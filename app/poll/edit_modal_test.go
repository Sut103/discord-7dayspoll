package poll

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/bwmarrin/discordgo"
)

const (
	discordComponentTypeTextInput     = 4
	discordComponentTypeChannelSelect = 8
	discordComponentTypeLabel         = 18
	discordLabelMaxLength             = 45
	discordLabelDescriptionMaxLength  = 100
	discordModalMaxComponents         = 5
	legacyShownDigests                = "0123456789abcdef0123456789abcdef01234567"
	previousLabelFormShownDigests     = legacyShownDigests + "89abcdef"
)

var editModalFieldIDs = []string{"date", "start-time", "end-time", "voice-channel", "description"}

type shownModalField struct {
	Type        int             `json:"type"`
	Label       string          `json:"label"`
	Description string          `json:"description"`
	Component   json.RawMessage `json:"component"`
}

type shownModalInput struct {
	Type          int                      `json:"type"`
	CustomID      string                   `json:"custom_id"`
	Style         discordgo.TextInputStyle `json:"style"`
	Value         string                   `json:"value"`
	Required      *bool                    `json:"required"`
	MinLength     int                      `json:"min_length"`
	MaxLength     int                      `json:"max_length"`
	MinValues     *int                     `json:"min_values"`
	MaxValues     int                      `json:"max_values"`
	ChannelTypes  []discordgo.ChannelType  `json:"channel_types"`
	DefaultValues []struct {
		ID   string `json:"id"`
		Type string `json:"type"`
	} `json:"default_values"`
}

func (f shownModalField) input(t *testing.T) shownModalInput {
	t.Helper()
	var input shownModalInput
	if err := json.Unmarshal(f.Component, &input); err != nil {
		t.Fatalf("decode the component of %q: %v", f.Label, err)
	}
	return input
}

func (f shownModalField) rawInput(t *testing.T) map[string]any {
	t.Helper()
	var raw map[string]any
	if err := json.Unmarshal(f.Component, &raw); err != nil {
		t.Fatalf("decode the component of %q: %v", f.Label, err)
	}
	return raw
}

// Discord does not document whether it counts code points or UTF-16 units, so both must fit.
func withinDiscordLength(s string, limit int) bool {
	return utf8.ValidString(s) && utf8.RuneCountInString(s) <= limit && len(utf16.Encode([]rune(s))) <= limit
}

// Decoded from the JSON sent to Discord so that the checks cover what the API receives.
func shownModalFields(t *testing.T, fake *fakePollSession) (string, []shownModalField) {
	t.Helper()
	response := fake.interactionRespondArg
	if response == nil || response.Type != discordgo.InteractionResponseModal || response.Data == nil {
		t.Fatalf("response = %+v, want a modal", response)
	}
	body, err := json.Marshal(response.Data.Components)
	if err != nil {
		t.Fatalf("marshal the modal components: %v", err)
	}
	var fields []shownModalField
	if err := json.Unmarshal(body, &fields); err != nil {
		t.Fatalf("decode the modal components %s: %v", body, err)
	}
	for _, field := range fields {
		if field.Type != discordComponentTypeLabel {
			t.Fatalf("modal components %s, want only Label components", body)
		}
	}
	return response.Data.CustomID, fields
}

func shownModalFieldByID(t *testing.T, fake *fakePollSession, customID string) shownModalField {
	t.Helper()
	_, fields := shownModalFields(t, fake)
	for _, field := range fields {
		if field.input(t).CustomID == customID {
			return field
		}
	}
	t.Fatalf("the modal has no %q field", customID)
	return shownModalField{}
}

func shownModal(t *testing.T, fake *fakePollSession) (string, map[string]string) {
	t.Helper()
	customID, fields := shownModalFields(t, fake)
	values := map[string]string{}
	for _, field := range fields {
		input := field.input(t)
		switch input.Type {
		case discordComponentTypeChannelSelect:
			values[input.CustomID] = ""
			if len(input.DefaultValues) > 0 {
				values[input.CustomID] = input.DefaultValues[0].ID
			}
		default:
			values[input.CustomID] = input.Value
		}
	}
	return customID, values
}

func decodeModalSubmission(t *testing.T, customID string, components []any) discordgo.ModalSubmitInteractionData {
	t.Helper()
	body, err := json.Marshal(map[string]any{"custom_id": customID, "components": components})
	if err != nil {
		t.Fatalf("marshal the modal submission: %v", err)
	}
	var data discordgo.ModalSubmitInteractionData
	if err := json.Unmarshal(body, &data); err != nil {
		t.Fatalf("decode the modal submission %s: %v", body, err)
	}
	return data
}

func submittedLabels(ids []string, values map[string]string) []any {
	var labels []any
	for i, id := range ids {
		component := map[string]any{"type": discordComponentTypeTextInput, "id": 2*i + 2, "custom_id": id, "value": values[id]}
		if id == "voice-channel" {
			selected := []string{}
			if values[id] != "" {
				selected = []string{values[id]}
			}
			component = map[string]any{"type": discordComponentTypeChannelSelect, "id": 2*i + 2, "custom_id": id, "values": selected}
		}
		labels = append(labels, map[string]any{"type": discordComponentTypeLabel, "id": 2*i + 1, "component": component})
	}
	return labels
}

// Built as the JSON Discord sends, so the submission goes through discordgo's decoding.
func withModalComponents(t *testing.T, interaction *discordgo.Interaction, customID string, components []any) *discordgo.Interaction {
	t.Helper()
	interaction.Type = discordgo.InteractionModalSubmit
	interaction.Data = decodeModalSubmission(t, customID, components)
	return interaction
}

func withEditModalValues(t *testing.T, interaction *discordgo.Interaction, customID string, values map[string]string) *discordgo.Interaction {
	t.Helper()
	return withModalComponents(t, interaction, customID, submittedLabels(editModalFieldIDs, values))
}

func withLegacyEditModalValues(t *testing.T, interaction *discordgo.Interaction, customID string, values map[string]string) *discordgo.Interaction {
	t.Helper()
	var rows []any
	for _, id := range []string{"description", "location", "date", "start-time", "end-time"} {
		rows = append(rows, map[string]any{"type": 1, "components": []any{
			map[string]any{"type": discordComponentTypeTextInput, "custom_id": id, "value": values[id]},
		}})
	}
	return withModalComponents(t, interaction, customID, rows)
}

