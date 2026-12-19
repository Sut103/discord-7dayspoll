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

var (
	pollMessageURLPattern         = regexp.MustCompile(`^https://discord\.com/channels/(\d+)/(\d+)/(\d+)$`)
	embeddedPollMessageURLPattern = regexp.MustCompile(`https://discord\.com/channels/(\d+)/(\d+)/(\d+)`)
)

type pollMessageRef struct {
	channelID string
	messageID string
}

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
	return correctScheduledEvents(session, message.GuildID, events, pollMessage.Poll, now, nil)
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

func correctLinkedEvents(session pollSession, guildID string, events []*discordgo.GuildScheduledEvent, pollMessage *discordgo.Message, botUserID string, now time.Time) error {
	return correctLinkedEventsOnce(session, guildID, events, pollMessage, botUserID, now, nil)
}

func correctLinkedEventsOnce(session pollSession, guildID string, events []*discordgo.GuildScheduledEvent, pollMessage *discordgo.Message, botUserID string, now time.Time, corrected map[string]bool) error {
	if pollMessage == nil {
		return nil
	}
	matched, err := selectLinkedEvents(session, guildID, events, pollMessage, botUserID)
	if err != nil {
		return err
	}
	return correctScheduledEvents(session, guildID, matched, pollMessage.Poll, now, corrected)
}

func selectLinkedEvents(session pollSession, guildID string, events []*discordgo.GuildScheduledEvent, pollMessage *discordgo.Message, botUserID string) ([]*discordgo.GuildScheduledEvent, error) {
	eventID, hasEventID, err := resolveLinkedEventID(session, guildID, pollMessage, botUserID)
	if err != nil {
		return nil, err
	}
	if hasEventID {
		var linked []*discordgo.GuildScheduledEvent
		for _, event := range events {
			if event != nil && event.CreatorID == botUserID && event.ID == eventID {
				linked = append(linked, event)
			}
		}
		return linked, nil
	}
	return filterEventsByLocation(events, guildID, pollMessage, botUserID), nil
}

func correctScheduledEvents(session pollSession, guildID string, events []*discordgo.GuildScheduledEvent, p *discordgo.Poll, now time.Time, corrected map[string]bool) error {
	var errs []error
	for _, event := range events {
		if event == nil || event.Status != discordgo.GuildScheduledEventStatusScheduled || corrected[event.ID] {
			continue
		}
		if err := correctEvent(session, guildID, event, p, now); err != nil {
			errs = append(errs, err)
			continue
		}
		if corrected != nil {
			corrected[event.ID] = true
		}
	}
	return errors.Join(errs...)
}

func correctEvent(session pollSession, guildID string, event *discordgo.GuildScheduledEvent, p *discordgo.Poll, now time.Time) error {
	parsed, ok, err := parseVotingEventTitle(event.Name)
	if err != nil || !ok {
		return err
	}
	params := &discordgo.GuildScheduledEventParams{
		Name: correctedEventName(parsed),
	}
	if confirmedDay, ok := resolveConfirmedDay(p, parsed.I18n, event.ScheduledStartTime, parsed.Location, now); ok {
		start, end := resolveCorrectedEventTimes(confirmedDay, event.ScheduledStartTime, event.ScheduledEndTime, now)
		// Discord rejects an event whose start is not before its end.
		if start.Before(end) {
			params.ScheduledStartTime = &start
			params.ScheduledEndTime = &end
		}
	}

	_, err = session.GuildScheduledEventEdit(guildID, event.ID, params)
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

func candidatePollMessageRefs(event *discordgo.GuildScheduledEvent, guildID string) []pollMessageRef {
	refs := extractPollMessageRefs(event.EntityMetadata.Location, guildID)
	return append(refs, extractPollMessageRefs(event.Description, guildID)...)
}

func extractPollMessageRefs(text, guildID string) []pollMessageRef {
	var refs []pollMessageRef
	for _, idx := range embeddedPollMessageURLPattern.FindAllStringSubmatchIndex(text, -1) {
		if hasURLBoundaryViolation(text, idx[0], idx[1]) {
			continue
		}
		if text[idx[2]:idx[3]] != guildID {
			continue
		}
		refs = append(refs, pollMessageRef{
			channelID: text[idx[4]:idx[5]],
			messageID: text[idx[6]:idx[7]],
		})
	}
	return refs
}
