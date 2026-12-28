package poll

import (
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/bwmarrin/discordgo"
)

const (
	discordCommandNameMaxLength      = 32
	discordModalTitleMaxLength       = 45
	discordModalCustomIDMaxLength    = 100
	discordPlaceholderMaxLength      = 100
	discordTextInputMaxLengthCeiling = 4000
	testCreateTargetID               = "333333333333333333"
	testSubmitterID                  = "submitter-1"
)

// The form's fields in the order the form shows them.
var createFormFieldNames = []string{"title", "start-date", "days", "duration", "time"}

var createFormLabelWords = map[discordgo.Locale][]string{
	discordgo.EnglishUS: {"Poll title", "First date option", "Number of date options", "Days the poll stays open", "Event start and end time"},
	discordgo.Japanese:  {"投票のタイトル", "候補の初日", "候補の日数", "投票の受付日数", "イベントの開始・終了時刻"},
}

func labelWord(locale discordgo.Locale, field string) string {
	for i, name := range createFormFieldNames {
		if name == field {
			return createFormLabelWords[locale][i]
		}
	}
	panic("unknown field " + field)
}

func createMenuInteraction(locale discordgo.Locale, target *discordgo.Message) *discordgo.Interaction {
	data := discordgo.ApplicationCommandInteractionData{
		ID:          "command-1",
		Name:        "Create Poll",
		CommandType: discordgo.MessageApplicationCommand,
		TargetID:    testCreateTargetID,
	}
	if target != nil {
		data.Resolved = &discordgo.ApplicationCommandInteractionDataResolved{
			Messages: map[string]*discordgo.Message{testCreateTargetID: target},
		}
	}
	return &discordgo.Interaction{
		Type:      discordgo.InteractionApplicationCommand,
		AppID:     "app-1",
		Token:     "token-1",
		GuildID:   "guild-1",
		ChannelID: "chan-1",
		Locale:    locale,
		Member:    &discordgo.Member{User: &discordgo.User{ID: testSubmitterID}},
		Data:      data,
	}
}

type shownCreateForm struct {
	customID string
	title    string
	fieldIDs []string
	fields   []shownModalField
	inputs   []shownModalInput
}

func openCreateForm(t *testing.T, locale discordgo.Locale) shownCreateForm {
	t.Helper()
	fake := &fakePollSession{}
	if err := CreateFromMessage(fake, createMenuInteraction(locale, &discordgo.Message{ID: testCreateTargetID, ChannelID: "chan-1", Content: "hello"})); err != nil {
		t.Fatalf("CreateFromMessage returned unexpected error: %v", err)
	}
	customID, fields := shownModalFields(t, fake)
	form := shownCreateForm{customID: customID, title: fake.interactionRespondArg.Data.Title, fields: fields}
	for _, field := range fields {
		input := field.input(t)
		form.inputs = append(form.inputs, input)
		form.fieldIDs = append(form.fieldIDs, input.CustomID)
	}
	if len(form.fieldIDs) != len(createFormFieldNames) {
		t.Fatalf("the form has %d fields, want %d", len(form.fieldIDs), len(createFormFieldNames))
	}
	return form
}

// values is keyed by the names in createFormFieldNames; fields left out are submitted empty, as Discord does.
func createFormSubmission(t *testing.T, locale discordgo.Locale, values map[string]string) *discordgo.Interaction {
	t.Helper()
	form := openCreateForm(t, locale)
	submitted := map[string]string{}
	for i, name := range createFormFieldNames {
		submitted[form.fieldIDs[i]] = values[name]
	}
	interaction := &discordgo.Interaction{
		AppID:     "app-1",
		Token:     "token-1",
		GuildID:   "guild-1",
		ChannelID: "chan-1",
		Locale:    locale,
		Member:    &discordgo.Member{User: &discordgo.User{ID: testSubmitterID}},
	}
	return withModalComponents(t, interaction, form.customID, submittedLabels(form.fieldIDs, submitted))
}

type pollCreation struct {
	Calls    []string
	Response *discordgo.InteractionResponse
	Followup any
	Event    *discordgo.GuildScheduledEventParams
	Edited   *discordgo.WebhookEdit
}

// Compared as JSON so that equal instants built from separately loaded time zones compare equal.
func creationJSON(t *testing.T, fake *fakePollSession) string {
	t.Helper()
	encoded, err := json.Marshal(pollCreation{
		Calls:    fake.calls,
		Response: fake.interactionRespondArg,
		Followup: fake.requestWithBucketIDData,
		Event:    fake.guildScheduledEventCreateParams,
		Edited:   fake.interactionResponseEditData,
	})
	if err != nil {
		t.Fatalf("encode the creation: %v", err)
	}
	return string(encoded)
}

