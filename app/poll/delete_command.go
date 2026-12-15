package poll

import (
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
)

const (
	deleteCustomIDPrefix = "poll-delete:"
	deleteActionConfirm  = "confirm"
	deleteActionCancel   = "cancel"
)

func DeleteMessageCommand() *discordgo.ApplicationCommand {
	return &discordgo.ApplicationCommand{
		Type: discordgo.MessageApplicationCommand,
		Name: "Delete Poll",
		NameLocalizations: &map[discordgo.Locale]string{
			discordgo.Japanese: "投票を削除",
		},
	}
}

func DeleteSlashCommand() *discordgo.ApplicationCommand {
	return &discordgo.ApplicationCommand{
		Type:                     discordgo.ChatApplicationCommand,
		Name:                     "poll-delete",
		Description:              "Delete your poll and its event",
		DescriptionLocalizations: &map[discordgo.Locale]string{discordgo.Japanese: "投票とイベントを削除する"},
		Options: []*discordgo.ApplicationCommandOption{
			messageOption(),
		},
	}
}

func DeleteFromMessage(session pollSession, interaction *discordgo.Interaction, botUserID string) error {
	return deleteFromMessage(session, interaction, botUserID, time.Now())
}

func deleteFromMessage(session pollSession, interaction *discordgo.Interaction, botUserID string, now time.Time) error {
	i18n := GetI18n(interaction.Locale)
	message, failure := targetFromMessageCommand(interaction, i18n)
	if message == nil {
		return respondEphemeral(session, interaction, failure)
	}
	return confirmDeletion(session, interaction, message, botUserID, i18n, now)
}

func DeleteFromSlash(session pollSession, interaction *discordgo.Interaction, botUserID string) error {
	return deleteFromSlash(session, interaction, botUserID, time.Now())
}

func deleteFromSlash(session pollSession, interaction *discordgo.Interaction, botUserID string, now time.Time) error {
	i18n := GetI18n(interaction.Locale)
	message, failure := targetFromSlash(session, interaction, i18n)
	if message == nil {
		return respondEphemeral(session, interaction, failure)
	}
	return confirmDeletion(session, interaction, message, botUserID, i18n, now)
}

func IsDeleteButton(customID string) bool {
	return strings.HasPrefix(customID, deleteCustomIDPrefix)
}

func HandleDeleteButton(session pollSession, interaction *discordgo.Interaction, botUserID string) error {
	return handleDeleteButton(session, interaction, botUserID, time.Now())
}

func handleDeleteButton(session pollSession, interaction *discordgo.Interaction, botUserID string, now time.Time) error {
	i18n := GetI18n(interaction.Locale)
	action, messageID, ok := parseDeleteCustomID(interaction.MessageComponentData().CustomID)
	if !ok {
		return respondEphemeral(session, interaction, i18n.PollTargetNotFound)
	}
	if action == deleteActionCancel {
		return cancelDeletion(session, interaction, messageID, i18n)
	}
	return executeDeletion(session, interaction, messageID, botUserID, i18n, now)
}

func deleteCustomID(action, messageID string) string {
	return deleteCustomIDPrefix + action + ":" + messageID
}

func parseDeleteCustomID(customID string) (action, messageID string, ok bool) {
	rest, found := strings.CutPrefix(customID, deleteCustomIDPrefix)
	if !found {
		return "", "", false
	}
	action, messageID, found = strings.Cut(rest, ":")
	if !found || (action != deleteActionConfirm && action != deleteActionCancel) || !messageIDPattern.MatchString(messageID) {
		return "", "", false
	}
	return action, messageID, true
}

// Discord's InteractionMetadata on another application's message names that application's
// invoker, and the bot may hold Manage Messages, so only the bot's own polls are trusted.
func isPollCreator(interaction *discordgo.Interaction, message *discordgo.Message, botUserID string) bool {
	if message.Author == nil || message.Author.ID != botUserID {
		return false
	}
	id := userID(interaction)
	return id != "" && id == pollCreatorID(message)
}

func deletionRejection(interaction *discordgo.Interaction, message *discordgo.Message, botUserID string, i18n I18n, now time.Time) (string, bool) {
	// Checked before the poll's own state so a member without rights learns nothing about it.
	if !isPollCreator(interaction, message, botUserID) {
		return i18n.PollDeleteNoPermission, true
	}
	if message.Poll == nil {
		return i18n.PollNotFound, true
	}
	if isFinalized(message.Poll, now) {
		return i18n.PollAlreadyEnded, true
	}
	return "", false
}

func confirmDeletion(session pollSession, interaction *discordgo.Interaction, message *discordgo.Message, botUserID string, i18n I18n, now time.Time) error {
	if reason, rejected := deletionRejection(interaction, message, botUserID, i18n, now); rejected {
		return respondEphemeral(session, interaction, reason)
	}
	return session.InteractionRespond(interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Content:    fmt.Sprintf(i18n.PollDeleteConfirm, message.Poll.Question.Text),
			Flags:      discordgo.MessageFlagsEphemeral,
			Components: deleteButtons(i18n, message.ID, false),
		},
	})
}

func cancelDeletion(session pollSession, interaction *discordgo.Interaction, messageID string, i18n I18n) error {
	return session.InteractionRespond(interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseUpdateMessage,
		Data: &discordgo.InteractionResponseData{
			Content:    i18n.PollDeleteCanceled,
			Components: deleteButtons(i18n, messageID, true),
		},
	})
}

func executeDeletion(session pollSession, interaction *discordgo.Interaction, messageID, botUserID string, i18n I18n, now time.Time) error {
	// Re-fetched because the poll may have changed since the confirmation was shown.
	message, err := session.ChannelMessage(interaction.ChannelID, messageID)
	if err != nil || message == nil {
		return respondEphemeral(session, interaction, i18n.PollTargetNotFound)
	}
	if reason, rejected := deletionRejection(interaction, message, botUserID, i18n, now); rejected {
		return respondEphemeral(session, interaction, reason)
	}

	// Several deletions can outlast Discord's 3-second response window, so respond first. Disabling
	// the buttons here, not after the deletion, keeps a repeated press from running a second deletion.
	// The content is resent because discordgo serializes an empty one, which would blank the message.
	if err := session.InteractionRespond(interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseUpdateMessage,
		Data: &discordgo.InteractionResponseData{
			Content:    fmt.Sprintf(i18n.PollDeleteConfirm, message.Poll.Question.Text),
			Components: deleteButtons(i18n, messageID, true),
		},
	}); err != nil {
		log.Println("Failed to respond to poll-delete interaction:", err)
		return err
	}

	notice := deletePollWithEvent(session, interaction.GuildID, message, botUserID).notice(i18n)
	components := deleteButtons(i18n, messageID, true)
	_, err = session.InteractionResponseEdit(interaction, &discordgo.WebhookEdit{
		Content:    &notice,
		Components: &components,
	})
	return err
}

func deleteButtons(i18n I18n, messageID string, disabled bool) []discordgo.MessageComponent {
	return []discordgo.MessageComponent{
		discordgo.ActionsRow{
			Components: []discordgo.MessageComponent{
				discordgo.Button{
					Label:    i18n.PollDeleteConfirmLabel,
					Style:    discordgo.DangerButton,
					CustomID: deleteCustomID(deleteActionConfirm, messageID),
					Disabled: disabled,
				},
				discordgo.Button{
					Label:    i18n.PollDeleteCancelLabel,
					Style:    discordgo.SecondaryButton,
					CustomID: deleteCustomID(deleteActionCancel, messageID),
					Disabled: disabled,
				},
			},
		},
	}
}
