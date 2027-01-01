package poll

import (
	"7dayspoll/schedule"
	"errors"
	"log"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
)

type scheduleInput struct {
	date      string
	startTime string
	endTime   string
}

func (s scheduleInput) specified() bool {
	return strings.TrimSpace(s.date) != "" || strings.TrimSpace(s.startTime) != "" || strings.TrimSpace(s.endTime) != ""
}

var errScheduleStartsInPast = errors.New("event must start in the future")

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
		return schedule.ErrInvalidScheduleFormat
	case c.endsBeforeStart:
		return schedule.ErrScheduleEndsBeforeStart
	case c.startsInPast:
		return errScheduleStartsInPast
	default:
		return nil
	}
}

// Until the correction moves the event, its times are judged and reported as they will be on the
// confirmed day. A kept start that has passed there is fine as long as the correction can delay it.
func (c scheduleCheck) onConfirmedDay(confirmedDay time.Time, startEntered bool, now time.Time) scheduleCheck {
	if c.startInvalid {
		return c
	}
	start, end := schedule.EventTimesOnDay(confirmedDay, c.start, c.end)
	delayedStart := schedule.ResolveEventStartTime(start, now)
	fits := c.endInvalid || delayedStart.Before(end)
	c.endsBeforeStart = c.endsBeforeStart || !c.endInvalid && !start.Before(end)
	c.startsInPast = !start.After(now) && (startEntered || !fits)
	c.start = delayedStart.In(now.Location())
	end = end.In(now.Location())
	c.end = &end
	return c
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

	day := schedule.Midnight(currentStart)
	shiftDays := 0
	if date := strings.TrimSpace(input.date); date != "" {
		newDay, err := schedule.ParseEventDate(date, now)
		if err != nil {
			check.dateInvalid = true
		} else {
			shiftDays = schedule.DaysBetween(day, newDay)
			day = newDay
		}
	}

	start, err := schedule.AtClock(day, strings.TrimSpace(input.startTime), currentStart.AddDate(0, 0, shiftDays))
	check.startInvalid = err != nil
	if endTime := strings.TrimSpace(input.endTime); endTime != "" {
		resolved, err := schedule.AtClock(day, endTime, time.Time{})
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

func scheduleRejection(err error, invalidFormat string, i18n I18n) string {
	switch {
	case errors.Is(err, schedule.ErrScheduleEndsBeforeStart):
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
