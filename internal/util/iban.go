package util

import (
	"crypto/rand"
	"fmt"
	"math/big"
	"strings"
)

const (
	ibanLength        = 28
	ibanBankCode      = "99900000"
	ibanCountryDigits = "2521"
)

var ibanAccountNumberSpace = big.NewInt(10_000_000_000_000_000)

func NewIBAN() string {
	n, err := rand.Int(rand.Reader, ibanAccountNumberSpace)
	if err != nil {
		panic(fmt.Sprintf("generate iban: %v", err))
	}
	bban := fmt.Sprintf("%s%016d", ibanBankCode, n)
	check := 98 - ibanMod97(bban, "00")
	return fmt.Sprintf("PL%02d%s", check, bban)
}

func ValidIBAN(s string) bool {
	if len(s) != ibanLength || s[:2] != "PL" {
		return false
	}
	for _, c := range s[2:] {
		if c < '0' || c > '9' {
			return false
		}
	}
	return ibanMod97(s[4:], s[2:4]) == 1
}

func NormalizeIBAN(s string) string {
	return strings.ToUpper(strings.Join(strings.Fields(s), ""))
}

func IsLedgerIBAN(s string) bool {
	return len(s) == ibanLength && s[4:12] == ibanBankCode
}

func ibanMod97(bban, checkDigits string) int {
	r := 0
	for _, part := range []string{bban, ibanCountryDigits, checkDigits} {
		for _, c := range part {
			r = (r*10 + int(c-'0')) % 97
		}
	}
	return r
}

// MaskIBAN keeps the country code, the check digits and the last four digits, e.g. "PL61 … 2874".
func MaskIBAN(s string) string {
	if len(s) < 8 {
		return s
	}
	return s[:4] + " … " + s[len(s)-4:]
}