func TestCreateMessageCommand(t *testing.T) {
	command := CreateMessageCommand()

	if command.Type != discordgo.MessageApplicationCommand {
		t.Errorf("Type = %v, want %v", command.Type, discordgo.MessageApplicationCommand)
	}
	if command.Name != "Create Poll" {
		t.Errorf("Name = %q, want %q", command.Name, "Create Poll")
	}
	if command.NameLocalizations == nil {
		t.Fatalf("NameLocalizations is nil, want a Japanese name")
	}
	japanese := (*command.NameLocalizations)[discordgo.Japanese]
	if japanese != "投票を作成" {
		t.Errorf("Japanese name = %q, want %q", japanese, "投票を作成")
	}
	for _, name := range []string{command.Name, japanese} {
		if !withinDiscordLength(name, discordCommandNameMaxLength) {
			t.Errorf("name %q is over %d characters", name, discordCommandNameMaxLength)
		}
	}
	if command.Description != "" || command.DescriptionLocalizations != nil {
		t.Errorf("description = %q, want none, which Discord rejects on message commands", command.Description)
	}
}

func TestCreateFromMessage_ShowsTheSameFormForAnyTarget(t *testing.T) {
	const botID = "bot-1"
	targets := map[string]*discordgo.Message{
		"plain message": {ID: testCreateTargetID, ChannelID: "chan-1", Content: "Let's meet", Author: &discordgo.User{ID: "someone"}},
		"bot's message": {ID: testCreateTargetID, ChannelID: "chan-1", Content: "https://discord.com/events/guild-1/event-1", Author: &discordgo.User{ID: botID, Bot: true}},
		"existing poll": {ID: testCreateTargetID, ChannelID: "chan-1", Author: &discordgo.User{ID: botID, Bot: true},
			Poll: &discordgo.Poll{Question: discordgo.PollMedia{Text: "Weekly sync"}}, InteractionMetadata: &discordgo.MessageInteractionMetadata{User: &discordgo.User{ID: "creator-1"}}},
		"no content":       {ID: testCreateTargetID, ChannelID: "chan-1", Author: &discordgo.User{ID: "someone"}},
		"system message":   {ID: testCreateTargetID, ChannelID: "chan-1", Type: discordgo.MessageTypeGuildMemberJoin, Author: &discordgo.User{ID: "someone"}},
		"in another place": {ID: testCreateTargetID, ChannelID: "thread-1", Content: "Thread message", Author: &discordgo.User{ID: "someone"}},
		"not resolved":     nil,
	}
	for _, locale := range []discordgo.Locale{discordgo.EnglishUS, discordgo.Japanese} {
		var want string
		for _, name := range []string{"plain message", "bot's message", "existing poll", "no content", "system message", "in another place", "not resolved"} {
			t.Run(string(locale)+"/"+name, func(t *testing.T) {
				fake := &fakePollSession{}
				interaction := createMenuInteraction(locale, targets[name])
				interaction.Member.Permissions = 0

				if err := CreateFromMessage(fake, interaction); err != nil {
					t.Fatalf("CreateFromMessage returned unexpected error: %v", err)
				}

				if wantCalls := []string{"InteractionRespond"}; !reflect.DeepEqual(fake.calls, wantCalls) {
					t.Fatalf("calls = %v, want %v (the form must open from the initial response alone)", fake.calls, wantCalls)
				}
				response := fake.interactionRespondArg
				if response.Type != discordgo.InteractionResponseModal {
					t.Fatalf("response Type = %v, want a modal", response.Type)
				}
				encoded, err := json.Marshal(response)
				if err != nil {
					t.Fatalf("encode the response: %v", err)
				}
				if want == "" {
					want = string(encoded)
				} else if string(encoded) != want {
					t.Errorf("response = %s, want the same form %s", encoded, want)
				}
				for _, text := range []string{"Let's meet", "Weekly sync", "Thread message", "events/guild-1", testCreateTargetID} {
					if strings.Contains(string(encoded), text) {
						t.Errorf("the form %s refers to the target message (%q)", encoded, text)
					}
				}
			})
		}
	}
}

func TestCreateFromMessage_OutsideGuild_IsRejectedWithoutForm(t *testing.T) {
	for _, locale := range []discordgo.Locale{discordgo.EnglishUS, discordgo.Japanese} {
		t.Run(string(locale), func(t *testing.T) {
			fake := &fakePollSession{}
			interaction := createMenuInteraction(locale, &discordgo.Message{ID: testCreateTargetID, Content: "hello"})
			interaction.GuildID = ""
			interaction.Member = nil
			interaction.User = &discordgo.User{ID: testSubmitterID}

			if err := CreateFromMessage(fake, interaction); err != nil {
				t.Fatalf("CreateFromMessage returned unexpected error: %v", err)
			}

			if wantCalls := []string{"InteractionRespond"}; !reflect.DeepEqual(fake.calls, wantCalls) {
				t.Fatalf("calls = %v, want %v", fake.calls, wantCalls)
			}
			response := fake.interactionRespondArg
			if response.Type != discordgo.InteractionResponseChannelMessageWithSource {
				t.Fatalf("response Type = %v, want a message instead of the form", response.Type)
			}
			if response.Data.Flags != discordgo.MessageFlagsEphemeral {
				t.Errorf("Flags = %v, want ephemeral", response.Data.Flags)
			}
			if want := GetI18n(locale).PollGuildOnly; response.Data.Content != want {
				t.Errorf("Content = %q, want %q", response.Data.Content, want)
			}
		})
	}
}

