package util

import (
	"time"
	_ "time/tzdata"
)

var warsaw = mustLoadLocation("Europe/Warsaw")

func mustLoadLocation(name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		panic("load location " + name + ": " + err.Error())
	}
	return loc
}

// SettlementTime is when an outgoing bank transfer ordered at created counts as booked:
// the end of the next business day in Poland. Saturdays and Sundays are skipped; public holidays are not.
func SettlementTime(created time.Time) time.Time {
	local := created.In(warsaw)
	day := time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, warsaw)
	for {
		day = day.AddDate(0, 0, 1)
		if wd := day.Weekday(); wd != time.Saturday && wd != time.Sunday {
			break
		}
	}
	return day.AddDate(0, 0, 1)
}
