package poll

import (
	"7dayspoll/schedule"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/bwmarrin/discordgo"
)

const (
	editCustomIDPrefix          = "poll-edit:"
	editDescriptionField        = "description"
	editLocationField           = "location"
	editVoiceChannelField       = "voice-channel"
	editDateField               = "date"
	editStartTimeField          = "start-time"
	editEndTimeField            = "end-time"
	scheduleInputMaxLength      = 10
	shownValueDigestSize        = 4
	shownDateLayout             = "01/02"
	clockLayout                 = "15:04"
	labelDescriptionMaxLength   = 100
	labelDescriptionEllipsis    = "…"
	shownVoiceChannelTimeBudget = 2 * time.Second
)

// Forms opened before this layout carry no version and are told apart by it, since their number of
// shown values says nothing reliable about which fields they had.
const editFormVersion = "v3:"

// The order fixes where each shown value's digest sits in the modal's custom ID.
var editModalShownValues = []string{editDateField, editStartTimeField, editEndTimeField, editVoiceChannelField, editDescriptionField}

type eventEditInput struct {
	description  *string
	location     *string
	voiceChannel *string
	schedule     scheduleInput
	outdatedForm bool
	// A form reports every problem with its input at once, each naming its field, once the event is known.
	fromForm bool
}

func (in eventEditInput) changesNothing() bool {
	return in.description == nil && in.location == nil && in.voiceChannel == nil && !in.schedule.specified()
}