func TestCreateFromMessage_FormLayout(t *testing.T) {
	shown := map[discordgo.Locale]shownCreateForm{}
	for _, locale := range []discordgo.Locale{discordgo.EnglishUS, discordgo.Japanese, discordgo.French} {
		form := openCreateForm(t, locale)
		shown[locale] = form

		if len(form.fields) > discordModalMaxComponents {
			t.Errorf("%s: %d top-level components, over Discord's limit of %d", locale, len(form.fields), discordModalMaxComponents)
		}
		if form.title == "" || !withinDiscordLength(form.title, discordModalTitleMaxLength) {
			t.Errorf("%s: title %q is empty or over %d characters", locale, form.title, discordModalTitleMaxLength)
		}
		if form.customID == "" || len(form.customID) > discordModalCustomIDMaxLength {
			t.Errorf("%s: custom ID %q is empty or over %d characters", locale, form.customID, discordModalCustomIDMaxLength)
		}
		seen := map[string]bool{}
		for i, field := range form.fields {
			input := form.inputs[i]
			if input.Type != discordComponentTypeTextInput || input.Style != discordgo.TextInputShort {
				t.Errorf("%s: field %d is %+v, want a short text input", locale, i, input)
			}
			if input.CustomID == "" || seen[input.CustomID] {
				t.Errorf("%s: field %d has an empty or duplicate custom ID %q", locale, i, input.CustomID)
			}
			seen[input.CustomID] = true
			if input.Required == nil || *input.Required {
				t.Errorf("%s: field %q required = %v, want explicitly optional", locale, input.CustomID, input.Required)
			}
			if input.Value != "" {
				t.Errorf("%s: field %q has the initial value %q, want none", locale, input.CustomID, input.Value)
			}
			if input.MaxLength <= 0 || input.MaxLength > discordTextInputMaxLengthCeiling {
				t.Errorf("%s: field %q max length = %d, want 1 to %d", locale, input.CustomID, input.MaxLength, discordTextInputMaxLengthCeiling)
			}
			if _, has := field.rawInput(t)["label"]; has {
				t.Errorf("%s: the component of %q sets its own label, which Discord rejects inside a Label", locale, input.CustomID)
			}
			if !withinDiscordLength(field.Label, discordLabelMaxLength) {
				t.Errorf("%s: label %q is over %d characters", locale, field.Label, discordLabelMaxLength)
			}
			if !withinDiscordLength(field.Description, discordLabelDescriptionMaxLength) {
				t.Errorf("%s: description %q is over %d characters", locale, field.Description, discordLabelDescriptionMaxLength)
			}
			if !withinDiscordLength(placeholderOf(t, field), discordPlaceholderMaxLength) {
				t.Errorf("%s: placeholder of %q is over %d characters", locale, input.CustomID, discordPlaceholderMaxLength)
			}
		}
	}

	english, japanese := shown[discordgo.EnglishUS], shown[discordgo.Japanese]
	if english.title == japanese.title {
		t.Errorf("title %q is not localized", english.title)
	}
	if english.customID != japanese.customID || !reflect.DeepEqual(english.fieldIDs, japanese.fieldIDs) {
		t.Errorf("custom IDs differ by locale: %q %v and %q %v", english.customID, english.fieldIDs, japanese.customID, japanese.fieldIDs)
	}
	for i := range english.fields {
		en, ja := english.fields[i], japanese.fields[i]
		if en.Label == ja.Label {
			t.Errorf("label %q is not localized", en.Label)
		}
		if en.Description != "" && en.Description == ja.Description {
			t.Errorf("description %q is not localized", en.Description)
		}
		if enPlaceholder, jaPlaceholder := placeholderOf(t, en), placeholderOf(t, ja); enPlaceholder != "" && enPlaceholder == jaPlaceholder {
			t.Errorf("placeholder %q is not localized", enPlaceholder)
		}
	}
	if !reflect.DeepEqual(shown[discordgo.French].fields, english.fields) || shown[discordgo.French].title != english.title {
		t.Errorf("French form = %+v, want the English one %+v", shown[discordgo.French], english)
	}
}

func placeholderOf(t *testing.T, field shownModalField) string {
	t.Helper()
	placeholder, _ := field.rawInput(t)["placeholder"].(string)
	return placeholder
}

func TestCreateFromMessage_LabelsUseThePollOptionWords(t *testing.T) {
	for _, locale := range []discordgo.Locale{discordgo.EnglishUS, discordgo.Japanese} {
		open, closing := " (", ")"
		if locale == discordgo.Japanese {
			open, closing = "（", "）"
		}
		form := openCreateForm(t, locale)
		for i, field := range form.fields {
			word := createFormLabelWords[locale][i]
			if field.Label == word {
				continue
			}
			format, ok := strings.CutPrefix(field.Label, word+open)
			if !ok || !strings.HasSuffix(format, closing) || format == closing {
				t.Errorf("%s: label %q, want %q optionally followed by a format in parentheses", locale, field.Label, word)
			}
		}
	}
}

