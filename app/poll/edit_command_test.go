package poll

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"
)

var (
	editNow          = time.Date(2026, time.December, 1, 12, 0, 0, 0, time.Local)
	editCurrentStart = time.Date(2026, time.December, 10, 0, 0, 0, 0, time.Local)
	editCurrentEnd   = time.Date(2026, time.December, 10, 23, 59, 59, 0, time.Local)
)

func linkedEvent(id string, status discordgo.GuildScheduledEventStatus, start, end time.Time) *discordgo.GuildScheduledEvent {
	event := botEvent(id, pollMessageURL())
	event.Name = "(🗳️Voting)予定調整"
	event.Status = status
	event.ScheduledStartTime = start
	event.ScheduledEndTime = &end
	event.EntityType = discordgo.GuildScheduledEventEntityTypeExternal
	event.Description = pollMessageFooter(GetI18n(discordgo.EnglishUS), pollMessageURL())
	return event
}

func scheduledLinkedEvent() *discordgo.GuildScheduledEvent {
	return linkedEvent(testEventID, discordgo.GuildScheduledEventStatusScheduled, editCurrentStart, editCurrentEnd)
}

func newEditSession() *fakePollSession {
	return &fakePollSession{
		channelMessageResult:       newDeletablePollMessage(),
		guildScheduledEventsResult: []*discordgo.GuildScheduledEvent{scheduledLinkedEvent()},
	}
}

func withEditMessageCommandData(interaction *discordgo.Interaction, message *discordgo.Message) *discordgo.Interaction {
	interaction = withMessageCommandData(interaction, message)
	data := interaction.Data.(discordgo.ApplicationCommandInteractionData)
	data.Name = "Edit Event"
	interaction.Data = data
	return interaction
}

func withEditSlashCommandData(interaction *discordgo.Interaction, messageOption string, options ...*discordgo.ApplicationCommandInteractionDataOption) *discordgo.Interaction {
	interaction.Data = discordgo.ApplicationCommandInteractionData{
		Name:        "poll-edit",
		CommandType: discordgo.ChatApplicationCommand,
		Options:     append([]*discordgo.ApplicationCommandInteractionDataOption{stringOption("message", messageOption)}, options...),
	}
	return interaction
}

func withEditModalData(interaction *discordgo.Interaction, customID, date, startTime, endTime string) *discordgo.Interaction {
	return withEditModalValues(interaction, customID, map[string]string{
		"description": "", "date": date, "start-time": startTime, "end-time": endTime,
	})
}

func withEditModalValues(interaction *discordgo.Interaction, customID string, values map[string]string) *discordgo.Interaction {
	var rows []discordgo.MessageComponent
	for _, id := range []string{"description", "location", "date", "start-time", "end-time"} {
		rows = append(rows, &discordgo.ActionsRow{Components: []discordgo.MessageComponent{
			&discordgo.TextInput{CustomID: id, Value: values[id]},
		}})
	}
	interaction.Type = discordgo.InteractionModalSubmit
	interaction.Data = discordgo.ModalSubmitInteractionData{CustomID: customID, Components: rows}
	return interaction
}

func scheduleSuccess(i18n I18n, schedule string) string {
	return i18n.PollEditSuccess + "\n- " + fmt.Sprintf(i18n.PollEditChangedSchedule, schedule)
}

func editModalInteraction(date, startTime, endTime string) *discordgo.Interaction {
	return withEditModalData(inGuild(newCreatorInteraction()), "poll-edit:"+testPollMessageID, date, startTime, endTime)
}

func textInputsOf(t *testing.T, components []discordgo.MessageComponent) []discordgo.TextInput {
	t.Helper()
	var inputs []discordgo.TextInput
	for _, component := range components {
		row, ok := component.(discordgo.ActionsRow)
		if !ok {
			t.Fatalf("component %T is not an ActionsRow", component)
		}
		if len(row.Components) != 1 {
			t.Fatalf("ActionsRow has %d components, want 1", len(row.Components))
		}
		input, ok := row.Components[0].(discordgo.TextInput)
		if !ok {
			t.Fatalf("component %T is not a TextInput", row.Components[0])
		}
		inputs = append(inputs, input)
	}
	return inputs
}

func assertEventEdited(t *testing.T, fake *fakePollSession, wantStart, wantEnd time.Time) {
	t.Helper()
	if fake.guildScheduledEventEditGuildID != testGuildID || fake.guildScheduledEventEditEventID != testEventID {
		t.Errorf("GuildScheduledEventEdit(%q, %q), want (%q, %q)",
			fake.guildScheduledEventEditGuildID, fake.guildScheduledEventEditEventID, testGuildID, testEventID)
	}
	params := fake.guildScheduledEventEditParams
	if params == nil {
		t.Fatal("GuildScheduledEventEdit was not called with params")
	}
	if params.ScheduledStartTime == nil || !params.ScheduledStartTime.Equal(wantStart) {
		t.Errorf("ScheduledStartTime = %v, want %v", params.ScheduledStartTime, wantStart)
	}
	if params.ScheduledEndTime == nil || !params.ScheduledEndTime.Equal(wantEnd) {
		t.Errorf("ScheduledEndTime = %v, want %v", params.ScheduledEndTime, wantEnd)
	}
	rest := *params
	rest.ScheduledStartTime = nil
	rest.ScheduledEndTime = nil
	if !reflect.DeepEqual(rest, discordgo.GuildScheduledEventParams{}) {
		t.Errorf("params set fields other than the schedule: %+v", rest)
	}
}

func assertDeferredEphemeral(t *testing.T, fake *fakePollSession) {
	t.Helper()
	response := fake.interactionRespondArg
	if response == nil {
		t.Fatal("no interaction response was sent")
	}
	if response.Type != discordgo.InteractionResponseDeferredChannelMessageWithSource {
		t.Errorf("response type = %v, want %v", response.Type, discordgo.InteractionResponseDeferredChannelMessageWithSource)
	}
	if response.Data == nil || response.Data.Flags&discordgo.MessageFlagsEphemeral == 0 {
		t.Error("deferred response is not ephemeral")
	}
}

func assertDeferredRejection(t *testing.T, fake *fakePollSession, want string) {
	t.Helper()
	assertDeferredEphemeral(t, fake)
	if got := editedContent(t, fake); got != want {
		t.Errorf("content = %q, want %q", got, want)
	}
}

