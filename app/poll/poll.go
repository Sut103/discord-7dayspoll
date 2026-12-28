package poll

import (
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
)

type Choice struct {
	Emoji string
	Name  string
}

func getDays(day time.Time, numDays int) []time.Time {
	days := make([]time.Time, numDays)
	for i := range days {
		days[i] = day.AddDate(0, 0, i)
	}
	return days
}

func getEmojis() []string {
	return []string{
		"1⃣",
		"2⃣",
		"3⃣",
		"4⃣",
		"5⃣",
		"6⃣",
		"7⃣",
		"❌",
	}
}

func getChoices(i18n I18n, startDate time.Time, numDays int) []Choice {
	days := getDays(startDate, numDays)
	emojis := getEmojis()

	choices := []Choice{}
	for i := 0; i < numDays; i++ {
		choices = append(choices, Choice{
			Emoji: emojis[i],
			Name:  fmt.Sprintf("%s (%s)", days[i].Format("01/02"), i18n.Weekdays[days[i].Weekday()]),
		})
	}
	absence := Choice{
		Emoji: emojis[7],
		Name:  i18n.Absence,
	}
	choices = append(choices, absence)
	return choices
}

type pollOptions struct {
	Title   string
	Start   time.Time
	NumDays int
	OptMap  map[string]*discordgo.ApplicationCommandInteractionDataOption
}

func parsePollOptions(interaction *discordgo.Interaction, i18n I18n, now time.Time) (*pollOptions, error) {
	// get timezone
	timezone, err := GetTimeZone(interaction.Locale)
	if err != nil {
		log.Println(http.StatusInternalServerError, "timezone error", err)
		return nil, err
	}
	// get options
	options := interaction.ApplicationCommandData().Options
	optMap := map[string]*discordgo.ApplicationCommandInteractionDataOption{}
	for _, opt := range options {
		optMap[opt.Name] = opt
	}
	title := ""
	if t, ok := optMap["title"]; ok {
		title = t.StringValue()
	}
	if title == "" {
		title = i18n.DefaultTitle
	}
	numDays := defaultNumDays
	if d, ok := optMap["days"]; ok {
		numDays = int(d.IntValue())
		if numDays < minNumDays {
			numDays = minNumDays
		} else if numDays > maxNumDays {
			numDays = maxNumDays
		}
	}
	// judgement start date
	now = now.In(timezone)
	start := midnight(now)
	if date, ok := optMap["start-date"]; ok {
		if upcoming, err := parseUpcomingDate(date.StringValue(), now); err == nil {
			start = upcoming
		}
	}
	return &pollOptions{
		Title:   title,
		Start:   start,
		NumDays: numDays,
		OptMap:  optMap,
	}, nil
}

func parseUpcomingDate(monthDay string, now time.Time) (time.Time, error) {
	date, err := time.ParseInLocation("2006/01/02", fmt.Sprintf("%d/%s", now.Year(), monthDay), now.Location())
	if err != nil {
		return time.Time{}, err
	}
	if midnight(now).After(date) {
		date = date.AddDate(1, 0, 0)
	}
	return date, nil
}

func buildMessageURL(guildID, channelID, messageID string) string {
	return fmt.Sprintf("https://discord.com/channels/%s/%s/%s", guildID, channelID, messageID)
}

func buildEventURL(guildID, eventID string) string {
	return fmt.Sprintf("https://discord.com/events/%s/%s", guildID, eventID)
}

const discordEventNameMaxLength = 100

// The event is placed on the final candidate day because once its scheduled
// start time passes it begins automatically, and its start time can no longer
// be updated after the date is decided.
func finalCandidateDay(start time.Time, numDays int) time.Time {
	days := getDays(start, numDays)
	day := days[len(days)-1]
	return time.Date(day.Year(), day.Month(), day.Day(), 0, 0, 0, 0, start.Location())
}

func resolvePollEventSchedule(opts *pollOptions) (start, end time.Time, err error) {
	return resolveEventWindow(finalCandidateDay(opts.Start, opts.NumDays), pollTimeOption(opts, "start-time"), pollTimeOption(opts, "end-time"))
}

func resolveEventWindow(finalDay time.Time, startTime, endTime string) (start, end time.Time, err error) {
	endOfDay := time.Date(finalDay.Year(), finalDay.Month(), finalDay.Day(), 23, 59, 59, 0, finalDay.Location())
	if start, err = atClock(finalDay, startTime, finalDay); err != nil {
		return time.Time{}, time.Time{}, err
	}
	if end, err = atClock(finalDay, endTime, endOfDay); err != nil {
		return time.Time{}, time.Time{}, err
	}
	if !start.Before(end) {
		return time.Time{}, time.Time{}, errScheduleEndsBeforeStart
	}
	return start, end, nil
}

func pollTimeOption(opts *pollOptions, name string) string {
	option, ok := opts.OptMap[name]
	if !ok {
		return ""
	}
	return strings.TrimSpace(option.StringValue())
}

func pollEventTimeRejection(err error, i18n I18n) string {
	if errors.Is(err, errScheduleEndsBeforeStart) {
		return i18n.PollTimeInvalidRange
	}
	return i18n.PollTimeInvalidFormat
}

// resolveEventStartTime returns the guild scheduled event's start time,
// bumped to now+1 minute if scheduledStart has already passed (Discord
// requires the scheduled start time to be in the future).
func resolveEventStartTime(scheduledStart, now time.Time) time.Time {
	if scheduledStart.Before(now) {
		return now.Add(1 * time.Minute)
	}
	return scheduledStart
}

// minPollDurationHours is the lower bound this bot enforces for a poll's
// duration when clamping it to fit before a linked scheduled event.
const minPollDurationHours = 1

// clampPollDurationToEvent floors durationHours so the poll's expiry never
// exceeds eventStart, guaranteeing pollDeadline <= eventStart. Falls back to
// minPollDurationHours instead of a non-positive value when eventStart is
// imminent or already passed.
func clampPollDurationToEvent(durationHours int, eventStart, now time.Time) int {
	remainingHours := int(eventStart.Sub(now).Hours()) // truncates toward zero == floor
	if remainingHours < minPollDurationHours {
		remainingHours = minPollDurationHours
	}
	if durationHours > remainingHours {
		durationHours = remainingHours
	}
	return durationHours
}

func createScheduledEvent(session pollSession, guildID string, i18n I18n, title string, messageURL string, eventStart, eventEnd time.Time) (*discordgo.GuildScheduledEvent, error) {
	eventTitle := truncateRunes(i18n.VotingPeriod+title, discordEventNameMaxLength)

	eventParams := &discordgo.GuildScheduledEventParams{
		Name:               eventTitle,
		Description:        pollMessageFooter(i18n, messageURL),
		ScheduledStartTime: &eventStart,
		ScheduledEndTime:   &eventEnd,
		PrivacyLevel:       discordgo.GuildScheduledEventPrivacyLevelGuildOnly,
		EntityType:         discordgo.GuildScheduledEventEntityTypeExternal,
		EntityMetadata: &discordgo.GuildScheduledEventEntityMetadata{
			Location: messageURL,
		},
	}

	return session.GuildScheduledEventCreate(guildID, eventParams)
}
