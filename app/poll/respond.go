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

func editResponse(session pollSession, interaction *discordgo.Interaction, content string) error {
	_, err := session.InteractionResponseEdit(interaction, &discordgo.WebhookEdit{Content: &content})
	return err
}

func editResponseOrLog(session pollSession, interaction *discordgo.Interaction, content string) {
	if err := editResponse(session, interaction, content); err != nil {
		log.Println("Failed to edit the interaction response:", err)
	}
}
