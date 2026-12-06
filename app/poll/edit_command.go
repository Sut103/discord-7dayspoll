package poll

import (
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
)

const (
	editCustomIDPrefix = "poll-edit:"
	editDateField      = "date"
	editStartTimeField = "start-time"
	editEndTimeField   = "end-time"
)

func EditMessageCommand() *discordgo.ApplicationCommand {
	return &discordgo.ApplicationCommand{
		Type: discordgo.MessageApplicationCommand,
		Name: "Edit Event",
		NameLocalizations: &map[discordgo.Locale]string{
			discordgo.Japanese: "イベントを編集",
		},
	}
}

func EditSlashCommand() *discordgo.ApplicationCommand {
	return &discordgo.ApplicationCommand{
		Type:                     discordgo.ChatApplicationCommand,
		Name:                     "poll-edit",
		Description:              "Change the date and time of your poll's event",
		DescriptionLocalizations: &map[discordgo.Locale]string{discordgo.Japanese: "投票のイベントの日時を変更する"},
		Options: []*discordgo.ApplicationCommandOption{
			messageOption(),
			{
				Name:                     editDateField,
				Description:              "e.g. 08/31 — New event date (omit to keep current)",
				DescriptionLocalizations: map[discordgo.Locale]string{discordgo.Japanese: "例: 08/31 — イベントの新しい開催日（省略時は現在の値）"},
				Type:                     discordgo.ApplicationCommandOptionString,
				MaxLength:                dateFieldMaxLength,
			},
			{
				Name:                     editStartTimeField,
				Description:              "e.g. 19:00 — New start time (omit to keep current)",
				DescriptionLocalizations: map[discordgo.Locale]string{discordgo.Japanese: "例: 19:00 — 新しい開始時刻（省略時は現在の値）"},
				Type:                     discordgo.ApplicationCommandOptionString,
				MaxLength:                timeFieldMaxLength,
			},
			{
				Name:                     editEndTimeField,
				Description:              "e.g. 21:00 — New end time (omit to keep current)",
				DescriptionLocalizations: map[discordgo.Locale]string{discordgo.Japanese: "例: 21:00 — 新しい終了時刻（省略時は現在の値）"},
				Type:                     discordgo.ApplicationCommandOptionString,
				MaxLength:                timeFieldMaxLength,
			},
		},
	}
}

func EditFromMessage(session pollSession, interaction *discordgo.Interaction, botUserID string) error {
	i18n := GetI18n(interaction.Locale)
	message, failure := targetFromMessageCommand(interaction, i18n)
	if message == nil {
		return respondEphemeral(session, interaction, failure)
	}
	event, reason := editableEvent(session, interaction, message, botUserID, i18n)
	if event == nil {
		return respondEphemeral(session, interaction, reason)
	}
	location, err := GetTimeZone(interaction.Locale)
	if err != nil {
		log.Println("Failed to load the time zone for poll-edit:", err)
		return respondEphemeral(session, interaction, i18n.PollEditFailed)
	}
	start, end := currentSchedule(event, location)
	return session.InteractionRespond(interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseModal,
		Data: &discordgo.InteractionResponseData{
			CustomID:   editCustomIDPrefix + message.ID,
			Title:      i18n.PollEditModalTitle,
			Components: editModalInputs(i18n, start, end),
		},
	})
}

func EditFromSlash(session pollSession, interaction *discordgo.Interaction, botUserID string) error {
	return editFromSlash(session, interaction, botUserID, time.Now())
}

func editFromSlash(session pollSession, interaction *discordgo.Interaction, botUserID string, now time.Time) error {
	i18n := GetI18n(interaction.Locale)
	message, failure := targetFromSlash(session, interaction, i18n)
	if message == nil {
		return respondEphemeral(session, interaction, failure)
	}
	var input scheduleInput
	for _, option := range interaction.ApplicationCommandData().Options {
		setScheduleField(&input, option.Name, option.StringValue())
	}
	return editEvent(session, interaction, message, botUserID, input, i18n, now)
}

func IsEditModal(customID string) bool {
	return strings.HasPrefix(customID, editCustomIDPrefix)
}

func HandleEditModal(session pollSession, interaction *discordgo.Interaction, botUserID string) error {
	return handleEditModal(session, interaction, botUserID, time.Now())
}

