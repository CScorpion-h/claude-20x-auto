package randomiban

import (
	"regexp"
	"testing"
)

func TestGenerateGermany(t *testing.T) {
	re := regexp.MustCompile(`^DE\d{2}50010517\d{10}$`)
	for i := 0; i < 20; i++ {
		iban, err := Generate("DE")
		if err != nil {
			t.Fatal(err)
		}
		if !re.MatchString(iban) {
			t.Fatalf("unexpected DE iban: %s", iban)
		}
		if !validIBANMod97(iban) {
			t.Fatalf("mod97 fail: %s", iban)
		}
	}
}

func TestGenerateSEPA(t *testing.T) {
	for _, iso := range []string{"DE", "NL", "BE", "AT", "LU", "IE", "ES", "IT", "FR", "PT", "FI", "GB"} {
		iban, err := Generate(iso)
		if err != nil {
			t.Fatalf("%s: %v", iso, err)
		}
		if len(iban) < 15 {
			t.Fatalf("%s too short: %s", iso, iban)
		}
		if !validIBANMod97(iban) {
			t.Fatalf("%s mod97 fail: %s", iso, iban)
		}
	}
}

func validIBANMod97(iban string) bool {
	iban = iban[4:] + iban[:4]
	s := replaceChars(iban)
	return modInt(s, 97) == 1
}
