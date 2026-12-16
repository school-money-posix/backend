package class

import "gorm.io/gorm"

func NewWithAccessCodes(db *gorm.DB, codes ...string) ClassRepository {
	next := 0
	return &classRepository{
		db: db,
		newAccessCode: func() string {
			code := codes[min(next, len(codes)-1)]
			next++
			return code
		},
	}
}
