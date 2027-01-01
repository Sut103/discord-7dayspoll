package poll

import (
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
)

const editButtonCustomIDPrefix = "poll-edit-open:"

func editButtonCustomID(messageID string) string {
	return editButtonCustomIDPrefix + messageID
}

func IsEditButton(customID string) bool {
	return strings.HasPrefix(customID, editButtonCustomIDPrefix)
}

func HandleEditButton(session pollSession, interaction *discordgo.Interaction, botUserID string) error {
	receivedAt := time.Now()
	session = urlRedactingSession{session}
	i18n := GetI18n(interaction.Locale)
	messageID := strings.TrimPrefix(interaction.MessageComponentData().CustomID, editButtonCustomIDPrefix)
	if !messageIDPattern.MatchString(messageID) {
		return respondEphemeral(session, interaction, i18n.PollTargetNotFound)
	}
	message, rejected, err := refetchPollMessage(session, interaction, messageID, i18n)
	if rejected {
		return err
	}
	return openEditForm(session, interaction, message, true, botUserID, i18n, receivedAt)
}