func (in eventEditInput) rejection(i18n I18n) string {
	if in.outdatedForm {
		return i18n.PollEditFormOutdated
	}
	if in.changesNothing() {
		return i18n.PollEditNothingToChange
	}
	if in.fromForm {
		return ""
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

func editMessageCommand() *discordgo.ApplicationCommand {
	return &discordgo.ApplicationCommand{
		Type: discordgo.MessageApplicationCommand,
		Name: "Edit Event",
		NameLocalizations: &map[discordgo.Locale]string{
			discordgo.Japanese: "イベントを編集",
		},
	}
}

func editSlashCommand() *discordgo.ApplicationCommand {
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

func runEditMessageCommand(session pollSession, request commandRequest) error {
	return openEditForm(session, request.interaction, request.target, false, request.botUser.ID, request.i18n, request.receivedAt)
}

// The voice channel lookup must end within its budget from the interaction's receipt so that the modal
// still opens within Discord's 3-second response window, whatever time fetching the event took.
func openEditForm(session pollSession, interaction *discordgo.Interaction, message *discordgo.Message, messageFetched bool, botUserID string, i18n I18n, receivedAt time.Time) error {
	voiceCheckDeadline := receivedAt.Add(shownVoiceChannelTimeBudget)
	event, reason := editableEvent(session, interaction, message, botUserID, i18n)
	if event == nil {
		return respondEphemeral(session, interaction, reason)
	}
	location, err := GetTimeZone(interaction.Locale)
	if err != nil {
		log.Println("Failed to load the time zone for poll-edit:", err)
		return respondEphemeral(session, interaction, i18n.PollEditFailed)
	}
	// Discord may leave the results out of the message a menu command carries.
	if !messageFetched && hasVotingPrefix(event.Name) && isFinalized(message.Poll, receivedAt) && message.Poll.Results == nil {
		fetched, rejected, err := refetchPollMessage(session, interaction, message.ID, i18n)
		if rejected {
			return err
		}
		message = fetched
	}
	correction, err := awaitedEventCorrection(event, message, receivedAt)
	if err != nil {
		log.Println("Failed to resolve the event's awaited correction:", err)
		return respondEphemeral(session, interaction, i18n.PollEditFailed)
	}
	description, _ := splitEventDescription(event.Description, buildMessageURL(interaction.GuildID, message.ChannelID, message.ID))
	shown := shownModalValues(description, event, location, shownVoiceChannel(session, interaction, event, voiceCheckDeadline))
	if correction.movesEvent() {
		start, _ := schedule.EventTimesOnDay(*correction.confirmedDay, event.ScheduledStartTime, event.ScheduledEndTime)
		shown[editDateField] = start.In(location).Format(shownDateLayout)
	}
	return session.InteractionRespond(interaction, editModalResponse(i18n, editModalCustomID(message.ID, shown), shown, voiceChannelDescription(i18n, event)))
}

func editModalResponse(i18n I18n, customID string, shown map[string]string, voiceChannelDescription string) *discordgo.InteractionResponse {
	return &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseModal,
		Data: &discordgo.InteractionResponseData{
			CustomID:   customID,
			Title:      i18n.PollEditModalTitle,
			Components: editModalInputs(i18n, shown, voiceChannelDescription),
		},
	}
}

func runEditSlashCommand(session pollSession, request commandRequest) error {
	input := slashEditInput(request.interaction.ApplicationCommandData().Options)
	return editEvent(session, request.interaction, request.target, request.botUser.ID, input, request.i18n, request.receivedAt)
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
	message, rejected, err := refetchPollMessage(session, interaction, messageID, i18n)
	if rejected {
		return err
	}
	submitted := map[string]string{}
	collectModalInputs(submitted, data.Components)
	form := editFormSubmission{
		input:      modalEditInput(submitted, shownDigests),
		submitted:  submitted,
		retryID:    editRetryButtonID(messageID, shownDigests),
		fromNotice: interaction.Message != nil && isReopenedEditForm(data.CustomID),
	}
	return submitEditForm(session, interaction, message, botUserID, form, i18n, now)
}

// A field left blank or as it was shown is not an edit, so the value shown when the modal opened is
// never written back over a change made while it was open.
func modalEditInput(submitted, shownDigests map[string]string) eventEditInput {
	if shownDigests == nil {
		return eventEditInput{outdatedForm: true, fromForm: true}
	}
	changed := func(field, value string) bool {
		return value != "" && shownValueDigest(value) != shownDigests[field]
	}
	input := eventEditInput{fromForm: true}
	if value := submitted[editVoiceChannelField]; changed(editVoiceChannelField, value) {
		input.voiceChannel = &value
	}
	if date := strings.TrimSpace(submitted[editDateField]); changed(editDateField, date) {
		input.schedule.date = date
	}
	if start := strings.TrimSpace(submitted[editStartTimeField]); changed(editStartTimeField, normalizeClock(start)) {
		input.schedule.startTime = start
	}
	if end := strings.TrimSpace(submitted[editEndTimeField]); changed(editEndTimeField, normalizeClock(end)) {
		input.schedule.endTime = end
	}
	// A description of only spaces is reported as a problem only beside another change, since alone
	// it changes nothing, as a blank one does.
	description := submitted[editDescriptionField]
	switch trimmed := strings.TrimSpace(description); {
	case trimmed == "" && description != "" && !input.changesNothing():
		input.description = &description
	case changed(editDescriptionField, trimmed):
		input.description = &description
	}
	return input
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
func shownVoiceChannel(session pollSession, interaction *discordgo.Interaction, event *discordgo.GuildScheduledEvent, deadline time.Time) string {
	if event.EntityType != discordgo.GuildScheduledEventEntityTypeVoice || event.ChannelID == "" {
		return ""
	}
	return joinableVoiceChannel(session, interaction, event.ChannelID, deadline)
}

func joinableVoiceChannel(session pollSession, interaction *discordgo.Interaction, channelID string, deadline time.Time) string {
	ctx, cancel := context.WithDeadline(context.Background(), deadline)
	defer cancel()
	if ctx.Err() != nil {
		return ""
	}
	joinable := make(chan bool, 1)
	go func() {
		_, _, access := checkInvokerVoiceAccess(session, interaction.GuildID, channelID, interaction.Member, time.Now(), discordgo.WithContext(ctx))
		joinable <- access == voiceAccessGranted
	}()
	select {
	case ok := <-joinable:
		if ok {
			return channelID
		}
		return ""
	case <-ctx.Done():
		return ""
	}
}

// The form has no room for a text location, so the current one is shown only to point to /poll-edit.
// A voice channel is never named here, since the invoker may not be allowed to view it.
func voiceChannelDescription(i18n I18n, event *discordgo.GuildScheduledEvent) string {
	location := strings.TrimSpace(event.EntityMetadata.Location)
	if event.EntityType != discordgo.GuildScheduledEventEntityTypeExternal || location == "" {
		return i18n.PollEditVoiceChannelHint
	}
	return fitLabelDescription(i18n.PollEditVoiceChannelCurrentText, location)
}

// Discord does not document whether it counts code points or UTF-16 units, so the larger UTF-16
// count is kept within the limit.
func fitLabelDescription(format, value string) string {
	if text := fmt.Sprintf(format, value); utf16Length(text) <= labelDescriptionMaxLength {
		return text
	}
	room := labelDescriptionMaxLength - utf16Length(fmt.Sprintf(format, labelDescriptionEllipsis))
	var kept strings.Builder
	for _, r := range value {
		if room -= utf16.RuneLen(r); room < 0 {
			break
		}
		kept.WriteRune(r)
	}
	return fmt.Sprintf(format, kept.String()+labelDescriptionEllipsis)
}

func utf16Length(s string) int {
	length := 0
	for _, r := range s {
		length += utf16.RuneLen(r)
	}
	return length
}

func editPermissionRejection(interaction *discordgo.Interaction, message *discordgo.Message, botUserID string, i18n I18n) string {
	if !isPollCreator(interaction, message, botUserID) {
		return i18n.PollEditNoPermission
	}
	return ""
}

func editableEvent(session pollSession, interaction *discordgo.Interaction, message *discordgo.Message, botUserID string, i18n I18n) (*discordgo.GuildScheduledEvent, string) {
	// Checked before the event's own state so a member without rights learns nothing about it.
	if reason := editPermissionRejection(interaction, message, botUserID, i18n); reason != "" {
		return nil, reason
	}
	return findScheduledEvent(session, interaction.GuildID, message, botUserID, i18n)
}

func editEvent(session pollSession, interaction *discordgo.Interaction, message *discordgo.Message, botUserID string, input eventEditInput, i18n I18n, now time.Time) error {
	if err := deferEditResponse(session, interaction, deferredEphemeralMessage()); err != nil {
		return err
	}
	outcome := attemptEventEdit(session, interaction, message, botUserID, input, i18n, now)
	if outcome.succeeded() {
		return editSummaryResponse(session, interaction, outcome.summary)
	}
	return editResponse(session, interaction, outcome.reasons[0])
}

// Fetching and editing the event can outlast Discord's 3-second response window, so acknowledge
// first. Deferring before the creator check keeps every outcome on one reporting path.
func deferEditResponse(session pollSession, interaction *discordgo.Interaction, response *discordgo.InteractionResponse) error {
	return deferResponse(session, interaction, response, "Failed to defer poll-edit interaction:")
}

func editSummaryResponse(session pollSession, interaction *discordgo.Interaction, summary string) error {
	return editInteractionResponse(session, interaction, &discordgo.WebhookEdit{
		Content:         &summary,
		AllowedMentions: &discordgo.MessageAllowedMentions{},
	})
}

type eventEditOutcome struct {
	summary string
	reasons []string
	// Only a problem with the input or a failure worth retrying lets the form be reopened.
	retryable bool
}

func (o eventEditOutcome) succeeded() bool {
	return o.summary != ""
}

func rejectedEdit(reason string) eventEditOutcome {
	return eventEditOutcome{reasons: []string{reason}}
}

// A failure is worth retrying exactly when it asks to try again; any other reason stays as it is.
func failedEdit(reason string, i18n I18n) eventEditOutcome {
	return eventEditOutcome{reasons: []string{reason}, retryable: reason == i18n.PollEditFailed}
}

func attemptEventEdit(session pollSession, interaction *discordgo.Interaction, message *discordgo.Message, botUserID string, input eventEditInput, i18n I18n, now time.Time) (outcome eventEditOutcome) {
	// Checked before the input and the event so a member without rights learns nothing about either.
	if reason := editPermissionRejection(interaction, message, botUserID, i18n); reason != "" {
		return rejectedEdit(reason)
	}
	if reason := input.rejection(i18n); reason != "" {
		return rejectedEdit(reason)
	}
	found, reason := findScheduledEvent(session, interaction.GuildID, message, botUserID, i18n)
	if found == nil {
		return failedEdit(reason, i18n)
	}
	location, err := GetTimeZone(interaction.Locale)
	if err != nil {
		log.Println("Failed to load the time zone for poll-edit:", err)
		return failedEdit(i18n.PollEditFailed, i18n)
	}

	withLatestEvent(session, interaction.GuildID, found.ID, func(event *discordgo.GuildScheduledEvent, fetchErr error) {
		if reason := latestEventRejection(event, fetchErr, botUserID, i18n); reason != "" {
			outcome = failedEdit(reason, i18n)
			return
		}
		outcome = applyEventEdit(session, interaction, event, message, botUserID, input, i18n, now.In(location))
	})
	return outcome
}

func applyEventEdit(session pollSession, interaction *discordgo.Interaction, event *discordgo.GuildScheduledEvent, message *discordgo.Message, botUserID string, input eventEditInput, i18n I18n, now time.Time) eventEditOutcome {
	correction, err := awaitedEventCorrection(event, message, now)
	if err != nil {
		log.Println("Failed to resolve the event's awaited correction:", err)
		return failedEdit(i18n.PollEditFailed, i18n)
	}
	pollURL := buildMessageURL(interaction.GuildID, message.ChannelID, message.ID)
	plan, reasons := planEventEdit(event, correction, pollURL, input, i18n, now)
	if plan.voiceChannelID != "" && (input.fromForm || len(reasons) == 0) {
		access := checkVoiceAccess(session, interaction.GuildID, plan.voiceChannelID, interaction.Member, botUserID, now)
		if reason := voiceAccessRejection(access, plan.keepsVoiceChannel, input.fromForm, i18n); reason != "" {
			reasons = append(reasons, reason)
		}
	}
	if len(reasons) > 0 {
		return eventEditOutcome{reasons: reasons, retryable: true}
	}

	// One request carries every change, so a failure leaves the event exactly as it was.
	if _, err := session.GuildScheduledEventEdit(interaction.GuildID, event.ID, &plan.params); err != nil {
		log.Println("Failed to edit the poll's scheduled event:", err)
		return failedEdit(i18n.PollEditFailed, i18n)
	}
	return eventEditOutcome{summary: plan.summary(i18n)}
}

func latestEventRejection(event *discordgo.GuildScheduledEvent, fetchErr error, botUserID string, i18n I18n) string {
	if fetchErr != nil {
		if isDiscordNotFoundError(fetchErr, unknownScheduledEventErrorCode) {
			return i18n.PollEditEventNotFound
		}
		log.Println("Failed to fetch the poll's scheduled event:", fetchErr)
		return i18n.PollEditFailed
	}
	if event == nil || event.CreatorID != botUserID {
		return i18n.PollEditEventNotFound
	}
	if event.Status != discordgo.GuildScheduledEventStatusScheduled {
		return i18n.PollEditEventNotScheduled
	}
	return ""
}

type eventEditPlan struct {
	params             discordgo.GuildScheduledEventParams
	voiceChannelID     string
	keepsVoiceChannel  bool
	descriptionChanged bool
	newLocation        string
	newSchedule        string
}

// Every problem is listed in the order /poll-edit has always reported the first of them.
func planEventEdit(event *discordgo.GuildScheduledEvent, correction *eventCorrection, pollURL string, input eventEditInput, i18n I18n, now time.Time) (eventEditPlan, []string) {
	var plan eventEditPlan
	var reasons []string

	if input.schedule.specified() {
		check := checkSchedule(event, input.schedule, now)
		sent := check
		dateEntered := strings.TrimSpace(input.schedule.date) != ""
		if correction.movesEvent() && !dateEntered {
			check = check.onConfirmedDay(*correction.confirmedDay, strings.TrimSpace(input.schedule.startTime) != "", now)
			// Discord rejects a start in the past, even on a day the correction is about to replace.
			if sent.startsInPast {
				sent = check
			}
		}
		if input.fromForm {
			reasons = append(reasons, check.formReasons(i18n)...)
		} else if err := check.err(); err != nil {
			reasons = append(reasons, scheduleRejection(err, i18n.PollEditInvalidFormat, i18n))
		}
		if len(reasons) == 0 {
			plan.params.ScheduledStartTime = &sent.start
			plan.params.ScheduledEndTime = sent.end
			plan.newSchedule = formatSchedule(check.start, check.end)
			// Without the voting prefix the correction leaves the event, and so the entered date, alone.
			if correction != nil && dateEntered {
				plan.params.Name = correction.name
			}
		}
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
		if event.EntityType != discordgo.GuildScheduledEventEntityTypeExternal && plan.params.ScheduledEndTime == nil && len(reasons) == 0 {
			// Discord requires an end time for an event held at a text location.
			if event.ScheduledEndTime == nil {
				reasons = append(reasons, i18n.PollEditEndTimeRequired)
			} else {
				end := *event.ScheduledEndTime
				plan.params.ScheduledEndTime = &end
			}
		}
		plan.newLocation = location
	case event.EntityType == discordgo.GuildScheduledEventEntityTypeVoice:
		plan.voiceChannelID = event.ChannelID
		plan.keepsVoiceChannel = true
	}

	description, reason := planDescription(event.Description, pollURL, input.description, i18n)
	if reason != "" {
		return plan, append(reasons, reason)
	}
	if input.description != nil || description != event.Description {
		plan.params.Description = description
	}
	plan.descriptionChanged = input.description != nil
	return plan, reasons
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
		editDateField:         start.Format(shownDateLayout),
		editStartTimeField:    start.Format(clockLayout),
		editEndTimeField:      "",
		editVoiceChannelField: voiceChannelID,
		editDescriptionField:  description,
	}
	if end != nil {
		shown[editEndTimeField] = end.Format(clockLayout)
	}
	return shown
}

func shownValueDigest(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:shownValueDigestSize])
}

