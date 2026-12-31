package poll

import (
	"log"

	"github.com/bwmarrin/discordgo"
)

func respondEphemeral(session pollSession, interaction *discordgo.Interaction, content string) error {
	return session.InteractionRespond(interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Content: content,
			Flags:   discordgo.MessageFlagsEphemeral,
		},
	})
}

func rejectOutsideGuild(session pollSession, interaction *discordgo.Interaction, i18n I18n) (bool, error) {
	if interaction.GuildID != "" {
		return false, nil
	}
	return true, respondEphemeral(session, interaction, i18n.PollGuildOnly)
}

func deferResponse(session pollSession, interaction *discordgo.Interaction, updatesMessage bool, failureLog string) error {
	response := &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseDeferredChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{Flags: discordgo.MessageFlagsEphemeral},
	}
	if updatesMessage {
		response = &discordgo.InteractionResponse{Type: discordgo.InteractionResponseDeferredMessageUpdate}
	}
	if err := session.InteractionRespond(interaction, response); err != nil {
		log.Println(failureLog, err)
		return err
	}
	return nil
}

func editInteractionResponse(session pollSession, interaction *discordgo.Interaction, edit *discordgo.WebhookEdit) error {
	_, err := session.InteractionResponseEdit(interaction, edit)
	return err
}

func editResponse(session pollSession, interaction *discordgo.Interaction, content string) error {
	return editInteractionResponse(session, interaction, &discordgo.WebhookEdit{Content: &content})
}

func editResponseOrLog(session pollSession, interaction *discordgo.Interaction, content string) {
	if err := editResponse(session, interaction, content); err != nil {
		log.Println("Failed to edit the interaction response:", err)
	}
}
