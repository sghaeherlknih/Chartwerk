package market

import (
	"time"
	// The runtime image has no zone database; embedding it keeps New York time correct.
	_ "time/tzdata"
)

// US stock market hours (NYSE and Nasdaq share them): regular trading from 09:30 to 16:00
// New York time on weekdays, closed on exchange holidays, closing at 13:00 on a few days around
// holidays. Stock charts show regular-hours data only, like most charting services by default.
//
// The holiday rules below are the exchanges' published rules (with the observance shifts for
// weekends), so no yearly table has to be maintained.

var newYork = mustLoadLocation("America/New_York")

const (
	sessionOpenMinute  = 9*60 + 30
	sessionCloseMinute = 16 * 60
	earlyCloseMinute   = 13 * 60
)

func mustLoadLocation(name string) *time.Location {
	location, err := time.LoadLocation(name)
	if err != nil {
		panic("load time zone " + name + ": " + err.Error())
	}
	return location
}

// tradingSession is one day's regular trading hours.
type tradingSession struct {
	Open  time.Time
	Close time.Time
}

// sessionOn returns the regular session of the given New York calendar day; ok is false on
// weekends and holidays.
func sessionOn(year int, month time.Month, day int) (tradingSession, bool) {
	date := time.Date(year, month, day, 0, 0, 0, 0, newYork)
	if weekday := date.Weekday(); weekday == time.Saturday || weekday == time.Sunday || isHoliday(date) {
		return tradingSession{}, false
	}
	closeMinute := sessionCloseMinute
	if isEarlyClose(date) {
		closeMinute = earlyCloseMinute
	}
	return tradingSession{
		Open:  time.Date(year, month, day, 0, sessionOpenMinute, 0, 0, newYork),
		Close: time.Date(year, month, day, 0, closeMinute, 0, 0, newYork),
	}, true
}

// sessionAt returns the session that is open at t; ok is false outside regular hours.
func sessionAt(t time.Time) (tradingSession, bool) {
	local := t.In(newYork)
	session, ok := sessionOn(local.Year(), local.Month(), local.Day())
	if !ok || t.Before(session.Open) || !t.Before(session.Close) {
		return tradingSession{}, false
	}
	return session, true
}

// MarketOpen reports whether US stocks trade in regular hours at t.
func MarketOpen(t time.Time) bool {
	_, ok := sessionAt(t)
	return ok
}

// NextMarketOpen returns the start of the next regular session after t (t itself when a
// session opens exactly then).
func NextMarketOpen(t time.Time) time.Time {
	local := t.In(newYork)
	for offset := 0; offset < 14; offset++ {
		day := local.AddDate(0, 0, offset)
		if session, ok := sessionOn(day.Year(), day.Month(), day.Day()); ok && !session.Open.Before(t) {
			return session.Open
		}
	}
	// Unreachable: no holiday rule closes the market for two weeks.
	return t.Add(24 * time.Hour)
}

// MarketClose returns the end of the session that is open at t; ok is false when none is.
func MarketClose(t time.Time) (time.Time, bool) {
	session, ok := sessionAt(t)
	return session.Close, ok
}

// newYorkDate returns the New York calendar day of t as midnight UTC of that date: the open time
// stock day bars use, so a day bar is labelled with its trading day in every time zone.
func newYorkDate(t time.Time) time.Time {
	local := t.In(newYork)
	return time.Date(local.Year(), local.Month(), local.Day(), 0, 0, 0, 0, time.UTC)
}

func isHoliday(date time.Time) bool {
	year, month, day := date.Year(), date.Month(), date.Day()
	for _, holiday := range holidays(year) {
		if holiday.month == month && holiday.day == day {
			return true
		}
	}
	return false
}

func isEarlyClose(date time.Time) bool {
	year, month, day := date.Year(), date.Month(), date.Day()
	weekday := date.Weekday()
	switch {
	case month == time.July && day == 3:
		// The day before Independence Day closes early when July 4 falls on Tuesday to Friday.
		return weekday >= time.Monday && weekday <= time.Thursday
	case month == time.December && day == 24:
		// Christmas Eve closes early on Monday to Thursday (on a Friday it is the holiday).
		return weekday >= time.Monday && weekday <= time.Thursday
	case month == time.November:
		thanksgiving := nthWeekday(year, time.November, time.Thursday, 4)
		return day == thanksgiving+1
	}
	return false
}

type monthDay struct {
	month time.Month
	day   int
}

// holidays returns the exchange holidays of year with their observed dates.
func holidays(year int) []monthDay {
	result := make([]monthDay, 0, 10)
	// New Year's Day: Sunday moves to Monday; Saturday is not observed.
	if newYear := time.Date(year, time.January, 1, 0, 0, 0, 0, time.UTC); newYear.Weekday() != time.Saturday {
		result = append(result, observed(newYear))
	}
	easter := easterSunday(year)
	goodFriday := easter.AddDate(0, 0, -2)
	result = append(result,
		monthDay{time.January, nthWeekday(year, time.January, time.Monday, 3)},   // Martin Luther King Jr. Day
		monthDay{time.February, nthWeekday(year, time.February, time.Monday, 3)}, // Washington's Birthday
		monthDay{goodFriday.Month(), goodFriday.Day()},
		monthDay{time.May, lastWeekday(year, time.May, time.Monday)}, // Memorial Day
	)
	if year >= 2022 {
		result = append(result, observed(time.Date(year, time.June, 19, 0, 0, 0, 0, time.UTC))) // Juneteenth
	}
	result = append(result,
		observed(time.Date(year, time.July, 4, 0, 0, 0, 0, time.UTC)),              // Independence Day
		monthDay{time.September, nthWeekday(year, time.September, time.Monday, 1)}, // Labor Day
		monthDay{time.November, nthWeekday(year, time.November, time.Thursday, 4)}, // Thanksgiving
		observed(time.Date(year, time.December, 25, 0, 0, 0, 0, time.UTC)),         // Christmas
	)
	return result
}

// observed moves a holiday on Saturday to Friday and one on Sunday to Monday.
func observed(date time.Time) monthDay {
	switch date.Weekday() {
	case time.Saturday:
		date = date.AddDate(0, 0, -1)
	case time.Sunday:
		date = date.AddDate(0, 0, 1)
	}
	return monthDay{date.Month(), date.Day()}
}

// nthWeekday returns the day of month of the n-th given weekday.
func nthWeekday(year int, month time.Month, weekday time.Weekday, n int) int {
	first := time.Date(year, month, 1, 0, 0, 0, 0, time.UTC)
	offset := (int(weekday) - int(first.Weekday()) + 7) % 7
	return 1 + offset + (n-1)*7
}

// lastWeekday returns the day of month of the last given weekday.
func lastWeekday(year int, month time.Month, weekday time.Weekday) int {
	last := time.Date(year, month+1, 0, 0, 0, 0, 0, time.UTC)
	offset := (int(last.Weekday()) - int(weekday) + 7) % 7
	return last.Day() - offset
}

// easterSunday computes the Gregorian Easter date (anonymous Gregorian algorithm).
func easterSunday(year int) time.Time {
	a := year % 19
	b, c := year/100, year%100
	d, e := b/4, b%4
	f := (b + 8) / 25
	g := (b - f + 1) / 3
	h := (19*a + b - d - g + 15) % 30
	i, k := c/4, c%4
	l := (32 + 2*e + 2*i - h - k) % 7
	m := (a + 11*h + 22*l) / 451
	month := (h + l - 7*m + 114) / 31
	day := (h+l-7*m+114)%31 + 1
	return time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.UTC)
}
