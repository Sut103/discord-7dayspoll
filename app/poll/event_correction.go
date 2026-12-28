package poll

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
)

// discordgo v0.29.0 has no constant for the message Discord posts when a poll ends.
const messageTypePollResult = discordgo.MessageType(46)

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
	events, err := linkedEvents(session, message.GuildID, pollMessage, botUserID)
	if err != nil {
		return err
	}
	settings, err := correctScheduledEvents(session, message.GuildID, events, pollMessage.Poll, now, map[string]bool{})
	announceEventSettings(session, message.GuildID, pollMessage, settings)
	return err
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
	corrected := map[string]bool{}
	var errs []error
	for _, event := range events {
		if !isPendingVotingEvent(event, botUserID) {
			continue
		}
		for _, ref := range candidatePollMessageRefs(event, guildID) {
			key := ref.channelID + "/" + ref.messageID
			if visited[key] {
				continue
			}
			visited[key] = true

			pollMessage, err := session.ChannelMessage(ref.channelID, ref.messageID)
			if err != nil {
				errs = append(errs, err)
				continue
			}
			if !isFinalizedBotPoll(pollMessage, botUserID, now) {
				continue
			}
			if err := correctLinkedEventsOnce(session, guildID, events, pollMessage, botUserID, now, corrected); err != nil {
				errs = append(errs, err)
			}
		}
	}
	return errors.Join(errs...)
}

func correctLinkedEventsOnce(session pollSession, guildID string, events []*discordgo.GuildScheduledEvent, pollMessage *discordgo.Message, botUserID string, now time.Time, corrected map[string]bool) error {
	if pollMessage == nil {
		return nil
	}
	matched, err := selectLinkedEvents(session, guildID, events, pollMessage, botUserID)
	if err != nil {
		return err
	}
	settings, err := correctScheduledEvents(session, guildID, matched, pollMessage.Poll, now, corrected)
	announceEventSettings(session, guildID, pollMessage, settings)
	return err
}

type eventSetting struct {
	name  string
	start time.Time
	end   time.Time
	tied  bool
	i18n  I18n
}

func correctScheduledEvents(session pollSession, guildID string, events []*discordgo.GuildScheduledEvent, p *discordgo.Poll, now time.Time, corrected map[string]bool) ([]eventSetting, error) {
	if corrected == nil {
		corrected = map[string]bool{}
	}
	var settings []eventSetting
	var errs []error
	for _, event := range events {
		if event == nil || event.Status != discordgo.GuildScheduledEventStatusScheduled || corrected[event.ID] {
			continue
		}
		setting, err := correctLatestEvent(session, guildID, event.ID, p, now)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		corrected[event.ID] = true
		if setting != nil {
			settings = append(settings, *setting)
		}
	}
	return settings, errors.Join(errs...)
}

func correctLatestEvent(session pollSession, guildID, eventID string, p *discordgo.Poll, now time.Time) (*eventSetting, error) {
	unlock := scheduledEventLocks.lock(eventID)
	defer unlock()
	event, err := session.GuildScheduledEvent(guildID, eventID, false)
	if err != nil {
		if isDiscordNotFoundError(err, unknownScheduledEventErrorCode) {
			return nil, nil
		}
		return nil, err
	}
	if event == nil || event.Status != discordgo.GuildScheduledEventStatusScheduled {
		return nil, nil
	}
	return correctEvent(session, guildID, event, p, now)
}

func correctEvent(session pollSession, guildID string, event *discordgo.GuildScheduledEvent, p *discordgo.Poll, now time.Time) (*eventSetting, error) {
	parsed, ok, err := parseVotingEventTitle(event.Name)
	if err != nil || !ok {
		return nil, err
	}
	params := &discordgo.GuildScheduledEventParams{
		Name: correctedEventName(parsed),
	}
	var setting *eventSetting
	if confirmedDay, ok := resolveConfirmedDay(p, parsed.I18n, event.ScheduledStartTime, parsed.Location, now); ok {
		start, end := resolveCorrectedEventTimes(confirmedDay, event.ScheduledStartTime, event.ScheduledEndTime, now)
		// Discord rejects an event whose start is not before its end.
		if start.Before(end) {
			params.ScheduledStartTime = &start
			params.ScheduledEndTime = &end
			setting = &eventSetting{
				name:  params.Name,
				start: start,
				end:   end,
				tied:  hasTiedTopDays(p, parsed.I18n, event.ScheduledStartTime, parsed.Location),
				i18n:  parsed.I18n,
			}
		}
	}

	if _, err := session.GuildScheduledEventEdit(guildID, event.ID, params); err != nil {
		return nil, err
	}
	return setting, nil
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

func candidatePollMessageRefs(event *discordgo.GuildScheduledEvent, guildID string) []pollMessageRef {
	if footerURL, ok := footerPollMessageURL(event.Description); ok {
		return extractPollMessageRefs(footerURL, guildID)
	}
	refs := extractPollMessageRefs(event.EntityMetadata.Location, guildID)
	return append(refs, extractPollMessageRefs(event.Description, guildID)...)
}
