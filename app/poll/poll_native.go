package poll

import (
	"7dayspoll/schedule"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/bwmarrin/discordgo"
)

const (
	defaultNumDays      = 7
	minNumDays          = 2
	maxNumDays          = 7
	defaultDurationDays = 3
	minDurationDays     = 1
	// Discord allows polls to stay open for up to 32 days (768 hours).
	maxDurationDays = 32
	// Discord's poll question text is capped at 300 characters.
	pollQuestionMaxLength = 300
)

const (
	pollTitleOptionName     = "title"
	pollStartDateOptionName = "start-date"
	pollDaysOptionName      = "days"
	pollDurationOptionName  = "duration"
	pollStartTimeOptionName = "start-time"
	pollEndTimeOptionName   = "end-time"
)

func nativePollCommand() *discordgo.ApplicationCommand {
	minLength := dateFieldMaxLength
	return &discordgo.ApplicationCommand{
		Type:                     discordgo.ChatApplicationCommand,
		Name:                     "poll",
		Description:              "Create a date poll",
		DescriptionLocalizations: &map[discordgo.Locale]string{discordgo.Japanese: "日程調整の投票を作成する"},
		Options: []*discordgo.ApplicationCommandOption{
			{
				Name:                     pollTitleOptionName,
				Description:              "e.g. Team meetup — Poll title",
				DescriptionLocalizations: map[discordgo.Locale]string{discordgo.Japanese: "例: 定例会 — 投票のタイトル"},
				Type:                     discordgo.ApplicationCommandOptionString,
				MaxLength:                pollQuestionMaxLength,
			},
			{
				Name:                     pollStartDateOptionName,
				Description:              "e.g. 08/31 — First date option",
				DescriptionLocalizations: map[discordgo.Locale]string{discordgo.Japanese: "例: 08/31 — 候補の初日"},
				Type:                     discordgo.ApplicationCommandOptionString,
				MaxLength:                dateFieldMaxLength,
				MinLength:                &minLength,
			},
			{
				Name:                     pollDaysOptionName,
				Description:              "e.g. 3 — Number of date options",
				DescriptionLocalizations: map[discordgo.Locale]string{discordgo.Japanese: "例: 3 — 候補の日数"},
				Type:                     discordgo.ApplicationCommandOptionInteger,
				MinValue:                 FloatPtr(float64(minNumDays)),
				MaxValue:                 float64(maxNumDays),
			},
			{
				Name:                     pollDurationOptionName,
				Description:              "e.g. 3 — Days the poll stays open",
				DescriptionLocalizations: map[discordgo.Locale]string{discordgo.Japanese: "例: 3 — 投票の受付日数"},
				Type:                     discordgo.ApplicationCommandOptionInteger,
				MinValue:                 FloatPtr(float64(minDurationDays)),
				MaxValue:                 float64(maxDurationDays),
			},
			{
				Name:                     pollStartTimeOptionName,
				Description:              "e.g. 19:00 — Event start time (default 00:00)",
				DescriptionLocalizations: map[discordgo.Locale]string{discordgo.Japanese: "例: 19:00 — イベントの開始時刻（省略時は 00:00）"},
				Type:                     discordgo.ApplicationCommandOptionString,
				MaxLength:                timeFieldMaxLength,
			},
			{
				Name:                     pollEndTimeOptionName,
				Description:              "e.g. 21:00 — Event end time (default 23:59)",
				DescriptionLocalizations: map[discordgo.Locale]string{discordgo.Japanese: "例: 21:00 — イベントの終了時刻（省略時は 23:59）"},
				Type:                     discordgo.ApplicationCommandOptionString,
				MaxLength:                timeFieldMaxLength,
			},
		},
	}
}

func runPollCommand(session pollSession, request commandRequest) error {
	return nativePoll(session, request.interaction, request.receivedAt)
}