func handleEditModal(session pollSession, interaction *discordgo.Interaction, botUserID string, now time.Time) error {
	i18n := GetI18n(interaction.Locale)
	data := interaction.ModalSubmitData()
	messageID, found := strings.CutPrefix(data.CustomID, editCustomIDPrefix)
	if !found || !messageIDPattern.MatchString(messageID) {
		return respondEphemeral(session, interaction, i18n.PollTargetNotFound)
	}
	// Re-fetched because the poll and its event may have changed while the modal was open.
	message, err := session.ChannelMessage(interaction.ChannelID, messageID)
	if err != nil || message == nil {
		return respondEphemeral(session, interaction, i18n.PollTargetNotFound)
	}
	var input scheduleInput
	collectModalInputs(&input, data.Components)
	return editEvent(session, interaction, message, botUserID, input, i18n, now)
}

func editableEvent(session pollSession, interaction *discordgo.Interaction, message *discordgo.Message, botUserID string, i18n I18n) (*discordgo.GuildScheduledEvent, string) {
	// Checked before the event's own state so a member without rights learns nothing about it.
	if !isPollCreator(interaction, message, botUserID) {
		return nil, i18n.PollEditNoPermission
	}
	return findScheduledEvent(session, interaction.GuildID, message, botUserID, i18n)
}

func editEvent(session pollSession, interaction *discordgo.Interaction, message *discordgo.Message, botUserID string, input scheduleInput, i18n I18n, now time.Time) error {
	// Fetching and editing the event can outlast Discord's 3-second response window, so acknowledge
	// first. Deferring before the creator check keeps every outcome on one reporting path.
	if err := session.InteractionRespond(interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseDeferredChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{Flags: discordgo.MessageFlagsEphemeral},
	}); err != nil {
		log.Println("Failed to defer poll-edit interaction:", err)
		return err
	}

	event, reason := editableEvent(session, interaction, message, botUserID, i18n)
	if event == nil {
		return editResponse(session, interaction, reason)
	}
	location, err := GetTimeZone(interaction.Locale)
	if err != nil {
		log.Println("Failed to load the time zone for poll-edit:", err)
		return editResponse(session, interaction, i18n.PollEditFailed)
	}
	start, end, err := resolveSchedule(event, input, now.In(location))
	if err != nil {
		return editResponse(session, interaction, scheduleRejection(err, i18n))
	}

	// External events require an end time, so both times are always sent together.
	if _, err := session.GuildScheduledEventEdit(interaction.GuildID, event.ID, &discordgo.GuildScheduledEventParams{
		ScheduledStartTime: &start,
		ScheduledEndTime:   &end,
	}); err != nil {
		log.Println("Failed to edit the poll's scheduled event:", err)
		return editResponse(session, interaction, i18n.PollEditFailed)
	}
	return editResponse(session, interaction, fmt.Sprintf(i18n.PollEditSuccess, formatSchedule(start, end)))
}

func setScheduleField(input *scheduleInput, field, value string) {
	switch field {
	case editDateField:
		input.date = value
	case editStartTimeField:
		input.startTime = value
	case editEndTimeField:
		input.endTime = value
	}
}

// discordgo decodes submitted components as pointers.
func collectModalInputs(input *scheduleInput, components []discordgo.MessageComponent) {
	for _, component := range components {
		switch component := component.(type) {
		case *discordgo.ActionsRow:
			collectModalInputs(input, component.Components)
		case *discordgo.TextInput:
			setScheduleField(input, component.CustomID, component.Value)
		}
	}
}

func editModalInputs(i18n I18n, start, end time.Time) []discordgo.MessageComponent {
	row := func(field, label, value string, maxLength int) discordgo.MessageComponent {
		return discordgo.ActionsRow{
			Components: []discordgo.MessageComponent{
				discordgo.TextInput{
					CustomID:  field,
					Label:     label,
					Style:     discordgo.TextInputShort,
					Value:     value,
					Required:  false,
					MaxLength: maxLength,
				},
			},
		}
	}
	return []discordgo.MessageComponent{
		row(editDateField, i18n.PollEditDateLabel, start.Format("01/02"), dateFieldMaxLength),
		row(editStartTimeField, i18n.PollEditStartTimeLabel, start.Format("15:04"), timeFieldMaxLength),
		row(editEndTimeField, i18n.PollEditEndTimeLabel, end.Format("15:04"), timeFieldMaxLength),
	}
}
