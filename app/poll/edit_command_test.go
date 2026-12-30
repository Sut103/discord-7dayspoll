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
	editNow          = time.Date(2026, time.December, 1, 12, 0, 0, 0, time.UTC)
	editCurrentStart = time.Date(2026, time.December, 10, 0, 0, 0, 0, time.UTC)
	editCurrentEnd   = time.Date(2026, time.December, 10, 23, 59, 59, 0, time.UTC)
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

func scheduleSuccess(i18n I18n, schedule string) string {
	return i18n.PollEditSuccess + "\n- " + fmt.Sprintf(i18n.PollEditChangedSchedule, schedule)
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
			"PollEditChangedSchedule":         i18n.PollEditChangedSchedule,
			"PollEditChangedLocation":         i18n.PollEditChangedLocation,
			"PollEditVoiceChannelCurrentText": i18n.PollEditVoiceChannelCurrentText,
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
	if customID := response.Data.CustomID; !IsEditModal(customID) || !strings.Contains(customID, testPollMessageID) || len(customID) > 100 {
		t.Errorf("modal CustomID = %q, want an Edit Event modal for %q within 100 characters", customID, testPollMessageID)
	}
	if response.Data.Title == "" {
		t.Error("modal has no title")
	}
	_, fields := shownModalFields(t, fake)
	want := []struct {
		id, value     string
		componentType int
		style         discordgo.TextInputStyle
		maxLength     int
	}{
		{"date", "12/10", discordComponentTypeTextInput, discordgo.TextInputShort, -1},
		{"start-time", "00:00", discordComponentTypeTextInput, discordgo.TextInputShort, -1},
		{"end-time", "23:59", discordComponentTypeTextInput, discordgo.TextInputShort, -1},
		{"voice-channel", "", discordComponentTypeChannelSelect, 0, 0},
		{"description", "", discordComponentTypeTextInput, discordgo.TextInputParagraph, 1000},
	}
	if len(fields) != len(want) {
		t.Fatalf("got %d fields, want %d", len(fields), len(want))
	}
	for i, field := range fields {
		input := field.input(t)
		if input.CustomID != want[i].id || input.Type != want[i].componentType {
			t.Errorf("field[%d] = %q of type %d, want %q of type %d", i, input.CustomID, input.Type, want[i].id, want[i].componentType)
		}
		if field.Label == "" {
			t.Errorf("field %q has no label", input.CustomID)
		}
		if input.Type == discordComponentTypeChannelSelect {
			if len(input.DefaultValues) != 0 {
				t.Errorf("field %q default_values = %v, want none for a text location", input.CustomID, input.DefaultValues)
			}
			continue
		}
		if input.Value != want[i].value {
			t.Errorf("field %q value = %q, want %q", input.CustomID, input.Value, want[i].value)
		}
		if input.Style != want[i].style {
			t.Errorf("field %q style = %v, want %v", input.CustomID, input.Style, want[i].style)
		}
		if want[i].maxLength >= 0 && input.MaxLength != want[i].maxLength {
			t.Errorf("field %q max_length = %d, want %d", input.CustomID, input.MaxLength, want[i].maxLength)
		}
		if want[i].maxLength < 0 && input.MaxLength != 0 && input.MaxLength < len(" 12/20 ") {
			t.Errorf("field %q max_length = %d, want room for spaces around the value", input.CustomID, input.MaxLength)
		}
		if input.MinLength != 0 {
			t.Errorf("field %q min_length = %d, want unset so that 9:30 is accepted", input.CustomID, input.MinLength)
		}
	}
}