func assertRejection(t *testing.T, fake *fakePollSession, deferred bool, want string) {
	t.Helper()
	if deferred {
		assertDeferredRejection(t, fake, want)
		return
	}
	assertEphemeralRejection(t, fake, want)
}

var editSucceededCalls = []string{
	"ChannelMessage", "InteractionRespond", "GuildScheduledEvents", "GuildScheduledEvent", "GuildScheduledEventEdit", "InteractionResponseEdit",
}

var editEventRejectedCalls = []string{"ChannelMessage", "InteractionRespond", "GuildScheduledEvents", "InteractionResponseEdit"}

var editPlanRejectedCalls = []string{"ChannelMessage", "InteractionRespond", "GuildScheduledEvents", "GuildScheduledEvent", "InteractionResponseEdit"}

var editPermissionRejectedCalls = []string{"ChannelMessage", "InteractionRespond", "InteractionResponseEdit"}

func TestEditMessageCommand(t *testing.T) {
	command := EditMessageCommand()

	if command.Type != discordgo.MessageApplicationCommand {
		t.Errorf("Type = %v, want %v", command.Type, discordgo.MessageApplicationCommand)
	}
	if command.Name != "Edit Event" {
		t.Errorf("Name = %q, want %q", command.Name, "Edit Event")
	}
	if command.NameLocalizations == nil {
		t.Fatalf("NameLocalizations is nil, want a Japanese name")
	}
	if got := (*command.NameLocalizations)[discordgo.Japanese]; got != "イベントを編集" {
		t.Errorf("Japanese name = %q, want %q", got, "イベントを編集")
	}
}

func TestEditSlashCommand(t *testing.T) {
	command := EditSlashCommand()

	if command.Type != discordgo.ChatApplicationCommand {
		t.Errorf("Type = %v, want %v", command.Type, discordgo.ChatApplicationCommand)
	}
	if command.Name != "poll-edit" {
		t.Errorf("Name = %q, want %q", command.Name, "poll-edit")
	}
	wantOptions := []struct {
		name         string
		optionType   discordgo.ApplicationCommandOptionType
		required     bool
		autocomplete bool
		maxLength    int
	}{
		{"message", discordgo.ApplicationCommandOptionString, true, true, 0},
		{"description", discordgo.ApplicationCommandOptionString, false, false, 1000},
		{"location", discordgo.ApplicationCommandOptionString, false, false, 100},
		{"voice-channel", discordgo.ApplicationCommandOptionChannel, false, false, 0},
		{"date", discordgo.ApplicationCommandOptionString, false, false, dateFieldMaxLength},
		{"start-time", discordgo.ApplicationCommandOptionString, false, false, timeFieldMaxLength},
		{"end-time", discordgo.ApplicationCommandOptionString, false, false, timeFieldMaxLength},
	}
	if len(command.Options) != len(wantOptions) {
		t.Fatalf("len(Options) = %d, want %d", len(command.Options), len(wantOptions))
	}
	for i, want := range wantOptions {
		option := command.Options[i]
		if option.Name != want.name {
			t.Errorf("option[%d] name = %q, want %q", i, option.Name, want.name)
		}
		if option.Type != want.optionType {
			t.Errorf("option %q type = %v, want %v", option.Name, option.Type, want.optionType)
		}
		if want.optionType == discordgo.ApplicationCommandOptionChannel &&
			!reflect.DeepEqual(option.ChannelTypes, []discordgo.ChannelType{discordgo.ChannelTypeGuildVoice}) {
			t.Errorf("option %q ChannelTypes = %v, want only voice channels", option.Name, option.ChannelTypes)
		}
		if option.Required != want.required {
			t.Errorf("option %q Required = %v, want %v", option.Name, option.Required, want.required)
		}
		if option.Autocomplete != want.autocomplete {
			t.Errorf("option %q Autocomplete = %v, want %v", option.Name, option.Autocomplete, want.autocomplete)
		}
		if option.MaxLength != want.maxLength {
			t.Errorf("option %q MaxLength = %d, want %d", option.Name, option.MaxLength, want.maxLength)
		}
		if option.MinLength != nil {
			t.Errorf("option %q MinLength = %d, want unset so that 9:30 is accepted", option.Name, *option.MinLength)
		}
	}
}

func TestScheduleFieldMaxLengths(t *testing.T) {
	if dateFieldMaxLength != 5 {
		t.Errorf("dateFieldMaxLength = %d, want 5", dateFieldMaxLength)
	}
	if timeFieldMaxLength != 5 {
		t.Errorf("timeFieldMaxLength = %d, want 5", timeFieldMaxLength)
	}
}

func TestEditSuccessItemsTakeTheirValue(t *testing.T) {
	for _, locale := range []discordgo.Locale{discordgo.EnglishUS, discordgo.Japanese} {
		i18n := GetI18n(locale)
		for name, format := range map[string]string{
			"PollEditChangedSchedule": i18n.PollEditChangedSchedule,
			"PollEditChangedLocation": i18n.PollEditChangedLocation,
		} {
			if got := fmt.Sprintf(format, "12/20 19:00–21:00"); !strings.Contains(got, "12/20 19:00–21:00") || strings.Contains(got, "%!") {
				t.Errorf("%s %s %q does not take the new value as its only argument", locale, name, format)
			}
		}
		for name, format := range map[string]string{
			"PollEditLocationTooLong":    i18n.PollEditLocationTooLong,
			"PollEditDescriptionTooLong": i18n.PollEditDescriptionTooLong,
		} {
			if got := fmt.Sprintf(format, 900); !strings.Contains(got, "900") || strings.Contains(got, "%!") {
				t.Errorf("%s %s %q does not take the limit as its only argument", locale, name, format)
			}
		}
	}
}

