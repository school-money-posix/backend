package util

import (
	"testing"
	"time"
)

func TestSettlementTime(t *testing.T) {
	tests := []struct {
		name    string
		created time.Time
		want    time.Time
	}{
		{"tuesday morning", time.Date(2026, 12, 15, 9, 30, 0, 0, warsaw), time.Date(2026, 12, 17, 0, 0, 0, 0, warsaw)},
		{"tuesday late evening", time.Date(2026, 12, 15, 23, 59, 0, 0, warsaw), time.Date(2026, 12, 17, 0, 0, 0, 0, warsaw)},
		{"thursday", time.Date(2026, 12, 17, 12, 0, 0, 0, warsaw), time.Date(2026, 12, 19, 0, 0, 0, 0, warsaw)},
		{"friday skips the weekend", time.Date(2026, 12, 18, 10, 0, 0, 0, warsaw), time.Date(2026, 12, 22, 0, 0, 0, 0, warsaw)},
		{"saturday", time.Date(2026, 12, 19, 10, 0, 0, 0, warsaw), time.Date(2026, 12, 22, 0, 0, 0, 0, warsaw)},
		{"sunday", time.Date(2026, 12, 20, 10, 0, 0, 0, warsaw), time.Date(2026, 12, 22, 0, 0, 0, 0, warsaw)},
		{"UTC input is read in Warsaw time", time.Date(2026, 12, 15, 23, 30, 0, 0, time.UTC), time.Date(2026, 12, 18, 0, 0, 0, 0, warsaw)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := SettlementTime(tt.created); !got.Equal(tt.want) {
				t.Fatalf("SettlementTime(%s) = %s, want %s", tt.created, got, tt.want)
			}
		})
	}
}

func TestMaskIBAN(t *testing.T) {
	if got, want := MaskIBAN("PL27114020040000300201355387"), "PL27 … 5387"; got != want {
		t.Fatalf("MaskIBAN = %q, want %q", got, want)
	}
	if got := MaskIBAN("PL1"); got != "PL1" {
		t.Fatalf("MaskIBAN of a short value = %q, want it unchanged", got)
	}
}
