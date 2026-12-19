package util

import (
	"crypto/rand"
	"fmt"
	"math/big"
	"strings"
)

const (
	accessCodeLength   = 6
	accessCodeAlphabet = "23456789ABCDEFGHJKMNPQRSTUVWXYZ"
)

var accessCodeAlphabetSize = big.NewInt(int64(len(accessCodeAlphabet)))

func NewAccessCode() string {
	code := make([]byte, accessCodeLength)
	for i := range code {
		n, err := rand.Int(rand.Reader, accessCodeAlphabetSize)
		if err != nil {
			panic(fmt.Sprintf("generate access code: %v", err))
		}
		code[i] = accessCodeAlphabet[n.Int64()]
	}
	return string(code)
}

func NormalizeAccessCode(s string) string {
	return strings.ToUpper(strings.ReplaceAll(strings.Join(strings.Fields(s), ""), "-", ""))
}

func FormatAccessCode(code string) string {
	if len(code) != accessCodeLength {
		return code
	}
	return code[:accessCodeLength/2] + "-" + code[accessCodeLength/2:]
}
