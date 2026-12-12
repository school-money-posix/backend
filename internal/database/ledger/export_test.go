package ledger

import "gorm.io/gorm"

func NewWithIBANs(db *gorm.DB, ibans ...string) Ledger {
	next := 0
	return &ledger{
		db: db,
		newIBAN: func() string {
			iban := ibans[min(next, len(ibans)-1)]
			next++
			return iban
		},
	}
}
