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

// A time that is entered lands on the event day, so an edit can never move the event across midnight.
// Times that are not entered keep their exact instants, shifted only by a new date, so the event day
// does not drift with the time zone the invoker's language maps to.
func resolveSchedule(event *discordgo.GuildScheduledEvent, input scheduleInput, now time.Time) (start time.Time, end *time.Time, err error) {
	currentStart, currentEnd := currentSchedule(event, now.Location())

	day := midnight(currentStart)
	shiftDays := 0
	if date := strings.TrimSpace(input.date); date != "" {
		newDay, err := parseEventDate(date, now)
		if err != nil {
			return time.Time{}, nil, err
		}
		shiftDays = daysBetween(day, newDay)
		day = newDay
	}

	if start, err = atClock(day, strings.TrimSpace(input.startTime), currentStart.AddDate(0, 0, shiftDays)); err != nil {
		return time.Time{}, nil, err
	}
	if endTime := strings.TrimSpace(input.endTime); endTime != "" {
		resolved, err := atClock(day, endTime, time.Time{})
		if err != nil {
			return time.Time{}, nil, err
		}
		end = &resolved
	} else if currentEnd != nil {
		shifted := currentEnd.AddDate(0, 0, shiftDays)
		end = &shifted
	}

	if end != nil && !start.Before(*end) {
		return time.Time{}, nil, errScheduleEndsBeforeStart
	}
	if !start.After(now) {
		return time.Time{}, nil, errScheduleStartsInPast
	}
	return start, end, nil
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