func TestCreateFromMessage_ShowsFormatsExamplesAndRanges(t *testing.T) {
	examples := map[string]string{"start-date": "08/31", "days": "3", "duration": "3", "time": "19:00-21:00"}
	ranges := map[string][]string{"days": {"2", "7"}, "duration": {"1", "32"}}
	for _, locale := range []discordgo.Locale{discordgo.EnglishUS, discordgo.Japanese} {
		form := openCreateForm(t, locale)
		for i, name := range createFormFieldNames {
			field := form.fields[i]
			shownText := field.Label + " " + field.Description + " " + placeholderOf(t, field)
			if example, ok := examples[name]; ok && !strings.Contains(placeholderOf(t, field), example) {
				t.Errorf("%s: placeholder of %q = %q, want the example %q", locale, name, placeholderOf(t, field), example)
			}
			for _, bound := range ranges[name] {
				if !strings.Contains(field.Description, bound) {
					t.Errorf("%s: description of %q = %q, want the range bound %s", locale, name, field.Description, bound)
				}
			}
			if name == "start-date" && !strings.Contains(shownText, "MM/DD") {
				t.Errorf("%s: %q shows %q, want the format MM/DD", locale, name, shownText)
			}
			if name == "time" && !strings.Contains(shownText, "HH:MM") {
				t.Errorf("%s: %q shows %q, want the format HH:MM", locale, name, shownText)
			}
		}
	}
}

func TestCreateFromMessage_MaxLengthsFitValidInputWithSurroundingSpaces(t *testing.T) {
	longestValid := map[string]string{
		"title":      strings.Repeat("😀", pollQuestionMaxLength),
		"start-date": "08/31",
		"days":       "07",
		"duration":   "32",
		"time":       "19:00 - 21:00",
	}
	form := openCreateForm(t, discordgo.EnglishUS)
	for i, name := range createFormFieldNames {
		value := " " + longestValid[name] + " "
		// Discord does not document whether it counts code points or UTF-16 units, so both must fit.
		if length := len([]rune(value)); form.inputs[i].MaxLength < length {
			t.Errorf("%q max length = %d, want at least %d code points", name, form.inputs[i].MaxLength, length)
		}
		if length := utf16Length(value); form.inputs[i].MaxLength < length {
			t.Errorf("%q max length = %d, want at least %d UTF-16 units", name, form.inputs[i].MaxLength, length)
		}
	}
}

func TestIsCreateModal_IsNotConfusedWithEditEvent(t *testing.T) {
	form := openCreateForm(t, discordgo.EnglishUS)
	if !IsCreateModal(form.customID) {
		t.Errorf("IsCreateModal(%q) = false, want true", form.customID)
	}
	if IsEditModal(form.customID) {
		t.Errorf("IsEditModal(%q) = true, want the Create Poll form not to be read as Edit Event", form.customID)
	}
	editCustomID, _ := openEditModal(t, newEditSession(), discordgo.EnglishUS)
	for _, customID := range []string{editCustomID, "poll-edit:" + testPollMessageID, "", "other:modal:1"} {
		if IsCreateModal(customID) {
			t.Errorf("IsCreateModal(%q) = true, want false", customID)
		}
	}
}

