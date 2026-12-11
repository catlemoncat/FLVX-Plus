package repo

import (
	"testing"
	"time"
)

func TestAdvanceByMonthsClampsToMonthEnd(t *testing.T) {
	loc := time.FixedZone("CST", 8*3600)
	old := time.Local
	time.Local = loc
	defer func() { time.Local = old }()

	jan31 := time.Date(2026, time.January, 31, 10, 30, 0, 0, loc).UnixMilli()
	got := time.UnixMilli(advanceByMonths(jan31, 1)).In(loc)
	if got.Month() != time.February || got.Day() != 28 || got.Hour() != 10 || got.Minute() != 30 {
		t.Fatalf("Jan 31 + 1 month = %v, want Feb 28 10:30", got)
	}
	got = time.UnixMilli(advanceByMonths(jan31, 2)).In(loc)
	if got.Month() != time.March || got.Day() != 31 {
		t.Fatalf("Jan 31 + 2 months = %v, want Mar 31", got)
	}
	aug31 := time.Date(2026, time.August, 31, 0, 0, 0, 0, loc).UnixMilli()
	got = time.UnixMilli(advanceByMonths(aug31, 1)).In(loc)
	if got.Month() != time.September || got.Day() != 30 {
		t.Fatalf("Aug 31 + 1 month = %v, want Sep 30", got)
	}
	dec15 := time.Date(2026, time.December, 15, 0, 0, 0, 0, loc).UnixMilli()
	got = time.UnixMilli(advanceByMonths(dec15, 12)).In(loc)
	if got.Year() != 2027 || got.Month() != time.December || got.Day() != 15 {
		t.Fatalf("Dec 15 + 12 months = %v", got)
	}
}
