package poll

import (
	"errors"
	"log"
	"strings"

	"github.com/bwmarrin/discordgo"
)

type canceledEvents struct {
	linked  int
	deleted []*discordgo.GuildScheduledEvent
}

func (c canceledEvents) partial() bool {
	return len(c.deleted) < c.linked
}

type deletionResult struct {
	pollDeleted bool
	eventFailed bool
	linkFailed  bool
	events      canceledEvents
}

type eventDeletionResult struct {
	eventNotFound bool
	eventFailed   bool
	linkFailed    bool
	events        canceledEvents
}

func (r eventDeletionResult) notice(i18n I18n) string {
	if r.eventNotFound {
		return i18n.PollDeleteEventNotFound
	}
	var lines []string
	if !r.eventFailed {
		lines = append(lines, i18n.PollEventDeleteSuccess)
	} else {
		lines = append(lines, i18n.PollDeleteEventFailed)
	}
	if r.linkFailed {
		lines = append(lines, i18n.PollDeleteLinkFailed)
	}
	return strings.Join(lines, "\n")
}

func deletePollEvent(session pollSession, guildID string, pollMessage *discordgo.Message, botUserID string) eventDeletionResult {
	events, err := linkedEvents(session, guildID, pollMessage, botUserID)
	if err != nil {
		log.Println("Failed to fetch the poll's scheduled events:", err)
		return eventDeletionResult{eventFailed: true}
	}
	if len(events) == 0 {
		return eventDeletionResult{eventNotFound: true}
	}

	deletion, err := deleteEvents(session, guildID, events)
	eventFailed, linkFailed := deleteLinksAfterEventDeletion(session, guildID, pollMessage, botUserID, deletion, err)
	return eventDeletionResult{eventFailed: eventFailed, linkFailed: linkFailed, events: deletion.canceled}
}

func (r deletionResult) notice(i18n I18n) string {
	if !r.pollDeleted {
		return i18n.PollDeleteFailed
	}
	lines := []string{i18n.PollDeleteSuccess}
	if r.eventFailed {
		lines = append(lines, i18n.PollDeleteEventFailed)
	}
	if r.linkFailed {
		lines = append(lines, i18n.PollDeleteLinkFailed)
	}
	return strings.Join(lines, "\n")
}

func deletePollWithEvent(session pollSession, guildID string, pollMessage *discordgo.Message, botUserID string) deletionResult {
	if err := session.ChannelMessageDelete(pollMessage.ChannelID, pollMessage.ID); err != nil {
		log.Println("Failed to delete poll message:", err)
		return deletionResult{}
	}

	deletion, err := deleteLinkedEvents(session, guildID, pollMessage, botUserID)
	eventFailed, linkFailed := deleteLinksAfterEventDeletion(session, guildID, pollMessage, botUserID, deletion, err)
	return deletionResult{pollDeleted: true, eventFailed: eventFailed, linkFailed: linkFailed, events: deletion.canceled}
}

func deleteLinksAfterEventDeletion(session pollSession, guildID string, pollMessage *discordgo.Message, botUserID string, deletion eventDeletion, deletionErr error) (eventFailed, linkFailed bool) {
	if deletionErr != nil {
		log.Println("Failed to delete the poll's scheduled event:", deletionErr)
	}
	linkErr := deleteEventLinks(session, guildID, pollMessage, botUserID, deletion)
	if linkErr != nil {
		log.Println("Failed to delete the poll's event link message:", linkErr)
	}
	return deletionErr != nil, linkErr != nil
}

// Links to events that may still exist are kept so the organizer and participants can still
// reach those events from the channel.
type eventDeletion struct {
	eventIDs      []string
	canceled      canceledEvents
	remaining     map[string]bool
	eventsUnknown bool
}

func (d eventDeletion) keepsLink(message *discordgo.Message, guildID string) bool {
	eventID, ok := parseEventURL(message.Content, guildID)
	return ok && (d.eventsUnknown || d.remaining[eventID])
}

