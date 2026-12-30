package poll

import (
	"log"
	"strings"
	"unicode/utf8"

	"github.com/bwmarrin/discordgo"
)

const (
	createRetryKind = "create:"
	// Changed whenever the notice's layout changes, so a notice of another layout is never misread.
	createNoticeVersion = "v1"
	createRetryButtonID = formRetryCustomIDPrefix + createRetryKind + createNoticeVersion
)

// The title gets an embed of its own, since escaping its longest input outgrows an embed field.
var createNoticeSlots = []noticeSlot{
	{id: createStartDateField},
	{id: createDaysField},
	{id: createDurationField},
	{id: createTimeField},
	{id: createTitleField, long: true},
}

func createNoticeLabels(i18n I18n) map[string]string {
	return map[string]string{
		createTitleField:     i18n.PollCreateTitleLabel,
		createStartDateField: i18n.PollCreateDateLabel,
		createDaysField:      i18n.PollCreateDaysLabel,
		createDurationField:  i18n.PollCreateDurationLabel,
		createTimeField:      i18n.PollCreateTimeLabel,
	}
}

func createFormReply(reasons []string, submitted map[string]string, i18n I18n) (noticeMessage, bool) {
	notice := formNotice{
		intro:       i18n.PollCreateNotCreated,
		reasons:     reasons,
		slots:       createNoticeSlots,
		labels:      createNoticeLabels(i18n),
		values:      submitted,
		buttonID:    createRetryButtonID,
		buttonLabel: i18n.PollFormRetryButton,
		i18n:        i18n,
	}
	if message, fits := notice.render(); fits {
		return message, true
	}
	return noticeMessage{content: strings.Join(reasons, "\n")}, false
}

// A form reopened from a notice answers by a deferred update of that notice, so the notice can be
// retired once its successor has been sent.
func rejectCreateForm(session pollSession, interaction *discordgo.Interaction, reasons []string, submitted map[string]string, i18n I18n) error {
	reply, isNotice := createFormReply(reasons, submitted, i18n)
	if interaction.Message == nil {
		return session.InteractionRespond(interaction, reply.ephemeralResponse())
	}
	if err := session.InteractionRespond(interaction, &discordgo.InteractionResponse{Type: discordgo.InteractionResponseDeferredMessageUpdate}); err != nil {
		log.Println("Failed to defer the Create Poll form:", err)
		return err
	}
	if _, err := session.FollowupMessageCreate(interaction, true, reply.ephemeralFollowup()); err != nil {
		log.Println("Failed to send the Create Poll form notice:", err)
		return err
	}
	if isNotice {
		retireNotice(session, interaction, i18n.PollFormNoticeSuperseded, createRetryButtonID, i18n)
	}
	return nil
}

// The public reply already shows the failure, so a notice that cannot be sent is only logged.
func offerCreateFormAgain(session pollSession, interaction *discordgo.Interaction, submitted map[string]string, i18n I18n) {
	reply, isNotice := createFormReply([]string{i18n.PollCreateFailed}, submitted, i18n)
	if !isNotice {
		return
	}
	if _, err := session.FollowupMessageCreate(interaction, true, reply.ephemeralFollowup()); err != nil {
		log.Println("Failed to send the Create Poll form notice:", err)
		return
	}
	if interaction.Message != nil {
		retireNoticeMessage(session, interaction, i18n.PollFormNoticeSuperseded, createRetryButtonID, i18n)
	}
}

// Nothing is fetched, so the form opens within Discord's 3-second response window.
func reopenCreateForm(session pollSession, interaction *discordgo.Interaction, version string) error {
	i18n := GetI18n(interaction.Locale)
	values, restored := restoreNoticeValues(interaction.Message, createNoticeSlots)
	if version != createNoticeVersion || !restored || !fitsCreateForm(values) {
		return respondEphemeral(session, interaction, i18n.PollFormRestoreFailed)
	}
	return session.InteractionRespond(interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseModal,
		Data: &discordgo.InteractionResponseData{
			CustomID:   createModalCustomID + ":" + reopenedFormNonce(),
			Title:      i18n.PollCreateModalTitle,
			Components: createModalInputs(i18n, values),
		},
	})
}

func fitsCreateForm(values map[string]string) bool {
	for field, maxLength := range createFieldMaxLengths {
		if utf8.RuneCountInString(values[field]) > maxLength {
			return false
		}
	}
	return true
}