func TestEditFromMessage_ShowsModalWithCurrentSchedule(t *testing.T) {
	fake := newEditSession()
	interaction := withEditMessageCommandData(inGuild(newCreatorInteraction()), newDeletablePollMessage())

	if err := EditFromMessage(fake, interaction, testBotUserID); err != nil {
		t.Fatalf("EditFromMessage returned unexpected error: %v", err)
	}

	wantCalls := []string{"GuildScheduledEvents", "InteractionRespond"}
	if !reflect.DeepEqual(fake.calls, wantCalls) {
		t.Fatalf("calls = %v, want %v", fake.calls, wantCalls)
	}
	if fake.guildScheduledEventsGuildID != testGuildID {
		t.Errorf("GuildScheduledEvents guildID = %q, want %q", fake.guildScheduledEventsGuildID, testGuildID)
	}
	response := fake.interactionRespondArg
	if response.Type != discordgo.InteractionResponseModal {
		t.Fatalf("response type = %v, want %v", response.Type, discordgo.InteractionResponseModal)
	}
	if response.Data == nil {
		t.Fatal("modal has no data")
	}
	if want := "poll-edit:" + testPollMessageID + ":"; !strings.HasPrefix(response.Data.CustomID, want) || len(response.Data.CustomID) > 100 {
		t.Errorf("modal CustomID = %q, want prefix %q within 100 characters", response.Data.CustomID, want)
	}
	if response.Data.Title == "" {
		t.Error("modal has no title")
	}
	inputs := textInputsOf(t, response.Data.Components)
	want := []struct {
		id, value string
		maxLength int
	}{
		{"description", "", 1000},
		{"location", pollMessageURL(), 100},
		{"date", "12/10", dateFieldMaxLength},
		{"start-time", "00:00", timeFieldMaxLength},
		{"end-time", "23:59", timeFieldMaxLength},
	}
	if len(inputs) != len(want) {
		t.Fatalf("got %d text inputs, want %d", len(inputs), len(want))
	}
	for i, input := range inputs {
		if input.CustomID != want[i].id {
			t.Errorf("input[%d].CustomID = %q, want %q", i, input.CustomID, want[i].id)
		}
		if input.Value != want[i].value {
			t.Errorf("input %q Value = %q, want %q", input.CustomID, input.Value, want[i].value)
		}
		if input.Required {
			t.Errorf("input %q is required, want optional", input.CustomID)
		}
		if input.Label == "" {
			t.Errorf("input %q has no label", input.CustomID)
		}
		wantStyle := discordgo.TextInputShort
		if input.CustomID == "description" {
			wantStyle = discordgo.TextInputParagraph
		}
		if input.Style != wantStyle {
			t.Errorf("input %q style = %v, want %v", input.CustomID, input.Style, wantStyle)
		}
		if input.MaxLength != want[i].maxLength {
			t.Errorf("input %q MaxLength = %d, want %d", input.CustomID, input.MaxLength, want[i].maxLength)
		}
		if input.MinLength != 0 {
			t.Errorf("input %q MinLength = %d, want unset so that 9:30 is accepted", input.CustomID, input.MinLength)
		}
	}
}

func TestEditFromMessage_PrefersTheScheduledEvent(t *testing.T) {
	fake := newEditSession()
	finished := linkedEvent("999999999999999998", discordgo.GuildScheduledEventStatusCompleted,
		time.Date(2026, time.November, 1, 9, 0, 0, 0, time.Local), time.Date(2026, time.November, 1, 10, 0, 0, 0, time.Local))
	fake.guildScheduledEventsResult = []*discordgo.GuildScheduledEvent{finished, scheduledLinkedEvent()}
	interaction := withEditMessageCommandData(inGuild(newCreatorInteraction()), newDeletablePollMessage())

	if err := EditFromMessage(fake, interaction, testBotUserID); err != nil {
		t.Fatalf("EditFromMessage returned unexpected error: %v", err)
	}

	if fake.interactionRespondArg == nil || fake.interactionRespondArg.Type != discordgo.InteractionResponseModal {
		t.Fatalf("response = %+v, want a modal", fake.interactionRespondArg)
	}
	inputs := textInputsOf(t, fake.interactionRespondArg.Data.Components)
	if len(inputs) != 5 || inputs[2].Value != "12/10" {
		t.Errorf("inputs = %+v, want the scheduled event's date 12/10", inputs)
	}
}

func TestEditFromMessage_Rejections(t *testing.T) {
	i18n := GetI18n(discordgo.EnglishUS)

	byAnotherApp := newDeletablePollMessage()
	byAnotherApp.Author = &discordgo.User{ID: "another-app"}
	humanEvent := scheduledLinkedEvent()
	humanEvent.CreatorID = "human-1"
	otherPollEvent := scheduledLinkedEvent()
	otherPollEvent.EntityMetadata.Location = buildMessageURL(testGuildID, testPollChannelID, "777777777777777777")
	otherPollEvent.Description = pollMessageFooter(i18n, otherPollEvent.EntityMetadata.Location)
	active := linkedEvent(testEventID, discordgo.GuildScheduledEventStatusActive, editCurrentStart, editCurrentEnd)
	completed := linkedEvent(testEventID, discordgo.GuildScheduledEventStatusCompleted, editCurrentStart, editCurrentEnd)
	canceled := linkedEvent(testEventID, discordgo.GuildScheduledEventStatusCanceled, editCurrentStart, editCurrentEnd)

	tests := []struct {
		name        string
		interaction *discordgo.Interaction
		message     *discordgo.Message
		events      []*discordgo.GuildScheduledEvent
		eventsErr   error
		wantCalls   []string
		want        string
	}{
		{"unresolved target", inGuild(newCreatorInteraction()), nil, nil, nil, []string{"InteractionRespond"}, i18n.PollTargetNotFound},
		{"a bystander", inGuild(newBystanderInteraction()), newDeletablePollMessage(), nil, nil, []string{"InteractionRespond"}, i18n.PollEditNoPermission},
		{"Manage Messages does not stand in for the creator", inGuild(newModeratorInteraction()), newDeletablePollMessage(), nil, nil, []string{"InteractionRespond"}, i18n.PollEditNoPermission},
		{"another application's message", inGuild(newCreatorInteraction()), byAnotherApp, nil, nil, []string{"InteractionRespond"}, i18n.PollEditNoPermission},
		{"an invoker identified only by User", userOnlyInteraction(testCreatorID), newDeletablePollMessage(), nil, nil, []string{"InteractionRespond"}, i18n.PollEditNoPermission},
		{"no events", inGuild(newCreatorInteraction()), newDeletablePollMessage(), nil, nil, []string{"GuildScheduledEvents", "InteractionRespond"}, i18n.PollEditEventNotFound},
		{"only unrelated events", inGuild(newCreatorInteraction()), newDeletablePollMessage(), []*discordgo.GuildScheduledEvent{humanEvent, otherPollEvent}, nil, []string{"GuildScheduledEvents", "InteractionRespond"}, i18n.PollEditEventNotFound},
		{"an active event", inGuild(newCreatorInteraction()), newDeletablePollMessage(), []*discordgo.GuildScheduledEvent{active}, nil, []string{"GuildScheduledEvents", "InteractionRespond"}, i18n.PollEditEventNotScheduled},
		{"completed and canceled events", inGuild(newCreatorInteraction()), newDeletablePollMessage(), []*discordgo.GuildScheduledEvent{completed, canceled}, nil, []string{"GuildScheduledEvents", "InteractionRespond"}, i18n.PollEditEventNotScheduled},
		{"events cannot be fetched", inGuild(newCreatorInteraction()), newDeletablePollMessage(), nil, errors.New("boom"), []string{"GuildScheduledEvents", "InteractionRespond"}, i18n.PollEditFailed},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := &fakePollSession{guildScheduledEventsResult: tt.events, guildScheduledEventsErr: tt.eventsErr}
			interaction := withEditMessageCommandData(tt.interaction, tt.message)

			if err := EditFromMessage(fake, interaction, testBotUserID); err != nil {
				t.Fatalf("EditFromMessage returned unexpected error: %v", err)
			}

			if !reflect.DeepEqual(fake.calls, tt.wantCalls) {
				t.Fatalf("calls = %v, want %v", fake.calls, tt.wantCalls)
			}
			assertEphemeralRejection(t, fake, tt.want)
		})
	}
}

