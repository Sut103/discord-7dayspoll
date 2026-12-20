package poll

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
)

const (
	editCustomIDPrefix    = "poll-edit:"
	editDescriptionField  = "description"
	editLocationField     = "location"
	editVoiceChannelField = "voice-channel"
	editDateField         = "date"
	editStartTimeField    = "start-time"
	editEndTimeField      = "end-time"
	editStartField        = "start"
	startFieldMaxLength   = 20
	shownValueDigestSize  = 4
	clockLayout           = "15:04"
)

// Bounds the lookup of the event's voice channel so that the modal still opens within Discord's
// 3-second response window after the event itself has been fetched.
const shownVoiceChannelTimeout = time.Second

// The order fixes where each shown value's digest sits in the modal's custom ID. The start field is
// tracked as its date and time so that changing one leaves the other free to follow concurrent edits.
var editModalShownValues = []string{editDescriptionField, editLocationField, editVoiceChannelField, editDateField, editStartTimeField, editEndTimeField}

type eventEditInput struct {
	description       *string
	location          *string
	voiceChannel      *string
	schedule          scheduleInput
	malformedSchedule bool
	outdatedForm      bool
	fromForm          bool
}

func (in eventEditInput) invalidFormat(i18n I18n) string {
	if in.fromForm {
		return i18n.PollEditFormInvalidFormat
	}
	return i18n.PollEditInvalidFormat
}

