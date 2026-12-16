package poll

import "github.com/bwmarrin/discordgo"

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
	events, err := session.GuildScheduledEvents(guildID, false)
	if err != nil {
		return nil, err
	}

	poll := pollRefOf(pollMessage)
	var linked []*discordgo.GuildScheduledEvent
	for _, event := range events {
		if isLinkedEvent(event, guildID, botUserID, poll) {
			linked = append(linked, event)
		}
	}
	return linked, nil
}