func TestIsEditModal(t *testing.T) {
	tests := []struct {
		customID string
		want     bool
	}{
		{"poll-edit:" + testPollMessageID, true},
		{"poll-delete:confirm:" + testPollMessageID, false},
		{"", false},
	}
	for _, tt := range tests {
		if got := IsEditModal(tt.customID); got != tt.want {
			t.Errorf("IsEditModal(%q) = %v, want %v", tt.customID, got, tt.want)
		}
	}
}

func TestHandleEditModal_UpdatesEvent(t *testing.T) {
	fake := newEditSession()
	i18n := GetI18n(discordgo.EnglishUS)

	if err := handleEditModal(fake, editModalInteraction("12/20", "19:00", "21:00"), testBotUserID, editNow); err != nil {
		t.Fatalf("handleEditModal returned unexpected error: %v", err)
	}

	if !reflect.DeepEqual(fake.calls, editSucceededCalls) {
		t.Fatalf("calls = %v, want %v", fake.calls, editSucceededCalls)
	}
	if fake.channelMessageChannelID != testPollChannelID || fake.channelMessageMessageID != testPollMessageID {
		t.Errorf("ChannelMessage(%q, %q), want (%q, %q)", fake.channelMessageChannelID, fake.channelMessageMessageID, testPollChannelID, testPollMessageID)
	}
	assertDeferredEphemeral(t, fake)
	assertEventEdited(t, fake,
		time.Date(2026, time.December, 20, 19, 0, 0, 0, time.Local),
		time.Date(2026, time.December, 20, 21, 0, 0, 0, time.Local))
	if got, want := editedContent(t, fake), scheduleSuccess(i18n, "12/20 19:00–21:00"); got != want {
		t.Errorf("content = %q, want %q", got, want)
	}
}

func TestHandleEditModal_BlankFieldsKeepCurrentValues(t *testing.T) {
	tests := []struct {
		name                     string
		date, startTime, endTime string
		wantStart, wantEnd       time.Time
		wantSchedule             string
	}{
		{
			name:         "only the date moves both times to the new day",
			date:         "12/20",
			wantStart:    time.Date(2026, time.December, 20, 0, 0, 0, 0, time.Local),
			wantEnd:      time.Date(2026, time.December, 20, 23, 59, 59, 0, time.Local),
			wantSchedule: "12/20 00:00–23:59",
		},
		{
			name:         "only the start time keeps the current day",
			startTime:    "09:00",
			wantStart:    time.Date(2026, time.December, 10, 9, 0, 0, 0, time.Local),
			wantEnd:      editCurrentEnd,
			wantSchedule: "12/10 09:00–23:59",
		},
		{
			name:         "a single-digit hour",
			startTime:    "9:30",
			wantStart:    time.Date(2026, time.December, 10, 9, 30, 0, 0, time.Local),
			wantEnd:      editCurrentEnd,
			wantSchedule: "12/10 09:30–23:59",
		},
		{
			name:         "only the end time keeps the current day",
			endTime:      "12:00",
			wantStart:    editCurrentStart,
			wantEnd:      time.Date(2026, time.December, 10, 12, 0, 0, 0, time.Local),
			wantSchedule: "12/10 00:00–12:00",
		},
		{
			name: "surrounding spaces are ignored",
			date: " 12/20 ", startTime: " 19:00", endTime: "21:00 ",
			wantStart:    time.Date(2026, time.December, 20, 19, 0, 0, 0, time.Local),
			wantEnd:      time.Date(2026, time.December, 20, 21, 0, 0, 0, time.Local),
			wantSchedule: "12/20 19:00–21:00",
		},
		{
			name: "a date before today falls in the next year",
			date: "11/30", startTime: "19:00", endTime: "21:00",
			wantStart:    time.Date(2027, time.November, 30, 19, 0, 0, 0, time.Local),
			wantEnd:      time.Date(2027, time.November, 30, 21, 0, 0, 0, time.Local),
			wantSchedule: "11/30 19:00–21:00",
		},
		{
			name: "today stays in this year",
			date: "12/01", startTime: "19:00", endTime: "21:00",
			wantStart:    time.Date(2026, time.December, 1, 19, 0, 0, 0, time.Local),
			wantEnd:      time.Date(2026, time.December, 1, 21, 0, 0, 0, time.Local),
			wantSchedule: "12/01 19:00–21:00",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := newEditSession()
			i18n := GetI18n(discordgo.EnglishUS)

			if err := handleEditModal(fake, editModalInteraction(tt.date, tt.startTime, tt.endTime), testBotUserID, editNow); err != nil {
				t.Fatalf("handleEditModal returned unexpected error: %v", err)
			}

			if !reflect.DeepEqual(fake.calls, editSucceededCalls) {
				t.Fatalf("calls = %v, want %v", fake.calls, editSucceededCalls)
			}
			assertEventEdited(t, fake, tt.wantStart, tt.wantEnd)
			if got, want := editedContent(t, fake), scheduleSuccess(i18n, tt.wantSchedule); got != want {
				t.Errorf("content = %q, want %q", got, want)
			}
		})
	}
}