// The form shown before this layout: a text location and a combined start field beside the voice channel.
func withPreviousLabelFormValues(t *testing.T, interaction *discordgo.Interaction, customID string, values map[string]string) *discordgo.Interaction {
	t.Helper()
	return withModalComponents(t, interaction, customID,
		submittedLabels([]string{"description", "location", "voice-channel", "start", "end-time"}, values))
}

func editModalSubmission(t *testing.T, date, start, end string) *discordgo.Interaction {
	t.Helper()
	customID, values := openEditModal(t, newEditSession(), discordgo.EnglishUS)
	for field, value := range map[string]string{"date": date, "start-time": start, "end-time": end} {
		if value != "" {
			values[field] = value
		}
	}
	return withEditModalValues(t, inGuild(newCreatorInteraction()), customID, values)
}

func TestEditFromMessage_ModalIsBuiltFromLabels(t *testing.T) {
	type shownTexts struct {
		title        string
		labels       []string
		descriptions []string
	}
	shown := map[discordgo.Locale]shownTexts{}
	for _, locale := range []discordgo.Locale{discordgo.EnglishUS, discordgo.Japanese, discordgo.French} {
		fake := editSessionWith(textLocatedEvent("Shibuya Station"))
		openEditModal(t, fake, locale)
		_, fields := shownModalFields(t, fake)

		if len(fields) != len(editModalFieldIDs) || len(fields) > discordModalMaxComponents {
			t.Fatalf("%s: got %d top-level components, want %d within Discord's limit of %d", locale, len(fields), len(editModalFieldIDs), discordModalMaxComponents)
		}
		texts := shownTexts{title: fake.interactionRespondArg.Data.Title}
		for i, field := range fields {
			input := field.input(t)
			if input.CustomID != editModalFieldIDs[i] {
				t.Errorf("%s: field[%d] = %q, want %q", locale, i, input.CustomID, editModalFieldIDs[i])
			}
			if field.Label == "" || !withinDiscordLength(field.Label, discordLabelMaxLength) {
				t.Errorf("%s: label %q of %q is empty or over %d characters", locale, field.Label, input.CustomID, discordLabelMaxLength)
			}
			if !withinDiscordLength(field.Description, discordLabelDescriptionMaxLength) {
				t.Errorf("%s: description %q of %q is over %d characters", locale, field.Description, input.CustomID, discordLabelDescriptionMaxLength)
			}
			if _, has := field.rawInput(t)["label"]; has {
				t.Errorf("%s: the component of %q sets its own label, which Discord rejects inside a Label", locale, input.CustomID)
			}
			if input.Required == nil || *input.Required {
				t.Errorf("%s: %q required = %v, want explicitly optional", locale, input.CustomID, input.Required)
			}
			texts.labels = append(texts.labels, field.Label)
			texts.descriptions = append(texts.descriptions, field.Description)
		}
		shown[locale] = texts
	}

	english, japanese := shown[discordgo.EnglishUS], shown[discordgo.Japanese]
	if english.title == "" || english.title == japanese.title {
		t.Errorf("titles = %q (en) and %q (ja), want both set and localized", english.title, japanese.title)
	}
	for i := range english.labels {
		if english.labels[i] == japanese.labels[i] {
			t.Errorf("label %q is not localized", english.labels[i])
		}
		if english.descriptions[i] != "" && english.descriptions[i] == japanese.descriptions[i] {
			t.Errorf("description %q is not localized", english.descriptions[i])
		}
		if (english.descriptions[i] == "") != (japanese.descriptions[i] == "") {
			t.Errorf("descriptions %q (en) and %q (ja) differ in presence", english.descriptions[i], japanese.descriptions[i])
		}
	}
	if !reflect.DeepEqual(shown[discordgo.French], english) {
		t.Errorf("French texts = %+v, want the English ones %+v", shown[discordgo.French], english)
	}
}

func TestEditFromMessage_FieldsShowWhatToEnter(t *testing.T) {
	formats := map[string]string{"date": "MM/DD", "start-time": "HH:MM", "end-time": "HH:MM"}
	locationWords := map[discordgo.Locale]string{discordgo.EnglishUS: "Location", discordgo.Japanese: "開催場所"}
	for locale, locationWord := range locationWords {
		fake := editSessionWith(textLocatedEvent("Shibuya Station"))
		openEditModal(t, fake, locale)
		_, fields := shownModalFields(t, fake)

		for _, field := range fields {
			input := field.input(t)
			if format, ok := formats[input.CustomID]; ok && !strings.Contains(field.Label+field.Description, format) {
				t.Errorf("%s: %q label %q and description %q do not show %s", locale, input.CustomID, field.Label, field.Description, format)
			}
			if input.CustomID == "voice-channel" && !strings.Contains(field.Label, locationWord) {
				t.Errorf("%s: voice channel label %q does not say it is the location", locale, field.Label)
			}
			if input.Type == discordComponentTypeTextInput && input.CustomID != "description" && formats[input.CustomID] == "" {
				t.Errorf("%s: unexpected text input %q", locale, input.CustomID)
			}
		}
	}
}

func TestEditFromMessage_VoiceChannelSelect(t *testing.T) {
	fake := editSessionWith(voiceLinkedEvent(nil))
	openEditModal(t, fake, discordgo.EnglishUS)
	field := shownModalFieldByID(t, fake, "voice-channel")
	input := field.input(t)

	if input.Type != discordComponentTypeChannelSelect {
		t.Fatalf("voice channel field = %+v, want a channel select", input)
	}
	if !reflect.DeepEqual(input.ChannelTypes, []discordgo.ChannelType{discordgo.ChannelTypeGuildVoice}) {
		t.Errorf("channel_types = %v, want only voice channels", input.ChannelTypes)
	}
	if input.MinValues == nil || *input.MinValues != 0 || input.MaxValues != 1 {
		t.Errorf("min_values = %v, max_values = %d, want 0 and 1", input.MinValues, input.MaxValues)
	}
	raw := field.rawInput(t)
	if _, has := raw["disabled"]; has {
		t.Errorf("channel select %v includes disabled", raw)
	}
	if placeholder, has := raw["placeholder"]; has && placeholder == "" {
		t.Errorf("channel select %v includes an empty placeholder", raw)
	}
}

