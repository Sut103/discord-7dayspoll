package poll

import (
	"context"
	"log"
	"slices"
	"time"

	"github.com/bwmarrin/discordgo"
)

const (
	editButtonMaxWait = time.Minute
	// Operations that discordgo makes wait for a stalled lookup must still be answered within
	// Discord's 3-second response window.
	eventLookupTimeout = time.Second
	// A lookup this short also fails when Discord is merely slow, which must not hold the button
	// back for long once the correction is over.
	eventLookupRetryInterval = 5 * time.Second
)

// Right after a poll ends, opening the edit form can outlast Discord's 3-second response window, so
// the button is held back until the correction is over.
func addEditButtonAfterCorrection(session pollSession, interaction *discordgo.Interaction, message *discordgo.Message, i18n I18n, correctionEnded <-chan struct{}, deadline time.Time) {
	if !awaitEditableEvent(session, interaction.GuildID, message, correctionEnded, deadline) {
		return
	}
	components := buttonRow(i18n.PollEndEditButton, editButtonCustomID(message.ID), false)
	err := editInteractionResponse(urlRedactingSession{session}, interaction, &discordgo.WebhookEdit{
		Content:         &i18n.PollEndSuccess,
		Components:      &components,
		AllowedMentions: &discordgo.MessageAllowedMentions{},
	})
	if err != nil {
		log.Println("Failed to add the edit button to the poll-end response:", err)
	}
}

// awaitEditableEvent reports whether the ended poll may have an event left to edit. The button looks
// the event up again when pressed, so only an event known to be gone rules it out.
func awaitEditableEvent(session pollSession, guildID string, message *discordgo.Message, correctionEnded <-chan struct{}, deadline time.Time) bool {
	ctx, cancel := context.WithDeadline(context.Background(), deadline)
	defer cancel()
	// The bot does not follow events being started, canceled, or renamed, so they are looked up once
	// more just before the wait runs out.
	lastLookupAt := deadline.Add(-eventLookupTimeout)
	corrected := false
	for {
		select {
		case <-correctionEnded:
			corrected, correctionEnded = true, nil
		default:
		}

		state := lookUpEndedPollEvents(ctx, session, guildID, message)
		switch {
		case state == noEventAhead:
			return false
		case state == eventsNeedNoCorrection, state == eventsNeedCorrection && corrected:
			return true
		}

		var nextLookup <-chan time.Time
		if now := time.Now(); now.Before(lastLookupAt) {
			wait := lastLookupAt.Sub(now)
			if state == eventsUnknown {
				wait = min(wait, eventLookupRetryInterval)
			}
			nextLookup = time.After(wait)
		}
		select {
		case <-ctx.Done():
			return true
		case <-correctionEnded:
		case <-nextLookup:
		}
	}
}

type endedPollEvents int

const (
	eventsUnknown endedPollEvents = iota
	noEventAhead
	eventsNeedCorrection
	eventsNeedNoCorrection
)

// The lookup runs apart because discordgo sleeps through a rate limit whatever the request's context.
func lookUpEndedPollEvents(ctx context.Context, session pollSession, guildID string, message *discordgo.Message) endedPollEvents {
	found := make(chan endedPollEvents, 1)
	go func() {
		lookupCtx, cancel := context.WithTimeout(ctx, eventLookupTimeout)
		defer cancel()
		events, err := linkedEvents(singleAttemptSession{session, lookupCtx}, guildID, message, message.Author.ID)
		if err != nil {
			log.Println("Failed to fetch the ended poll's scheduled events:", err)
			found <- eventsUnknown
			return
		}
		found <- endedPollEventsOf(events, message.Author.ID)
	}()
	select {
	case state := <-found:
		return state
	case <-ctx.Done():
		return eventsUnknown
	}
}

func endedPollEventsOf(events []*discordgo.GuildScheduledEvent, botUserID string) endedPollEvents {
	switch {
	case slices.ContainsFunc(events, func(event *discordgo.GuildScheduledEvent) bool { return isPendingVotingEvent(event, botUserID) }):
		return eventsNeedCorrection
	case slices.ContainsFunc(events, func(event *discordgo.GuildScheduledEvent) bool {
		return event.Status == discordgo.GuildScheduledEventStatusScheduled
	}):
		return eventsNeedNoCorrection
	default:
		return noEventAhead
	}
}

// singleAttemptSession bounds the lookups, because discordgo makes other requests to the same
// endpoint wait for the one in progress and for its retries.
type singleAttemptSession struct {
	pollSession
	ctx context.Context
}

func (s singleAttemptSession) options() []discordgo.RequestOption {
	return []discordgo.RequestOption{
		discordgo.WithContext(s.ctx),
		discordgo.WithRestRetries(0),
		discordgo.WithRetryOnRatelimit(false),
	}
}

func (s singleAttemptSession) ChannelMessage(channelID, messageID string, options ...discordgo.RequestOption) (*discordgo.Message, error) {
	return s.pollSession.ChannelMessage(channelID, messageID, append(s.options(), options...)...)
}

func (s singleAttemptSession) GuildScheduledEvent(guildID, eventID string, userCount bool, options ...discordgo.RequestOption) (*discordgo.GuildScheduledEvent, error) {
	return s.pollSession.GuildScheduledEvent(guildID, eventID, userCount, append(s.options(), options...)...)
}

func (s singleAttemptSession) GuildScheduledEvents(guildID string, userCount bool, options ...discordgo.RequestOption) ([]*discordgo.GuildScheduledEvent, error) {
	return s.pollSession.GuildScheduledEvents(guildID, userCount, append(s.options(), options...)...)
}
