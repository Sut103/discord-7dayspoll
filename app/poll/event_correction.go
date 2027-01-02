package poll

import (
	"7dayspoll/schedule"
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
	// The result message proves that the poll has ended, so failing even to fetch it is a failed attempt.
	defer pollCorrections.begin(correctionKey{message.GuildID, pollMessageRef{ref.ChannelID, ref.MessageID}})()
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
	settings, err := correctScheduledEvents(session, message.GuildID, events, pollMessage, now, map[string]bool{})
	announceEventSettings(session, pollMessage.ChannelID, settings)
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
	defer pollCorrections.begin(correctionKey{guildID, pollMessageRef{pollMessage.ChannelID, pollMessage.ID}})()
	matched, err := selectLinkedEvents(session, guildID, events, pollMessage, botUserID)
	if err != nil {
		return err
	}
	settings, err := correctScheduledEvents(session, guildID, matched, pollMessage, now, corrected)
	announceEventSettings(session, pollMessage.ChannelID, settings)
	return err
}

type eventSetting struct {
	name  string
	start time.Time
	i18n  I18n
}

func correctScheduledEvents(session pollSession, guildID string, events []*discordgo.GuildScheduledEvent, pollMessage *discordgo.Message, now time.Time, corrected map[string]bool) ([]eventSetting, error) {
	if corrected == nil {
		corrected = map[string]bool{}
	}
	var settings []eventSetting
	var errs []error
	for _, event := range events {
		if event == nil || event.Status != discordgo.GuildScheduledEventStatusScheduled || corrected[event.ID] {
			continue
		}
		setting, err := correctLatestEvent(session, guildID, event.ID, pollMessage, now)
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

func correctLatestEvent(session pollSession, guildID, eventID string, pollMessage *discordgo.Message, now time.Time) (setting *eventSetting, err error) {
	withLatestEvent(session, guildID, eventID, func(event *discordgo.GuildScheduledEvent, fetchErr error) {
		if fetchErr != nil {
			if !isDiscordNotFoundError(fetchErr, unknownScheduledEventErrorCode) {
				err = fetchErr
			}
			return
		}
		if event == nil || event.Status != discordgo.GuildScheduledEventStatusScheduled {
			return
		}
		setting, err = correctEvent(session, guildID, event, pollMessage, now)
	})
	return setting, err
}

func correctEvent(session pollSession, guildID string, event *discordgo.GuildScheduledEvent, pollMessage *discordgo.Message, now time.Time) (*eventSetting, error) {
	correction, err := resolveEventCorrection(event, pollMessage, now)
	if err != nil || correction == nil {
		return nil, err
	}
	params := &discordgo.GuildScheduledEventParams{Name: correction.name}
	var setting *eventSetting
	if correction.movesEvent() {
		if move := correction.move(event.ScheduledStartTime, event.ScheduledEndTime, now); move.possible() {
			params.ScheduledStartTime = &move.start
			params.ScheduledEndTime = &move.end
			setting = &eventSetting{
				name:  params.Name,
				start: move.start,
				i18n:  correction.i18n,
			}
		}
	}

	if _, err := session.GuildScheduledEventEdit(guildID, event.ID, params); err != nil {
		return nil, err
	}
	return setting, nil
}

type eventCorrection struct {
	name         string
	i18n         I18n
	confirmedDay *time.Time
}

func (c *eventCorrection) movesEvent() bool {
	return c != nil && c.confirmedDay != nil
}

// eventMove is where the correction puts an event on the confirmed day.
type eventMove struct {
	// The start before it is delayed for having passed.
	undelayedStart time.Time
	start          time.Time
	end            time.Time
}

func (c *eventCorrection) move(start time.Time, end *time.Time, now time.Time) eventMove {
	var move eventMove
	move.undelayedStart, _ = schedule.EventTimesOnDay(*c.confirmedDay, start, end)
	move.start, move.end = schedule.ResolveCorrectedEventTimes(*c.confirmedDay, start, end, now)
	return move
}

// Discord rejects an event whose start is not before its end.
func (m eventMove) possible() bool {
	return m.start.Before(m.end)
}

// An event without the voting prefix has already been corrected or given its final date, so it has none.
func resolveEventCorrection(event *discordgo.GuildScheduledEvent, pollMessage *discordgo.Message, now time.Time) (*eventCorrection, error) {
	parsed, ok, err := parseVotingEventTitle(event.Name)
	if err != nil || !ok {
		return nil, err
	}
	correction := &eventCorrection{name: correctedEventName(parsed), i18n: parsed.I18n}
	if confirmedDay, ok := resolvePollConfirmedDay(pollMessage, parsed, now); ok {
		correction.confirmedDay = &confirmedDay
	}
	return correction, nil
}

// The correction runs only once Discord posts the poll's result, so an edit can come before it.
func awaitedEventCorrection(event *discordgo.GuildScheduledEvent, pollMessage *discordgo.Message, now time.Time) (*eventCorrection, error) {
	if !isFinalized(pollMessage.Poll, now) {
		return nil, nil
	}
	return resolveEventCorrection(event, pollMessage, now)
}

// The event's start may have been moved during voting, so only the poll message's
// creation time, which never changes, can anchor the candidates' years.
func resolvePollConfirmedDay(pollMessage *discordgo.Message, parsed votingEventTitle, now time.Time) (time.Time, bool) {
	createdAt, ok := pollMessageCreatedAt(pollMessage)
	if !ok {
		return time.Time{}, false
	}
	return resolveConfirmedDay(pollMessage.Poll, parsed.I18n, createdAt, parsed.Location, now)
}

func pollMessageCreatedAt(pollMessage *discordgo.Message) (time.Time, bool) {
	if !pollMessage.Timestamp.IsZero() {
		return pollMessage.Timestamp, true
	}
	createdAt, err := discordgo.SnowflakeTimestamp(pollMessage.ID)
	return createdAt, err == nil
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
