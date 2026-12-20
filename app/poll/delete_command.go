package poll

import (
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
)

type deleteMode int

const (
	deleteModePoll deleteMode = iota
	deleteModeEvent
)

const (
	// Kept as "poll-delete:" because confirmation buttons already shown must still work after the rename.
	deleteCustomIDPrefix      = "poll-delete:"
	deleteEventCustomIDPrefix = "event:"
	deleteActionConfirm       = "confirm"
	deleteActionCancel        = "cancel"
)

func DeleteMessageCommand() *discordgo.ApplicationCommand {
	return &discordgo.ApplicationCommand{
		Type: discordgo.MessageApplicationCommand,
		Name: "Cancel Event",
		NameLocalizations: &map[discordgo.Locale]string{
			discordgo.Japanese: "イベントを中止",
		},
	}
}

func DeleteSlashCommand() *discordgo.ApplicationCommand {
	return &discordgo.ApplicationCommand{
		Type:                     discordgo.ChatApplicationCommand,
		Name:                     "poll-cancel",
		Description:              "Cancel the event: delete your poll and its event, or just the event after the poll ends",
		DescriptionLocalizations: &map[discordgo.Locale]string{discordgo.Japanese: "イベントを中止する（投票終了前は投票とイベントを削除、終了後はイベントのみ削除）"},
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
	mode, action, messageID, ok := parseDeleteCustomID(interaction.MessageComponentData().CustomID)
	if !ok {
		return respondEphemeral(session, interaction, i18n.PollTargetNotFound)
	}
	if action == deleteActionCancel {
		return cancelDeletion(session, interaction, mode, messageID, i18n)
	}
	return executeDeletion(session, interaction, mode, messageID, botUserID, i18n, now)
}

func deleteCustomID(mode deleteMode, action, messageID string) string {
	if mode == deleteModeEvent {
		return deleteCustomIDPrefix + deleteEventCustomIDPrefix + action + ":" + messageID
	}
	return deleteCustomIDPrefix + action + ":" + messageID
}

func parseDeleteCustomID(customID string) (mode deleteMode, action, messageID string, ok bool) {
	rest, found := strings.CutPrefix(customID, deleteCustomIDPrefix)
	if !found {
		return 0, "", "", false
	}
	if afterEvent, isEvent := strings.CutPrefix(rest, deleteEventCustomIDPrefix); isEvent {
		mode = deleteModeEvent
		rest = afterEvent
	}
	action, messageID, found = strings.Cut(rest, ":")
	if !found || (action != deleteActionConfirm && action != deleteActionCancel) || !messageIDPattern.MatchString(messageID) {
		return 0, "", "", false
	}
	return mode, action, messageID, true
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

func deletionTargetRejection(interaction *discordgo.Interaction, message *discordgo.Message, botUserID string, i18n I18n) (string, bool) {
	// Checked before the poll's own state so a member without rights learns nothing about it.
	if !isPollCreator(interaction, message, botUserID) {
		return i18n.PollDeleteNoPermission, true
	}
	if message.Poll == nil {
		return i18n.PollNotFound, true
	}
	return "", false
}

func confirmDeletion(session pollSession, interaction *discordgo.Interaction, message *discordgo.Message, botUserID string, i18n I18n, now time.Time) error {
	if reason, rejected := deletionTargetRejection(interaction, message, botUserID, i18n); rejected {
		return respondEphemeral(session, interaction, reason)
	}
	if isFinalized(message.Poll, now) {
		return confirmEventDeletion(session, interaction, message, botUserID, i18n)
	}
	return session.InteractionRespond(interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Content:    fmt.Sprintf(i18n.PollDeleteConfirm, message.Poll.Question.Text),
			Flags:      discordgo.MessageFlagsEphemeral,
			Components: deleteButtons(i18n, deleteModePoll, message.ID, false),
		},
	})
}