func TestEditFromMessage_VoiceChannelDescription(t *testing.T) {
	shownDescription := func(t *testing.T, event *discordgo.GuildScheduledEvent, locale discordgo.Locale, setup func(*fakePollSession)) string {
		t.Helper()
		fake := editSessionWith(event)
		if setup != nil {
			setup(fake)
		}
		openEditModal(t, fake, locale)
		return shownModalFieldByID(t, fake, "voice-channel").Description
	}
	locales := []discordgo.Locale{discordgo.EnglishUS, discordgo.Japanese}

	var generic []string
	for _, locale := range locales {
		generic = append(generic, shownDescription(t, voiceLinkedEvent(nil), locale, nil))
	}
	for i, description := range generic {
		if !strings.Contains(description, "/poll-edit") || !withinDiscordLength(description, discordLabelDescriptionMaxLength) {
			t.Errorf("%s: description %q does not point to /poll-edit within the limit", locales[i], description)
		}
	}

	t.Run("a text location is shown with /poll-edit", func(t *testing.T) {
		for i, locale := range locales {
			description := shownDescription(t, textLocatedEvent("  Shibuya Station "), locale, nil)
			if !strings.Contains(description, "Shibuya Station") || !strings.Contains(description, "/poll-edit") {
				t.Errorf("%s: description = %q, want the current location and /poll-edit", locale, description)
			}
			if description == generic[i] || !withinDiscordLength(description, discordLabelDescriptionMaxLength) {
				t.Errorf("%s: description = %q, want it to differ from the generic hint within the limit", locale, description)
			}
		}
	})

	for name, location := range map[string]string{
		"the poll message link":     pollMessageURL(),
		"80 characters":             strings.Repeat("x", 80),
		"100 full-width characters": strings.Repeat("あ", 100),
		"100 emoji":                 strings.Repeat("😀", 100),
	} {
		t.Run("a long text location is shortened: "+name, func(t *testing.T) {
			for _, locale := range locales {
				description := shownDescription(t, textLocatedEvent(location), locale, nil)
				if !withinDiscordLength(description, discordLabelDescriptionMaxLength) {
					t.Errorf("%s: description %q is over %d characters", locale, description, discordLabelDescriptionMaxLength)
				}
				if !strings.Contains(description, "/poll-edit") {
					t.Errorf("%s: description = %q, want /poll-edit kept", locale, description)
				}
			}
		})
	}

	otherCases := map[string]struct {
		event func() *discordgo.GuildScheduledEvent
		setup func(*fakePollSession)
	}{
		"a voice channel the invoker can join": {event: func() *discordgo.GuildScheduledEvent { return voiceLinkedEvent(nil) }},
		"a voice channel the invoker cannot view": {
			event: func() *discordgo.GuildScheduledEvent { return voiceLinkedEvent(nil) },
			setup: func(f *fakePollSession) {
				f.channelResults[testVoiceChannelID] = voiceChannel(testVoiceChannelID, memberDeny(testCreatorID, discordgo.PermissionViewChannel))
			},
		},
		"an empty text location":    {event: func() *discordgo.GuildScheduledEvent { return textLocatedEvent("") }},
		"a text location of spaces": {event: func() *discordgo.GuildScheduledEvent { return textLocatedEvent(" \u3000 ") }},
		"a stage channel": {event: func() *discordgo.GuildScheduledEvent {
			event := voiceLinkedEvent(nil)
			event.EntityType = discordgo.GuildScheduledEventEntityTypeStageInstance
			return event
		}},
	}
	for name, tt := range otherCases {
		t.Run(name+" shows only the /poll-edit hint", func(t *testing.T) {
			for i, locale := range locales {
				description := shownDescription(t, tt.event(), locale, tt.setup)
				if description != generic[i] {
					t.Errorf("%s: description = %q, want the generic hint %q", locale, description, generic[i])
				}
				if strings.Contains(description, testVoiceChannelID) {
					t.Errorf("%s: description %q reveals the channel", locale, description)
				}
			}
		})
	}
}

func TestEditFromMessage_ShownVoiceChannel(t *testing.T) {
	tests := []struct {
		name      string
		setup     func(*fakePollSession, *discordgo.Interaction)
		wantShown bool
	}{
		{name: "the invoker can join it", wantShown: true},
		{
			name: "only the bot cannot join it",
			setup: func(f *fakePollSession, _ *discordgo.Interaction) {
				f.channelResults[testVoiceChannelID] = voiceChannel(testVoiceChannelID, memberDeny(testBotUserID, voiceChannelAccess))
			},
			wantShown: true,
		},
		{
			name: "the invoker cannot view it",
			setup: func(f *fakePollSession, _ *discordgo.Interaction) {
				f.channelResults[testVoiceChannelID] = voiceChannel(testVoiceChannelID, memberDeny(testCreatorID, discordgo.PermissionViewChannel))
			},
		},
		{
			name: "the invoker cannot connect",
			setup: func(f *fakePollSession, _ *discordgo.Interaction) {
				f.channelResults[testVoiceChannelID] = voiceChannel(testVoiceChannelID, memberDeny(testCreatorID, discordgo.PermissionVoiceConnect))
			},
		},
		{
			name: "the invoker is timed out",
			setup: func(_ *fakePollSession, interaction *discordgo.Interaction) {
				until := time.Now().Add(time.Hour)
				interaction.Member.CommunicationDisabledUntil = &until
			},
		},
		{
			name: "the channel was deleted",
			setup: func(f *fakePollSession, _ *discordgo.Interaction) {
				delete(f.channelResults, testVoiceChannelID)
			},
		},
		{
			name: "the bot cannot see the channel",
			setup: func(f *fakePollSession, _ *discordgo.Interaction) {
				f.channelErrs = map[string]error{testVoiceChannelID: restError(http.StatusForbidden, discordgo.ErrCodeMissingAccess, "Missing Access")}
			},
		},
		{
			name: "the channel cannot be fetched",
			setup: func(f *fakePollSession, _ *discordgo.Interaction) {
				f.channelErrs = map[string]error{testVoiceChannelID: errors.New("discord unavailable")}
			},
		},
		{
			name: "the guild cannot be fetched",
			setup: func(f *fakePollSession, _ *discordgo.Interaction) {
				f.guildErr = errors.New("discord unavailable")
			},
		},
		{
			name: "a channel of another server",
			setup: func(f *fakePollSession, _ *discordgo.Interaction) {
				f.channelResults[testVoiceChannelID].GuildID = "999999999999999999"
			},
		},
		{
			name: "a stage channel",
			setup: func(f *fakePollSession, _ *discordgo.Interaction) {
				f.channelResults[testVoiceChannelID].Type = discordgo.ChannelTypeGuildStageVoice
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := editSessionWith(voiceLinkedEvent(timePtr(editCurrentEnd)))
			interaction := withEditMessageCommandData(inGuild(newCreatorInteraction()), newDeletablePollMessage())
			if tt.setup != nil {
				tt.setup(fake, interaction)
			}

			if err := HandleCommand(fake, interaction, testBotUser); err != nil {
				t.Fatalf("HandleCommand returned unexpected error: %v", err)
			}

			_, values := shownModal(t, fake)
			want := ""
			if tt.wantShown {
				want = testVoiceChannelID
			}
			if values["voice-channel"] != want {
				t.Errorf("voice channel shown = %q, want %q", values["voice-channel"], want)
			}
		})
	}

	t.Run("an event at a text location does not look up channels", func(t *testing.T) {
		fake := editSessionWith(textLocatedEvent("Shibuya Station"))
		openEditModal(t, fake, discordgo.EnglishUS)

		_, values := shownModal(t, fake)
		if values["voice-channel"] != "" {
			t.Errorf("voice channel shown = %q, want none", values["voice-channel"])
		}
	})
}