func TestHandleCreateModal_MatchesPollCommand(t *testing.T) {
	tests := []struct {
		name    string
		values  map[string]string
		options []*discordgo.ApplicationCommandInteractionDataOption
	}{
		{"all blank uses the defaults", nil, nil},
		{"only spaces are omitted", map[string]string{"title": "  ", "start-date": " ", "days": "\t", "duration": "　", "time": "   "}, nil},
		{
			"every field",
			map[string]string{"title": "Team meetup", "start-date": "06/20", "days": "2", "duration": "5", "time": "19:00-21:00"},
			[]*discordgo.ApplicationCommandInteractionDataOption{stringOption("title", "Team meetup"), stringOption("start-date", "06/20"), intOption("days", 2), intOption("duration", 5), stringOption("start-time", "19:00"), stringOption("end-time", "21:00")},
		},
		{
			"surrounding spaces are trimmed",
			map[string]string{"title": "  Team meetup  ", "start-date": " 06/20 ", "days": " 3 ", "duration": " 4 ", "time": "  19:00 - 21:00  "},
			[]*discordgo.ApplicationCommandInteractionDataOption{stringOption("title", "Team meetup"), stringOption("start-date", "06/20"), intOption("days", 3), intOption("duration", 4), stringOption("start-time", "19:00"), stringOption("end-time", "21:00")},
		},
		{"leading zeros", map[string]string{"days": "007", "duration": "0032"}, []*discordgo.ApplicationCommandInteractionDataOption{intOption("days", 7), intOption("duration", 32)}},
		{"start time only", map[string]string{"time": "19:00-"}, []*discordgo.ApplicationCommandInteractionDataOption{stringOption("start-time", "19:00")}},
		{"end time only", map[string]string{"time": "-21:00"}, []*discordgo.ApplicationCommandInteractionDataOption{stringOption("end-time", "21:00")}},
		{"single digit hours", map[string]string{"time": "9:00-10:30"}, []*discordgo.ApplicationCommandInteractionDataOption{stringOption("start-time", "9:00"), stringOption("end-time", "10:30")}},
		{"start just before the default end", map[string]string{"time": "23:59-"}, []*discordgo.ApplicationCommandInteractionDataOption{stringOption("start-time", "23:59")}},
		{"a past date rolls over to next year", map[string]string{"start-date": "06/10"}, []*discordgo.ApplicationCommandInteractionDataOption{stringOption("start-date", "06/10")}},
		{"today", map[string]string{"start-date": "06/15", "days": "2"}, []*discordgo.ApplicationCommandInteractionDataOption{stringOption("start-date", "06/15"), intOption("days", 2)}},
		{"longest title", map[string]string{"title": strings.Repeat("あ", pollQuestionMaxLength)}, []*discordgo.ApplicationCommandInteractionDataOption{stringOption("title", strings.Repeat("あ", pollQuestionMaxLength))}},
		{"minimum days and duration", map[string]string{"days": "2", "duration": "1"}, []*discordgo.ApplicationCommandInteractionDataOption{intOption("days", 2), intOption("duration", 1)}},
	}
	for _, locale := range []discordgo.Locale{discordgo.EnglishUS, discordgo.Japanese} {
		for _, tt := range tests {
			t.Run(string(locale)+"/"+tt.name, func(t *testing.T) {
				now := pollNow(t)
				viaCommand := newGuildPollSession()
				if err := nativePoll(viaCommand, newGuildInteraction(locale, tt.options...), now); err != nil {
					t.Fatalf("nativePoll returned unexpected error: %v", err)
				}
				viaForm := newGuildPollSession()
				if err := handleCreateModal(viaForm, createFormSubmission(t, locale, tt.values), now); err != nil {
					t.Fatalf("handleCreateModal returned unexpected error: %v", err)
				}

				wantCalls := []string{"InteractionRespond", "RequestWithBucketID", "GuildScheduledEventCreate", "InteractionResponseEdit"}
				if !reflect.DeepEqual(viaForm.calls, wantCalls) {
					t.Fatalf("calls = %v, want %v", viaForm.calls, wantCalls)
				}
				if got, want := creationJSON(t, viaForm), creationJSON(t, viaCommand); got != want {
					t.Errorf("form creation = %s\nwant the /poll one %s", got, want)
				}
			})
		}
	}
}

func TestHandleCreateModal_CreatesExpectedPollAndEvent(t *testing.T) {
	location := mustLoadLocation(t, "Asia/Tokyo")
	fake := newGuildPollSession()
	submission := createFormSubmission(t, discordgo.Japanese, map[string]string{"title": " 定例会 ", "start-date": "06/20", "days": "2", "time": "19:00-21:00"})

	if err := handleCreateModal(fake, submission, pollNow(t)); err != nil {
		t.Fatalf("handleCreateModal returned unexpected error: %v", err)
	}

	response := fake.interactionRespondArg
	if response.Type != discordgo.InteractionResponseChannelMessageWithSource || response.Data.Flags&discordgo.MessageFlagsEphemeral != 0 {
		t.Errorf("initial response = %+v, want a public message", response)
	}
	poll := postedPoll(t, fake)
	if poll.Question.Text != "定例会" {
		t.Errorf("Question = %q, want %q", poll.Question.Text, "定例会")
	}
	wantAnswers := []string{"06/20 (金)", "06/21 (土)", "欠席"}
	if len(poll.Answers) != len(wantAnswers) {
		t.Fatalf("Answers = %+v, want %v", poll.Answers, wantAnswers)
	}
	for i, want := range wantAnswers {
		if poll.Answers[i].Media == nil || poll.Answers[i].Media.Text != want {
			t.Errorf("Answers[%d] = %+v, want %q", i, poll.Answers[i].Media, want)
		}
	}
	if !poll.AllowMultiselect {
		t.Error("AllowMultiselect = false, want true")
	}
	if poll.Duration != defaultDurationDays*24 {
		t.Errorf("Duration = %d, want %d", poll.Duration, defaultDurationDays*24)
	}
	params := fake.guildScheduledEventCreateParams
	wantStart := time.Date(2025, time.June, 21, 19, 0, 0, 0, location)
	wantEnd := time.Date(2025, time.June, 21, 21, 0, 0, 0, location)
	if params == nil || params.ScheduledStartTime == nil || !params.ScheduledStartTime.Equal(wantStart) || params.ScheduledEndTime == nil || !params.ScheduledEndTime.Equal(wantEnd) {
		t.Fatalf("event = %+v, want %v - %v", params, wantStart, wantEnd)
	}
	if want := GetI18n(discordgo.Japanese).VotingPeriod + "定例会"; params.Name != want {
		t.Errorf("event Name = %q, want %q", params.Name, want)
	}
	wantMessageURL := buildMessageURL("guild-1", "chan-1", "msg-1")
	if params.EntityMetadata == nil || params.EntityMetadata.Location != wantMessageURL {
		t.Errorf("event location = %+v, want %q", params.EntityMetadata, wantMessageURL)
	}
	if got, want := editedContent(t, fake), buildEventURL("guild-1", "event-1"); got != want {
		t.Errorf("edited content = %q, want %q", got, want)
	}
}