func (d eventDeletion) keepsEveryLink() bool {
	if d.eventsUnknown {
		return true
	}
	if len(d.eventIDs) == 0 {
		return false
	}
	for _, id := range d.eventIDs {
		if !d.remaining[id] {
			return false
		}
	}
	return true
}

func deleteLinkedEvents(session pollSession, guildID string, pollMessage *discordgo.Message, botUserID string) (eventDeletion, error) {
	events, err := linkedEvents(session, guildID, pollMessage, botUserID)
	if err != nil {
		return eventDeletion{eventsUnknown: true}, err
	}
	return deleteEvents(session, guildID, events)
}

func deleteEvents(session pollSession, guildID string, events []*discordgo.GuildScheduledEvent) (eventDeletion, error) {
	deletion := eventDeletion{
		eventIDs:  make([]string, 0, len(events)),
		canceled:  canceledEvents{linked: len(events)},
		remaining: make(map[string]bool),
	}
	var errs []error
	for _, event := range events {
		deletion.eventIDs = append(deletion.eventIDs, event.ID)
		if err := session.GuildScheduledEventDelete(guildID, event.ID); err != nil {
			errs = append(errs, err)
			if !isDiscordNotFoundError(err, unknownScheduledEventErrorCode) {
				deletion.remaining[event.ID] = true
			}
			continue
		}
		deletion.canceled.deleted = append(deletion.canceled.deleted, event)
	}
	return deletion, errors.Join(errs...)
}

func deleteEventLinks(session pollSession, guildID string, pollMessage *discordgo.Message, botUserID string, deletion eventDeletion) error {
	messages, err := session.ChannelMessages(pollMessage.ChannelID, scanLimit, "", "", pollMessage.ID)
	if err != nil {
		if deletion.keepsEveryLink() {
			log.Println("Failed to fetch messages around the poll; every event link is kept anyway:", err)
			return nil
		}
		return err
	}

	var errs []error
	for _, link := range eventLinks(messages, guildID, pollMessage, botUserID, deletion.eventIDs) {
		if deletion.keepsLink(link, guildID) {
			continue
		}
		if err := session.ChannelMessageDelete(pollMessage.ChannelID, link.ID); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// Interaction metadata (original response message ID or interaction ID) ties the event link
// to its poll exactly; the event URL is a fallback for when that metadata is missing.
func eventLinks(messages []*discordgo.Message, guildID string, pollMessage *discordgo.Message, botUserID string, eventIDs []string) []*discordgo.Message {
	eventURLs := make(map[string]bool, len(eventIDs))
	for _, id := range eventIDs {
		eventURLs[buildEventURL(guildID, id)] = true
	}

	var byInteraction, byEventURL []*discordgo.Message
	for _, message := range messages {
		if message == nil || message.Author == nil || message.Author.ID != botUserID {
			continue
		}
		if message.Poll != nil || message.Type == messageTypePollResult {
			continue
		}
		switch {
		case fromSameInteraction(message, pollMessage):
			byInteraction = append(byInteraction, message)
		case eventURLs[message.Content]:
			byEventURL = append(byEventURL, message)
		}
	}
	if len(byInteraction) > 0 {
		return byInteraction
	}
	return byEventURL
}

func fromSameInteraction(message, pollMessage *discordgo.Message) bool {
	if message.ID == pollMessage.ID || pollMessage.InteractionMetadata == nil {
		return false
	}
	if pollMessage.InteractionMetadata.OriginalResponseMessageID != "" && message.ID == pollMessage.InteractionMetadata.OriginalResponseMessageID {
		return true
	}
	if message.InteractionMetadata == nil {
		return false
	}
	return pollMessage.InteractionMetadata.ID != "" && message.InteractionMetadata.ID == pollMessage.InteractionMetadata.ID
}
