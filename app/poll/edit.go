package poll

import (
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
)

const (
	dateFieldMaxLength = len("MM/DD")
	timeFieldMaxLength = len("HH:MM")
)

type scheduleInput struct {
	date      string
	startTime string
	endTime   string
}

func (s scheduleInput) specified() bool {
	return strings.TrimSpace(s.date) != "" || strings.TrimSpace(s.startTime) != "" || strings.TrimSpace(s.endTime) != ""
}

var (
	errInvalidScheduleFormat   = errors.New("invalid event date or time format")
	errScheduleEndsBeforeStart = errors.New("event must end after it starts")
	errScheduleStartsInPast    = errors.New("event must start in the future")
)

func findScheduledEvent(session pollSession, guildID string, pollMessage *discordgo.Message, botUserID string, i18n I18n) (*discordgo.GuildScheduledEvent, string) {
	events, err := linkedEvents(session, guildID, pollMessage, botUserID)
	if err != nil {
		log.Println("Failed to fetch the poll's scheduled events:", err)
		return nil, i18n.PollEditFailed
	}
	if len(events) == 0 {
		return nil, i18n.PollEditEventNotFound
	}
	for _, event := range events {
		if event.Status == discordgo.GuildScheduledEventStatusScheduled {
			return event, ""
		}
	}
	return nil, i18n.PollEditEventNotScheduled
}

func currentSchedule(event *discordgo.GuildScheduledEvent, location *time.Location) (start time.Time, end *time.Time) {
	start = event.ScheduledStartTime.In(location)
	if event.ScheduledEndTime == nil {
		return start, nil
	}
	inLocation := event.ScheduledEndTime.In(location)
	return start, &inLocation
}

type scheduleCheck struct {
	start                                 time.Time
	end                                   *time.Time
	dateInvalid, startInvalid, endInvalid bool
	endsBeforeStart, startsInPast         bool
}

func (c scheduleCheck) err() error {
	switch {
	case c.dateInvalid || c.startInvalid || c.endInvalid:
		return errInvalidScheduleFormat
	case c.endsBeforeStart:
		return errScheduleEndsBeforeStart
	case c.startsInPast:
		return errScheduleStartsInPast
	default:
		return nil
	}
}

func (c scheduleCheck) formReasons(i18n I18n) []string {
	var reasons []string
	for _, problem := range []struct {
		found  bool
		reason string
	}{
		{c.dateInvalid, i18n.PollEditDateInvalid},
		{c.startInvalid, i18n.PollEditStartTimeInvalid},
		{c.endInvalid, i18n.PollEditEndTimeInvalid},
		{c.endsBeforeStart, i18n.PollEditInvalidRange},
		{c.startsInPast, i18n.PollEditStartInPast},
	} {
		if problem.found {
			reasons = append(reasons, problem.reason)
		}
	}
	return reasons
}

// A time that is entered lands on the event day, so an edit can never move the event across midnight.
// Times that are not entered keep their exact instants, shifted only by a new date, so the event day
// does not drift with the time zone the invoker's language maps to.
// An invalid date leaves the times on the current day, which still tells whether the start comes
// before the end, but not whether it is in the future.
func checkSchedule(event *discordgo.GuildScheduledEvent, input scheduleInput, now time.Time) scheduleCheck {
	var check scheduleCheck
	currentStart, currentEnd := currentSchedule(event, now.Location())

	day := midnight(currentStart)
	shiftDays := 0
	if date := strings.TrimSpace(input.date); date != "" {
		newDay, err := parseEventDate(date, now)
		if err != nil {
			check.dateInvalid = true
		} else {
			shiftDays = daysBetween(day, newDay)
			day = newDay
		}
	}

	start, err := atClock(day, strings.TrimSpace(input.startTime), currentStart.AddDate(0, 0, shiftDays))
	check.startInvalid = err != nil
	if endTime := strings.TrimSpace(input.endTime); endTime != "" {
		resolved, err := atClock(day, endTime, time.Time{})
		check.endInvalid = err != nil
		check.end = &resolved
	} else if currentEnd != nil {
		shifted := currentEnd.AddDate(0, 0, shiftDays)
		check.end = &shifted
	}
	check.start = start

	if !check.startInvalid && !check.endInvalid && check.end != nil && !start.Before(*check.end) {
		check.endsBeforeStart = true
	}
	if !check.dateInvalid && !check.startInvalid && !start.After(now) {
		check.startsInPast = true
	}
	return check
}

func midnight(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
}

func daysBetween(from, to time.Time) int {
	fromDate := time.Date(from.Year(), from.Month(), from.Day(), 0, 0, 0, 0, time.UTC)
	toDate := time.Date(to.Year(), to.Month(), to.Day(), 0, 0, 0, 0, time.UTC)
	return int(toDate.Sub(fromDate).Hours() / 24)
}

// Next year is also tried so that 02/29 resolves to the coming leap day.
func parseEventDate(value string, now time.Time) (time.Time, error) {
	today := midnight(now)
	for _, year := range []int{now.Year(), now.Year() + 1} {
		date, err := time.ParseInLocation("2006/01/02", fmt.Sprintf("%d/%s", year, value), now.Location())
		if err == nil && !date.Before(today) {
			return date, nil
		}
	}
	return time.Time{}, errInvalidScheduleFormat
}

func atClock(day time.Time, value string, fallback time.Time) (time.Time, error) {
	if value == "" {
		return fallback, nil
	}
	clock, err := time.Parse("15:04", value)
	if err != nil {
		return time.Time{}, errInvalidScheduleFormat
	}
	return time.Date(day.Year(), day.Month(), day.Day(), clock.Hour(), clock.Minute(), 0, 0, day.Location()), nil
}

func onDayAt(day, clock time.Time) time.Time {
	return time.Date(day.Year(), day.Month(), day.Day(), clock.Hour(), clock.Minute(), clock.Second(), 0, day.Location())
}

func scheduleRejection(err error, invalidFormat string, i18n I18n) string {
	switch {
	case errors.Is(err, errScheduleEndsBeforeStart):
		return i18n.PollEditInvalidRange
	case errors.Is(err, errScheduleStartsInPast):
		return i18n.PollEditStartInPast
	default:
		return invalidFormat
	}
}

func formatSchedule(start time.Time, end *time.Time) string {
	if end == nil {
		return start.Format("01/02 15:04")
	}
	return start.Format("01/02 15:04") + "–" + end.Format("15:04")
}
