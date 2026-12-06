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

func currentSchedule(event *discordgo.GuildScheduledEvent, location *time.Location) (start, end time.Time) {
	start = event.ScheduledStartTime.In(location)
	if event.ScheduledEndTime == nil {
		return start, start
	}
	return start, event.ScheduledEndTime.In(location)
}

// The new start and end share one day, so an event can never be moved across midnight.
func resolveSchedule(event *discordgo.GuildScheduledEvent, input scheduleInput, now time.Time) (start, end time.Time, err error) {
	currentStart, currentEnd := currentSchedule(event, now.Location())

	day := currentStart
	if date := strings.TrimSpace(input.date); date != "" {
		if day, err = parseEventDate(date, now); err != nil {
			return time.Time{}, time.Time{}, err
		}
	}
	if start, err = atClock(day, strings.TrimSpace(input.startTime), currentStart); err != nil {
		return time.Time{}, time.Time{}, err
	}
	if end, err = atClock(day, strings.TrimSpace(input.endTime), currentEnd); err != nil {
		return time.Time{}, time.Time{}, err
	}

	if !start.Before(end) {
		return time.Time{}, time.Time{}, errScheduleEndsBeforeStart
	}
	if !start.After(now) {
		return time.Time{}, time.Time{}, errScheduleStartsInPast
	}
	return start, end, nil
}

// Next year is also tried so that 02/29 resolves to the coming leap day.
func parseEventDate(value string, now time.Time) (time.Time, error) {
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	for _, year := range []int{now.Year(), now.Year() + 1} {
		date, err := time.ParseInLocation("2006/01/02", fmt.Sprintf("%d/%s", year, value), now.Location())
		if err == nil && !date.Before(today) {
			return date, nil
		}
	}
	return time.Time{}, errInvalidScheduleFormat
}

func atClock(day time.Time, value string, current time.Time) (time.Time, error) {
	if value == "" {
		return onDayAt(day, current), nil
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

func scheduleRejection(err error, i18n I18n) string {
	switch {
	case errors.Is(err, errScheduleEndsBeforeStart):
		return i18n.PollEditInvalidRange
	case errors.Is(err, errScheduleStartsInPast):
		return i18n.PollEditStartInPast
	default:
		return i18n.PollEditInvalidFormat
	}
}

func formatSchedule(start, end time.Time) string {
	return start.Format("01/02 15:04") + "–" + end.Format("15:04")
}