func TestHandleCreateModal_PostedPollIsTreatedAsThePollCommand(t *testing.T) {
	const botID = "bot-1"
	fake := newGuildPollSession()
	if err := handleCreateModal(fake, createFormSubmission(t, discordgo.EnglishUS, nil), pollNow(t)); err != nil {
		t.Fatalf("handleCreateModal returned unexpected error: %v", err)
	}
	poll := postedPoll(t, fake)
	posted := &discordgo.Message{
		ID:                  "msg-1",
		ChannelID:           "chan-1",
		Author:              &discordgo.User{ID: botID, Bot: true},
		Poll:                &poll,
		InteractionMetadata: &discordgo.MessageInteractionMetadata{ID: "interaction-1", User: &discordgo.User{ID: testSubmitterID}, OriginalResponseMessageID: "link-1"},
	}
	submitter := &discordgo.Interaction{Member: &discordgo.Member{User: &discordgo.User{ID: testSubmitterID}}}
	if !isPollCreator(submitter, posted, botID) {
		t.Error("the member who submitted the form is not treated as the poll's creator")
	}
	if got := originalResponseMessageID(posted); got != "link-1" {
		t.Errorf("event link message = %q, want %q", got, "link-1")
	}
	params := fake.guildScheduledEventCreateParams
	if params == nil || params.EntityMetadata == nil || params.EntityMetadata.Location != buildMessageURL("guild-1", "chan-1", posted.ID) {
		t.Errorf("event = %+v, want it located at the posted poll", params)
	}
}

func TestHandleCreateModal_DoesNotReadTheTargetMessage(t *testing.T) {
	fake := newGuildPollSession()
	fake.channelMessageErr = errors.New("the target message was deleted")
	form := openCreateForm(t, discordgo.EnglishUS)
	if strings.Contains(form.customID, testCreateTargetID) {
		t.Errorf("custom ID %q carries the target message", form.customID)
	}

	if err := handleCreateModal(fake, createFormSubmission(t, discordgo.EnglishUS, map[string]string{"title": "Team meetup"}), pollNow(t)); err != nil {
		t.Fatalf("handleCreateModal returned unexpected error: %v", err)
	}

	for _, call := range fake.calls {
		if call == "ChannelMessage" || call == "ChannelMessages" {
			t.Errorf("calls = %v, want the target message never fetched", fake.calls)
		}
	}
	if got := postedPoll(t, fake).Question.Text; got != "Team meetup" {
		t.Errorf("Question = %q, want %q", got, "Team meetup")
	}
}

func TestHandleCreateModal_OutsideGuild_IsRejected(t *testing.T) {
	for _, locale := range []discordgo.Locale{discordgo.EnglishUS, discordgo.Japanese} {
		for name, values := range map[string]map[string]string{
			"valid input":   {"title": "Team meetup"},
			"invalid input": {"days": "99"},
		} {
			t.Run(string(locale)+"/"+name, func(t *testing.T) {
				fake := newGuildPollSession()
				interaction := createFormSubmission(t, locale, values)
				interaction.GuildID = ""
				interaction.Member = nil
				interaction.User = &discordgo.User{ID: testSubmitterID}

				if err := handleCreateModal(fake, interaction, pollNow(t)); err != nil {
					t.Fatalf("handleCreateModal returned unexpected error: %v", err)
				}

				assertCreateRejected(t, fake, GetI18n(locale).PollGuildOnly)
			})
		}
	}
}

func assertCreateRejected(t *testing.T, fake *fakePollSession, wantContent string) {
	t.Helper()
	if wantCalls := []string{"InteractionRespond"}; !reflect.DeepEqual(fake.calls, wantCalls) {
		t.Fatalf("calls = %v, want %v (no poll or event may be created)", fake.calls, wantCalls)
	}
	data := fake.interactionRespondArg.Data
	if data == nil {
		t.Fatal("response has no data")
	}
	if data.Poll != nil {
		t.Error("a poll was posted")
	}
	if data.Flags != discordgo.MessageFlagsEphemeral {
		t.Errorf("Flags = %v, want ephemeral", data.Flags)
	}
	if wantContent != "" && data.Content != wantContent {
		t.Errorf("Content = %q, want %q", data.Content, wantContent)
	}
}