func TestEditFromMessage_ShowsTheModalWhenTheVoiceChannelCheckHangs(t *testing.T) {
	fake := editSessionWith(voiceLinkedEvent(timePtr(editCurrentEnd)))
	release := make(chan struct{})
	t.Cleanup(func() { close(release) })
	fake.channelFn = func(string) (*discordgo.Channel, error) {
		<-release
		return nil, errors.New("too late")
	}
	interaction := withEditMessageCommandData(inGuild(newCreatorInteraction()), newDeletablePollMessage())

	started := time.Now()
	if err := HandleCommand(fake, interaction, testBotUser); err != nil {
		t.Fatalf("HandleCommand returned unexpected error: %v", err)
	}

	if elapsed := time.Since(started); elapsed > 2500*time.Millisecond {
		t.Errorf("the modal took %v, want it well within Discord's 3-second window", elapsed)
	}
	_, values := shownModal(t, fake)
	if values["voice-channel"] != "" || values["date"] != "12/10" || values["start-time"] != "00:00" {
		t.Errorf("values = %v, want the modal without a voice channel selected", values)
	}
}

func TestEditFromMessage_SkipsTheVoiceChannelCheckPastItsDeadline(t *testing.T) {
	fake := editSessionWith(voiceLinkedEvent(timePtr(editCurrentEnd)))
	interaction := withEditMessageCommandData(inGuild(newCreatorInteraction()), newDeletablePollMessage())

	if err := handleCommand(fake, interaction, testBotUser, time.Now().Add(-shownVoiceChannelTimeBudget-time.Millisecond)); err != nil {
		t.Fatalf("handleCommand returned unexpected error: %v", err)
	}

	if want := []string{"GuildScheduledEvents", "InteractionRespond"}; !reflect.DeepEqual(fake.calls, want) {
		t.Errorf("calls = %v, want %v without a voice channel lookup", fake.calls, want)
	}
	if _, values := shownModal(t, fake); values["voice-channel"] != "" {
		t.Errorf("voice channel shown = %q, want none", values["voice-channel"])
	}
}

