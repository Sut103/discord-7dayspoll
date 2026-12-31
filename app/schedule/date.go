package schedule

import (
	"fmt"
	"time"
)

func GetDays(day time.Time, numDays int) []time.Time {
	days := make([]time.Time, numDays)
	for i := range days {
		days[i] = day.AddDate(0, 0, i)
	}
	return days
}

func Midnight(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
}

func DaysBetween(from, to time.Time) int {
	fromDate := time.Date(from.Year(), from.Month(), from.Day(), 0, 0, 0, 0, time.UTC)
	toDate := time.Date(to.Year(), to.Month(), to.Day(), 0, 0, 0, 0, time.UTC)
	return int(toDate.Sub(fromDate).Hours() / 24)
}

// Next year is also tried so that 02/29 resolves to the coming leap day.
func ParseEventDate(value string, now time.Time) (time.Time, error) {
	today := Midnight(now)
	for _, year := range []int{now.Year(), now.Year() + 1} {
		date, err := time.ParseInLocation("2006/01/02", fmt.Sprintf("%d/%s", year, value), now.Location())
		if err == nil && !date.Before(today) {
			return date, nil
		}
	}
	return time.Time{}, ErrInvalidScheduleFormat
}

func ParseUpcomingDate(monthDay string, now time.Time) (time.Time, error) {
	date, err := time.ParseInLocation("2006/01/02", fmt.Sprintf("%d/%s", now.Year(), monthDay), now.Location())
	if err != nil {
		return time.Time{}, err
	}
	if Midnight(now).After(date) {
		date = date.AddDate(1, 0, 0)
	}
	return date, nil
}