func (in eventEditInput) rejection(i18n I18n) string {
	if in.outdatedForm {
		return i18n.PollEditFormOutdated
	}
	if in.malformedSchedule {
		return in.invalidFormat(i18n)
	}
	if in.description == nil && in.location == nil && in.voiceChannel == nil && !in.schedule.specified() {
		return i18n.PollEditNothingToChange
	}
	if in.location != nil && in.voiceChannel != nil {
		return i18n.PollEditLocationConflict
	}
	for _, text := range []*string{in.description, in.location} {
		if text != nil && strings.TrimSpace(*text) == "" {
			return i18n.PollEditBlankText
		}
	}
	if in.location != nil && len([]rune(strings.TrimSpace(*in.location))) > eventLocationMaxLength {
		return fmt.Sprintf(i18n.PollEditLocationTooLong, eventLocationMaxLength)
	}
	return ""
}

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
		Description:              "Change the description, location, or date and time of your poll's event",
		DescriptionLocalizations: &map[discordgo.Locale]string{discordgo.Japanese: "投票のイベントの説明・開催場所・日時を変更する"},
		Options: []*discordgo.ApplicationCommandOption{
			messageOption(),
			{
				Name:                     editDescriptionField,
				Description:              "e.g. Bring snacks — New event description (omit to keep current)",
				DescriptionLocalizations: map[discordgo.Locale]string{discordgo.Japanese: "例: お菓子持参 — イベントの新しい説明（省略時は現在の値）"},
				Type:                     discordgo.ApplicationCommandOptionString,
				MaxLength:                eventDescriptionMaxLength,
			},
			{
				Name:                     editLocationField,
				Description:              "e.g. Shibuya Station — New location as text (omit to keep current)",
				DescriptionLocalizations: map[discordgo.Locale]string{discordgo.Japanese: "例: 渋谷駅 — 文字列で指定する新しい開催場所（省略時は現在の値）"},
				Type:                     discordgo.ApplicationCommandOptionString,
				MaxLength:                eventLocationMaxLength,
			},
			{
				Name:                     editVoiceChannelField,
				Description:              "e.g. General — New location as a voice channel (omit to keep current)",
				DescriptionLocalizations: map[discordgo.Locale]string{discordgo.Japanese: "例: 雑談 — ボイスチャンネルで指定する新しい開催場所（省略時は現在の値）"},
				Type:                     discordgo.ApplicationCommandOptionChannel,
				ChannelTypes:             []discordgo.ChannelType{discordgo.ChannelTypeGuildVoice},
			},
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
	description, _ := splitEventDescription(event.Description, buildMessageURL(interaction.GuildID, message.ChannelID, message.ID))
	shown := shownModalValues(description, event, location, shownVoiceChannel(session, interaction, event, time.Now()))
	return session.InteractionRespond(interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseModal,
		Data: &discordgo.InteractionResponseData{
			CustomID:   editModalCustomID(message.ID, shown),
			Title:      i18n.PollEditModalTitle,
			Components: editModalInputs(i18n, shown),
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
	return editEvent(session, interaction, message, botUserID, slashEditInput(interaction.ApplicationCommandData().Options), i18n, now)
}

func slashEditInput(options []*discordgo.ApplicationCommandInteractionDataOption) eventEditInput {
	var input eventEditInput
	for _, option := range options {
		value, _ := option.Value.(string)
		switch option.Name {
		case editDescriptionField:
			input.description = &value
		case editLocationField:
			input.location = &value
		case editVoiceChannelField:
			input.voiceChannel = &value
		default:
			setScheduleField(&input.schedule, option.Name, value)
		}
	}
	return input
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
	messageID, shownDigests, ok := parseEditModalCustomID(data.CustomID)
	if !ok {
		return respondEphemeral(session, interaction, i18n.PollTargetNotFound)
	}
	// Re-fetched because the poll and its event may have changed while the modal was open.
	message, err := session.ChannelMessage(interaction.ChannelID, messageID)
	if err != nil || message == nil {
		return respondEphemeral(session, interaction, i18n.PollTargetNotFound)
	}
	submitted := map[string]string{}
	collectModalInputs(submitted, data.Components)
	return editEvent(session, interaction, message, botUserID, modalEditInput(submitted, shownDigests), i18n, now)
}

// A field left blank or as it was shown is not an edit, so the value shown when the modal opened is
// never written back over a change made while it was open.
func modalEditInput(submitted, shownDigests map[string]string) eventEditInput {
	if shownDigests == nil {
		return eventEditInput{outdatedForm: true}
	}
	changed := func(field, value string) bool {
		return value != "" && shownValueDigest(value) != shownDigests[field]
	}
	input := eventEditInput{fromForm: true}
	for _, field := range []string{editDescriptionField, editLocationField, editVoiceChannelField} {
		if value := submitted[field]; changed(field, value) {
			switch field {
			case editDescriptionField:
				input.description = &value
			case editLocationField:
				input.location = &value
			case editVoiceChannelField:
				input.voiceChannel = &value
			}
		}
	}
	if start := strings.TrimSpace(submitted[editStartField]); start != "" {
		date, clock, ok := splitStartField(start)
		if !ok {
			input.malformedSchedule = true
		}
		if changed(editDateField, date) {
			input.schedule.date = date
		}
		if changed(editStartTimeField, normalizeClock(clock)) {
			input.schedule.startTime = clock
		}
	}
	if end := strings.TrimSpace(submitted[editEndTimeField]); changed(editEndTimeField, normalizeClock(end)) {
		input.schedule.endTime = end
	}
	return input
}

func splitStartField(value string) (date, clock string, ok bool) {
	parts := strings.FieldsFunc(value, func(r rune) bool { return r == ' ' })
	if len(parts) != 2 {
		return "", "", false
	}
	return parts[0], parts[1], true
}

// A time is compared by what it means, so 9:00 entered over a shown 09:00 is not a change.
func normalizeClock(value string) string {
	clock, err := time.Parse(clockLayout, value)
	if err != nil {
		return value
	}
	return clock.Format(clockLayout)
}

// Only the invoker's access decides what is shown, so a channel they cannot view is never revealed and
// a slow or failed lookup leaves it unselected rather than delaying the modal.
func shownVoiceChannel(session pollSession, interaction *discordgo.Interaction, event *discordgo.GuildScheduledEvent, now time.Time) string {
	if event.EntityType != discordgo.GuildScheduledEventEntityTypeVoice || event.ChannelID == "" {
		return ""
	}
	ctx, cancel := context.WithTimeout(context.Background(), shownVoiceChannelTimeout)
	defer cancel()
	joinable := make(chan bool, 1)
	go func() {
		_, _, access := checkInvokerVoiceAccess(session, interaction.GuildID, event.ChannelID, interaction.Member, now, discordgo.WithContext(ctx))
		joinable <- access == voiceAccessGranted
	}()
	select {
	case ok := <-joinable:
		if ok {
			return event.ChannelID
		}
		return ""
	case <-ctx.Done():
		return ""
	}
}

func editableEvent(session pollSession, interaction *discordgo.Interaction, message *discordgo.Message, botUserID string, i18n I18n) (*discordgo.GuildScheduledEvent, string) {
	// Checked before the event's own state so a member without rights learns nothing about it.
	if !isPollCreator(interaction, message, botUserID) {
		return nil, i18n.PollEditNoPermission
	}
	return findScheduledEvent(session, interaction.GuildID, message, botUserID, i18n)
}

func editEvent(session pollSession, interaction *discordgo.Interaction, message *discordgo.Message, botUserID string, input eventEditInput, i18n I18n, now time.Time) error {
	// Fetching and editing the event can outlast Discord's 3-second response window, so acknowledge
	// first. Deferring before the creator check keeps every outcome on one reporting path.
	if err := session.InteractionRespond(interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseDeferredChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{Flags: discordgo.MessageFlagsEphemeral},
	}); err != nil {
		log.Println("Failed to defer poll-edit interaction:", err)
		return err
	}

	// Checked before the input and the event so a member without rights learns nothing about either.
	if !isPollCreator(interaction, message, botUserID) {
		return editResponse(session, interaction, i18n.PollEditNoPermission)
	}
	if reason := input.rejection(i18n); reason != "" {
		return editResponse(session, interaction, reason)
	}
	found, reason := findScheduledEvent(session, interaction.GuildID, message, botUserID, i18n)
	if found == nil {
		return editResponse(session, interaction, reason)
	}
	location, err := GetTimeZone(interaction.Locale)
	if err != nil {
		log.Println("Failed to load the time zone for poll-edit:", err)
		return editResponse(session, interaction, i18n.PollEditFailed)
	}

	unlock := scheduledEventLocks.lock(found.ID)
	defer unlock()
	event, reason := latestScheduledEvent(session, interaction.GuildID, found.ID, botUserID, i18n)
	if event == nil {
		return editResponse(session, interaction, reason)
	}
	pollURL := buildMessageURL(interaction.GuildID, message.ChannelID, message.ID)
	plan, reason := planEventEdit(event, pollURL, input, i18n, now.In(location))
	if reason != "" {
		return editResponse(session, interaction, reason)
	}
	if plan.voiceChannelID != "" {
		access := checkVoiceAccess(session, interaction.GuildID, plan.voiceChannelID, interaction.Member, botUserID, now)
		if reason := voiceAccessRejection(access, plan.keepsVoiceChannel, i18n); reason != "" {
			return editResponse(session, interaction, reason)
		}
	}

	// One request carries every change, so a failure leaves the event exactly as it was.
	if _, err := session.GuildScheduledEventEdit(interaction.GuildID, event.ID, &plan.params); err != nil {
		log.Println("Failed to edit the poll's scheduled event:", err)
		return editResponse(session, interaction, i18n.PollEditFailed)
	}
	summary := plan.summary(i18n)
	_, err = session.InteractionResponseEdit(interaction, &discordgo.WebhookEdit{
		Content:         &summary,
		AllowedMentions: &discordgo.MessageAllowedMentions{},
	})
	return err
}

func latestScheduledEvent(session pollSession, guildID, eventID, botUserID string, i18n I18n) (*discordgo.GuildScheduledEvent, string) {
	event, err := session.GuildScheduledEvent(guildID, eventID, false)
	if err != nil {
		if isDiscordNotFoundError(err, unknownScheduledEventErrorCode) {
			return nil, i18n.PollEditEventNotFound
		}
		log.Println("Failed to fetch the poll's scheduled event:", err)
		return nil, i18n.PollEditFailed
	}
	if event == nil || event.CreatorID != botUserID {
		return nil, i18n.PollEditEventNotFound
	}
	if event.Status != discordgo.GuildScheduledEventStatusScheduled {
		return nil, i18n.PollEditEventNotScheduled
	}
	return event, ""
}

type eventEditPlan struct {
	params             discordgo.GuildScheduledEventParams
	voiceChannelID     string
	keepsVoiceChannel  bool
	descriptionChanged bool
	newLocation        string
	newSchedule        string
}

func planEventEdit(event *discordgo.GuildScheduledEvent, pollURL string, input eventEditInput, i18n I18n, now time.Time) (eventEditPlan, string) {
	var plan eventEditPlan

	if input.schedule.specified() {
		start, end, err := resolveSchedule(event, input.schedule, now)
		if err != nil {
			return plan, scheduleRejection(err, input.invalidFormat(i18n), i18n)
		}
		plan.params.ScheduledStartTime = &start
		plan.params.ScheduledEndTime = end
		plan.newSchedule = formatSchedule(start, end)
	}

	switch {
	case input.voiceChannel != nil:
		plan.params.EntityType = discordgo.GuildScheduledEventEntityTypeVoice
		plan.params.ChannelID = *input.voiceChannel
		plan.voiceChannelID = *input.voiceChannel
		plan.newLocation = "<#" + *input.voiceChannel + ">"
	case input.location != nil:
		location := strings.TrimSpace(*input.location)
		// Leaving ChannelID empty makes discordgo send channel_id as null, which Discord requires here.
		plan.params.EntityType = discordgo.GuildScheduledEventEntityTypeExternal
		plan.params.EntityMetadata = &discordgo.GuildScheduledEventEntityMetadata{Location: location}
		if event.EntityType != discordgo.GuildScheduledEventEntityTypeExternal && plan.params.ScheduledEndTime == nil {
			// Discord requires an end time for an event held at a text location.
			if event.ScheduledEndTime == nil {
				return plan, i18n.PollEditEndTimeRequired
			}
			end := *event.ScheduledEndTime
			plan.params.ScheduledEndTime = &end
		}
		plan.newLocation = location
	case event.EntityType == discordgo.GuildScheduledEventEntityTypeVoice:
		plan.voiceChannelID = event.ChannelID
		plan.keepsVoiceChannel = true
	}

	description, reason := planDescription(event.Description, pollURL, input.description, i18n)
	if reason != "" {
		return plan, reason
	}
	if input.description != nil || description != event.Description {
		plan.params.Description = description
	}
	plan.descriptionChanged = input.description != nil
	return plan, ""
}

// The poll message link stays as the last line of the description so the event keeps pointing at its
// poll after the location no longer does.
func planDescription(current, pollURL string, requested *string, i18n I18n) (string, string) {
	text, footer := splitEventDescription(current, pollURL)
	if footer == "" {
		footer = pollMessageFooter(i18n, pollURL)
	}
	if requested != nil {
		if text, _ = splitEventDescription(*requested, pollURL); text == "" {
			return "", i18n.PollEditBlankText
		}
	}
	description := composeEventDescription(text, footer)
	if len([]rune(description)) > eventDescriptionMaxLength {
		return "", fmt.Sprintf(i18n.PollEditDescriptionTooLong, descriptionTextMaxLength(footer))
	}
	return description, ""
}

func (p eventEditPlan) summary(i18n I18n) string {
	lines := []string{i18n.PollEditSuccess}
	if p.descriptionChanged {
		lines = append(lines, "- "+i18n.PollEditChangedDescription)
	}
	if p.newLocation != "" {
		lines = append(lines, "- "+fmt.Sprintf(i18n.PollEditChangedLocation, p.newLocation))
	}
	if p.newSchedule != "" {
		lines = append(lines, "- "+fmt.Sprintf(i18n.PollEditChangedSchedule, p.newSchedule))
	}
	return strings.Join(lines, "\n")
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
func collectModalInputs(values map[string]string, components []discordgo.MessageComponent) {
	for _, component := range components {
		switch component := component.(type) {
		case *discordgo.ActionsRow:
			collectModalInputs(values, component.Components)
		case *discordgo.Label:
			collectModalInputs(values, []discordgo.MessageComponent{component.Component})
		case *discordgo.TextInput:
			values[component.CustomID] = component.Value
		case *discordgo.SelectMenu:
			if len(component.Values) == 1 {
				values[component.CustomID] = component.Values[0]
			}
		}
	}
}

func shownModalValues(description string, event *discordgo.GuildScheduledEvent, location *time.Location, voiceChannelID string) map[string]string {
	start, end := currentSchedule(event, location)
	shown := map[string]string{
		editDescriptionField:  description,
		editLocationField:     "",
		editVoiceChannelField: voiceChannelID,
		editDateField:         start.Format("01/02"),
		editStartTimeField:    start.Format(clockLayout),
		editEndTimeField:      "",
	}
	if end != nil {
		shown[editEndTimeField] = end.Format(clockLayout)
	}
	if event.EntityType == discordgo.GuildScheduledEventEntityTypeExternal {
		shown[editLocationField] = event.EntityMetadata.Location
	}
	return shown
}

func shownValueDigest(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:shownValueDigestSize])
}

