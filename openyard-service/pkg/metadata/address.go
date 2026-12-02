package metadata

import (
	"regexp"
	"strings"
)

// postalCodeAndCity matches the "PLZ Ort" part of a one-line address.
var postalCodeAndCity = regexp.MustCompile(`^(\d{5})\s+(\S.*)$`)

// SplitAddress takes a one-line address whose parts are separated by ";"
// and returns its fields:
//
//	Name[; name addition]; street and number[; district]; PLZ city[; country]
//	"Aldi GmbH & Co Beucha KG; Gebrüder-Helfmann-Straße 8; Beucha; 04824 Brandis; Deutschland"
//	→ name, street, sub_locality, postal_code, city, country
//
// The "PLZ city" part (five digits) is the anchor. The street is the last
// part before it that contains a digit; parts between street and PLZ are the
// district (sub_locality), parts between name and street the name_addition.
// Without a part that contains a digit, the parts before the PLZ cannot be
// told apart: they all become name_addition and no street is returned.
// Without a PLZ part only name (and name_addition) are returned.
func SplitAddress(address string) map[string]string {
	var parts []string
	for _, part := range strings.Split(address, ";") {
		if part = strings.TrimSpace(part); part != "" {
			parts = append(parts, part)
		}
	}
	fields := make(map[string]string)
	if len(parts) == 0 {
		return fields
	}
	fields["name"] = parts[0]

	postalIndex := -1
	for index := 1; index < len(parts); index++ {
		if match := postalCodeAndCity.FindStringSubmatch(parts[index]); match != nil {
			postalIndex = index
			fields["postal_code"] = match[1]
			fields["city"] = strings.TrimSpace(match[2])
			break
		}
	}
	beforePostal := parts[1:]
	if postalIndex >= 0 {
		beforePostal = parts[1:postalIndex]
		if postalIndex+1 < len(parts) {
			fields["country"] = strings.Join(parts[postalIndex+1:], "; ")
		}
	}

	streetIndex := -1
	if postalIndex >= 0 {
		for index := len(beforePostal) - 1; index >= 0; index-- {
			if strings.ContainsAny(beforePostal[index], "0123456789") {
				streetIndex = index
				break
			}
		}
	}
	nameAddition := beforePostal
	if streetIndex >= 0 {
		fields["street"] = beforePostal[streetIndex]
		nameAddition = beforePostal[:streetIndex]
		if district := beforePostal[streetIndex+1:]; len(district) > 0 {
			fields["sub_locality"] = strings.Join(district, "; ")
		}
	}
	if len(nameAddition) > 0 {
		fields["name_addition"] = strings.Join(nameAddition, "; ")
	}
	return fields
}

// AddressMetadata returns the storage keys derived from the one-line address
// fields of the user's namespace (NamespaceConfig.AddressFields): for
// "DEBITOR: recipient" the DocIndex value of DEBITOR is split (SplitAddress)
// into recipient.name, recipient.street, recipient.postal_code, ... The
// original key is stored unchanged by the caller.
func (c *Config) AddressMetadata(login string, index map[string]string) map[string]string {
	addressFields := c.NamespaceForUser(login).AddressFields
	derived := make(map[string]string)
	if len(addressFields) == 0 {
		return derived
	}
	for clientKey, value := range index {
		for fieldKey, targetPrefix := range addressFields {
			if targetPrefix == "" || !strings.EqualFold(clientKey, fieldKey) {
				continue
			}
			for field, fieldValue := range SplitAddress(value) {
				derived[strings.ToLower(targetPrefix)+"."+field] = fieldValue
			}
		}
	}
	return derived
}
