package util

import "testing"

func TestNewIBAN(t *testing.T) {
	seen := make(map[string]bool)
	for range 1000 {
		iban := NewIBAN()
		if !ValidIBAN(iban) {
			t.Fatalf("NewIBAN() = %q, not a valid IBAN", iban)
		}
		if got := iban[4:12]; got != ibanBankCode {
			t.Fatalf("NewIBAN() = %q, bank code %q, want %q", iban, got, ibanBankCode)
		}
		if seen[iban] {
			t.Fatalf("NewIBAN() returned %q twice", iban)
		}
		seen[iban] = true
	}
}

func TestValidIBAN(t *testing.T) {
	const valid = "PL61109010140000071219812874"

	tests := []struct {
		name string
		iban string
		want bool
	}{
		{"valid", valid, true},
		{"changed digit", "PL61109010140000071219812875", false},
		{"swapped digits", "PL61109010140000071219812847", false},
		{"wrong check digits", "PL62109010140000071219812874", false},
		{"lowercase country", "pl61109010140000071219812874", false},
		{"other country", "DE89370400440532013000", false},
		{"with spaces", "PL61 1090 1014 0000 0712 1981 2874", false},
		{"too short", valid[:27], false},
		{"too long", valid + "0", false},
		{"letter in account number", "PL6110901014000007121981287A", false},
		{"empty", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ValidIBAN(tt.iban); got != tt.want {
				t.Errorf("ValidIBAN(%q) = %v, want %v", tt.iban, got, tt.want)
			}
		})
	}
}