// The shown values are carried as digests because a description cannot fit in a custom ID.
func editModalCustomID(messageID string, shown map[string]string) string {
	digests := map[string]string{}
	for _, field := range editModalShownValues {
		digests[field] = shownValueDigest(shown[field])
	}
	return editCustomIDPrefix + editFormKey(messageID, digests)
}

// The key names the poll and the values first shown, which every form reopened from it keeps comparing
// the submitted values with.
func editFormKey(messageID string, shownDigests map[string]string) string {
	var digests strings.Builder
	for _, field := range editModalShownValues {
		digests.WriteString(shownDigests[field])
	}
	return editFormVersion + messageID + ":" + digests.String()
}

// Modals of an earlier layout come back as nil shown digests, so their fields are never read as
// fields of this one. Anything after the digests only tells reopened forms apart and is ignored.
func parseEditModalCustomID(customID string) (messageID string, shownDigests map[string]string, ok bool) {
	rest, found := strings.CutPrefix(customID, editCustomIDPrefix)
	if !found {
		return "", nil, false
	}
	rest, current := strings.CutPrefix(rest, editFormVersion)
	messageID, digests, _ := strings.Cut(rest, ":")
	if current {
		digests, _, _ = strings.Cut(digests, ":")
	}
	if !messageIDPattern.MatchString(messageID) {
		return "", nil, false
	}
	digestLength := hex.EncodedLen(shownValueDigestSize)
	if !current || len(digests) != digestLength*len(editModalShownValues) {
		return messageID, nil, true
	}
	shownDigests = map[string]string{}
	for i, field := range editModalShownValues {
		shownDigests[field] = digests[i*digestLength : (i+1)*digestLength]
	}
	return messageID, shownDigests, true
}