func TestHandleEditModal_InputRejections(t *testing.T) {
	i18n := GetI18n(discordgo.EnglishUS)

	tests := []struct {
		name                     string
		date, startTime, endTime string
		want                     string
	}{
		{"a date with dashes", "12-20", "", "", i18n.PollEditInvalidFormat},
		{"a month out of range", "13/01", "", "", i18n.PollEditInvalidFormat},
		{"a day out of range", "12/32", "", "", i18n.PollEditInvalidFormat},
		{"a date with a year", "2026/12/20", "", "", i18n.PollEditInvalidFormat},
		{"an hour out of range", "", "24:00", "", i18n.PollEditInvalidFormat},
		{"a 12-hour time", "", "7pm", "", i18n.PollEditInvalidFormat},
		{"a minute out of range", "", "", "21:60", i18n.PollEditInvalidFormat},
		{"a start after the end", "12/20", "21:00", "19:00", i18n.PollEditInvalidRange},
		{"a start equal to the end", "12/20", "19:00", "19:00", i18n.PollEditInvalidRange},
		{"a start after the kept end", "", "", "00:00", i18n.PollEditInvalidRange},
		{"a start earlier today", "12/01", "11:00", "13:00", i18n.PollEditStartInPast},
		{"a start right now", "12/01", "12:00", "13:00", i18n.PollEditStartInPast},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := newEditSession()

			if err := handleEditModal(fake, editModalInteraction(tt.date, tt.startTime, tt.endTime), testBotUserID, editNow); err != nil {
				t.Fatalf("handleEditModal returned unexpected error: %v", err)
			}

			if !reflect.DeepEqual(fake.calls, editPlanRejectedCalls) {
				t.Fatalf("calls = %v, want %v", fake.calls, editPlanRejectedCalls)
			}
			assertDeferredRejection(t, fake, tt.want)
		})
	}
}

func TestHandleEditModal_RevalidatesOnSubmit(t *testing.T) {
	i18n := GetI18n(discordgo.EnglishUS)
	started := linkedEvent(testEventID, discordgo.GuildScheduledEventStatusActive, editCurrentStart, editCurrentEnd)

	tests := []struct {
		name        string
		fake        *fakePollSession
		interaction *discordgo.Interaction
		wantCalls   []string
		deferred    bool
		want        string
	}{
		{
			name:        "a malformed custom ID",
			fake:        newEditSession(),
			interaction: withEditModalData(inGuild(newCreatorInteraction()), "poll-edit:not-a-message", "12/20", "", ""),
			wantCalls:   []string{"InteractionRespond"},
			want:        i18n.PollTargetNotFound,
		},
		{
			name:        "the poll was deleted",
			fake:        &fakePollSession{channelMessageErr: errors.New("unknown message")},
			interaction: editModalInteraction("12/20", "", ""),
			wantCalls:   []string{"ChannelMessage", "InteractionRespond"},
			want:        i18n.PollTargetNotFound,
		},
		{
			name:        "a nil message without error",
			fake:        &fakePollSession{},
			interaction: editModalInteraction("12/20", "", ""),
			wantCalls:   []string{"ChannelMessage", "InteractionRespond"},
			want:        i18n.PollTargetNotFound,
		},
		{
			name:        "a bystander submitting a crafted modal",
			fake:        newEditSession(),
			interaction: withEditModalData(inGuild(newBystanderInteraction()), "poll-edit:"+testPollMessageID, "12/20", "", ""),
			wantCalls:   editPermissionRejectedCalls,
			deferred:    true,
			want:        i18n.PollEditNoPermission,
		},
		{
			name:        "the event started after the modal was shown",
			fake:        &fakePollSession{channelMessageResult: newDeletablePollMessage(), guildScheduledEventsResult: []*discordgo.GuildScheduledEvent{started}},
			interaction: editModalInteraction("12/20", "", ""),
			wantCalls:   editEventRejectedCalls,
			deferred:    true,
			want:        i18n.PollEditEventNotScheduled,
		},
		{
			name:        "the event was deleted after the modal was shown",
			fake:        &fakePollSession{channelMessageResult: newDeletablePollMessage()},
			interaction: editModalInteraction("12/20", "", ""),
			wantCalls:   editEventRejectedCalls,
			deferred:    true,
			want:        i18n.PollEditEventNotFound,
		},
		{
			name:        "the events cannot be fetched",
			fake:        &fakePollSession{channelMessageResult: newDeletablePollMessage(), guildScheduledEventsErr: errors.New("boom")},
			interaction: editModalInteraction("12/20", "", ""),
			wantCalls:   editEventRejectedCalls,
			deferred:    true,
			want:        i18n.PollEditFailed,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := handleEditModal(tt.fake, tt.interaction, testBotUserID, editNow); err != nil {
				t.Fatalf("handleEditModal returned unexpected error: %v", err)
			}
			if !reflect.DeepEqual(tt.fake.calls, tt.wantCalls) {
				t.Fatalf("calls = %v, want %v", tt.fake.calls, tt.wantCalls)
			}
			assertRejection(t, tt.fake, tt.deferred, tt.want)
		})
	}
}

func TestHandleEditModal_EditFailure(t *testing.T) {
	fake := newEditSession()
	fake.guildScheduledEventEditErr = errors.New("discord unavailable")
	i18n := GetI18n(discordgo.EnglishUS)

	if err := handleEditModal(fake, editModalInteraction("12/20", "19:00", "21:00"), testBotUserID, editNow); err != nil {
		t.Fatalf("handleEditModal returned unexpected error: %v", err)
	}

	if !reflect.DeepEqual(fake.calls, editSucceededCalls) {
		t.Fatalf("calls = %v, want %v", fake.calls, editSucceededCalls)
	}
	if got := editedContent(t, fake); got != i18n.PollEditFailed {
		t.Errorf("content = %q, want %q", got, i18n.PollEditFailed)
	}
}

func TestHandleEditModal_DeferFailureStops(t *testing.T) {
	wantErr := errors.New("defer failed")
	fake := newEditSession()
	fake.interactionRespondErr = wantErr

	err := handleEditModal(fake, editModalInteraction("12/20", "19:00", "21:00"), testBotUserID, editNow)

	if !errors.Is(err, wantErr) {
		t.Fatalf("err = %v, want %v", err, wantErr)
	}
	if want := []string{"ChannelMessage", "InteractionRespond"}; !reflect.DeepEqual(fake.calls, want) {
		t.Fatalf("calls = %v, want %v", fake.calls, want)
	}
}