func nativePoll(session pollSession, interaction *discordgo.Interaction, now time.Time) error {
	i18n := GetI18n(interaction.Locale)
	if rejected, err := rejectOutsideGuild(session, interaction, i18n); rejected {
		return err
	}
	opts, err := parsePollOptions(interaction, i18n, now)
	if errors.Is(err, errInvalidStartDate) {
		return respondEphemeral(session, interaction, i18n.PollCreateDateInvalid)
	}
	if err != nil {
		return err
	}
	scheduledStart, eventEnd, err := resolvePollEventSchedule(opts)
	if err != nil {
		return respondEphemeral(session, interaction, pollEventTimeRejection(err, i18n))
	}
	durationDays := defaultDurationDays
	if d, ok := opts.OptMap[pollDurationOptionName]; ok {
		durationDays = boundedIntOption(d, minDurationDays, maxDurationDays)
	}
	_, err = createPoll(session, interaction, i18n, pollSpec{
		title:          opts.Title,
		start:          opts.Start,
		numDays:        opts.NumDays,
		durationDays:   durationDays,
		scheduledStart: scheduledStart,
		eventEnd:       eventEnd,
	}, now)
	return err
}

// pollSpec is a validated request shared by /poll and the Create Poll form, so that both create
// the same poll and event from the same values.
type pollSpec struct {
	title          string
	start          time.Time
	numDays        int
	durationDays   int
	scheduledStart time.Time
	eventEnd       time.Time
}

func createPoll(session pollSession, interaction *discordgo.Interaction, i18n I18n, spec pollSpec, now time.Time) (posted bool, err error) {
	choices := getChoices(i18n, spec.start, spec.numDays)
	answers := make([]discordgo.PollAnswer, 0, len(choices))
	for _, choice := range choices {
		answers = append(answers, discordgo.PollAnswer{
			Media: &discordgo.PollMedia{
				Text:  choice.Name,
				Emoji: &discordgo.ComponentEmoji{Name: choice.Emoji},
			},
		})
	}
	durationHours := spec.durationDays * 24
	// A poll shouldn't outlive the scheduled event linked to it, so clamp the
	// duration to the time remaining before the event's start. The same
	// eventStart is passed on to the event creation, so the two can never
	// disagree on when the event starts.
	eventStart := schedule.ResolveEventStartTime(spec.scheduledStart, now)
	poll := &discordgo.Poll{
		Question:         discordgo.PollMedia{Text: truncateRunes(spec.title, pollQuestionMaxLength)},
		Answers:          answers,
		AllowMultiselect: true,
		Duration:         schedule.ClampPollDurationToEvent(durationHours, eventStart, now),
	}
	return postPollWithEvent(session, interaction, i18n, spec.title, poll, eventStart, spec.eventEnd)
}

// postPollWithEvent posts the event link before the poll so that the poll stays
// at the bottom of the channel, where the event link's card cannot push it out
// of view on mobile.
func postPollWithEvent(session pollSession, interaction *discordgo.Interaction, i18n I18n, title string, poll *discordgo.Poll, eventStart, eventEnd time.Time) (posted bool, err error) {
	err = session.InteractionRespond(interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{Content: i18n.PollEventPreparing},
	})
	if err != nil {
		log.Println(err)
		return false, err
	}

	pollMessage, err := createPollFollowup(session, interaction, poll)
	if err != nil {
		log.Println("Failed to post poll follow-up message:", err)
		editResponseOrLog(session, interaction, i18n.PollCreateFailed)
		return false, nil
	}
	messageURL := buildMessageURL(interaction.GuildID, interaction.ChannelID, pollMessage.ID)

	event, err := createScheduledEvent(session, interaction.GuildID, i18n, title, messageURL, eventStart, eventEnd)
	if err != nil {
		log.Println("Failed to create guild scheduled event:", err)
		editResponseOrLog(session, interaction, i18n.PollEventCreateFailed)
		return true, nil
	}

	editResponseOrLog(session, interaction, buildEventURL(interaction.GuildID, event.ID))
	return true, nil
}

type pollFollowupParams struct {
	Poll *discordgo.Poll `json:"poll"`
}

// createPollFollowup sends the request itself because discordgo's
// WebhookParams has no Poll field.
func createPollFollowup(session pollSession, interaction *discordgo.Interaction, poll *discordgo.Poll) (*discordgo.Message, error) {
	uri := discordgo.EndpointWebhookToken(interaction.AppID, interaction.Token) + "?wait=true"
	response, err := session.RequestWithBucketID(http.MethodPost, uri, pollFollowupParams{Poll: poll}, uri)
	if err != nil {
		return nil, err
	}
	var message discordgo.Message
	if err := json.Unmarshal(response, &message); err != nil {
		return nil, fmt.Errorf("decode poll follow-up response: %w", err)
	}
	if message.ID == "" {
		return nil, errors.New("poll follow-up response has no message ID")
	}
	return &message, nil
}
