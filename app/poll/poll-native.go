package poll

import (
	"log"
	"time"

	"github.com/bwmarrin/discordgo"
)

const (
	defaultDurationDays = 3
	minDurationDays     = 1
	// Discord allows polls to stay open for up to 32 days (768 hours).
	maxDurationDays = 32
	// Discord's poll question text is capped at 300 characters.
	pollQuestionMaxLength = 300
)

func GetNativePollCommand() *discordgo.ApplicationCommand {
	minLength := 5
	minDays := 2
	maxDays := 7
	return &discordgo.ApplicationCommand{
		Type:                     discordgo.ChatApplicationCommand,
		Name:                     "poll",
		Description:              "Create a date poll",
		DescriptionLocalizations: &map[discordgo.Locale]string{discordgo.Japanese: "日程調整の投票を作成する"},
		Options: []*discordgo.ApplicationCommandOption{
			{
				Name:                     "title",
				Description:              "e.g. Team meetup — Poll title",
				DescriptionLocalizations: map[discordgo.Locale]string{discordgo.Japanese: "例: 定例会 — 投票のタイトル"},
				Type:                     discordgo.ApplicationCommandOptionString,
				MaxLength:                pollQuestionMaxLength,
			},
			{
				Name:                     "start-date",
				Description:              "e.g. 08/31 — First date option",
				DescriptionLocalizations: map[discordgo.Locale]string{discordgo.Japanese: "例: 08/31 — 候補の初日"},
				Type:                     discordgo.ApplicationCommandOptionString,
				MaxLength:                5,
				MinLength:                &minLength,
			},
			{
				Name:                     "days",
				Description:              "e.g. 3 — Number of date options",
				DescriptionLocalizations: map[discordgo.Locale]string{discordgo.Japanese: "例: 3 — 候補の日数"},
				Type:                     discordgo.ApplicationCommandOptionInteger,
				MinValue:                 FloatPtr(float64(minDays)),
				MaxValue:                 float64(maxDays),
			},
			{
				Name:                     "duration",
				Description:              "e.g. 3 — Days the poll stays open",
				DescriptionLocalizations: map[discordgo.Locale]string{discordgo.Japanese: "例: 3 — 投票の受付日数"},
				Type:                     discordgo.ApplicationCommandOptionInteger,
				MinValue:                 FloatPtr(float64(minDurationDays)),
				MaxValue:                 float64(maxDurationDays),
			},
			{
				Name:                     "start-time",
				Description:              "e.g. 19:00 — Event start time (default 00:00)",
				DescriptionLocalizations: map[discordgo.Locale]string{discordgo.Japanese: "例: 19:00 — イベントの開始時刻（省略時は 00:00）"},
				Type:                     discordgo.ApplicationCommandOptionString,
				MaxLength:                editFieldMaxLength,
			},
			{
				Name:                     "end-time",
				Description:              "e.g. 21:00 — Event end time (default 23:59)",
				DescriptionLocalizations: map[discordgo.Locale]string{discordgo.Japanese: "例: 21:00 — イベントの終了時刻（省略時は 23:59）"},
				Type:                     discordgo.ApplicationCommandOptionString,
				MaxLength:                editFieldMaxLength,
			},
		},
	}
}

func NativePoll(session pollSession, interaction *discordgo.Interaction) error {
	return nativePoll(session, interaction, time.Now())
}

func nativePoll(session pollSession, interaction *discordgo.Interaction, now time.Time) error {
	i18n := GetI18n(interaction.Locale)
	if interaction.GuildID == "" {
		return respondEphemeral(session, interaction, i18n.PollGuildOnly)
	}
	opts, err := parsePollOptions(interaction, i18n, now)
	if err != nil {
		return err
	}
	scheduledStart, eventEnd, err := resolvePollEventSchedule(opts)
	if err != nil {
		return respondEphemeral(session, interaction, pollEventTimeRejection(err, i18n))
	}
	durationDays := defaultDurationDays
	if d, ok := opts.OptMap["duration"]; ok {
		durationDays = int(d.IntValue())
		if durationDays < minDurationDays {
			durationDays = minDurationDays
		} else if durationDays > maxDurationDays {
			durationDays = maxDurationDays
		}
	}
	choices := getChoices(i18n, opts.Start, opts.NumDays)
	answers := make([]discordgo.PollAnswer, 0, len(choices))
	for _, choice := range choices {
		answers = append(answers, discordgo.PollAnswer{
			Media: &discordgo.PollMedia{
				Text:  choice.Name,
				Emoji: &discordgo.ComponentEmoji{Name: choice.Emoji},
			},
		})
	}
	durationHours := durationDays * 24
	// A poll shouldn't outlive the scheduled event linked to it, so clamp the
	// duration to the time remaining before the event's start. eventStart is
	// reused below when actually creating the event, so the two can never
	// disagree on when the event starts.
	eventStart := resolveEventStartTime(scheduledStart, now)
	durationHours = clampPollDurationToEvent(durationHours, eventStart, now)
	body := discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Poll: &discordgo.Poll{
				Question:         discordgo.PollMedia{Text: truncateRunes(opts.Title, pollQuestionMaxLength)},
				Answers:          answers,
				AllowMultiselect: true,
				Duration:         durationHours,
			},
		},
	}
	err = session.InteractionRespond(interaction, &body)
	if err != nil {
		log.Println(err)
		return err
	}

	message, err := session.InteractionResponse(interaction)
	if err != nil {
		return err
	}
	messageURL := buildMessageURL(interaction.GuildID, interaction.ChannelID, message.ID)

	event, err := createScheduledEvent(session, interaction.GuildID, i18n, opts.Title, messageURL, eventStart, eventEnd)
	if err != nil {
		log.Println("Failed to create guild scheduled event:", err)
		return nil
	}

	// A message containing a poll cannot be edited, so the event link is posted
	// as a follow-up message instead of being embedded into the poll message.
	_, err = session.FollowupMessageCreate(interaction, true, &discordgo.WebhookParams{
		Content: buildEventURL(interaction.GuildID, event.ID),
	})
	if err != nil {
		log.Println("Failed to post event link follow-up message:", err)
	}

	return nil
}
