package poll

import (
	"log"

	"github.com/bwmarrin/discordgo"
)

// urlRedactingSession answers interactions like the session it wraps, but leaves the request URL,
// which carries the interaction token, out of the errors so that they can be logged.
type urlRedactingSession struct{ pollSession }

func (s urlRedactingSession) InteractionRespond(interaction *discordgo.Interaction, resp *discordgo.InteractionResponse, options ...discordgo.RequestOption) error {
	return withoutRequestURL(s.pollSession.InteractionRespond(interaction, resp, options...))
}

func (s urlRedactingSession) InteractionResponseEdit(interaction *discordgo.Interaction, newresp *discordgo.WebhookEdit, options ...discordgo.RequestOption) (*discordgo.Message, error) {
	message, err := s.pollSession.InteractionResponseEdit(interaction, newresp, options...)
	return message, withoutRequestURL(err)
}

func (s urlRedactingSession) FollowupMessageCreate(interaction *discordgo.Interaction, wait bool, data *discordgo.WebhookParams, options ...discordgo.RequestOption) (*discordgo.Message, error) {
	message, err := s.pollSession.FollowupMessageCreate(interaction, wait, data, options...)
	return message, withoutRequestURL(err)
}

func (s urlRedactingSession) FollowupMessageEdit(interaction *discordgo.Interaction, messageID string, data *discordgo.WebhookEdit, options ...discordgo.RequestOption) (*discordgo.Message, error) {
	message, err := s.pollSession.FollowupMessageEdit(interaction, messageID, data, options...)
	return message, withoutRequestURL(err)
}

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

func deferredEphemeralMessage() *discordgo.InteractionResponse {
	return &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseDeferredChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{Flags: discordgo.MessageFlagsEphemeral},
	}
}

func deferredMessageUpdate() *discordgo.InteractionResponse {
	return &discordgo.InteractionResponse{Type: discordgo.InteractionResponseDeferredMessageUpdate}
}

func deferResponse(session pollSession, interaction *discordgo.Interaction, response *discordgo.InteractionResponse, failureLog string) error {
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