func TestHandleEditModal_VoiceChannel(t *testing.T) {
	i18n := GetI18n(discordgo.EnglishUS)
	submit := func(t *testing.T, fake *fakePollSession, customID string, values map[string]string) {
		t.Helper()
		runModalEdit(t, fake, withEditModalValues(t, inGuild(newCreatorInteraction()), customID, values), editNow)
	}
	onlyDescription := discordgo.GuildScheduledEventParams{Description: "Bring snacks\n\n" + enFooter()}

	t.Run("text to a voice channel", func(t *testing.T) {
		fake := editSessionWith(textLocatedEvent("Shibuya Station"))
		customID, values := openEditModal(t, fake, discordgo.EnglishUS)
		values["voice-channel"] = testVoiceChannelID

		submit(t, fake, customID, values)

		want := discordgo.GuildScheduledEventParams{EntityType: discordgo.GuildScheduledEventEntityTypeVoice, ChannelID: testVoiceChannelID}
		if got := onlyEditParams(t, fake); !reflect.DeepEqual(got, want) {
			t.Errorf("params = %+v, want %+v", got, want)
		}
		if got, want := editedContent(t, fake), successWith(i18n, "Location: <#"+testVoiceChannelID+">"); got != want {
			t.Errorf("content = %q, want %q", got, want)
		}
		mentions := fake.interactionResponseEditData.AllowedMentions
		if mentions == nil || len(mentions.Parse) != 0 || len(mentions.Users) != 0 || len(mentions.Roles) != 0 {
			t.Errorf("AllowedMentions = %+v, want no mentions", mentions)
		}
	})

	t.Run("a voice channel to another voice channel without an end time", func(t *testing.T) {
		fake := editSessionWith(voiceLinkedEvent(nil))
		customID, values := openEditModal(t, fake, discordgo.EnglishUS)
		if values["voice-channel"] != testVoiceChannelID {
			t.Fatalf("voice channel shown = %q, want %q", values["voice-channel"], testVoiceChannelID)
		}
		values["voice-channel"] = testOtherVoiceChannelID

		submit(t, fake, customID, values)

		want := discordgo.GuildScheduledEventParams{EntityType: discordgo.GuildScheduledEventEntityTypeVoice, ChannelID: testOtherVoiceChannelID}
		if got := onlyEditParams(t, fake); !reflect.DeepEqual(got, want) {
			t.Errorf("params = %+v, want %+v", got, want)
		}
	})

	t.Run("a voice channel and a description at once keep a single poll link", func(t *testing.T) {
		event := textLocatedEvent("Shibuya Station")
		event.Description = "Old text\n\n" + enFooter()
		fake := editSessionWith(event)
		customID, values := openEditModal(t, fake, discordgo.EnglishUS)
		values["voice-channel"] = testVoiceChannelID
		values["description"] = "New text\n\n" + enFooter()

		submit(t, fake, customID, values)

		got := onlyEditParams(t, fake)
		if got.ChannelID != testVoiceChannelID || got.Description != "New text\n\n"+enFooter() {
			t.Errorf("params = %+v, want the voice channel and one poll link", got)
		}
		want := successWith(i18n, i18n.PollEditChangedDescription, "Location: <#"+testVoiceChannelID+">")
		if content := editedContent(t, fake); content != want {
			t.Errorf("content = %q, want %q", content, want)
		}
		edited := voiceBotEvent(testEventID, got.ChannelID)
		edited.Description = got.Description
		thisPoll := []pollMessageRef{{channelID: testPollChannelID, messageID: testPollMessageID}}
		if refs := candidatePollMessageRefs(edited, testGuildID); !reflect.DeepEqual(refs, thisPoll) {
			t.Errorf("refs = %+v, want the edited event to stay linked to %+v", refs, thisPoll)
		}
	})

	t.Run("the shown voice channel left as is keeps the location", func(t *testing.T) {
		fake := editSessionWith(voiceLinkedEvent(nil))
		customID, values := openEditModal(t, fake, discordgo.EnglishUS)
		values["description"] = "Bring snacks"

		submit(t, fake, customID, values)

		if got := onlyEditParams(t, fake); !reflect.DeepEqual(got, onlyDescription) {
			t.Errorf("params = %+v, want %+v", got, onlyDescription)
		}
	})

	t.Run("a deselected voice channel keeps the location", func(t *testing.T) {
		fake := editSessionWith(voiceLinkedEvent(nil))
		customID, values := openEditModal(t, fake, discordgo.EnglishUS)
		values["voice-channel"] = ""
		values["description"] = "Bring snacks"

		submit(t, fake, customID, values)

		if got := onlyEditParams(t, fake); !reflect.DeepEqual(got, onlyDescription) {
			t.Errorf("params = %+v, want %+v", got, onlyDescription)
		}
	})

	t.Run("a voice channel left out of the submission keeps the location", func(t *testing.T) {
		fake := editSessionWith(voiceLinkedEvent(nil))
		customID, values := openEditModal(t, fake, discordgo.EnglishUS)
		values["description"] = "Bring snacks"
		interaction := withModalComponents(t, inGuild(newCreatorInteraction()), customID,
			submittedLabels([]string{"date", "start-time", "end-time", "description"}, values))

		runModalEdit(t, fake, interaction, editNow)

		if got := onlyEditParams(t, fake); !reflect.DeepEqual(got, onlyDescription) {
			t.Errorf("params = %+v, want %+v", got, onlyDescription)
		}
	})

	t.Run("only deselecting the voice channel changes nothing", func(t *testing.T) {
		fake := editSessionWith(voiceLinkedEvent(nil))
		customID, values := openEditModal(t, fake, discordgo.EnglishUS)
		values["voice-channel"] = ""

		submit(t, fake, customID, values)

		assertNotEdited(t, fake)
		assertDeferredRejection(t, fake, i18n.PollEditNothingToChange)
	})

	t.Run("a text location is kept when other fields change", func(t *testing.T) {
		fake := editSessionWith(textLocatedEvent("Shibuya Station"))
		customID, values := openEditModal(t, fake, discordgo.EnglishUS)
		values["description"] = "Bring snacks"

		submit(t, fake, customID, values)

		if got := onlyEditParams(t, fake); !reflect.DeepEqual(got, onlyDescription) {
			t.Errorf("params = %+v, want %+v", got, onlyDescription)
		}
	})

	t.Run("a voice channel changed by someone else while the modal was open is kept", func(t *testing.T) {
		fake := editSessionWith(voiceLinkedEvent(nil))
		customID, values := openEditModal(t, fake, discordgo.EnglishUS)
		moved := voiceLinkedEvent(nil)
		moved.ChannelID = testOtherVoiceChannelID
		fake.guildScheduledEventsResult = []*discordgo.GuildScheduledEvent{moved}
		values["description"] = "Bring snacks"

		submit(t, fake, customID, values)

		if got := onlyEditParams(t, fake); !reflect.DeepEqual(got, onlyDescription) {
			t.Errorf("params = %+v, want only the description %+v", got, onlyDescription)
		}
	})

	t.Run("a voice channel the invoker lost access to can be replaced", func(t *testing.T) {
		fake := editSessionWith(voiceLinkedEvent(timePtr(editCurrentEnd)))
		fake.channelResults[testVoiceChannelID] = voiceChannel(testVoiceChannelID, memberDeny(testCreatorID, discordgo.PermissionViewChannel))
		customID, values := openEditModal(t, fake, discordgo.EnglishUS)
		if values["voice-channel"] != "" {
			t.Fatalf("voice channel shown = %q, want none", values["voice-channel"])
		}
		values["voice-channel"] = testOtherVoiceChannelID

		submit(t, fake, customID, values)

		if got := onlyEditParams(t, fake); got.ChannelID != testOtherVoiceChannelID {
			t.Errorf("params = %+v, want the other voice channel", got)
		}
	})

	t.Run("a voice channel the invoker lost access to is not kept", func(t *testing.T) {
		fake := editSessionWith(voiceLinkedEvent(timePtr(editCurrentEnd)))
		fake.channelResults[testVoiceChannelID] = voiceChannel(testVoiceChannelID, memberDeny(testCreatorID, discordgo.PermissionVoiceConnect))
		customID, values := openEditModal(t, fake, discordgo.EnglishUS)
		values["description"] = "Bring snacks"

		submit(t, fake, customID, values)

		assertNotEdited(t, fake)
		assertEditNotice(t, fake, i18n.PollEditVoiceChannelNoAccess)
	})

	t.Run("a deleted voice channel can be replaced", func(t *testing.T) {
		fake := editSessionWith(voiceLinkedEvent(nil))
		delete(fake.channelResults, testVoiceChannelID)
		customID, values := openEditModal(t, fake, discordgo.EnglishUS)
		values["voice-channel"] = testOtherVoiceChannelID

		submit(t, fake, customID, values)

		if got := onlyEditParams(t, fake); got.ChannelID != testOtherVoiceChannelID {
			t.Errorf("params = %+v, want the other voice channel", got)
		}
	})

	t.Run("a value that is not a channel ID", func(t *testing.T) {
		fake := editSessionWith(textLocatedEvent("Shibuya Station"))
		customID, values := openEditModal(t, fake, discordgo.EnglishUS)
		values["voice-channel"] = "../guilds/" + testGuildID

		submit(t, fake, customID, values)

		assertNotEdited(t, fake)
		for _, call := range fake.calls {
			if call == "Channel" {
				t.Errorf("calls = %v, want no channel lookup for a malformed ID", fake.calls)
			}
		}
		assertEditNotice(t, fake, i18n.PollEditVoiceChannelUnavailable)
	})

	t.Run("a bystander submitting a crafted voice channel", func(t *testing.T) {
		fake := editSessionWith(textLocatedEvent("Shibuya Station"))
		customID, values := openEditModal(t, fake, discordgo.EnglishUS)
		values["voice-channel"] = testVoiceChannelID

		runModalEdit(t, fake, withEditModalValues(t, inGuild(newBystanderInteraction()), customID, values), editNow)

		if !reflect.DeepEqual(fake.calls, editPermissionRejectedCalls) {
			t.Fatalf("calls = %v, want %v", fake.calls, editPermissionRejectedCalls)
		}
		assertDeferredRejection(t, fake, i18n.PollEditNoPermission)
	})
}

