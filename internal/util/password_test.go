package util

import (
	"errors"
	"strings"
	"testing"
)

func TestPasswordMatches(t *testing.T) {
	hash, err := HashPassword("correct horse")
	if err != nil {
		t.Fatalf("HashPassword: %v", err)
	}

	tests := []struct {
		name     string
		password string
		want     bool
	}{
		{"same password", "correct horse", true},
		{"changed letter", "correct horsf", false},
		{"different case", "Correct horse", false},
		{"empty", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := PasswordMatches(hash, tt.password)
			if err != nil {
				t.Fatalf("PasswordMatches: %v", err)
			}
			if got != tt.want {
				t.Errorf("PasswordMatches(%q) = %v, want %v", tt.password, got, tt.want)
			}
		})
	}
}

func TestPasswordMatchesBrokenHash(t *testing.T) {
	if got, err := PasswordMatches("not a hash", "password"); err == nil || got {
		t.Fatalf("PasswordMatches with broken hash = %v, %v, want false and an error", got, err)
	}
}

func TestHashPasswordLength(t *testing.T) {
	tests := []struct {
		name     string
		password string
		wantErr  error
	}{
		{"72 bytes", strings.Repeat("a", 72), nil},
		{"73 bytes", strings.Repeat("a", 73), ErrPasswordTooLong},
		{"37 two-byte letters", strings.Repeat("ą", 37), ErrPasswordTooLong},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := HashPassword(tt.password); !errors.Is(err, tt.wantErr) {
				t.Errorf("HashPassword error = %v, want %v", err, tt.wantErr)
			}
		})
	}
}
