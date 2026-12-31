package schedule

import "time"

// The event is placed on the final candidate day because once its scheduled
// start time passes it begins automatically, and its start time can no longer
// be updated after the date is decided.
func FinalCandidateDay(start time.Time, numDays int) time.Time {
	days := GetDays(start, numDays)
	return Midnight(days[len(days)-1])
}

func ResolveEventWindow(finalDay time.Time, startTime, endTime string) (start, end time.Time, err error) {
	if start, err = AtClock(finalDay, startTime, finalDay); err != nil {
		return time.Time{}, time.Time{}, err
	}
	if end, err = AtClock(finalDay, endTime, EndOfDay(finalDay)); err != nil {
		return time.Time{}, time.Time{}, err
	}
	if !start.Before(end) {
		return time.Time{}, time.Time{}, ErrScheduleEndsBeforeStart
	}
	return start, end, nil
}

// ResolveEventStartTime returns the guild scheduled event's start time,
// bumped to now+1 minute if scheduledStart has already passed (Discord
// requires the scheduled start time to be in the future).
func ResolveEventStartTime(scheduledStart, now time.Time) time.Time {
	if scheduledStart.Before(now) {
		return now.Add(1 * time.Minute)
	}
	return scheduledStart
}

func ResolveCorrectedEventTimes(confirmedDay, currentStart time.Time, currentEnd *time.Time, now time.Time) (time.Time, time.Time) {
	location := confirmedDay.Location()
	start := ResolveEventStartTime(onDayAt(confirmedDay, currentStart.In(location)), now)
	end := EndOfDay(confirmedDay)
	if currentEnd != nil {
		end = onDayAt(confirmedDay, currentEnd.In(location))
	}
	return start, end
}