// The shown values are carried as digests because a description cannot fit in a custom ID.
func editModalCustomID(messageID string, shown map[string]string) string {
	var digests strings.Builder
	for _, field := range editModalShownValues {
		digests.WriteString(shownValueDigest(shown[field]))
	}
	return editCustomIDPrefix + messageID + ":" + digests.String()
}

// Modals opened before the start field existed carry fewer digests, or none, and come back as nil
// shown digests so that their separate date and time fields are never read as something else.
func parseEditModalCustomID(customID string) (messageID string, shownDigests map[string]string, ok bool) {
	rest, found := strings.CutPrefix(customID, editCustomIDPrefix)
	if !found {
		return "", nil, false
	}
	messageID, digests, _ := strings.Cut(rest, ":")
	if !messageIDPattern.MatchString(messageID) {
		return "", nil, false
	}
	digestLength := hex.EncodedLen(shownValueDigestSize)
	if len(digests) != digestLength*len(editModalShownValues) {
		return messageID, nil, true
	}
	shownDigests = map[string]string{}
	for i, field := range editModalShownValues {
		shownDigests[field] = digests[i*digestLength : (i+1)*digestLength]
	}
	return messageID, shownDigests, true
}

func editModalInputs(i18n I18n, shown map[string]string) []discordgo.MessageComponent {
	text := func(field, label string, style discordgo.TextInputStyle, maxLength int, value string) discordgo.MessageComponent {
		return discordgo.Label{
			Label: label,
			Component: discordgo.TextInput{
				CustomID:  field,
				Style:     style,
				Value:     value,
				Required:  new(bool),
				MaxLength: maxLength,
			},
		}
	}
	return []discordgo.MessageComponent{
		text(editDescriptionField, i18n.PollEditDescriptionLabel, discordgo.TextInputParagraph, eventDescriptionMaxLength, shown[editDescriptionField]),
		text(editLocationField, i18n.PollEditLocationLabel, discordgo.TextInputShort, eventLocationMaxLength, shown[editLocationField]),
		discordgo.Label{
			Label:       i18n.PollEditVoiceChannelLabel,
			Description: i18n.PollEditVoiceChannelDescription,
			Component:   voiceChannelSelect{customID: editVoiceChannelField, channelID: shown[editVoiceChannelField]},
		},
		text(editStartField, i18n.PollEditStartLabel, discordgo.TextInputShort, startFieldMaxLength, shown[editDateField]+" "+shown[editStartTimeField]),
		text(editEndTimeField, i18n.PollEditEndTimeLabel, discordgo.TextInputShort, timeFieldMaxLength, shown[editEndTimeField]),
	}
}

