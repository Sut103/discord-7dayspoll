package schedule

import "time"

func AtClock(day time.Time, value string, fallback time.Time) (time.Time, error) {
	if value == "" {
		return fallback, nil
	}
	clock, err := time.Parse("15:04", value)
	if err != nil {
		return time.Time{}, ErrInvalidScheduleFormat
	}
	return time.Date(day.Year(), day.Month(), day.Day(), clock.Hour(), clock.Minute(), 0, 0, day.Location()), nil
}

func onDayAt(day, clock time.Time) time.Time {
	return time.Date(day.Year(), day.Month(), day.Day(), clock.Hour(), clock.Minute(), clock.Second(), 0, day.Location())
}

func EndOfDay(day time.Time) time.Time {
	return time.Date(day.Year(), day.Month(), day.Day(), 23, 59, 59, 0, day.Location())
}