func TestEditFromMessage_PrefersTheScheduledEvent(t *testing.T) {
	fake := newEditSession()
	finished := linkedEvent("999999999999999998", discordgo.GuildScheduledEventStatusCompleted,
		time.Date(2026, time.November, 1, 9, 0, 0, 0, time.UTC), time.Date(2026, time.November, 1, 10, 0, 0, 0, time.UTC))
	fake.guildScheduledEventsResult = []*discordgo.GuildScheduledEvent{finished, scheduledLinkedEvent()}
	interaction := withEditMessageCommandData(inGuild(newCreatorInteraction()), newDeletablePollMessage())

	if err := EditFromMessage(fake, interaction, testBotUserID); err != nil {
		t.Fatalf("EditFromMessage returned unexpected error: %v", err)
	}

	if fake.interactionRespondArg == nil || fake.interactionRespondArg.Type != discordgo.InteractionResponseModal {
		t.Fatalf("response = %+v, want a modal", fake.interactionRespondArg)
	}
	if _, values := shownModal(t, fake); values["date"] != "12/10" || values["start-time"] != "00:00" {
		t.Errorf("values = %v, want the scheduled event's start 12/10 00:00", values)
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

	if err := handleEditModal(fake, editModalSubmission(t, "12/20", "19:00", "21:00"), testBotUserID, editNow); err != nil {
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
		time.Date(2026, time.December, 20, 19, 0, 0, 0, time.UTC),
		time.Date(2026, time.December, 20, 21, 0, 0, 0, time.UTC))
	if got, want := editedContent(t, fake), scheduleSuccess(i18n, "12/20 19:00–21:00"); got != want {
		t.Errorf("content = %q, want %q", got, want)
	}
}

func TestHandleEditModal_UnchangedPartsKeepCurrentValues(t *testing.T) {
	tests := []struct {
		name               string
		date, start, end   string
		wantStart, wantEnd time.Time
		wantSchedule       string
	}{
		{
			name:         "only the date moves both times to the new day",
			date:         "12/20",
			wantStart:    time.Date(2026, time.December, 20, 0, 0, 0, 0, time.UTC),
			wantEnd:      time.Date(2026, time.December, 20, 23, 59, 59, 0, time.UTC),
			wantSchedule: "12/20 00:00–23:59",
		},
		{
			name:         "only the start time keeps the current day",
			start:        "09:00",
			wantStart:    time.Date(2026, time.December, 10, 9, 0, 0, 0, time.UTC),
			wantEnd:      editCurrentEnd,
			wantSchedule: "12/10 09:00–23:59",
		},
		{
			name:         "a single-digit hour",
			start:        "9:30",
			wantStart:    time.Date(2026, time.December, 10, 9, 30, 0, 0, time.UTC),
			wantEnd:      editCurrentEnd,
			wantSchedule: "12/10 09:30–23:59",
		},
		{
			name:         "only the end time keeps the current day",
			end:          "12:00",
			wantStart:    editCurrentStart,
			wantEnd:      time.Date(2026, time.December, 10, 12, 0, 0, 0, time.UTC),
			wantSchedule: "12/10 00:00–12:00",
		},
		{
			name: "spaces around the values are ignored",
			date: " 12/20 ", start: "  19:00", end: "21:00 ",
			wantStart:    time.Date(2026, time.December, 20, 19, 0, 0, 0, time.UTC),
			wantEnd:      time.Date(2026, time.December, 20, 21, 0, 0, 0, time.UTC),
			wantSchedule: "12/20 19:00–21:00",
		},
		{
			name: "a date before today falls in the next year",
			date: "11/30", start: "19:00", end: "21:00",
			wantStart:    time.Date(2027, time.November, 30, 19, 0, 0, 0, time.UTC),
			wantEnd:      time.Date(2027, time.November, 30, 21, 0, 0, 0, time.UTC),
			wantSchedule: "11/30 19:00–21:00",
		},
		{
			name: "today stays in this year",
			date: "12/01", start: "19:00", end: "21:00",
			wantStart:    time.Date(2026, time.December, 1, 19, 0, 0, 0, time.UTC),
			wantEnd:      time.Date(2026, time.December, 1, 21, 0, 0, 0, time.UTC),
			wantSchedule: "12/01 19:00–21:00",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := newEditSession()
			i18n := GetI18n(discordgo.EnglishUS)

			if err := handleEditModal(fake, editModalSubmission(t, tt.date, tt.start, tt.end), testBotUserID, editNow); err != nil {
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
	date, start, end := i18n.PollEditDateInvalid, i18n.PollEditStartTimeInvalid, i18n.PollEditEndTimeInvalid

	tests := []struct {
		name             string
		date, start, end string
		want             []string
	}{
		{name: "a date with dashes", date: "12-20", want: []string{date}},
		{name: "a month out of range", date: "13/01", want: []string{date}},
		{name: "a day out of range", date: "12/32", want: []string{date}},
		{name: "a date that does not exist", date: "11/31", want: []string{date}},
		{name: "a date with a year", date: "2026/12/20", want: []string{date}},
		{name: "a date with a time", date: "12/20 19:00", want: []string{date}},
		{name: "full-width digits", date: "１２/２０", want: []string{date}},
		{name: "an hour out of range", start: "24:00", want: []string{start}},
		{name: "a 12-hour time", start: "7pm", want: []string{start}},
		{name: "a time with seconds", start: "19:00:00", want: []string{start}},
		{name: "a date in the time field", start: "12/20", want: []string{start}},
		{name: "a minute out of range", end: "21:60", want: []string{end}},
		{name: "a start after the end", date: "12/20", start: "21:00", end: "19:00", want: []string{i18n.PollEditInvalidRange}},
		{name: "a start equal to the end", date: "12/20", start: "19:00", end: "19:00", want: []string{i18n.PollEditInvalidRange}},
		{name: "a start after the kept end", end: "00:00", want: []string{i18n.PollEditInvalidRange}},
		{name: "a start earlier today", date: "12/01", start: "11:00", end: "13:00", want: []string{i18n.PollEditStartInPast}},
		{name: "a start right now", date: "12/01", start: "12:00", end: "13:00", want: []string{i18n.PollEditStartInPast}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := newEditSession()

			if err := handleEditModal(fake, editModalSubmission(t, tt.date, tt.start, tt.end), testBotUserID, editNow); err != nil {
				t.Fatalf("handleEditModal returned unexpected error: %v", err)
			}

			assertNotEdited(t, fake)
			assertEditNotice(t, fake, tt.want...)
		})
	}
}

func TestHandleEditModal_InvalidFormatInJapanese(t *testing.T) {
	const (
		date  = "日付: 本日以降の実在する日付を、MM/DD（例: 08/31）の形式で入力してください。"
		start = "開始時刻: 24時間制のHH:MM（例: 19:00）の形式で入力してください。"
		end   = "終了時刻: 24時間制のHH:MM（例: 21:00）の形式で入力してください。"
	)
	for _, tt := range []struct {
		name             string
		date, start, end string
		want             string
	}{
		{name: "a date with a time", date: "12/20 19:00", want: date},
		{name: "a date that does not exist", date: "13/01", want: date},
		{name: "a start that is not a time", start: "7pm", want: start},
		{name: "an end that is not a time", end: "21:60", want: end},
	} {
		t.Run(tt.name, func(t *testing.T) {
			fake := newEditSession()
			interaction := editModalSubmission(t, tt.date, tt.start, tt.end)
			interaction.Locale = discordgo.Japanese

			if err := handleEditModal(fake, interaction, testBotUserID, editNow); err != nil {
				t.Fatalf("handleEditModal returned unexpected error: %v", err)
			}

			assertNotEdited(t, fake)
			assertEditNotice(t, fake, tt.want)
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
		notice      bool
		want        string
	}{
		{
			name:        "a malformed custom ID",
			fake:        newEditSession(),
			interaction: withEditModalValues(t, inGuild(newCreatorInteraction()), "poll-edit:not-a-message", map[string]string{"date": "12/20"}),
			wantCalls:   []string{"InteractionRespond"},
			want:        i18n.PollTargetNotFound,
		},
		{
			name:        "the poll was deleted",
			fake:        &fakePollSession{channelMessageErr: errors.New("unknown message")},
			interaction: editModalSubmission(t, "12/20", "", ""),
			wantCalls:   []string{"ChannelMessage", "InteractionRespond"},
			want:        i18n.PollTargetNotFound,
		},
		{
			name:        "a nil message without error",
			fake:        &fakePollSession{},
			interaction: editModalSubmission(t, "12/20", "", ""),
			wantCalls:   []string{"ChannelMessage", "InteractionRespond"},
			want:        i18n.PollTargetNotFound,
		},
		{
			name:        "a bystander submitting a crafted modal",
			fake:        newEditSession(),
			interaction: withEditModalValues(t, inGuild(newBystanderInteraction()), "poll-edit:"+testPollMessageID, map[string]string{"date": "12/20"}),
			wantCalls:   editPermissionRejectedCalls,
			deferred:    true,
			want:        i18n.PollEditNoPermission,
		},
		{
			name:        "the event started after the modal was shown",
			fake:        &fakePollSession{channelMessageResult: newDeletablePollMessage(), guildScheduledEventsResult: []*discordgo.GuildScheduledEvent{started}},
			interaction: editModalSubmission(t, "12/20", "", ""),
			wantCalls:   editEventRejectedCalls,
			deferred:    true,
			want:        i18n.PollEditEventNotScheduled,
		},
		{
			name:        "the event was deleted after the modal was shown",
			fake:        &fakePollSession{channelMessageResult: newDeletablePollMessage()},
			interaction: editModalSubmission(t, "12/20", "", ""),
			wantCalls:   editEventRejectedCalls,
			deferred:    true,
			want:        i18n.PollEditEventNotFound,
		},
		{
			name:        "the events cannot be fetched",
			fake:        &fakePollSession{channelMessageResult: newDeletablePollMessage(), guildScheduledEventsErr: errors.New("boom")},
			interaction: editModalSubmission(t, "12/20", "", ""),
			wantCalls:   editEventRejectedCalls,
			deferred:    true,
			notice:      true,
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
			switch {
			case tt.notice:
				assertEditNotice(t, tt.fake, tt.want)
			case tt.deferred:
				assertPlainEditReply(t, tt.fake, tt.want)
			default:
				assertEphemeralRejection(t, tt.fake, tt.want)
			}
		})
	}
}

func TestHandleEditModal_EditFailure(t *testing.T) {
	fake := newEditSession()
	fake.guildScheduledEventEditErr = errors.New("discord unavailable")
	i18n := GetI18n(discordgo.EnglishUS)

	if err := handleEditModal(fake, editModalSubmission(t, "12/20", "19:00", "21:00"), testBotUserID, editNow); err != nil {
		t.Fatalf("handleEditModal returned unexpected error: %v", err)
	}

	if !reflect.DeepEqual(fake.calls, editSucceededCalls) {
		t.Fatalf("calls = %v, want %v", fake.calls, editSucceededCalls)
	}
	assertEditNotice(t, fake, i18n.PollEditFailed)
}

func TestHandleEditModal_DeferFailureStops(t *testing.T) {
	wantErr := errors.New("defer failed")
	fake := newEditSession()
	fake.interactionRespondErr = wantErr

	err := handleEditModal(fake, editModalSubmission(t, "12/20", "19:00", "21:00"), testBotUserID, editNow)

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
	customID, values := openEditModal(t, fake, discordgo.Japanese)
	values["date"], values["start-time"] = "12/20", "19:00"
	interaction := withEditModalValues(t, inGuild(newCreatorInteraction()), customID, values)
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
		time.Date(2026, time.December, 20, 19, 0, 0, 0, time.UTC),
		time.Date(2026, time.December, 20, 21, 0, 0, 0, time.UTC))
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
	assertEventEdited(t, fake, time.Date(2026, time.December, 10, 20, 0, 0, 0, time.UTC), editCurrentEnd)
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
		time.Date(2026, time.December, 20, 19, 0, 0, 0, time.UTC),
		time.Date(2026, time.December, 20, 21, 0, 0, 0, time.UTC))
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
	wantStart := time.Date(2026, time.December, 20, 19, 0, 0, 0, time.UTC)
	wantEnd := time.Date(2026, time.December, 20, 21, 0, 0, 0, time.UTC)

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
			if _, values := shownModal(t, fake); values["date"] != "12/10" || values["start-time"] != "00:00" {
				t.Errorf("values = %v, want modal pre-filled with 12/10 00:00", values)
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

			if err := handleEditModal(fake, editModalSubmission(t, "12/20", "19:00", "21:00"), testBotUserID, editNow); err != nil {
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

			if err := handleEditModal(fake, editModalSubmission(t, "12/20", "", ""), testBotUserID, editNow); err != nil {
				t.Fatalf("handleEditModal returned unexpected error: %v", err)
			}
			assertEditNotice(t, fake, i18n.PollEditFailed)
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
