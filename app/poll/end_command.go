package poll

import (
	"errors"
	"log"
	"time"

	"github.com/bwmarrin/discordgo"
)

func EndMessageCommand() *discordgo.ApplicationCommand {
	return &discordgo.ApplicationCommand{
		Type: discordgo.MessageApplicationCommand,
		Name: "End Poll",
		NameLocalizations: &map[discordgo.Locale]string{
			discordgo.Japanese: "投票を終了",
		},
	}
}

func EndSlashCommand() *discordgo.ApplicationCommand {
	return &discordgo.ApplicationCommand{
		Type:                     discordgo.ChatApplicationCommand,
		Name:                     "poll-end",
		Description:              "End a poll early",
		DescriptionLocalizations: &map[discordgo.Locale]string{discordgo.Japanese: "投票を早期終了する"},
		Options: []*discordgo.ApplicationCommandOption{
			messageOption(),
		},
	}
}

func EndFromMessage(session pollSession, interaction *discordgo.Interaction) error {
	i18n := GetI18n(interaction.Locale)
	message, failure := targetFromMessageCommand(interaction, i18n)
	if message == nil {
		return respondEphemeral(session, interaction, failure)
	}
	return endPoll(session, interaction, message, i18n, time.Now())
}

func EndFromSlash(session pollSession, interaction *discordgo.Interaction) error {
	i18n := GetI18n(interaction.Locale)
	message, failure := targetFromSlash(session, interaction, i18n)
	if message == nil {
		return respondEphemeral(session, interaction, failure)
	}
	return endPoll(session, interaction, message, i18n, time.Now())
}

func endPoll(session pollSession, interaction *discordgo.Interaction, message *discordgo.Message, i18n I18n, now time.Time) error {
	// Checked before the poll's own state so a member without rights learns nothing about it.
	if !canEndPoll(interaction, message) {
		return respondEphemeral(session, interaction, i18n.PollEndNoPermission)
	}
	if message.Poll == nil {
		return respondEphemeral(session, interaction, i18n.PollNotFound)
	}
	if isFinalized(message.Poll, now) {
		return respondEphemeral(session, interaction, i18n.PollAlreadyEnded)
	}

	// PollExpire can outlast Discord's 3-second response window, so acknowledge first.
	if err := session.InteractionRespond(interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseDeferredChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{Flags: discordgo.MessageFlagsEphemeral},
	}); err != nil {
		log.Println("Failed to defer poll-end interaction:", err)
		return err
	}

	if _, err := session.PollExpire(message.ChannelID, message.ID); err != nil {
		log.Println("Failed to expire poll:", err)
		// The poll can end between the check above and this call; retrying would never help.
		if isPollExpiredError(err) {
			return editResponse(session, interaction, i18n.PollAlreadyEnded)
		}
		return editResponse(session, interaction, i18n.PollEndFailed)
	}
	return editResponse(session, interaction, i18n.PollEndSuccess)
}

// Discord's JSON error code for an already-expired poll.
const pollExpiredErrorCode = 520001

func isPollExpiredError(err error) bool {
	var restErr *discordgo.RESTError
	if !errors.As(err, &restErr) {
		return false
	}
	return restErr.Message != nil && restErr.Message.Code == pollExpiredErrorCode
}