func TestHandleEditModal_VoiceChannelChecksMatchPollEdit(t *testing.T) {
	i18n := GetI18n(discordgo.EnglishUS)
	tests := []struct {
		name  string
		setup func(*fakePollSession)
		want  string
	}{
		{"the invoker and the bot can join", nil, ""},
		{"the invoker cannot view it", func(f *fakePollSession) {
			f.channelResults[testOtherVoiceChannelID] = voiceChannel(testOtherVoiceChannelID, memberDeny(testCreatorID, discordgo.PermissionViewChannel))
		}, i18n.PollEditVoiceChannelUnavailable},
		{"the invoker cannot connect", func(f *fakePollSession) {
			f.channelResults[testOtherVoiceChannelID] = voiceChannel(testOtherVoiceChannelID, memberDeny(testCreatorID, discordgo.PermissionVoiceConnect))
		}, i18n.PollEditVoiceChannelUnavailable},
		{"the channel does not exist", func(f *fakePollSession) {
			delete(f.channelResults, testOtherVoiceChannelID)
		}, i18n.PollEditVoiceChannelUnavailable},
		{"a channel of another server", func(f *fakePollSession) {
			f.channelResults[testOtherVoiceChannelID].GuildID = "999999999999999999"
		}, i18n.PollEditVoiceChannelUnavailable},
		{"a text channel", func(f *fakePollSession) {
			f.channelResults[testOtherVoiceChannelID].Type = discordgo.ChannelTypeGuildText
		}, i18n.PollEditVoiceChannelUnavailable},
		{"the bot cannot connect", func(f *fakePollSession) {
			f.channelResults[testOtherVoiceChannelID] = voiceChannel(testOtherVoiceChannelID, memberDeny(testBotUserID, discordgo.PermissionVoiceConnect))
		}, i18n.PollEditBotVoicePermission},
		{"the channel cannot be fetched", func(f *fakePollSession) {
			f.channelErrs = map[string]error{testOtherVoiceChannelID: errors.New("discord unavailable")}
		}, i18n.PollEditFailed},
	}
	outcome := func(t *testing.T, fake *fakePollSession) string {
		t.Helper()
		content := editedContent(t, fake)
		if len(fake.guildScheduledEventEdits) == 1 && fake.guildScheduledEventEdits[0].params.ChannelID == testOtherVoiceChannelID {
			return "edited"
		}
		if reasons := noticeReasons(content); len(reasons) == 1 {
			return reasons[0]
		}
		return content
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			slash := editSessionWith(scheduledLinkedEvent())
			if tt.setup != nil {
				tt.setup(slash)
			}
			runSlashEdit(t, slash, slashEdit(channelOption("voice-channel", testOtherVoiceChannelID)))

			modal := editSessionWith(scheduledLinkedEvent())
			customID, values := openEditModal(t, modal, discordgo.EnglishUS)
			if tt.setup != nil {
				tt.setup(modal)
			}
			values["voice-channel"] = testOtherVoiceChannelID
			runModalEdit(t, modal, withEditModalValues(t, inGuild(newCreatorInteraction()), customID, values), editNow)

			want := tt.want
			if want == "" {
				want = "edited"
			}
			if got := outcome(t, slash); got != want {
				t.Errorf("/poll-edit outcome = %q, want %q", got, want)
			}
			if got := outcome(t, modal); got != want {
				t.Errorf("Edit Event outcome = %q, want %q", got, want)
			}
		})
	}
}

