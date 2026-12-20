package poll

import (
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"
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
)

var editModalFieldIDs = []string{"description", "location", "voice-channel", "start", "end-time"}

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

// Built as the JSON Discord sends, so the submission goes through discordgo's decoding.
func withEditModalValues(t *testing.T, interaction *discordgo.Interaction, customID string, values map[string]string) *discordgo.Interaction {
	t.Helper()
	var labels []any
	for i, id := range editModalFieldIDs {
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
	interaction.Type = discordgo.InteractionModalSubmit
	interaction.Data = decodeModalSubmission(t, customID, labels)
	return interaction
}

func withLegacyEditModalValues(t *testing.T, interaction *discordgo.Interaction, customID string, values map[string]string) *discordgo.Interaction {
	t.Helper()
	var rows []any
	for _, id := range []string{"description", "location", "date", "start-time", "end-time"} {
		rows = append(rows, map[string]any{"type": 1, "components": []any{
			map[string]any{"type": discordComponentTypeTextInput, "custom_id": id, "value": values[id]},
		}})
	}
	interaction.Type = discordgo.InteractionModalSubmit
	interaction.Data = decodeModalSubmission(t, customID, rows)
	return interaction
}

func editModalSubmission(t *testing.T, start, end string) *discordgo.Interaction {
	t.Helper()
	customID, values := openEditModal(t, newEditSession(), discordgo.EnglishUS)
	if start != "" {
		values["start"] = start
	}
	if end != "" {
		values["end-time"] = end
	}
	return withEditModalValues(t, inGuild(newCreatorInteraction()), customID, values)
}

func TestEditFromMessage_ModalIsBuiltFromLabels(t *testing.T) {
	labels := map[discordgo.Locale][]string{}
	for _, locale := range []discordgo.Locale{discordgo.EnglishUS, discordgo.Japanese} {
		fake := editSessionWith(voiceLinkedEvent(nil))
		openEditModal(t, fake, locale)
		_, fields := shownModalFields(t, fake)

		if len(fields) != len(editModalFieldIDs) || len(fields) > discordModalMaxComponents {
			t.Fatalf("%s: got %d top-level components, want %d within Discord's limit of %d", locale, len(fields), len(editModalFieldIDs), discordModalMaxComponents)
		}
		for i, field := range fields {
			input := field.input(t)
			if input.CustomID != editModalFieldIDs[i] {
				t.Errorf("%s: field[%d] = %q, want %q", locale, i, input.CustomID, editModalFieldIDs[i])
			}
			if field.Label == "" || utf8.RuneCountInString(field.Label) > discordLabelMaxLength {
				t.Errorf("%s: label %q of %q is empty or over %d characters", locale, field.Label, input.CustomID, discordLabelMaxLength)
			}
			if utf8.RuneCountInString(field.Description) > discordLabelDescriptionMaxLength {
				t.Errorf("%s: description %q of %q is over %d characters", locale, field.Description, input.CustomID, discordLabelDescriptionMaxLength)
			}
			if _, has := field.rawInput(t)["label"]; has {
				t.Errorf("%s: the component of %q sets its own label, which Discord rejects inside a Label", locale, input.CustomID)
			}
			if input.Required == nil || *input.Required {
				t.Errorf("%s: %q required = %v, want explicitly optional", locale, input.CustomID, input.Required)
			}
			labels[locale] = append(labels[locale], field.Label)
		}
	}
	for i := range labels[discordgo.EnglishUS] {
		if i < len(labels[discordgo.Japanese]) && labels[discordgo.EnglishUS][i] == labels[discordgo.Japanese][i] {
			t.Errorf("label %q is not localized", labels[discordgo.EnglishUS][i])
		}
	}
}

func TestEditFromMessage_VoiceChannelSelect(t *testing.T) {
	fake := editSessionWith(voiceLinkedEvent(nil))
	openEditModal(t, fake, discordgo.EnglishUS)
	_, fields := shownModalFields(t, fake)
	if len(fields) != len(editModalFieldIDs) {
		t.Fatalf("got %d fields, want %d", len(fields), len(editModalFieldIDs))
	}
	field := fields[2]
	input := field.input(t)

	if input.Type != discordComponentTypeChannelSelect || input.CustomID != "voice-channel" {
		t.Fatalf("field[2] = %+v, want the voice channel select", input)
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

			if err := EditFromMessage(fake, interaction, testBotUserID); err != nil {
				t.Fatalf("EditFromMessage returned unexpected error: %v", err)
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
	if err := EditFromMessage(fake, interaction, testBotUserID); err != nil {
		t.Fatalf("EditFromMessage returned unexpected error: %v", err)
	}

	if elapsed := time.Since(started); elapsed > 2500*time.Millisecond {
		t.Errorf("the modal took %v, want it well within Discord's 3-second window", elapsed)
	}
	_, values := shownModal(t, fake)
	if values["voice-channel"] != "" || values["start"] != "12/10 00:00" {
		t.Errorf("values = %v, want the modal without a voice channel selected", values)
	}
}

func TestHandleEditModal_VoiceChannel(t *testing.T) {
	i18n := GetI18n(discordgo.EnglishUS)
	submit := func(t *testing.T, fake *fakePollSession, customID string, values map[string]string) {
		t.Helper()
		runModalEdit(t, fake, withEditModalValues(t, inGuild(newCreatorInteraction()), customID, values), editNow)
	}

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
	})

	t.Run("the shown voice channel left as is keeps the location", func(t *testing.T) {
		fake := editSessionWith(voiceLinkedEvent(nil))
		customID, values := openEditModal(t, fake, discordgo.EnglishUS)
		values["description"] = "Bring snacks"

		submit(t, fake, customID, values)

		want := discordgo.GuildScheduledEventParams{Description: "Bring snacks\n\n" + enFooter()}
		if got := onlyEditParams(t, fake); !reflect.DeepEqual(got, want) {
			t.Errorf("params = %+v, want %+v", got, want)
		}
	})

	t.Run("the shown text location left as is does not conflict with a voice channel", func(t *testing.T) {
		fake := editSessionWith(textLocatedEvent("Shibuya Station"))
		customID, values := openEditModal(t, fake, discordgo.EnglishUS)
		if values["location"] != "Shibuya Station" {
			t.Fatalf("location shown = %q, want %q", values["location"], "Shibuya Station")
		}
		values["voice-channel"] = testOtherVoiceChannelID

		submit(t, fake, customID, values)

		if got := onlyEditParams(t, fake); got.ChannelID != testOtherVoiceChannelID {
			t.Errorf("params = %+v, want the voice channel", got)
		}
	})

	t.Run("a changed text location and a voice channel conflict", func(t *testing.T) {
		fake := editSessionWith(textLocatedEvent("Shibuya Station"))
		customID, values := openEditModal(t, fake, discordgo.EnglishUS)
		values["location"] = "Shinjuku Station"
		values["voice-channel"] = testVoiceChannelID

		submit(t, fake, customID, values)

		if !reflect.DeepEqual(fake.calls, editPermissionRejectedCalls) {
			t.Fatalf("calls = %v, want %v", fake.calls, editPermissionRejectedCalls)
		}
		assertDeferredRejection(t, fake, i18n.PollEditLocationConflict)
	})

	t.Run("a voice channel changed by someone else while the modal was open is kept", func(t *testing.T) {
		fake := editSessionWith(voiceLinkedEvent(nil))
		customID, values := openEditModal(t, fake, discordgo.EnglishUS)
		moved := voiceLinkedEvent(nil)
		moved.ChannelID = testOtherVoiceChannelID
		fake.guildScheduledEventsResult = []*discordgo.GuildScheduledEvent{moved}
		values["description"] = "New text"

		submit(t, fake, customID, values)

		want := discordgo.GuildScheduledEventParams{Description: "New text\n\n" + enFooter()}
		if got := onlyEditParams(t, fake); !reflect.DeepEqual(got, want) {
			t.Errorf("params = %+v, want only the description %+v", got, want)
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
		assertDeferredRejection(t, fake, i18n.PollEditVoiceChannelNoAccess)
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
		assertDeferredRejection(t, fake, i18n.PollEditVoiceChannelUnavailable)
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

func TestHandleEditModal_StartField(t *testing.T) {
	i18n := GetI18n(discordgo.EnglishUS)
	submit := func(t *testing.T, fake *fakePollSession, customID string, values map[string]string) {
		t.Helper()
		runModalEdit(t, fake, withEditModalValues(t, inGuild(newCreatorInteraction()), customID, values), editNow)
	}

	for _, start := range []string{"12/10 0:00", "  12/10    00:00 "} {
		t.Run("the shown date and time written as "+start, func(t *testing.T) {
			fake := editSessionWith(scheduledLinkedEvent())
			customID, values := openEditModal(t, fake, discordgo.EnglishUS)
			values["start"] = start

			submit(t, fake, customID, values)

			assertNotEdited(t, fake)
			assertDeferredRejection(t, fake, i18n.PollEditNothingToChange)
		})
	}

	moved := func() *discordgo.GuildScheduledEvent {
		event := scheduledLinkedEvent()
		event.ScheduledStartTime = time.Date(2026, time.December, 15, 19, 0, 0, 0, time.Local)
		event.ScheduledEndTime = timePtr(time.Date(2026, time.December, 15, 21, 0, 0, 0, time.Local))
		return event
	}

	t.Run("only the time changed keeps a date moved meanwhile", func(t *testing.T) {
		fake := editSessionWith(scheduledLinkedEvent())
		customID, values := openEditModal(t, fake, discordgo.EnglishUS)
		fake.guildScheduledEventsResult = []*discordgo.GuildScheduledEvent{moved()}
		values["start"] = "12/10 10:00"

		submit(t, fake, customID, values)

		assertEventEdited(t, fake,
			time.Date(2026, time.December, 15, 10, 0, 0, 0, time.Local),
			time.Date(2026, time.December, 15, 21, 0, 0, 0, time.Local))
	})

	t.Run("only the date changed keeps a time moved meanwhile", func(t *testing.T) {
		fake := editSessionWith(scheduledLinkedEvent())
		customID, values := openEditModal(t, fake, discordgo.EnglishUS)
		fake.guildScheduledEventsResult = []*discordgo.GuildScheduledEvent{moved()}
		values["start"] = "12/20 0:00"

		submit(t, fake, customID, values)

		assertEventEdited(t, fake,
			time.Date(2026, time.December, 20, 19, 0, 0, 0, time.Local),
			time.Date(2026, time.December, 20, 21, 0, 0, 0, time.Local))
	})
}

func TestHandleEditModal_LegacyForm(t *testing.T) {
	reopenHint := map[discordgo.Locale]string{discordgo.EnglishUS: "Edit Event", discordgo.Japanese: "イベントを編集"}
	tests := []struct {
		name     string
		customID string
	}{
		{"with the shown values", "poll-edit:" + testPollMessageID + ":" + legacyShownDigests},
		{"without the shown values", "poll-edit:" + testPollMessageID},
	}
	for _, tt := range tests {
		for locale, hint := range reopenHint {
			t.Run(tt.name+"/"+string(locale), func(t *testing.T) {
				fake := newEditSession()
				interaction := withLegacyEditModalValues(t, inGuild(newCreatorInteraction()), tt.customID,
					map[string]string{"date": "12/20", "start-time": "19:00", "end-time": "21:00"})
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
	}

	t.Run("a bystander", func(t *testing.T) {
		fake := newEditSession()
		interaction := withLegacyEditModalValues(t, inGuild(newBystanderInteraction()), tests[0].customID,
			map[string]string{"date": "12/20"})

		runModalEdit(t, fake, interaction, editNow)

		if !reflect.DeepEqual(fake.calls, editPermissionRejectedCalls) {
			t.Fatalf("calls = %v, want %v", fake.calls, editPermissionRejectedCalls)
		}
		assertDeferredRejection(t, fake, GetI18n(discordgo.EnglishUS).PollEditNoPermission)
	})
}