func confirmEventDeletion(session pollSession, interaction *discordgo.Interaction, message *discordgo.Message, botUserID string, i18n I18n) error {
	// Listing the guild's scheduled events after fetching the poll message in /poll-cancel
	// can outlast Discord's 3-second response window, so acknowledge first.
	if err := session.InteractionRespond(interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseDeferredChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{Flags: discordgo.MessageFlagsEphemeral},
	}); err != nil {
		log.Println("Failed to defer poll-cancel interaction:", err)
		return err
	}

	events, err := linkedEvents(session, interaction.GuildID, message, botUserID)
	if err != nil {
		log.Println("Failed to fetch the poll's scheduled events:", err)
		return editResponse(session, interaction, i18n.PollDeleteEventFetchFailed)
	}
	if len(events) == 0 {
		return editResponse(session, interaction, i18n.PollDeleteEventNotFound)
	}

	content := fmt.Sprintf(i18n.PollEventDeleteConfirm, message.Poll.Question.Text)
	components := deleteButtons(i18n, deleteModeEvent, message.ID, false)
	_, err = session.InteractionResponseEdit(interaction, &discordgo.WebhookEdit{
		Content:    &content,
		Components: &components,
	})
	return err
}

func cancelDeletion(session pollSession, interaction *discordgo.Interaction, mode deleteMode, messageID string, i18n I18n) error {
	return session.InteractionRespond(interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseUpdateMessage,
		Data: &discordgo.InteractionResponseData{
			Content:    i18n.PollDeleteCanceled,
			Components: deleteButtons(i18n, mode, messageID, true),
		},
	})
}

func executeDeletion(session pollSession, interaction *discordgo.Interaction, mode deleteMode, messageID, botUserID string, i18n I18n, now time.Time) error {
	// Re-fetched because the poll may have changed since the confirmation was shown.
	message, err := session.ChannelMessage(interaction.ChannelID, messageID)
	if err != nil || message == nil {
		return respondEphemeral(session, interaction, i18n.PollTargetNotFound)
	}
	if reason, rejected := deletionTargetRejection(interaction, message, botUserID, i18n); rejected {
		return respondEphemeral(session, interaction, reason)
	}

	finalized := isFinalized(message.Poll, now)
	if mode == deleteModePoll && finalized {
		return respondEphemeral(session, interaction, i18n.PollAlreadyEnded)
	}
	if mode == deleteModeEvent && !finalized {
		return respondEphemeral(session, interaction, i18n.PollTargetNotFound)
	}

	confirmTemplate := i18n.PollDeleteConfirm
	if mode == deleteModeEvent {
		confirmTemplate = i18n.PollEventDeleteConfirm
	}

	// Several deletions can outlast Discord's 3-second response window, so respond first. Disabling
	// the buttons here, not after the deletion, keeps a repeated press from running a second deletion.
	// The content is resent because discordgo serializes an empty one, which would blank the message.
	if err := session.InteractionRespond(interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseUpdateMessage,
		Data: &discordgo.InteractionResponseData{
			Content:    fmt.Sprintf(confirmTemplate, message.Poll.Question.Text),
			Components: deleteButtons(i18n, mode, messageID, true),
		},
	}); err != nil {
		log.Println("Failed to respond to poll-cancel interaction:", err)
		return err
	}

	var notice string
	if mode == deleteModeEvent {
		notice = deletePollEvent(session, interaction.GuildID, message, botUserID).notice(i18n)
	} else {
		notice = deletePollWithEvent(session, interaction.GuildID, message, botUserID).notice(i18n)
	}
	components := deleteButtons(i18n, mode, messageID, true)
	_, err = session.InteractionResponseEdit(interaction, &discordgo.WebhookEdit{
		Content:    &notice,
		Components: &components,
	})
	return err
}

func deleteButtons(i18n I18n, mode deleteMode, messageID string, disabled bool) []discordgo.MessageComponent {
	return []discordgo.MessageComponent{
		discordgo.ActionsRow{
			Components: []discordgo.MessageComponent{
				discordgo.Button{
					Label:    i18n.PollDeleteConfirmLabel,
					Style:    discordgo.DangerButton,
					CustomID: deleteCustomID(mode, deleteActionConfirm, messageID),
					Disabled: disabled,
				},
				discordgo.Button{
					Label:    i18n.PollDeleteCancelLabel,
					Style:    discordgo.SecondaryButton,
					CustomID: deleteCustomID(mode, deleteActionCancel, messageID),
					Disabled: disabled,
				},
			},
		},
	}
}