func TestHandleEditModal_ScheduleFields(t *testing.T) {
	i18n := GetI18n(discordgo.EnglishUS)
	submit := func(t *testing.T, fake *fakePollSession, customID string, values map[string]string) {
		t.Helper()
		runModalEdit(t, fake, withEditModalValues(t, inGuild(newCreatorInteraction()), customID, values), editNow)
	}

	for name, written := range map[string]map[string]string{
		"the shown values written differently": {"date": " 12/10 ", "start-time": "0:00", "end-time": " 23:59"},
		"only spaces":                          {"date": "   ", "start-time": " ", "end-time": "\u3000"},
	} {
		t.Run(name+" change nothing", func(t *testing.T) {
			fake := editSessionWith(scheduledLinkedEvent())
			customID, values := openEditModal(t, fake, discordgo.EnglishUS)
			for field, value := range written {
				values[field] = value
			}

			submit(t, fake, customID, values)

			assertNotEdited(t, fake)
			assertDeferredRejection(t, fake, i18n.PollEditNothingToChange)
		})
	}

	t.Run("spaces in the schedule fields keep the schedule when the description changes", func(t *testing.T) {
		fake := editSessionWith(scheduledLinkedEvent())
		customID, values := openEditModal(t, fake, discordgo.EnglishUS)
		values["date"], values["start-time"], values["end-time"] = " ", " ", " "
		values["description"] = "Bring snacks"

		submit(t, fake, customID, values)

		want := discordgo.GuildScheduledEventParams{Description: "Bring snacks\n\n" + enFooter()}
		if got := onlyEditParams(t, fake); !reflect.DeepEqual(got, want) {
			t.Errorf("params = %+v, want %+v", got, want)
		}
	})

	moved := func() *discordgo.GuildScheduledEvent {
		event := scheduledLinkedEvent()
		event.ScheduledStartTime = time.Date(2026, time.December, 15, 19, 0, 0, 0, time.UTC)
		event.ScheduledEndTime = timePtr(time.Date(2026, time.December, 15, 21, 0, 0, 0, time.UTC))
		return event
	}

	t.Run("only the start time changed keeps a date and an end moved meanwhile", func(t *testing.T) {
		fake := editSessionWith(scheduledLinkedEvent())
		customID, values := openEditModal(t, fake, discordgo.EnglishUS)
		fake.guildScheduledEventsResult = []*discordgo.GuildScheduledEvent{moved()}
		values["start-time"] = "10:00"

		submit(t, fake, customID, values)

		assertEventEdited(t, fake,
			time.Date(2026, time.December, 15, 10, 0, 0, 0, time.UTC),
			time.Date(2026, time.December, 15, 21, 0, 0, 0, time.UTC))
	})

	t.Run("only the date changed keeps times moved meanwhile", func(t *testing.T) {
		fake := editSessionWith(scheduledLinkedEvent())
		customID, values := openEditModal(t, fake, discordgo.EnglishUS)
		fake.guildScheduledEventsResult = []*discordgo.GuildScheduledEvent{moved()}
		values["date"] = "12/20"

		submit(t, fake, customID, values)

		assertEventEdited(t, fake,
			time.Date(2026, time.December, 20, 19, 0, 0, 0, time.UTC),
			time.Date(2026, time.December, 20, 21, 0, 0, 0, time.UTC))
	})

	t.Run("only the end time changed keeps a start moved meanwhile", func(t *testing.T) {
		fake := editSessionWith(scheduledLinkedEvent())
		customID, values := openEditModal(t, fake, discordgo.EnglishUS)
		fake.guildScheduledEventsResult = []*discordgo.GuildScheduledEvent{moved()}
		values["end-time"] = "22:00"

		submit(t, fake, customID, values)

		assertEventEdited(t, fake,
			time.Date(2026, time.December, 15, 19, 0, 0, 0, time.UTC),
			time.Date(2026, time.December, 15, 22, 0, 0, 0, time.UTC))
	})
}

func TestHandleEditModal_ScheduleMatchesPollEdit(t *testing.T) {
	tests := []struct {
		name             string
		date, start, end string
	}{
		{name: "a full schedule", date: "12/20", start: "19:00", end: "21:00"},
		{name: "a single-digit hour", start: "9:30"},
		{name: "spaces around the values", date: " 12/20 ", start: " 19:00", end: "21:00 "},
		{name: "a date before today", date: "11/30"},
		{name: "today", date: "12/01", start: "19:00", end: "21:00"},
		{name: "a leap day", date: "02/29"},
		{name: "a date with dashes", date: "12-20"},
		{name: "a single-digit month", date: "1/05"},
		{name: "a date with a year", date: "2026/12/20"},
		{name: "a date that does not exist", date: "11/31"},
		{name: "a date and a time in the date field", date: "12/20 19:00"},
		{name: "an hour out of range", start: "24:00"},
		{name: "a 12-hour time", start: "7pm"},
		{name: "a minute out of range", end: "21:60"},
		{name: "a start after the end", date: "12/20", start: "21:00", end: "19:00"},
		{name: "a start equal to the end", date: "12/20", start: "19:00", end: "19:00"},
		{name: "a start after the kept end", end: "00:00"},
		{name: "a start in the past", date: "12/01", start: "11:00", end: "13:00"},
		{name: "a start right now", date: "12/01", start: "12:00", end: "13:00"},
	}
	i18n := GetI18n(discordgo.EnglishUS)
	// The form names the field of a malformed value, where /poll-edit gives one message for any of them.
	asPollEditReason := strings.NewReplacer(
		i18n.PollEditDateInvalid, i18n.PollEditInvalidFormat,
		i18n.PollEditStartTimeInvalid, i18n.PollEditInvalidFormat,
		i18n.PollEditEndTimeInvalid, i18n.PollEditInvalidFormat,
	)
	outcome := func(fake *fakePollSession) string {
		content := *fake.interactionResponseEditData.Content
		if reasons := noticeReasons(content); len(reasons) > 0 {
			return asPollEditReason.Replace(reasons[0])
		}
		if len(fake.guildScheduledEventEdits) != 1 {
			return content
		}
		params := fake.guildScheduledEventEdits[0].params
		return fmt.Sprintf("%v %v %s", params.ScheduledStartTime, params.ScheduledEndTime, content)
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			slash := editSessionWith(scheduledLinkedEvent())
			var options []*discordgo.ApplicationCommandInteractionDataOption
			for _, option := range []struct{ name, value string }{{"date", tt.date}, {"start-time", tt.start}, {"end-time", tt.end}} {
				if option.value != "" {
					options = append(options, stringOption(option.name, option.value))
				}
			}
			runSlashEdit(t, slash, slashEdit(options...))

			modal := editSessionWith(scheduledLinkedEvent())
			runModalEdit(t, modal, editModalSubmission(t, tt.date, tt.start, tt.end), editNow)

			if got, want := outcome(modal), outcome(slash); got != want {
				t.Errorf("Edit Event outcome = %q, want the /poll-edit outcome %q", got, want)
			}
		})
	}
}

func TestHandleEditModal_DescriptionLengthIncludesThePollLink(t *testing.T) {
	i18n := GetI18n(discordgo.EnglishUS)
	limit := descriptionTextMaxLength(enFooter())
	for _, tt := range []struct {
		name   string
		length int
		edited bool
	}{
		{"at the limit", limit, true},
		{"over the limit", limit + 1, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			fake := editSessionWith(scheduledLinkedEvent())
			customID, values := openEditModal(t, fake, discordgo.EnglishUS)
			values["description"] = strings.Repeat("あ", tt.length)

			runModalEdit(t, fake, withEditModalValues(t, inGuild(newCreatorInteraction()), customID, values), editNow)

			if !tt.edited {
				assertNotEdited(t, fake)
				assertEditNotice(t, fake, fmt.Sprintf(i18n.PollEditDescriptionTooLong, limit))
				return
			}
			if got := onlyEditParams(t, fake).Description; got != values["description"]+"\n\n"+enFooter() {
				t.Errorf("Description = %q, want the text followed by the poll link", got)
			}
		})
	}
}

