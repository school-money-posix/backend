package util

import (
	"strings"
	"testing"
)

func TestNewAccessCode(t *testing.T) {
	seen := make(map[string]bool)
	for range 1000 {
		code := NewAccessCode()
		if len(code) != accessCodeLength {
			t.Fatalf("NewAccessCode() = %q, length %d, want %d", code, len(code), accessCodeLength)
		}
		for _, c := range code {
			if !strings.ContainsRune(accessCodeAlphabet, c) {
				t.Fatalf("NewAccessCode() = %q, has %q outside the alphabet", code, c)
			}
		}
		if seen[code] {
			t.Fatalf("NewAccessCode() returned %q twice", code)
		}
		seen[code] = true
	}
}

func TestAccessCodeAlphabetHasNoLookAlikes(t *testing.T) {
	for _, c := range "01ILO" {
		if strings.ContainsRune(accessCodeAlphabet, c) {
			t.Fatalf("alphabet %q contains look-alike %q", accessCodeAlphabet, c)
		}
	}
}

func TestFormatAccessCode(t *testing.T) {
	tests := map[string]string{
		"K7P3QX": "K7P-3QX",
		"":       "",
		"K7P3Q":  "K7P3Q",
	}
	for code, want := range tests {
		if got := FormatAccessCode(code); got != want {
			t.Fatalf("FormatAccessCode(%q) = %q, want %q", code, got, want)
		}
	}
}

func TestNormalizeAccessCode(t *testing.T) {
	for _, code := range []string{"K7P3QX", "K7P-3QX", "k7p-3qx", " k7p 3qx\n"} {
		if got := NormalizeAccessCode(code); got != "K7P3QX" {
			t.Fatalf("NormalizeAccessCode(%q) = %q, want K7P3QX", code, got)
		}
	}
}