func isReopenedEditForm(customID string) bool {
	key, current := strings.CutPrefix(customID, editCustomIDPrefix+editFormVersion)
	return current && strings.Count(key, ":") > 1
}

func editModalInputs(i18n I18n, shown map[string]string, voiceChannelDescription string) []discordgo.MessageComponent {
	text := func(field, label, description string, style discordgo.TextInputStyle, maxLength int) discordgo.MessageComponent {
		return discordgo.Label{
			Label:       label,
			Description: description,
			Component: discordgo.TextInput{
				CustomID:  field,
				Style:     style,
				Value:     shown[field],
				Required:  new(bool),
				MaxLength: maxLength,
			},
		}
	}
	return []discordgo.MessageComponent{
		text(editDateField, i18n.PollEditDateLabel, i18n.PollEditDateDescription, discordgo.TextInputShort, scheduleInputMaxLength),
		text(editStartTimeField, i18n.PollEditStartTimeLabel, i18n.PollEditStartTimeDescription, discordgo.TextInputShort, scheduleInputMaxLength),
		text(editEndTimeField, i18n.PollEditEndTimeLabel, i18n.PollEditEndTimeDescription, discordgo.TextInputShort, scheduleInputMaxLength),
		discordgo.Label{
			Label:       i18n.PollEditVoiceChannelLabel,
			Description: voiceChannelDescription,
			Component:   voiceChannelSelect{customID: editVoiceChannelField, channelID: shown[editVoiceChannelField]},
		},
		text(editDescriptionField, i18n.PollEditDescriptionLabel, "", discordgo.TextInputParagraph, eventDescriptionMaxLength),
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
