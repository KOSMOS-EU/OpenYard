package handlers

import (
	"context"
	"fmt"
	"strings"
	"time"

	rpc "github.com/cs3org/go-cs3apis/cs3/rpc/v1beta1"
	provider "github.com/cs3org/go-cs3apis/cs3/storage/provider/v1beta1"
	"github.com/rs/zerolog/log"
)

// ruleFolderID applies the namespace's folder templates to an import and
// returns the FolderID (encoded ObjectID) of the resulting folder, creating
// missing levels. Empty when no template applies or the folder cannot be
// prepared; the caller then uploads to the space root as before.
func (h *Handlers) ruleFolderID(ctx context.Context, login, docType, spaceID string, entries []DocIndexEntry) string {
	if h.gw == nil || h.gw.Gateway == nil {
		return ""
	}
	index := make(map[string]string, len(entries))
	for _, entry := range entries {
		index[entry.Key] = entry.Value
	}
	now := time.Now()
	// File plan lookup first (metadata config "lookups"), then the path templates
	if folderID, ok := h.lookupFolderID(ctx, login, docType, index, now); ok {
		return folderID
	}
	folderPath := h.metaConfig().FolderPath(login, docType, index, now)
	if folderPath == "" {
		return ""
	}
	folderID, err := h.ensureFolderPath(ctx, spaceID, folderPath)
	if err != nil {
		log.Warn().Err(err).Str("docType", docType).Str("folder", folderPath).
			Msg("folder rule: cannot prepare folder, importing to space root")
		return ""
	}
	log.Debug().Str("docType", docType).Str("folder", folderPath).Msg("folder rule applied")
	h.applyFolderType(ctx, login, docType, index, now, folderID, folderPath)
	return folderID
}

// ensureFolderPath walks folderPath below the target space root (spaceID, or
// the personal/first project space like the uploader) and creates each
// missing level. Returns the encoded ObjectID of the last folder.
func (h *Handlers) ensureFolderPath(ctx context.Context, spaceID, folderPath string) (string, error) {
	root, err := h.importSpaceRoot(ctx, spaceID)
	if err != nil {
		return "", err
	}
	parent := root
	for _, segment := range strings.Split(folderPath, "/") {
		ref := &provider.Reference{ResourceId: parent, Path: "./" + escapeFolderName(segment)}
		statRes, err := h.gw.Gateway.Stat(ctx, &provider.StatRequest{Ref: ref})
		if err != nil {
			return "", fmt.Errorf("stat %s: %w", segment, err)
		}
		if statRes.Status.Code == rpc.Code_CODE_NOT_FOUND {
			createRes, err := h.gw.Gateway.CreateContainer(ctx, &provider.CreateContainerRequest{Ref: ref})
			if err != nil {
				return "", fmt.Errorf("create %s: %w", segment, err)
			}
			if createRes.Status.Code != rpc.Code_CODE_OK && createRes.Status.Code != rpc.Code_CODE_ALREADY_EXISTS {
				return "", fmt.Errorf("create %s: %s", segment, createRes.Status.Message)
			}
			if createRes.Status.Code == rpc.Code_CODE_OK {
				log.Info().Str("name", segment).Str("path", folderPath).Str("parent", encodeObjectID(parent)).
					Msg("folder rule: folder created")
			}
			statRes, err = h.gw.Gateway.Stat(ctx, &provider.StatRequest{Ref: ref})
			if err != nil {
				return "", fmt.Errorf("stat %s after create: %w", segment, err)
			}
		}
		if statRes.Status.Code != rpc.Code_CODE_OK || statRes.Info == nil || statRes.Info.Id == nil {
			return "", fmt.Errorf("stat %s: %s", segment, statRes.Status.GetMessage())
		}
		if statRes.Info.Type != provider.ResourceType_RESOURCE_TYPE_CONTAINER {
			return "", fmt.Errorf("%s exists and is not a folder", segment)
		}
		parent = statRes.Info.Id
	}
	return encodeObjectID(parent), nil
}

// importSpaceRoot resolves the space an import goes to: the given SpaceId, or
// the personal space, or the first project space (same order as upload.Reva).
func (h *Handlers) importSpaceRoot(ctx context.Context, spaceID string) (*provider.ResourceId, error) {
	if spaceID != "" {
		return decodeObjectID(spaceID)
	}
	spacesRes, err := h.gw.Gateway.ListStorageSpaces(ctx, &provider.ListStorageSpacesRequest{})
	if err != nil {
		return nil, fmt.Errorf("list spaces: %w", err)
	}
	if spacesRes.Status.Code != rpc.Code_CODE_OK {
		return nil, fmt.Errorf("list spaces: %s", spacesRes.Status.Message)
	}
	var selected *provider.StorageSpace
	for _, space := range spacesRes.StorageSpaces {
		if space.Root == nil {
			continue
		}
		if space.SpaceType == "personal" {
			selected = space
			break
		}
		if space.SpaceType == "project" && selected == nil {
			selected = space
		}
	}
	if selected == nil {
		return nil, fmt.Errorf("no space for import")
	}
	return selected.Root, nil
}

// spaceIDByName returns the encoded ObjectID of the root of the project space
// with the given name (metadata config "folder_space"). Error if the user
// does not see exactly one such space.
func (h *Handlers) spaceIDByName(ctx context.Context, spaceName string) (string, error) {
	if h.gw == nil || h.gw.Gateway == nil {
		return "", fmt.Errorf("no gateway")
	}
	spacesRes, err := h.gw.Gateway.ListStorageSpaces(ctx, &provider.ListStorageSpacesRequest{})
	if err != nil {
		return "", fmt.Errorf("list spaces: %w", err)
	}
	if spacesRes.Status.Code != rpc.Code_CODE_OK {
		return "", fmt.Errorf("list spaces: %s", spacesRes.Status.Message)
	}
	var matches []*provider.StorageSpace
	for _, space := range spacesRes.StorageSpaces {
		if space.Root != nil && space.Name == spaceName {
			matches = append(matches, space)
		}
	}
	switch len(matches) {
	case 0:
		return "", fmt.Errorf("space %q is not visible to the user", spaceName)
	case 1:
		return encodeObjectID(matches[0].Root), nil
	default:
		return "", fmt.Errorf("space name %q is not unique (%d spaces)", spaceName, len(matches))
	}
}

// folderTypeKey is the folder metadata the web UI reads the folder type from.
const folderTypeKey = "oy.ftype"

// applyFolderType sets the configured folder type (metadata config
// "folder_types") on the folder a path template filed into, unless the
// folder already carries a type. Only when the document type's own template
// produced folderPath (not folder_default). Failures are logged, the import
// goes on.
func (h *Handlers) applyFolderType(ctx context.Context, login, docType string, index map[string]string, now time.Time, folderID, folderPath string) {
	folderType := h.metaConfig().FolderType(login, docType)
	if folderType == "" {
		return
	}
	if ownPath, err := h.metaConfig().ExpandTemplate(login, h.metaConfig().NamespaceForUser(login).Folders[docType], docType, index, nil, now); err != nil || ownPath != folderPath {
		return
	}
	folder, err := decodeObjectID(folderID)
	if err != nil {
		return
	}
	if h.folderValue(ctx, folder, folderTypeKey) != "" {
		return
	}
	if err := h.setFolderMetadata(ctx, folder, map[string]string{folderTypeKey: folderType}); err != nil {
		log.Warn().Err(err).Str("folder", folderPath).Str("type", folderType).Msg("folder rule: cannot set folder type")
		return
	}
	log.Info().Str("folder", folderPath).Str("type", folderType).Msg("folder rule: folder type set")
}
