package poll

import (
	"7dayspoll/schedule"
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

func getEmojis() []string {
	return []string{
		"1⃣",
		"2⃣",
		"3⃣",
		"4⃣",
		"5⃣",
		"6⃣",
		"7⃣",
	}
}

func getChoices(i18n I18n, startDate time.Time, numDays int) []Choice {
	days := schedule.GetDays(startDate, numDays)
	emojis := getEmojis()

	choices := []Choice{}
	for i := 0; i < numDays; i++ {
		choices = append(choices, Choice{
			Emoji: emojis[i],
			Name:  fmt.Sprintf("%s (%s)", days[i].Format("01/02"), i18n.Weekdays[days[i].Weekday()]),
		})
	}
	return choices
}

var errInvalidStartDate = errors.New("invalid start date")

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
	if t, ok := optMap[pollTitleOptionName]; ok {
		title = t.StringValue()
	}
	if title == "" {
		title = i18n.DefaultTitle
	}
	numDays := defaultNumDays
	if d, ok := optMap[pollDaysOptionName]; ok {
		numDays = boundedIntOption(d, minNumDays, maxNumDays)
	}
	// judgement start date
	now = now.In(timezone)
	start := schedule.Midnight(now)
	if option, ok := optMap[pollStartDateOptionName]; ok {
		if date := strings.TrimSpace(option.StringValue()); date != "" {
			upcoming, valid := parseCreateStartDate(date, now)
			if !valid {
				return nil, errInvalidStartDate
			}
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

func boundedIntOption(option *discordgo.ApplicationCommandInteractionDataOption, minimum, maximum int) int {
	return min(max(int(option.IntValue()), minimum), maximum)
}

func buildMessageURL(guildID, channelID, messageID string) string {
	return fmt.Sprintf("https://discord.com/channels/%s/%s/%s", guildID, channelID, messageID)
}

func buildEventURL(guildID, eventID string) string {
	return fmt.Sprintf("https://discord.com/events/%s/%s", guildID, eventID)
}

const discordEventNameMaxLength = 100

func resolvePollEventSchedule(opts *pollOptions) (start, end time.Time, err error) {
	return schedule.ResolveEventWindow(schedule.FinalCandidateDay(opts.Start, opts.NumDays), pollTimeOption(opts, pollStartTimeOptionName), pollTimeOption(opts, pollEndTimeOptionName))
}

func pollTimeOption(opts *pollOptions, name string) string {
	option, ok := opts.OptMap[name]
	if !ok {
		return ""
	}
	return strings.TrimSpace(option.StringValue())
}

func pollEventTimeRejection(err error, i18n I18n) string {
	if errors.Is(err, schedule.ErrScheduleEndsBeforeStart) {
		return i18n.PollTimeInvalidRange
	}
	return i18n.PollTimeInvalidFormat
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