func TestHandleEditModal_UsesTheLocaleTimeZone(t *testing.T) {
	tokyo, err := time.LoadLocation("Asia/Tokyo")
	if err != nil {
		t.Skipf("tzdata unavailable: %v", err)
	}
	fake := newEditSession()
	fake.guildScheduledEventsResult = []*discordgo.GuildScheduledEvent{
		linkedEvent(testEventID, discordgo.GuildScheduledEventStatusScheduled,
			time.Date(2026, time.December, 10, 0, 0, 0, 0, tokyo), time.Date(2026, time.December, 10, 23, 59, 59, 0, tokyo)),
	}
	interaction := editModalInteraction("12/20", "19:00", "")
	interaction.Locale = discordgo.Japanese
	i18n := GetI18n(discordgo.Japanese)

	if err := handleEditModal(fake, interaction, testBotUserID, time.Date(2026, time.December, 1, 12, 0, 0, 0, tokyo)); err != nil {
		t.Fatalf("handleEditModal returned unexpected error: %v", err)
	}

	assertEventEdited(t, fake,
		time.Date(2026, time.December, 20, 19, 0, 0, 0, tokyo),
		time.Date(2026, time.December, 20, 23, 59, 59, 0, tokyo))
	if got, want := editedContent(t, fake), scheduleSuccess(i18n, "12/20 19:00–23:59"); got != want {
		t.Errorf("content = %q, want %q", got, want)
	}
}

func TestEditFromSlash_UpdatesEvent(t *testing.T) {
	fake := newEditSession()
	i18n := GetI18n(discordgo.EnglishUS)
	interaction := withEditSlashCommandData(inGuild(newCreatorInteraction()), testPollMessageID,
		stringOption("date", "12/20"), stringOption("start-time", "19:00"), stringOption("end-time", "21:00"))

	if err := editFromSlash(fake, interaction, testBotUserID, editNow); err != nil {
		t.Fatalf("editFromSlash returned unexpected error: %v", err)
	}

	if !reflect.DeepEqual(fake.calls, editSucceededCalls) {
		t.Fatalf("calls = %v, want %v", fake.calls, editSucceededCalls)
	}
	if fake.channelMessageChannelID != testPollChannelID || fake.channelMessageMessageID != testPollMessageID {
		t.Errorf("ChannelMessage(%q, %q), want (%q, %q)", fake.channelMessageChannelID, fake.channelMessageMessageID, testPollChannelID, testPollMessageID)
	}
	assertDeferredEphemeral(t, fake)
	assertEventEdited(t, fake,
		time.Date(2026, time.December, 20, 19, 0, 0, 0, time.Local),
		time.Date(2026, time.December, 20, 21, 0, 0, 0, time.Local))
	if got, want := editedContent(t, fake), scheduleSuccess(i18n, "12/20 19:00–21:00"); got != want {
		t.Errorf("content = %q, want %q", got, want)
	}
}

func TestEditFromSlash_OmittedOptionsKeepCurrentValues(t *testing.T) {
	fake := newEditSession()
	link := "https://discord.com/channels/" + testGuildID + "/" + testPollChannelID + "/" + testPollMessageID
	interaction := withEditSlashCommandData(inGuild(newCreatorInteraction()), link, stringOption("start-time", "20:00"))

	if err := editFromSlash(fake, interaction, testBotUserID, editNow); err != nil {
		t.Fatalf("editFromSlash returned unexpected error: %v", err)
	}

	if fake.channelMessageMessageID != testPollMessageID {
		t.Errorf("ChannelMessage messageID = %q, want %q", fake.channelMessageMessageID, testPollMessageID)
	}
	assertEventEdited(t, fake, time.Date(2026, time.December, 10, 20, 0, 0, 0, time.Local), editCurrentEnd)
}

func TestEditFromSlash_MessageOptionInAnyPosition(t *testing.T) {
	fake := newEditSession()
	interaction := withSlashOptions(inGuild(newCreatorInteraction()),
		stringOption("date", "12/20"), stringOption("start-time", "19:00"),
		stringOption("message", testPollMessageID), stringOption("end-time", "21:00"))

	if err := editFromSlash(fake, interaction, testBotUserID, editNow); err != nil {
		t.Fatalf("editFromSlash returned unexpected error: %v", err)
	}

	if fake.channelMessageMessageID != testPollMessageID {
		t.Errorf("ChannelMessage messageID = %q, want %q", fake.channelMessageMessageID, testPollMessageID)
	}
	assertEventEdited(t, fake,
		time.Date(2026, time.December, 20, 19, 0, 0, 0, time.Local),
		time.Date(2026, time.December, 20, 21, 0, 0, 0, time.Local))
}

func TestEditFromSlash_Rejections(t *testing.T) {
	i18n := GetI18n(discordgo.EnglishUS)

	tests := []struct {
		name        string
		fake        *fakePollSession
		interaction *discordgo.Interaction
		wantCalls   []string
		deferred    bool
		want        string
	}{
		{
			name:        "an invalid message reference",
			fake:        newEditSession(),
			interaction: withEditSlashCommandData(inGuild(newCreatorInteraction()), "yesterday's poll"),
			wantCalls:   []string{"InteractionRespond"},
			want:        i18n.PollInvalidMessage,
		},
		{
			name:        "a missing message",
			fake:        &fakePollSession{channelMessageErr: errors.New("unknown message")},
			interaction: withEditSlashCommandData(inGuild(newCreatorInteraction()), testPollMessageID),
			wantCalls:   []string{"ChannelMessage", "InteractionRespond"},
			want:        i18n.PollTargetNotFound,
		},
		{
			name:        "a bystander",
			fake:        newEditSession(),
			interaction: withEditSlashCommandData(inGuild(newBystanderInteraction()), testPollMessageID, stringOption("date", "bad")),
			wantCalls:   editPermissionRejectedCalls,
			deferred:    true,
			want:        i18n.PollEditNoPermission,
		},
		{
			name:        "no linked event",
			fake:        &fakePollSession{channelMessageResult: newDeletablePollMessage()},
			interaction: withEditSlashCommandData(inGuild(newCreatorInteraction()), testPollMessageID, stringOption("date", "12/20")),
			wantCalls:   editEventRejectedCalls,
			deferred:    true,
			want:        i18n.PollEditEventNotFound,
		},
		{
			name:        "an invalid time",
			fake:        newEditSession(),
			interaction: withEditSlashCommandData(inGuild(newCreatorInteraction()), testPollMessageID, stringOption("end-time", "9pm")),
			wantCalls:   editPlanRejectedCalls,
			deferred:    true,
			want:        i18n.PollEditInvalidFormat,
		},
		{
			name:        "a start in the past",
			fake:        newEditSession(),
			interaction: withEditSlashCommandData(inGuild(newCreatorInteraction()), testPollMessageID, stringOption("date", "12/01"), stringOption("start-time", "08:00")),
			wantCalls:   editPlanRejectedCalls,
			deferred:    true,
			want:        i18n.PollEditStartInPast,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := editFromSlash(tt.fake, tt.interaction, testBotUserID, editNow); err != nil {
				t.Fatalf("editFromSlash returned unexpected error: %v", err)
			}
			if !reflect.DeepEqual(tt.fake.calls, tt.wantCalls) {
				t.Fatalf("calls = %v, want %v", tt.fake.calls, tt.wantCalls)
			}
			assertRejection(t, tt.fake, tt.deferred, tt.want)
		})
	}
}