func TestHandleEditModal_SendsEveryChangeInOneRequest(t *testing.T) {
	i18n := GetI18n(discordgo.EnglishUS)
	fill := func(values map[string]string) {
		values["date"], values["start-time"], values["end-time"] = "12/20", "19:00", "21:00"
		values["voice-channel"] = testOtherVoiceChannelID
		values["description"] = "Bring snacks"
	}

	t.Run("succeeds", func(t *testing.T) {
		fake := editSessionWith(voiceLinkedEvent(nil))
		customID, values := openEditModal(t, fake, discordgo.EnglishUS)
		fill(values)

		runModalEdit(t, fake, withEditModalValues(t, inGuild(newCreatorInteraction()), customID, values), editNow)

		got := onlyEditParams(t, fake)
		if want := time.Date(2026, time.December, 20, 19, 0, 0, 0, time.UTC); got.ScheduledStartTime == nil || !got.ScheduledStartTime.Equal(want) {
			t.Errorf("ScheduledStartTime = %v, want %v", got.ScheduledStartTime, want)
		}
		if want := time.Date(2026, time.December, 20, 21, 0, 0, 0, time.UTC); got.ScheduledEndTime == nil || !got.ScheduledEndTime.Equal(want) {
			t.Errorf("ScheduledEndTime = %v, want %v", got.ScheduledEndTime, want)
		}
		got.ScheduledStartTime, got.ScheduledEndTime = nil, nil
		want := discordgo.GuildScheduledEventParams{
			Description: "Bring snacks\n\n" + enFooter(),
			EntityType:  discordgo.GuildScheduledEventEntityTypeVoice,
			ChannelID:   testOtherVoiceChannelID,
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("params = %+v, want %+v", got, want)
		}
	})

	t.Run("fails as a whole", func(t *testing.T) {
		fake := editSessionWith(voiceLinkedEvent(nil))
		fake.guildScheduledEventEditErr = errors.New("discord unavailable")
		customID, values := openEditModal(t, fake, discordgo.EnglishUS)
		fill(values)

		runModalEdit(t, fake, withEditModalValues(t, inGuild(newCreatorInteraction()), customID, values), editNow)

		edits := 0
		for _, call := range fake.calls {
			if call == "GuildScheduledEventEdit" {
				edits++
			}
		}
		if edits != 1 {
			t.Errorf("calls = %v, want exactly one edit request", fake.calls)
		}
		assertEditNotice(t, fake, i18n.PollEditFailed)
	})
}

func TestHandleEditModal_LegacyForm(t *testing.T) {
	reopenHint := map[discordgo.Locale]string{discordgo.EnglishUS: "Edit Event", discordgo.Japanese: "イベントを編集"}
	tests := []struct {
		name   string
		submit func(t *testing.T, interaction *discordgo.Interaction) *discordgo.Interaction
	}{
		{"action rows with the shown values", func(t *testing.T, interaction *discordgo.Interaction) *discordgo.Interaction {
			return withLegacyEditModalValues(t, interaction, "poll-edit:"+testPollMessageID+":"+legacyShownDigests,
				map[string]string{"date": "12/20", "start-time": "19:00", "end-time": "21:00"})
		}},
		{"action rows without the shown values", func(t *testing.T, interaction *discordgo.Interaction) *discordgo.Interaction {
			return withLegacyEditModalValues(t, interaction, "poll-edit:"+testPollMessageID,
				map[string]string{"date": "12/20", "start-time": "19:00", "end-time": "21:00"})
		}},
		{"labels with a text location and a combined start", func(t *testing.T, interaction *discordgo.Interaction) *discordgo.Interaction {
			return withPreviousLabelFormValues(t, interaction, "poll-edit:"+testPollMessageID+":"+previousLabelFormShownDigests,
				map[string]string{"description": "New text", "location": "Shibuya Station", "start": "12/20 19:00", "end-time": "21:00"})
		}},
		{"labels with only a voice channel chosen", func(t *testing.T, interaction *discordgo.Interaction) *discordgo.Interaction {
			return withPreviousLabelFormValues(t, interaction, "poll-edit:"+testPollMessageID+":"+previousLabelFormShownDigests,
				map[string]string{"voice-channel": testOtherVoiceChannelID})
		}},
		{"current field names under an old custom ID", func(t *testing.T, interaction *discordgo.Interaction) *discordgo.Interaction {
			return withEditModalValues(t, interaction, "poll-edit:"+testPollMessageID+":"+previousLabelFormShownDigests,
				map[string]string{"date": "12/20", "start-time": "19:00", "end-time": "21:00", "description": "New text"})
		}},
	}
	for _, tt := range tests {
		for locale, hint := range reopenHint {
			t.Run(tt.name+"/"+string(locale), func(t *testing.T) {
				fake := editSessionWith(scheduledLinkedEvent())
				interaction := tt.submit(t, inGuild(newCreatorInteraction()))
				interaction.Locale = locale

				runModalEdit(t, fake, interaction, editNow)

				assertNotEdited(t, fake)
				i18n := GetI18n(locale)
				content := editedContent(t, fake)
				if !strings.Contains(content, hint) || content == i18n.PollEditNothingToChange || content == i18n.PollEditInvalidFormat {
					t.Errorf("content = %q, want a request to open %q again", content, hint)
				}
			})
		}

		t.Run(tt.name+"/a bystander", func(t *testing.T) {
			fake := editSessionWith(scheduledLinkedEvent())
			interaction := tt.submit(t, inGuild(newBystanderInteraction()))

			runModalEdit(t, fake, interaction, editNow)

			if !reflect.DeepEqual(fake.calls, editPermissionRejectedCalls) {
				t.Fatalf("calls = %v, want %v", fake.calls, editPermissionRejectedCalls)
			}
			assertDeferredRejection(t, fake, GetI18n(discordgo.EnglishUS).PollEditNoPermission)
		})
	}
}
