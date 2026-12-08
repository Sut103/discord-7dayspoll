package poll

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
)

// discordgo v0.29.0 has no constant for the message Discord posts when a poll ends.
const messageTypePollResult = discordgo.MessageType(46)

var pollMessageURLPattern = regexp.MustCompile(`^https://discord\.com/channels/(\d+)/(\d+)/(\d+)$`)

func CorrectEventsFromResultMessage(session pollSession, message *discordgo.Message, botUserID string) error {
	return correctEventsFromResultMessage(session, message, botUserID, time.Now())
}

func CorrectEventsOnStartup(session pollSession, guildIDs []string, botUserID string) error {
	return correctEventsOnStartup(session, guildIDs, botUserID, time.Now())
}

func correctEventsFromResultMessage(session pollSession, message *discordgo.Message, botUserID string, now time.Time) error {
	if message == nil || message.Type != messageTypePollResult || message.GuildID == "" || message.MessageReference == nil {
		return nil
	}
	ref := message.MessageReference
	pollMessage, err := session.ChannelMessage(ref.ChannelID, ref.MessageID)
	if err != nil {
		return err
	}
	if !isFinalizedBotPoll(pollMessage, botUserID, now) {
		return nil
	}
	events, err := session.GuildScheduledEvents(message.GuildID, false)
	if err != nil {
		return err
	}
	return correctLinkedEvents(session, message.GuildID, events, pollMessage, botUserID, now)
}

func correctEventsOnStartup(session pollSession, guildIDs []string, botUserID string, now time.Time) error {
	var errs []error
	for _, guildID := range guildIDs {
		if err := correctGuildEvents(session, guildID, botUserID, now); err != nil {
			errs = append(errs, fmt.Errorf("guild %s: %w", guildID, err))
		}
	}
	return errors.Join(errs...)
}

func correctGuildEvents(session pollSession, guildID, botUserID string, now time.Time) error {
	events, err := session.GuildScheduledEvents(guildID, false)
	if err != nil {
		return err
	}

	visited := map[string]bool{}
	var errs []error
	for _, event := range events {
		if !isPendingVotingEvent(event, botUserID) {
			continue
		}
		channelID, messageID, ok := parsePollMessageURL(event.EntityMetadata.Location, guildID)
		if !ok || visited[channelID+"/"+messageID] {
			continue
		}
		visited[channelID+"/"+messageID] = true

		pollMessage, err := session.ChannelMessage(channelID, messageID)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if !isFinalizedBotPoll(pollMessage, botUserID, now) {
			continue
		}
		if err := correctLinkedEvents(session, guildID, events, pollMessage, botUserID, now); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func correctLinkedEvents(session pollSession, guildID string, events []*discordgo.GuildScheduledEvent, pollMessage *discordgo.Message, botUserID string, now time.Time) error {
	pollURL := buildMessageURL(guildID, pollMessage.ChannelID, pollMessage.ID)
	var errs []error
	for _, event := range events {
		if !isLinkedEvent(event, botUserID, pollURL) || event.Status != discordgo.GuildScheduledEventStatusScheduled {
			continue
		}
		if err := correctEvent(session, guildID, event, pollMessage.Poll, now); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func correctEvent(session pollSession, guildID string, event *discordgo.GuildScheduledEvent, p *discordgo.Poll, now time.Time) error {
	parsed, ok, err := parseVotingEventTitle(event.Name)
	if err != nil || !ok {
		return err
	}
	confirmedDay, ok := resolveConfirmedDay(p, parsed.I18n, event.ScheduledStartTime, parsed.Location, now)
	if !ok {
		return nil
	}
	start, end := resolveCorrectedEventTimes(confirmedDay, event.ScheduledStartTime, event.ScheduledEndTime, now)
	// Discord rejects an event whose start is not before its end.
	if !start.Before(end) {
		return nil
	}

	_, err = session.GuildScheduledEventEdit(guildID, event.ID, &discordgo.GuildScheduledEventParams{
		Name:               correctedEventName(parsed),
		ScheduledStartTime: &start,
		ScheduledEndTime:   &end,
	})
	return err
}

// Discord requires a non-blank name, and an empty Name is omitted from the edit, leaving the prefix.
func correctedEventName(parsed votingEventTitle) string {
	if strings.TrimSpace(parsed.Title) == "" {
		return parsed.I18n.DefaultTitle
	}
	return parsed.Title
}

func isFinalizedBotPoll(message *discordgo.Message, botUserID string, now time.Time) bool {
	return message != nil && message.Author != nil && message.Author.ID == botUserID && isFinalized(message.Poll, now)
}

func isPendingVotingEvent(event *discordgo.GuildScheduledEvent, botUserID string) bool {
	return event != nil &&
		event.CreatorID == botUserID &&
		event.Status == discordgo.GuildScheduledEventStatusScheduled &&
		hasVotingPrefix(event.Name)
}

func parsePollMessageURL(location, guildID string) (channelID, messageID string, ok bool) {
	match := pollMessageURLPattern.FindStringSubmatch(location)
	if match == nil || match[1] != guildID {
		return "", "", false
	}
	return match[2], match[3], true
}