func relocatedEditableEvents() map[string]*discordgo.GuildScheduledEvent {
	textLocation := scheduledLinkedEvent()
	textLocation.EntityMetadata.Location = "渋谷駅ハチ公前"

	voiceLocation := voiceBotEvent(testEventID, testVoiceChannelID)
	voiceLocation.Name = "(🗳️Voting)予定調整"
	voiceLocation.Status = discordgo.GuildScheduledEventStatusScheduled
	voiceLocation.ScheduledStartTime = editCurrentStart
	end := editCurrentEnd
	voiceLocation.ScheduledEndTime = &end
	voiceLocation.Description = pollMessageFooter(GetI18n(discordgo.EnglishUS), pollMessageURL())

	return map[string]*discordgo.GuildScheduledEvent{
		"text location":  textLocation,
		"voice location": voiceLocation,
	}
}

func TestEditEvent_AfterLocationChangedToTextOrVoice(t *testing.T) {
	i18n := GetI18n(discordgo.EnglishUS)
	eventURL := buildEventURL(testGuildID, testEventID)
	wantStart := time.Date(2026, time.December, 20, 19, 0, 0, 0, time.Local)
	wantEnd := time.Date(2026, time.December, 20, 21, 0, 0, 0, time.Local)

	for kind, event := range relocatedEditableEvents() {
		t.Run(kind+"/EditFromMessage", func(t *testing.T) {
			pollMessage := withOriginalResponse(newDeletablePollMessage(), testLinkMessageID)
			fake := &fakePollSession{
				channelMessageResults: map[string]*discordgo.Message{
					testLinkMessageID: botMessage(testLinkMessageID, eventURL, sameInteraction()),
				},
				guildScheduledEventResults: map[string]*discordgo.GuildScheduledEvent{
					testEventID: event,
				},
			}
			interaction := withEditMessageCommandData(inGuild(newCreatorInteraction()), pollMessage)

			if err := EditFromMessage(fake, interaction, testBotUserID); err != nil {
				t.Fatalf("EditFromMessage returned unexpected error: %v", err)
			}

			if fake.interactionRespondArg == nil || fake.interactionRespondArg.Type != discordgo.InteractionResponseModal {
				t.Fatalf("response = %+v, want a modal", fake.interactionRespondArg)
			}
			inputs := textInputsOf(t, fake.interactionRespondArg.Data.Components)
			if len(inputs) != 5 || inputs[2].Value != "12/10" {
				t.Errorf("inputs = %+v, want modal pre-filled with 12/10", inputs)
			}
		})

		t.Run(kind+"/editFromSlash", func(t *testing.T) {
			pollMessage := withOriginalResponse(newDeletablePollMessage(), testLinkMessageID)
			fake := &fakePollSession{
				channelMessageResults: map[string]*discordgo.Message{
					testPollMessageID: pollMessage,
					testLinkMessageID: botMessage(testLinkMessageID, eventURL, sameInteraction()),
				},
				guildScheduledEventResults: map[string]*discordgo.GuildScheduledEvent{
					testEventID: event,
				},
			}
			withVoiceAccess(fake)
			interaction := withEditSlashCommandData(inGuild(newCreatorInteraction()), testPollMessageID,
				stringOption("date", "12/20"), stringOption("start-time", "19:00"), stringOption("end-time", "21:00"))

			if err := editFromSlash(fake, interaction, testBotUserID, editNow); err != nil {
				t.Fatalf("editFromSlash returned unexpected error: %v", err)
			}

			assertDeferredEphemeral(t, fake)
			assertEventEdited(t, fake, wantStart, wantEnd)
			if got, want := editedContent(t, fake), scheduleSuccess(i18n, "12/20 19:00–21:00"); got != want {
				t.Errorf("content = %q, want %q", got, want)
			}
		})

		t.Run(kind+"/handleEditModal", func(t *testing.T) {
			pollMessage := withOriginalResponse(newDeletablePollMessage(), testLinkMessageID)
			fake := &fakePollSession{
				channelMessageResults: map[string]*discordgo.Message{
					testPollMessageID: pollMessage,
					testLinkMessageID: botMessage(testLinkMessageID, eventURL, sameInteraction()),
				},
				guildScheduledEventResults: map[string]*discordgo.GuildScheduledEvent{
					testEventID: event,
				},
			}
			withVoiceAccess(fake)

			if err := handleEditModal(fake, editModalInteraction("12/20", "19:00", "21:00"), testBotUserID, editNow); err != nil {
				t.Fatalf("handleEditModal returned unexpected error: %v", err)
			}

			assertDeferredEphemeral(t, fake)
			assertEventEdited(t, fake, wantStart, wantEnd)
			if got, want := editedContent(t, fake), scheduleSuccess(i18n, "12/20 19:00–21:00"); got != want {
				t.Errorf("content = %q, want %q", got, want)
			}
		})
	}
}