func TestHandleCreateModal_RejectsInvalidInput(t *testing.T) {
	tests := []struct {
		name   string
		field  string
		value  string
		now    time.Time
		format []string
	}{
		{"title over the limit", "title", strings.Repeat("あ", pollQuestionMaxLength+1), time.Time{}, []string{"300"}},
		{"title over the limit in emoji", "title", " " + strings.Repeat("😀", pollQuestionMaxLength+1) + " ", time.Time{}, []string{"300"}},
		{"date with a single digit month", "start-date", "6/20", time.Time{}, []string{"MM/DD"}},
		{"date with hyphens", "start-date", "06-20", time.Time{}, []string{"MM/DD"}},
		{"date without a separator", "start-date", "0620", time.Time{}, []string{"MM/DD"}},
		{"date with a year", "start-date", "2025/06/20", time.Time{}, []string{"MM/DD"}},
		{"date with full-width digits", "start-date", "０６/２０", time.Time{}, []string{"MM/DD"}},
		{"date with spaces inside", "start-date", "06 / 20", time.Time{}, []string{"MM/DD"}},
		{"date as text", "start-date", "tomorrow", time.Time{}, []string{"MM/DD"}},
		{"month 13", "start-date", "13/01", time.Time{}, []string{"MM/DD"}},
		{"month 00", "start-date", "00/10", time.Time{}, []string{"MM/DD"}},
		{"day 00", "start-date", "06/00", time.Time{}, []string{"MM/DD"}},
		{"day not in the month", "start-date", "06/31", time.Time{}, []string{"MM/DD"}},
		{"leap day in a common year", "start-date", "02/29", time.Date(2025, time.January, 10, 10, 0, 0, 0, time.UTC), []string{"MM/DD"}},
		{"leap day rolling over to a common year", "start-date", "02/29", time.Date(2028, time.March, 1, 10, 0, 0, 0, time.UTC), []string{"MM/DD"}},
		{"days below the range", "days", "1", time.Time{}, []string{"2", "7"}},
		{"days above the range", "days", "8", time.Time{}, []string{"2", "7"}},
		{"days zero", "days", "0", time.Time{}, []string{"2", "7"}},
		{"days negative", "days", "-3", time.Time{}, []string{"2", "7"}},
		{"days with a plus sign", "days", "+3", time.Time{}, []string{"2", "7"}},
		{"days as a decimal", "days", "3.0", time.Time{}, []string{"2", "7"}},
		{"days in full-width digits", "days", "３", time.Time{}, []string{"2", "7"}},
		{"days overflowing", "days", "99999999999999999999", time.Time{}, []string{"2", "7"}},
		{"days with a unit", "days", "3 days", time.Time{}, []string{"2", "7"}},
		{"duration zero", "duration", "0", time.Time{}, []string{"1", "32"}},
		{"duration above the range", "duration", "33", time.Time{}, []string{"1", "32"}},
		{"duration in exponent form", "duration", "1e1", time.Time{}, []string{"1", "32"}},
		{"duration in full-width digits", "duration", "３", time.Time{}, []string{"1", "32"}},
		{"duration overflowing", "duration", "18446744073709551617", time.Time{}, []string{"1", "32"}},
		{"time without a separator", "time", "19:00", time.Time{}, []string{"HH:MM"}},
		{"time with only a separator", "time", "-", time.Time{}, []string{"HH:MM"}},
		{"time with only a separator and spaces", "time", " - ", time.Time{}, []string{"HH:MM"}},
		{"time with two separators", "time", "19:00-20:00-21:00", time.Time{}, []string{"HH:MM"}},
		{"time with a doubled separator", "time", "19:00--21:00", time.Time{}, []string{"HH:MM"}},
		{"time with a wave dash", "time", "19:00〜21:00", time.Time{}, []string{"HH:MM"}},
		{"start hour 24", "time", "24:00-", time.Time{}, []string{"HH:MM"}},
		{"end minute 60", "time", "-21:60", time.Time{}, []string{"HH:MM"}},
		{"single digit minute", "time", "19:0-", time.Time{}, []string{"HH:MM"}},
		{"three digit hour", "time", "019:00-", time.Time{}, []string{"HH:MM"}},
		{"seconds", "time", "19:00:00-", time.Time{}, []string{"HH:MM"}},
		{"space inside a time", "time", "19 : 00-", time.Time{}, []string{"HH:MM"}},
		{"am/pm", "time", "7pm-9pm", time.Time{}, []string{"HH:MM"}},
		{"kanji", "time", "19時-21時", time.Time{}, []string{"HH:MM"}},
		{"full-width digits", "time", "１９:００-", time.Time{}, []string{"HH:MM"}},
		{"same start and end", "time", "19:00-19:00", time.Time{}, []string{"HH:MM"}},
		{"overnight", "time", "22:00-02:00", time.Time{}, []string{"HH:MM"}},
		{"end 00:00 only", "time", "-00:00", time.Time{}, []string{"HH:MM"}},
	}
	for _, locale := range []discordgo.Locale{discordgo.EnglishUS, discordgo.Japanese} {
		for _, tt := range tests {
			t.Run(string(locale)+"/"+tt.name, func(t *testing.T) {
				now := tt.now
				if now.IsZero() {
					now = pollNow(t)
				}
				fake := newGuildPollSession()

				if err := handleCreateModal(fake, createFormSubmission(t, locale, map[string]string{tt.field: tt.value}), now); err != nil {
					t.Fatalf("handleCreateModal returned unexpected error: %v", err)
				}

				assertCreateRejected(t, fake, "")
				content := fake.interactionRespondArg.Data.Content
				if word := labelWord(locale, tt.field); !strings.Contains(content, word) {
					t.Errorf("Content = %q, want it to name the field %q", content, word)
				}
				for _, format := range tt.format {
					if !strings.Contains(content, format) {
						t.Errorf("Content = %q, want it to show the correct format (%q)", content, format)
					}
				}
				if !utf8.ValidString(content) || utf8.RuneCountInString(content) > 2000 {
					t.Errorf("Content = %q, want it within Discord's message limit", content)
				}
			})
		}
	}
}

