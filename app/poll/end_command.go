package poll

import (
	"errors"
	"log"
	"slices"
	"time"

	"github.com/bwmarrin/discordgo"
)

func endMessageCommand() *discordgo.ApplicationCommand {
	return &discordgo.ApplicationCommand{
		Type: discordgo.MessageApplicationCommand,
		Name: "End Poll",
		NameLocalizations: &map[discordgo.Locale]string{
			discordgo.Japanese: "投票を終了",
		},
	}
}

func endSlashCommand() *discordgo.ApplicationCommand {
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

// The poll is judged as of now rather than of the command's receipt, so one that expired while it
// was being fetched is reported as ended.
func runEndCommand(session pollSession, request commandRequest) error {
	return endPoll(session, request.interaction, request.target, request.i18n, time.Now())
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
	if err := deferResponse(session, interaction, deferredEphemeralMessage(), "Failed to defer poll-end interaction:"); err != nil {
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
	if !offersEventEdit(session, interaction, message) {
		return editResponse(session, interaction, i18n.PollEndSuccess)
	}
	components := buttonRow(i18n.PollEndEditButton, editButtonCustomID(message.ID), false)
	return editInteractionResponse(session, interaction, &discordgo.WebhookEdit{
		Content:         &i18n.PollEndSuccess,
		Components:      &components,
		AllowedMentions: &discordgo.MessageAllowedMentions{},
	})
}

// Only for a poll the bot has just ended, which Discord allows for its own polls alone, so the
// message's author is the bot. The button looks the event up again when pressed, so it is offered
// even when this lookup fails.
func offersEventEdit(session pollSession, interaction *discordgo.Interaction, message *discordgo.Message) bool {
	if message.Author == nil || !isPollCreator(interaction, message, message.Author.ID) {
		return false
	}
	events, err := linkedEvents(session, interaction.GuildID, message, message.Author.ID)
	if err != nil {
		log.Println("Failed to fetch the ended poll's scheduled events:", err)
		return true
	}
	return slices.ContainsFunc(events, func(event *discordgo.GuildScheduledEvent) bool {
		return event.Status == discordgo.GuildScheduledEventStatusScheduled
	})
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