func TestEditEvent_NonScheduledStatusesOmittedFromEventListReportNotScheduled(t *testing.T) {
	i18n := GetI18n(discordgo.EnglishUS)
	eventURL := buildEventURL(testGuildID, testEventID)

	for _, status := range []discordgo.GuildScheduledEventStatus{
		discordgo.GuildScheduledEventStatusActive,
		discordgo.GuildScheduledEventStatusCompleted,
		discordgo.GuildScheduledEventStatusCanceled,
	} {
		event := voiceBotEvent(testEventID, testVoiceChannelID)
		event.Status = status
		event.ScheduledStartTime = editCurrentStart

		t.Run(fmt.Sprintf("status-%d/EditFromMessage", status), func(t *testing.T) {
			pollMessage := withOriginalResponse(newDeletablePollMessage(), testLinkMessageID)
			fake := &fakePollSession{
				channelMessageResults: map[string]*discordgo.Message{
					testLinkMessageID: botMessage(testLinkMessageID, eventURL, sameInteraction()),
				},
				guildScheduledEventResults: map[string]*discordgo.GuildScheduledEvent{
					testEventID: event,
				},
			}
			interaction := withEditMessageCommandData(inGuild(newCreatorInteraction()), pollMessage)

			if err := EditFromMessage(fake, interaction, testBotUserID); err != nil {
				t.Fatalf("EditFromMessage returned unexpected error: %v", err)
			}
			assertEphemeralRejection(t, fake, i18n.PollEditEventNotScheduled)
		})

		t.Run(fmt.Sprintf("status-%d/editFromSlash", status), func(t *testing.T) {
			pollMessage := withOriginalResponse(newDeletablePollMessage(), testLinkMessageID)
			fake := &fakePollSession{
				channelMessageResults: map[string]*discordgo.Message{
					testPollMessageID: pollMessage,
					testLinkMessageID: botMessage(testLinkMessageID, eventURL, sameInteraction()),
				},
				guildScheduledEventResults: map[string]*discordgo.GuildScheduledEvent{
					testEventID: event,
				},
			}
			interaction := withEditSlashCommandData(inGuild(newCreatorInteraction()), testPollMessageID, stringOption("date", "12/20"))

			if err := editFromSlash(fake, interaction, testBotUserID, editNow); err != nil {
				t.Fatalf("editFromSlash returned unexpected error: %v", err)
			}
			assertDeferredRejection(t, fake, i18n.PollEditEventNotScheduled)
		})
	}
}

func TestEditEvent_LinkResolutionAPIFailuresReportEditFailed(t *testing.T) {
	i18n := GetI18n(discordgo.EnglishUS)
	eventURL := buildEventURL(testGuildID, testEventID)

	setups := map[string]func(*fakePollSession){
		"link message fetch fails": func(f *fakePollSession) {
			f.channelMessageErrs = map[string]error{testLinkMessageID: errors.New("link fetch failed")}
		},
		"single event fetch fails": func(f *fakePollSession) {
			f.channelMessageResults[testLinkMessageID] = botMessage(testLinkMessageID, eventURL, sameInteraction())
			f.guildScheduledEventErrs = map[string]error{testEventID: errors.New("event fetch failed")}
		},
	}

	for name, setup := range setups {
		t.Run(name+"/EditFromMessage", func(t *testing.T) {
			pollMessage := withOriginalResponse(newDeletablePollMessage(), testLinkMessageID)
			fake := &fakePollSession{channelMessageResults: map[string]*discordgo.Message{}}
			setup(fake)
			interaction := withEditMessageCommandData(inGuild(newCreatorInteraction()), pollMessage)

			if err := EditFromMessage(fake, interaction, testBotUserID); err != nil {
				t.Fatalf("EditFromMessage returned unexpected error: %v", err)
			}
			assertEphemeralRejection(t, fake, i18n.PollEditFailed)
		})

		t.Run(name+"/editFromSlash", func(t *testing.T) {
			pollMessage := withOriginalResponse(newDeletablePollMessage(), testLinkMessageID)
			fake := &fakePollSession{
				channelMessageResults: map[string]*discordgo.Message{testPollMessageID: pollMessage},
			}
			setup(fake)
			interaction := withEditSlashCommandData(inGuild(newCreatorInteraction()), testPollMessageID, stringOption("date", "12/20"))

			if err := editFromSlash(fake, interaction, testBotUserID, editNow); err != nil {
				t.Fatalf("editFromSlash returned unexpected error: %v", err)
			}
			assertDeferredRejection(t, fake, i18n.PollEditFailed)
		})

		t.Run(name+"/handleEditModal", func(t *testing.T) {
			pollMessage := withOriginalResponse(newDeletablePollMessage(), testLinkMessageID)
			fake := &fakePollSession{
				channelMessageResults: map[string]*discordgo.Message{testPollMessageID: pollMessage},
			}
			setup(fake)

			if err := handleEditModal(fake, editModalInteraction("12/20", "", ""), testBotUserID, editNow); err != nil {
				t.Fatalf("handleEditModal returned unexpected error: %v", err)
			}
			assertDeferredRejection(t, fake, i18n.PollEditFailed)
		})
	}
}

func TestEditEvent_NonCreatorDoesNotFetchLinkOrEvent(t *testing.T) {
	i18n := GetI18n(discordgo.EnglishUS)
	pollMessage := withOriginalResponse(newDeletablePollMessage(), testLinkMessageID)

	t.Run("EditFromMessage", func(t *testing.T) {
		fake := &fakePollSession{}
		interaction := withEditMessageCommandData(inGuild(newBystanderInteraction()), pollMessage)

		if err := EditFromMessage(fake, interaction, testBotUserID); err != nil {
			t.Fatalf("EditFromMessage returned unexpected error: %v", err)
		}
		if want := []string{"InteractionRespond"}; !reflect.DeepEqual(fake.calls, want) {
			t.Fatalf("calls = %v, want %v", fake.calls, want)
		}
		assertEphemeralRejection(t, fake, i18n.PollEditNoPermission)
	})

	t.Run("editFromSlash", func(t *testing.T) {
		fake := &fakePollSession{channelMessageResults: map[string]*discordgo.Message{testPollMessageID: pollMessage}}
		interaction := withEditSlashCommandData(inGuild(newBystanderInteraction()), testPollMessageID, stringOption("date", "12/20"))

		if err := editFromSlash(fake, interaction, testBotUserID, editNow); err != nil {
			t.Fatalf("editFromSlash returned unexpected error: %v", err)
		}
		if !reflect.DeepEqual(fake.calls, editPermissionRejectedCalls) {
			t.Fatalf("calls = %v, want %v", fake.calls, editPermissionRejectedCalls)
		}
		assertDeferredRejection(t, fake, i18n.PollEditNoPermission)
	})
}
