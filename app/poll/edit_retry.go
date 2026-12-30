package poll

import (
	"crypto/rand"
	"encoding/hex"
	"log"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/bwmarrin/discordgo"
)

const editRetryKind = "edit:"

var editNoticeSlots = []noticeSlot{
	{id: editDateField},
	{id: editStartTimeField},
	{id: editEndTimeField},
	{id: editVoiceChannelField, channel: true},
	{id: editDescriptionField, long: true},
}

func editNoticeLabels(i18n I18n) map[string]string {
	return map[string]string{
		editDateField:         i18n.PollEditDateLabel,
		editStartTimeField:    i18n.PollEditStartTimeLabel,
		editEndTimeField:      i18n.PollEditEndTimeLabel,
		editVoiceChannelField: i18n.PollEditVoiceChannelLabel,
		editDescriptionField:  i18n.PollEditDescriptionLabel,
	}
}

// Only a form of the current layout can be reopened, since only its values can be compared again.
func editRetryButtonID(messageID string, shownDigests map[string]string) string {
	if shownDigests == nil {
		return ""
	}
	return formRetryCustomIDPrefix + editRetryKind + editFormKey(messageID, shownDigests)
}

type editFormSubmission struct {
	input     eventEditInput
	submitted map[string]string
	retryID   string
}

// A form reopened from a notice reports in a message of its own, so a failed update of the notice
// never hides the result, and the notice is retired only once that result has been sent.
func submitEditForm(session pollSession, interaction *discordgo.Interaction, message *discordgo.Message, botUserID string, form editFormSubmission, i18n I18n, now time.Time) error {
	fromNotice := interaction.Message != nil
	if err := deferEditResponse(session, interaction, fromNotice); err != nil {
		return err
	}
	outcome := attemptEventEdit(session, interaction, message, botUserID, form.input, i18n, now)
	reply, isNotice := editFormReply(outcome, form, i18n)

	if !fromNotice {
		switch {
		case outcome.succeeded():
			return editSummaryResponse(session, interaction, outcome.summary)
		case isNotice:
			_, err := session.InteractionResponseEdit(interaction, reply.webhookEdit())
			return err
		default:
			return editResponse(session, interaction, reply.content)
		}
	}

	if _, err := session.FollowupMessageCreate(interaction, true, reply.ephemeralFollowup()); err != nil {
		log.Println("Failed to send the poll-edit result:", err)
		return err
	}
	switch {
	case outcome.succeeded():
		retireNotice(session, interaction, i18n.PollFormNoticeSubmitted, form.retryID, i18n)
	case isNotice:
		retireNotice(session, interaction, i18n.PollFormNoticeSuperseded, form.retryID, i18n)
	}
	return nil
}

func editFormReply(outcome eventEditOutcome, form editFormSubmission, i18n I18n) (noticeMessage, bool) {
	if outcome.succeeded() {
		return noticeMessage{content: outcome.summary}, false
	}
	if outcome.retryable && form.retryID != "" {
		notice := formNotice{
			intro:       i18n.PollEditNotUpdated,
			reasons:     outcome.reasons,
			slots:       editNoticeSlots,
			labels:      editNoticeLabels(i18n),
			values:      form.submitted,
			buttonID:    form.retryID,
			buttonLabel: i18n.PollFormRetryButton,
			i18n:        i18n,
		}
		if message, fits := notice.render(); fits {
			return message, true
		}
	}
	return noticeMessage{content: strings.Join(outcome.reasons, "\n")}, false
}

func (m noticeMessage) webhookEdit() *discordgo.WebhookEdit {
	return &discordgo.WebhookEdit{
		Content:         &m.content,
		Embeds:          &m.embeds,
		Components:      &m.components,
		AllowedMentions: &discordgo.MessageAllowedMentions{},
	}
}

func (m noticeMessage) ephemeralFollowup() *discordgo.WebhookParams {
	components := m.components
	if components == nil {
		components = []discordgo.MessageComponent{}
	}
	return &discordgo.WebhookParams{
		Content:         m.content,
		Embeds:          m.embeds,
		Components:      components,
		Flags:           discordgo.MessageFlagsEphemeral,
		AllowedMentions: &discordgo.MessageAllowedMentions{},
	}
}

// The submitted values stay listed in the retired notice; only its button stops working.
func retireNotice(session pollSession, interaction *discordgo.Interaction, content, retryID string, i18n I18n) {
	components := []discordgo.MessageComponent{}
	if retryID != "" {
		components = retryButtonRow(i18n.PollFormRetryButton, retryID, true)
	}
	if _, err := session.InteractionResponseEdit(interaction, &discordgo.WebhookEdit{
		Content:    &content,
		Components: &components,
	}); err != nil {
		log.Println("Failed to retire the form retry notice:", err)
	}
}

// Nothing is fetched but the voice channel, which must be checked by voiceCheckDeadline, so the form
// opens within Discord's 3-second response window even after the poll or its event is gone.
func reopenEditForm(session pollSession, interaction *discordgo.Interaction, key string, voiceCheckDeadline time.Time) error {
	i18n := GetI18n(interaction.Locale)
	messageID, shownDigests, ok := parseEditModalCustomID(editCustomIDPrefix + key)
	values, restored := restoreNoticeValues(interaction.Message, editNoticeSlots)
	if !ok || shownDigests == nil || !restored || !fitsEditForm(values) {
		return respondEphemeral(session, interaction, i18n.PollFormRestoreFailed)
	}

	voiceDescription := i18n.PollEditVoiceChannelHint
	if previous := values[editVoiceChannelField]; previous != "" {
		values[editVoiceChannelField] = joinableVoiceChannel(session, interaction, previous, voiceCheckDeadline)
		if values[editVoiceChannelField] == "" {
			voiceDescription = i18n.PollEditVoiceChannelReselect
		}
	}
	return session.InteractionRespond(interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseModal,
		Data: &discordgo.InteractionResponseData{
			CustomID:   editCustomIDPrefix + editFormKey(messageID, shownDigests) + ":" + reopenedFormNonce(),
			Title:      i18n.PollEditModalTitle,
			Components: editModalInputs(i18n, values, voiceDescription),
		},
	})
}

func fitsEditForm(values map[string]string) bool {
	for _, field := range []string{editDateField, editStartTimeField, editEndTimeField} {
		if utf8.RuneCountInString(values[field]) > scheduleInputMaxLength {
			return false
		}
	}
	return utf8.RuneCountInString(values[editDescriptionField]) <= eventDescriptionMaxLength
}

// Discord may fill a form from an earlier one with the same ID, which would hide the restored values.
func reopenedFormNonce() string {
	nonce := make([]byte, 4)
	_, _ = rand.Read(nonce)
	return hex.EncodeToString(nonce)
}
