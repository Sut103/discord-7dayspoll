package poll

import (
	"fmt"
	"log"
	"strings"

	"github.com/bwmarrin/discordgo"
)

type cancellation interface {
	notice(i18n I18n) string
	announcement(i18n I18n, target cancelNoticeTarget) (string, bool)
}

type cancelNoticeTarget struct {
	organizerID string
	guildID     string
	pollMessage *discordgo.Message
}

func cancelAndAnnounce(session pollSession, interaction *discordgo.Interaction, mode deleteMode, message *discordgo.Message, botUserID string, i18n I18n) string {
	var result cancellation
	if mode == deleteModeEvent {
		result = deletePollEvent(session, interaction.GuildID, message, botUserID)
	} else {
		result = deletePollWithEvent(session, interaction.GuildID, message, botUserID)
	}
	notice := result.notice(i18n)

	target := cancelNoticeTarget{organizerID: userID(interaction), guildID: interaction.GuildID, pollMessage: message}
	announcement, ok := result.announcement(i18n, target)
	if !ok {
		return notice
	}
	if err := postChannelNotice(session, message.ChannelID, announcement); err != nil {
		log.Println("Failed to post the cancellation notice:", err)
		return notice + "\n" + i18n.PollCancelNoticeFailed
	}
	return notice
}

func (r deletionResult) announcement(i18n I18n, target cancelNoticeTarget) (string, bool) {
	if !r.pollDeleted {
		return "", false
	}
	if len(r.events.deleted) == 0 {
		return target.headline(i18n.PollCancelNoticePollWithdrawn), true
	}
	return target.eventsCanceled(i18n, r.events, i18n.PollCancelNoticeAlsoWithdrawn), true
}

func (r eventDeletionResult) announcement(i18n I18n, target cancelNoticeTarget) (string, bool) {
	if len(r.events.deleted) == 0 {
		return "", false
	}
	pollURL := buildMessageURL(target.guildID, target.pollMessage.ChannelID, target.pollMessage.ID)
	return target.eventsCanceled(i18n, r.events, fmt.Sprintf(i18n.PollCancelNoticePollKept, pollURL)), true
}

func (t cancelNoticeTarget) eventsCanceled(i18n I18n, events canceledEvents, pollStatus string) string {
	if !events.partial() {
		return t.headline(i18n.PollCancelNoticeEventCanceled) + "\n" + pollStatus
	}
	lines := []string{t.headline(i18n.PollCancelNoticeSomeCanceled)}
	for _, event := range events.deleted {
		lines = append(lines, fmt.Sprintf(i18n.PollCancelNoticeEventItem, event.Name, fmt.Sprintf("<t:%d:f>", event.ScheduledStartTime.Unix())))
	}
	return strings.Join(append(lines, pollStatus), "\n")
}

func (t cancelNoticeTarget) headline(template string) string {
	return fmt.Sprintf(template, "<@"+t.organizerID+">", t.pollMessage.Poll.Question.Text, pollPostedAt(t.pollMessage))
}

// The posting time tells apart polls that share a title and organizer, even after the poll
// message itself has been deleted.
func pollPostedAt(pollMessage *discordgo.Message) string {
	posted, err := discordgo.SnowflakeTimestamp(pollMessage.ID)
	if err != nil {
		posted = pollMessage.Timestamp
	}
	return fmt.Sprintf("<t:%d:d> <t:%d:T>", posted.Unix(), posted.Unix())
}

// The title and event names are user input, so no mention in the notice may notify anyone.
func postChannelNotice(session pollSession, channelID, content string) error {
	_, err := session.ChannelMessageSendComplex(channelID, &discordgo.MessageSend{
		Content:         content,
		AllowedMentions: &discordgo.MessageAllowedMentions{Parse: []discordgo.AllowedMentionType{}},
	})
	return err
}
