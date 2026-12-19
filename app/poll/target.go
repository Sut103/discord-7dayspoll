package poll

import (
	"errors"
	"net/http"
	"regexp"

	"github.com/bwmarrin/discordgo"
)

// Discord's JSON error code for a deleted or expired scheduled event.
const unknownScheduledEventErrorCode = 10070

var embeddedEventURLPattern = regexp.MustCompile(`https://discord\.com/events/(\d+)/(\d+)`)

const messageOptionName = "message"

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

func targetFromMessageCommand(interaction *discordgo.Interaction, i18n I18n) (*discordgo.Message, string) {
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

func slashOption(interaction *discordgo.Interaction, name string) *discordgo.ApplicationCommandInteractionDataOption {
	for _, option := range interaction.ApplicationCommandData().Options {
		if option.Name == name {
			return option
		}
	}
	return nil
}

func linkedEvents(session pollSession, guildID string, pollMessage *discordgo.Message, botUserID string) ([]*discordgo.GuildScheduledEvent, error) {
	if pollMessage == nil {
		return nil, nil
	}
	eventID, hasEventID, err := resolveLinkedEventID(session, guildID, pollMessage, botUserID)
	if err != nil {
		return nil, err
	}
	if hasEventID {
		// Completed and canceled events may be omitted from the guild's event list,
		// so fetch by ID directly.
		event, err := session.GuildScheduledEvent(guildID, eventID, false)
		if err != nil {
			if isDiscordNotFoundError(err, unknownScheduledEventErrorCode) {
				return nil, nil
			}
			return nil, err
		}
		if event == nil || event.CreatorID != botUserID {
			return nil, nil
		}
		return []*discordgo.GuildScheduledEvent{event}, nil
	}

	events, err := session.GuildScheduledEvents(guildID, false)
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
	return event != nil && event.CreatorID == botUserID && event.EntityMetadata.Location == pollURL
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

func parseEventURL(content, guildID string) (string, bool) {
	var eventID string
	for _, idx := range embeddedEventURLPattern.FindAllStringSubmatchIndex(content, -1) {
		if hasURLBoundaryViolation(content, idx[0], idx[1]) {
			continue
		}
		if content[idx[2]:idx[3]] != guildID {
			continue
		}
		candidate := content[idx[4]:idx[5]]
		if eventID != "" && eventID != candidate {
			return "", false
		}
		eventID = candidate
	}
	return eventID, eventID != ""
}

func hasURLBoundaryViolation(text string, start, end int) bool {
	if start > 0 && isURLTokenCharBefore(text[start-1]) {
		return true
	}
	if end < len(text) {
		next := text[end]
		if isURLTokenCharAfter(next) {
			return true
		}
		if next == '.' && end+1 < len(text) && isASCIIAlnum(text[end+1]) {
			return true
		}
	}
	return false
}

func isURLTokenCharBefore(b byte) bool {
	if isASCIIAlnum(b) {
		return true
	}
	switch b {
	case '/', '.', '-', '_', '?', '&', '=', '%', '#', '@':
		return true
	default:
		return false
	}
}

func isURLTokenCharAfter(b byte) bool {
	if isASCIIAlnum(b) {
		return true
	}
	switch b {
	case '/', '-', '_', '?', '&', '=', '%', '#':
		return true
	default:
		return false
	}
}

func isASCIIAlnum(b byte) bool {
	return ('0' <= b && b <= '9') || ('A' <= b && b <= 'Z') || ('a' <= b && b <= 'z')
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