func TestHandleCreateModal_RejectionMessagesAreLocalized(t *testing.T) {
	values := map[string]string{"title": strings.Repeat("a", pollQuestionMaxLength+1), "start-date": "6/20", "days": "9", "duration": "0", "time": "21:00-19:00"}
	contents := map[discordgo.Locale]string{}
	for _, locale := range []discordgo.Locale{discordgo.EnglishUS, discordgo.Japanese, discordgo.French} {
		fake := newGuildPollSession()
		if err := handleCreateModal(fake, createFormSubmission(t, locale, values), pollNow(t)); err != nil {
			t.Fatalf("%s: handleCreateModal returned unexpected error: %v", locale, err)
		}
		assertCreateRejected(t, fake, "")
		contents[locale] = fake.interactionRespondArg.Data.Content
	}
	if contents[discordgo.EnglishUS] == contents[discordgo.Japanese] {
		t.Errorf("rejection %q is not localized", contents[discordgo.EnglishUS])
	}
	if contents[discordgo.French] != contents[discordgo.EnglishUS] {
		t.Errorf("French rejection = %q, want the English one %q", contents[discordgo.French], contents[discordgo.EnglishUS])
	}
	for _, locale := range []discordgo.Locale{discordgo.EnglishUS, discordgo.Japanese} {
		for _, word := range createFormLabelWords[locale] {
			if !strings.Contains(contents[locale], word) {
				t.Errorf("%s: rejection %q does not name the invalid field %q", locale, contents[locale], word)
			}
		}
	}
}

func TestHandleCreateModal_AcceptsLeapDayBeforeItPasses(t *testing.T) {
	now := time.Date(2028, time.February, 1, 10, 0, 0, 0, time.UTC)
	fake := newGuildPollSession()

	if err := handleCreateModal(fake, createFormSubmission(t, discordgo.EnglishUS, map[string]string{"start-date": "02/29", "days": "2"}), now); err != nil {
		t.Fatalf("handleCreateModal returned unexpected error: %v", err)
	}

	poll := postedPoll(t, fake)
	if len(poll.Answers) == 0 || poll.Answers[0].Media == nil || !strings.HasPrefix(poll.Answers[0].Media.Text, "02/29") {
		t.Errorf("Answers = %+v, want the first option on 02/29", poll.Answers)
	}
}

func TestHandleCreateModal_FailuresMatchPollCommand(t *testing.T) {
	tests := []struct {
		name  string
		setup func(*fakePollSession)
	}{
		{"initial response fails", func(f *fakePollSession) { f.interactionRespondErr = errors.New("respond failed") }},
		{"poll follow-up fails", func(f *fakePollSession) { f.requestWithBucketIDErr = errors.New("followup failed") }},
		{"poll follow-up has no message ID", func(f *fakePollSession) { f.requestWithBucketIDResult = []byte(`{"id":""}`) }},
		{"event creation fails", func(f *fakePollSession) { f.guildScheduledEventCreateErr = errors.New("event create failed") }},
		{"response edit fails", func(f *fakePollSession) { f.interactionResponseEditErr = errors.New("edit failed") }},
	}
	for _, locale := range []discordgo.Locale{discordgo.EnglishUS, discordgo.Japanese} {
		for _, tt := range tests {
			t.Run(string(locale)+"/"+tt.name, func(t *testing.T) {
				now := pollNow(t)
				viaCommand := newGuildPollSession()
				tt.setup(viaCommand)
				commandErr := nativePoll(viaCommand, newGuildInteraction(locale), now)
				viaForm := newGuildPollSession()
				tt.setup(viaForm)
				formErr := handleCreateModal(viaForm, createFormSubmission(t, locale, nil), now)

				if (formErr == nil) != (commandErr == nil) || (formErr != nil && formErr.Error() != commandErr.Error()) {
					t.Errorf("handleCreateModal error = %v, want the /poll one %v", formErr, commandErr)
				}
				if got, want := creationJSON(t, viaForm), creationJSON(t, viaCommand); got != want {
					t.Errorf("form creation = %s\nwant the /poll one %s", got, want)
				}
			})
		}
	}
}
