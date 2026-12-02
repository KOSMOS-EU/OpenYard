package metadata

import (
	"reflect"
	"testing"
)

func TestSplitAddress(t *testing.T) {
	cases := map[string]map[string]string{
		"Aldi GmbH & Co Beucha KG; Gebrüder-Helfmann-Straße 8; Beucha; 04824 Brandis; Deutschland": {
			"name": "Aldi GmbH & Co Beucha KG", "street": "Gebrüder-Helfmann-Straße 8", "sub_locality": "Beucha",
			"postal_code": "04824", "city": "Brandis", "country": "Deutschland"},
		"Anna Muster; Markt 3; 04821 Brandis": {
			"name": "Anna Muster", "street": "Markt 3", "postal_code": "04821", "city": "Brandis"},
		"Muster GbR; z. Hd. Herrn Muster; Hauptstraße 12 a; 04821 Brandis; Deutschland": {
			"name": "Muster GbR", "name_addition": "z. Hd. Herrn Muster", "street": "Hauptstraße 12 a",
			"postal_code": "04821", "city": "Brandis", "country": "Deutschland"},
		// no part with a digit before the PLZ: street and name addition cannot be told apart
		"Anna Muster; Am Anger; Polenz; 04821 Brandis; Deutschland": {
			"name": "Anna Muster", "name_addition": "Am Anger; Polenz", "postal_code": "04821", "city": "Brandis",
			"country": "Deutschland"},
		"Erbengemeinschaft Muster; Erbengemeinschaft Muster / Beispiel": {
			"name": "Erbengemeinschaft Muster", "name_addition": "Erbengemeinschaft Muster / Beispiel"},
		"Stadt Brandis": {"name": "Stadt Brandis"},
		" ; ":           {},
		"":              {},
	}
	for address, want := range cases {
		if got := SplitAddress(address); !reflect.DeepEqual(got, want) {
			t.Errorf("SplitAddress(%q)\n got %v\nwant %v", address, got, want)
		}
	}
}

func TestAddressMetadata(t *testing.T) {
	cfg := folderConfig(t)
	ns := cfg.Namespaces["saskia"]
	ns.AddressFields = map[string]string{"DEBITOR": "recipient"}
	cfg.Namespaces["saskia"] = ns

	index := map[string]string{"Debitor": "Anna Muster; Markt 3; 04821 Brandis", "HH_JAHR": "2026"}
	want := map[string]string{"recipient.name": "Anna Muster", "recipient.street": "Markt 3",
		"recipient.postal_code": "04821", "recipient.city": "Brandis"}
	if got := cfg.AddressMetadata("saskia", index); !reflect.DeepEqual(got, want) {
		t.Errorf("AddressMetadata = %v, want %v", got, want)
	}
	if got := cfg.AddressMetadata("someone", index); len(got) != 0 {
		t.Errorf("AddressMetadata without address_fields = %v, want empty", got)
	}
}