// discordgo.SelectMenu always writes disabled and an empty placeholder, which a modal's channel select must not carry.
type voiceChannelSelect struct {
	customID  string
	channelID string
}

func (voiceChannelSelect) Type() discordgo.ComponentType {
	return discordgo.ChannelSelectMenuComponent
}

func (s voiceChannelSelect) MarshalJSON() ([]byte, error) {
	var defaults []discordgo.SelectMenuDefaultValue
	if s.channelID != "" {
		defaults = []discordgo.SelectMenuDefaultValue{{ID: s.channelID, Type: discordgo.SelectMenuDefaultValueChannel}}
	}
	return json.Marshal(struct {
		Type          discordgo.ComponentType            `json:"type"`
		CustomID      string                             `json:"custom_id"`
		ChannelTypes  []discordgo.ChannelType            `json:"channel_types"`
		MinValues     int                                `json:"min_values"`
		MaxValues     int                                `json:"max_values"`
		Required      bool                               `json:"required"`
		DefaultValues []discordgo.SelectMenuDefaultValue `json:"default_values,omitempty"`
	}{
		Type:          s.Type(),
		CustomID:      s.customID,
		ChannelTypes:  []discordgo.ChannelType{discordgo.ChannelTypeGuildVoice},
		MinValues:     0,
		MaxValues:     1,
		Required:      false,
		DefaultValues: defaults,
	})
}
