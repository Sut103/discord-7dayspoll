package poll

import (
	"errors"
	"net/http"

	"github.com/bwmarrin/discordgo"
)

// Discord's JSON error code for a deleted or expired scheduled event.
const unknownScheduledEventErrorCode = 10070

const messageOptionName = "message"

const snowflakeDigits = `\d{17,20}`

func messageOption() *discordgo.ApplicationCommandOption {
	return &discordgo.ApplicationCommandOption{
		Name:                     messageOptionName,
		Description:              "e.g. https://discord.com/channels/... or 123456789012345678 — Poll message link or ID",
		DescriptionLocalizations: map[discordgo.Locale]string{discordgo.Japanese: "例: https://discord.com/channels/... または 123456789012345678 — 投票メッセージのリンクまたはID"},
		Type:                     discordgo.ApplicationCommandOptionString,
		Required:                 true,
		Autocomplete:             true,
	}
}

func noTarget(pollSession, *discordgo.Interaction, I18n) (*discordgo.Message, string) {
	return nil, ""
}

func targetFromMessageCommand(_ pollSession, interaction *discordgo.Interaction, i18n I18n) (*discordgo.Message, string) {
	data := interaction.ApplicationCommandData()
	if data.Resolved != nil {
		if message := data.Resolved.Messages[data.TargetID]; message != nil {
			return message, ""
		}
	}
	return nil, i18n.PollTargetNotFound
}

func targetFromSlash(session pollSession, interaction *discordgo.Interaction, i18n I18n) (*discordgo.Message, string) {
	option := slashOption(interaction, messageOptionName)
	if option == nil {
		return nil, i18n.PollInvalidMessage
	}

	messageID, err := resolveMessageID(option.StringValue(), interaction.ChannelID)
	if err != nil {
		return nil, i18n.PollInvalidMessage
	}
	// discordgo returns (nil, nil) when the response body is null.
	message, err := session.ChannelMessage(interaction.ChannelID, messageID)
	if err != nil || message == nil {
		return nil, i18n.PollTargetNotFound
	}
	return message, ""
}

func refetchPollMessage(session pollSession, interaction *discordgo.Interaction, messageID string, i18n I18n) (*discordgo.Message, bool, error) {
	message, err := session.ChannelMessage(interaction.ChannelID, messageID)
	if err != nil || message == nil {
		return nil, true, respondEphemeral(session, interaction, i18n.PollTargetNotFound)
	}
	return message, false, nil
}

func slashOption(interaction *discordgo.Interaction, name string) *discordgo.ApplicationCommandInteractionDataOption {
	for _, option := range interaction.ApplicationCommandData().Options {
		if option.Name == name {
			return option
		}
	}
	return nil
}

func linkedEvents(session pollSession, guildID string, pollMessage *discordgo.Message, botUserID string) ([]*discordgo.GuildScheduledEvent, error) {
	return resolveLinkedEvents(
		session, guildID, pollMessage, botUserID,
		func(eventID string) (*discordgo.GuildScheduledEvent, error) {
			// Completed and canceled events may be omitted from the guild's event list,
			// so fetch by ID directly.
			event, err := session.GuildScheduledEvent(guildID, eventID, false)
			if err != nil {
				if isDiscordNotFoundError(err, unknownScheduledEventErrorCode) {
					return nil, nil
				}
				return nil, err
			}
			return event, nil
		},
		func() ([]*discordgo.GuildScheduledEvent, error) {
			return session.GuildScheduledEvents(guildID, false)
		},
	)
}

func selectLinkedEvents(session pollSession, guildID string, events []*discordgo.GuildScheduledEvent, pollMessage *discordgo.Message, botUserID string) ([]*discordgo.GuildScheduledEvent, error) {
	return resolveLinkedEvents(
		session, guildID, pollMessage, botUserID,
		func(eventID string) (*discordgo.GuildScheduledEvent, error) {
			for _, event := range events {
				if event != nil && event.ID == eventID {
					return event, nil
				}
			}
			return nil, nil
		},
		func() ([]*discordgo.GuildScheduledEvent, error) {
			return events, nil
		},
	)
}

func resolveLinkedEvents(
	session pollSession,
	guildID string,
	pollMessage *discordgo.Message,
	botUserID string,
	findEventByID func(eventID string) (*discordgo.GuildScheduledEvent, error),
	listEvents func() ([]*discordgo.GuildScheduledEvent, error),
) ([]*discordgo.GuildScheduledEvent, error) {
	if pollMessage == nil {
		return nil, nil
	}
	eventID, hasEventID, err := resolveLinkedEventID(session, guildID, pollMessage, botUserID)
	if err != nil {
		return nil, err
	}
	if hasEventID {
		event, err := findEventByID(eventID)
		if err != nil {
			return nil, err
		}
		if event == nil || event.CreatorID != botUserID {
			return nil, nil
		}
		return []*discordgo.GuildScheduledEvent{event}, nil
	}

	events, err := listEvents()
	if err != nil {
		return nil, err
	}
	return filterEventsByLocation(events, guildID, pollMessage, botUserID), nil
}

func filterEventsByLocation(events []*discordgo.GuildScheduledEvent, guildID string, pollMessage *discordgo.Message, botUserID string) []*discordgo.GuildScheduledEvent {
	pollURL := buildMessageURL(guildID, pollMessage.ChannelID, pollMessage.ID)
	var linked []*discordgo.GuildScheduledEvent
	for _, event := range events {
		if isLinkedEvent(event, botUserID, pollURL) {
			linked = append(linked, event)
		}
	}
	return linked
}

func isLinkedEvent(event *discordgo.GuildScheduledEvent, botUserID, pollURL string) bool {
	linkedURL, ok := linkedPollURL(event, botUserID)
	return ok && linkedURL == pollURL
}

func linkedPollURL(event *discordgo.GuildScheduledEvent, botUserID string) (string, bool) {
	if event == nil || event.CreatorID != botUserID {
		return "", false
	}
	if footerURL, ok := footerPollMessageURL(event.Description); ok {
		return footerURL, true
	}
	return event.EntityMetadata.Location, true
}

func resolveLinkedEventID(session pollSession, guildID string, pollMessage *discordgo.Message, botUserID string) (string, bool, error) {
	origID := originalResponseMessageID(pollMessage)
	if origID == "" {
		return "", false, nil
	}
	linkMessage, err := session.ChannelMessage(pollMessage.ChannelID, origID)
	if err != nil {
		if isDiscordNotFoundError(err, discordgo.ErrCodeUnknownMessage) {
			return "", false, nil
		}
		return "", false, err
	}
	if linkMessage == nil || linkMessage.Author == nil || linkMessage.Author.ID != botUserID {
		return "", false, nil
	}
	eventID, ok := parseEventURL(linkMessage.Content, guildID)
	if !ok {
		return "", false, nil
	}
	return eventID, true, nil
}

func originalResponseMessageID(message *discordgo.Message) string {
	if message == nil || message.InteractionMetadata == nil {
		return ""
	}
	origID := message.InteractionMetadata.OriginalResponseMessageID
	if origID == message.ID {
		return ""
	}
	return origID
}

func isDiscordNotFoundError(err error, code int) bool {
	var restErr *discordgo.RESTError
	if !errors.As(err, &restErr) {
		return false
	}
	if restErr.Message != nil && restErr.Message.Code != 0 {
		return restErr.Message.Code == code
	}
	return restErr.Response != nil && restErr.Response.StatusCode == http.StatusNotFound
}
