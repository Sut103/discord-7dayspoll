package poll

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/bwmarrin/discordgo"
)

const createRetryButtonPrefix = "poll-retry:create:"

// ids are the form's field IDs in the order the form shows them; values is keyed by them.
func createFormInteraction(t *testing.T, locale discordgo.Locale, customID string, ids []string, values map[string]string) *discordgo.Interaction {
	t.Helper()
	interaction := &discordgo.Interaction{
		AppID:     "app-1",
		Token:     "token-1",
		GuildID:   "guild-1",
		ChannelID: "chan-1",
		Locale:    locale,
		Member:    &discordgo.Member{User: &discordgo.User{ID: testSubmitterID}},
	}
	return withModalComponents(t, interaction, customID, submittedLabels(ids, values))
}

// Returns the notice as Discord would hand it back when its button is pressed.
func assertCreateNotice(t *testing.T, fake *fakePollSession, want ...string) *discordgo.Message {
	t.Helper()
	response := fake.interactionRespondArg
	if response == nil || response.Type != discordgo.InteractionResponseChannelMessageWithSource || response.Data == nil {
		t.Fatalf("response = %+v, want a message", response)
	}
	data := response.Data
	if data.Flags&discordgo.MessageFlagsEphemeral == 0 {
		t.Errorf("the notice is not ephemeral")
	}
	if data.Poll != nil {
		t.Errorf("the notice carries a poll")
	}
	message := deliveredMessage(t, data.Content, data.Embeds, data.Components)
	assertNoticeMessage(t, message, data.AllowedMentions, createRetryButtonPrefix, want)
	return message
}

func assertCreateFollowupNotice(t *testing.T, params *discordgo.WebhookParams, want ...string) *discordgo.Message {
	t.Helper()
	if params.Flags&discordgo.MessageFlagsEphemeral == 0 {
		t.Errorf("the notice is not ephemeral")
	}
	message := deliveredMessage(t, params.Content, params.Embeds, params.Components)
	assertNoticeMessage(t, message, params.AllowedMentions, createRetryButtonPrefix, want)
	return message
}

func assertNothingCreated(t *testing.T, fake *fakePollSession) {
	t.Helper()
	for _, call := range fake.calls {
		if call == "RequestWithBucketID" || call == "GuildScheduledEventCreate" {
			t.Errorf("calls = %v, want neither a poll nor an event created", fake.calls)
			return
		}
	}
}

func assertCalls(t *testing.T, fake *fakePollSession, want ...string) {
	t.Helper()
	if !reflect.DeepEqual(fake.calls, want) {
		t.Fatalf("calls = %v, want %v", fake.calls, want)
	}
}

func submitCreateForm(t *testing.T, fake *fakePollSession, values map[string]string, locale discordgo.Locale) {
	t.Helper()
	if err := handleCreateModal(fake, createFormSubmission(t, locale, values), pollNow(t)); err != nil {
		t.Fatalf("handleCreateModal returned unexpected error: %v", err)
	}
}

type reopenedCreateForm struct {
	notice   *discordgo.Message
	customID string
	ids      []string
	values   map[string]string
}

func reopenCreateFormFrom(t *testing.T, fake *fakePollSession, notice *discordgo.Message, locale discordgo.Locale) reopenedCreateForm {
	t.Helper()
	pressRetryButton(t, fake, retryButtonInteraction(t, notice, locale))
	customID, fields := shownModalFields(t, fake)
	_, values := shownModal(t, fake)
	form := reopenedCreateForm{notice: notice, customID: customID, values: values}
	for _, field := range fields {
		form.ids = append(form.ids, field.input(t).CustomID)
	}
	resetCreateRecords(fake)
	return form
}

// Submits values on a new form, which must be rejected, and reopens it from the notice.
func reopenCreateFromNotice(t *testing.T, fake *fakePollSession, values map[string]string, locale discordgo.Locale) reopenedCreateForm {
	t.Helper()
	submitCreateForm(t, fake, values, locale)
	data := fake.interactionRespondArg.Data
	return reopenCreateFormFrom(t, fake, deliveredMessage(t, data.Content, data.Embeds, data.Components), locale)
}

func resetCreateRecords(fake *fakePollSession) {
	resetRecords(fake)
	fake.followupMessageEdits = nil
	fake.requestWithBucketIDData = nil
	fake.guildScheduledEventCreateParams = nil
}

func (f reopenedCreateForm) resubmit(t *testing.T, fake *fakePollSession, values map[string]string, locale discordgo.Locale) error {
	t.Helper()
	interaction := createFormInteraction(t, locale, f.customID, f.ids, values)
	interaction.Message = f.notice
	return handleCreateModal(fake, interaction, pollNow(t))
}

func withValues(base map[string]string, changes map[string]string) map[string]string {
	merged := map[string]string{}
	for field, value := range base {
		merged[field] = value
	}
	for field, value := range changes {
		merged[field] = value
	}
	return merged
}

func assertNoticeRetiredByMessage(t *testing.T, fake *fakePollSession, noticeID, wantContent string) {
	t.Helper()
	if len(fake.followupMessageEdits) != 1 {
		t.Fatalf("notice updates = %+v, want exactly one", fake.followupMessageEdits)
	}
	edit := fake.followupMessageEdits[0]
	if edit.messageID != noticeID {
		t.Errorf("updated message = %q, want the notice %q", edit.messageID, noticeID)
	}
	if edit.data.Content == nil || *edit.data.Content != wantContent {
		t.Errorf("retired content = %v, want %q", edit.data.Content, wantContent)
	}
	if edit.data.Embeds != nil {
		t.Errorf("retired embeds = %+v, want the submitted values left as they were", *edit.data.Embeds)
	}
	if edit.data.Components == nil {
		t.Fatal("retired components were left as they were, want the button disabled")
	}
	for _, button := range messageButtons(t, *edit.data.Components) {
		if !button.Disabled {
			t.Errorf("button %+v is still enabled", button)
		}
	}
}

func TestHandleCreateModal_ReportsEveryProblemAtOnce(t *testing.T) {
	for _, locale := range []discordgo.Locale{discordgo.EnglishUS, discordgo.Japanese} {
		i18n := GetI18n(locale)
		tooLong := fmt.Sprintf(i18n.PollCreateTitleInvalid, pollQuestionMaxLength)
		tests := []struct {
			name   string
			values map[string]string
			want   []string
		}{
			{
				name:   "every field malformed",
				values: map[string]string{"title": strings.Repeat("a", pollQuestionMaxLength+1), "start-date": "6/20", "days": "9", "duration": "0", "time": "7pm-9pm"},
				want:   []string{tooLong, i18n.PollCreateDateInvalid, i18n.PollCreateDaysInvalid, i18n.PollCreateDurationInvalid, i18n.PollCreateTimeInvalidFormat},
			},
			{
				name:   "every field invalid with the times in the wrong order",
				values: map[string]string{"title": strings.Repeat("😀", pollQuestionMaxLength+1), "start-date": "13/01", "days": "1", "duration": "33", "time": "21:00-19:00"},
				want:   []string{tooLong, i18n.PollCreateDateInvalid, i18n.PollCreateDaysInvalid, i18n.PollCreateDurationInvalid, i18n.PollCreateTimeInvalidRange},
			},
			{
				name:   "a malformed end time skips the order of the times",
				values: map[string]string{"days": "8", "time": "21:00-19:60"},
				want:   []string{i18n.PollCreateDaysInvalid, i18n.PollCreateTimeInvalidFormat},
			},
			{
				name:   "a malformed start time skips the order of the times",
				values: map[string]string{"time": "25:00-19:00"},
				want:   []string{i18n.PollCreateTimeInvalidFormat},
			},
			{
				name:   "a malformed date still checks the order of the times",
				values: map[string]string{"start-date": "xx", "time": "19:00-19:00"},
				want:   []string{i18n.PollCreateDateInvalid, i18n.PollCreateTimeInvalidRange},
			},
		}
		for _, tt := range tests {
			t.Run(string(locale)+"/"+tt.name, func(t *testing.T) {
				fake := newGuildPollSession()

				submitCreateForm(t, fake, tt.values, locale)

				assertCalls(t, fake, "InteractionRespond")
				assertNothingCreated(t, fake)
				assertCreateNotice(t, fake, tt.want...)
			})
		}
	}
}

func TestHandleCreateModal_PollFollowupFailureOffersTheForm(t *testing.T) {
	tests := []struct {
		name  string
		setup func(*fakePollSession)
	}{
		{"the poll cannot be posted", func(f *fakePollSession) { f.requestWithBucketIDErr = errors.New("followup failed") }},
		{"the posted poll has no message ID", func(f *fakePollSession) { f.requestWithBucketIDResult = []byte(`{"id":""}`) }},
	}
	values := map[string]string{"title": "Team meetup", "days": " 3 ", "time": "19:00-"}
	for _, tt := range tests {
		for _, locale := range []discordgo.Locale{discordgo.EnglishUS, discordgo.Japanese} {
			i18n := GetI18n(locale)
			t.Run(tt.name+"/"+string(locale), func(t *testing.T) {
				fake := newGuildPollSession()
				tt.setup(fake)

				submitCreateForm(t, fake, values, locale)

				assertCalls(t, fake, "InteractionRespond", "RequestWithBucketID", "InteractionResponseEdit", "FollowupMessageCreate")
				response := fake.interactionRespondArg
				if response.Type != discordgo.InteractionResponseChannelMessageWithSource || response.Data.Flags&discordgo.MessageFlagsEphemeral != 0 ||
					response.Data.Content != i18n.PollEventPreparing || len(response.Data.Embeds) != 0 || len(response.Data.Components) != 0 {
					t.Errorf("initial response = %+v, want the public message alone", response.Data)
				}
				if got := editedContent(t, fake); got != i18n.PollCreateFailed {
					t.Errorf("public message = %q, want %q", got, i18n.PollCreateFailed)
				}
				if edit := fake.interactionResponseEditData; (edit.Embeds != nil && len(*edit.Embeds) > 0) || (edit.Components != nil && len(*edit.Components) > 0) {
					t.Errorf("public message = %+v, want neither the input nor a button", edit)
				}
				notice := assertCreateFollowupNotice(t, onlyFollowup(t, fake), i18n.PollCreateFailed)

				reopened := reopenCreateFormFrom(t, &fakePollSession{}, notice, locale)
				if want := map[string]string{"title": "Team meetup", "start-date": "", "days": "3", "duration": "", "time": "19:00-"}; !reflect.DeepEqual(reopened.values, want) {
					t.Errorf("restored = %q, want %q", reopened.values, want)
				}
			})
		}
	}

	t.Run("a notice that cannot be sent leaves the failure on the public message", func(t *testing.T) {
		fake := newGuildPollSession()
		fake.requestWithBucketIDErr = errors.New("followup failed")
		fake.followupMessageErr = errors.New("discord unavailable")

		submitCreateForm(t, fake, values, discordgo.EnglishUS)

		assertCalls(t, fake, "InteractionRespond", "RequestWithBucketID", "InteractionResponseEdit", "FollowupMessageCreate")
		if got := editedContent(t, fake); got != GetI18n(discordgo.EnglishUS).PollCreateFailed {
			t.Errorf("public message = %q, want the failure", got)
		}
	})
}

func TestHandleCreateModal_NoNoticeOutsideItsConditions(t *testing.T) {
	en := GetI18n(discordgo.EnglishUS)
	invalid := map[string]string{"title": "Team meetup", "days": "9"}

	t.Run("outside a server", func(t *testing.T) {
		fake := newGuildPollSession()
		interaction := createFormSubmission(t, discordgo.EnglishUS, invalid)
		interaction.GuildID = ""
		interaction.Member = nil
		interaction.User = &discordgo.User{ID: testSubmitterID}

		if err := handleCreateModal(fake, interaction, pollNow(t)); err != nil {
			t.Fatalf("handleCreateModal returned unexpected error: %v", err)
		}

		assertCreateRejected(t, fake, en.PollGuildOnly)
		if data := fake.interactionRespondArg.Data; len(data.Embeds) != 0 || len(data.Components) != 0 {
			t.Errorf("response = %+v, want neither the input nor a button", data)
		}
	})

	valid := map[string]string{"title": "Team meetup"}
	tests := []struct {
		name    string
		setup   func(*fakePollSession)
		wantErr bool
		calls   []string
	}{
		{"the public message cannot be sent", func(f *fakePollSession) { f.interactionRespondErr = errors.New("respond failed") }, true,
			[]string{"InteractionRespond"}},
		{"the event cannot be created", func(f *fakePollSession) { f.guildScheduledEventCreateErr = errors.New("event create failed") }, false,
			[]string{"InteractionRespond", "RequestWithBucketID", "GuildScheduledEventCreate", "InteractionResponseEdit"}},
		{"the event link cannot be shown", func(f *fakePollSession) { f.interactionResponseEditErr = errors.New("edit failed") }, false,
			[]string{"InteractionRespond", "RequestWithBucketID", "GuildScheduledEventCreate", "InteractionResponseEdit"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := newGuildPollSession()
			tt.setup(fake)

			err := handleCreateModal(fake, createFormSubmission(t, discordgo.EnglishUS, valid), pollNow(t))

			if (err != nil) != tt.wantErr {
				t.Errorf("handleCreateModal error = %v, want error %v", err, tt.wantErr)
			}
			assertCalls(t, fake, tt.calls...)
		})
	}
}

func TestCreateNotice_FitsDiscordLimits(t *testing.T) {
	form := openCreateForm(t, discordgo.EnglishUS)
	maxLength := map[string]int{}
	for i, id := range form.fieldIDs {
		maxLength[id] = form.inputs[i].MaxLength
	}
	filled := func(field, fill string) string {
		return strings.Repeat(fill, maxLength[field])
	}
	padded := func(field, value string) string {
		room := maxLength[field] - len(value)
		return strings.Repeat(" ", room/2) + value + strings.Repeat(" ", room-room/2)
	}

	for _, locale := range []discordgo.Locale{discordgo.EnglishUS, discordgo.Japanese} {
		i18n := GetI18n(locale)
		for _, titleFill := range []string{"😀", "`", "\\", "あ"} {
			for timeName, timeValue := range map[string]string{"malformed": filled("time", "-"), "in the wrong order": padded("time", "23:59-00:00")} {
				t.Run(fmt.Sprintf("%s/title of %s/time %s", locale, titleFill, timeName), func(t *testing.T) {
					values := map[string]string{
						"title":      filled("title", titleFill),
						"start-date": filled("start-date", "/"),
						"days":       filled("days", "+"),
						"duration":   filled("duration", "_"),
						"time":       timeValue,
					}
					timeReason := i18n.PollCreateTimeInvalidFormat
					if timeName == "in the wrong order" {
						timeReason = i18n.PollCreateTimeInvalidRange
					}
					fake := newGuildPollSession()

					submitCreateForm(t, fake, values, locale)

					notice := assertCreateNotice(t, fake, fmt.Sprintf(i18n.PollCreateTitleInvalid, pollQuestionMaxLength),
						i18n.PollCreateDateInvalid, i18n.PollCreateDaysInvalid, i18n.PollCreateDurationInvalid, timeReason)
					data := fake.interactionRespondArg.Data
					assertNoticeWithinDiscordLimits(t, noticeMessage{content: data.Content, embeds: data.Embeds, components: data.Components})

					reopened := reopenCreateFormFrom(t, &fakePollSession{}, notice, locale)
					for field, value := range values {
						if reopened.values[field] != strings.TrimSpace(value) {
							t.Errorf("restored %s = %q, want %q", field, reopened.values[field], strings.TrimSpace(value))
						}
					}
				})
			}
		}
	}
}

func TestHandleFormRetryButton_RestoresTheCreateFormValues(t *testing.T) {
	title := "  **Number of date options**: 3 _meet_ `up` ~~s~~ ||spoiler|| > quote # heading <@123456789012345678> <#777777777777777770> " +
		"@everyone https://example.com/a_b?c=d&e=f 😀👍🏽 \\ back\\slash *(empty)* （未入力）  inner   spaces  "
	values := map[string]string{"title": title, "start-date": "", "days": " 3 ", "duration": "*(empty)*", "time": " 19:00 - 21:00 "}
	want := map[string]string{"title": strings.TrimSpace(title), "start-date": "", "days": "3", "duration": "*(empty)*", "time": "19:00 - 21:00"}
	for _, locales := range [][2]discordgo.Locale{
		{discordgo.EnglishUS, discordgo.EnglishUS},
		{discordgo.Japanese, discordgo.Japanese},
		{discordgo.Japanese, discordgo.EnglishUS},
		{discordgo.EnglishUS, discordgo.Japanese},
		{discordgo.French, discordgo.Japanese},
	} {
		shownIn, pressedIn := locales[0], locales[1]
		t.Run(string(shownIn)+" to "+string(pressedIn), func(t *testing.T) {
			fake := newGuildPollSession()
			submitCreateForm(t, fake, values, shownIn)
			notice := assertCreateNotice(t, fake, GetI18n(shownIn).PollCreateDurationInvalid)
			initial := openCreateForm(t, pressedIn)

			for press := range 2 {
				pressRetryButton(t, fake, retryButtonInteraction(t, notice, pressedIn))

				assertCalls(t, fake, "InteractionRespond")
				reopenedID, restored := shownModal(t, fake)
				if !reflect.DeepEqual(restored, want) {
					t.Errorf("press %d: restored = %q, want %q", press, restored, want)
				}
				if reopenedID == initial.customID || !IsCreateModal(reopenedID) || IsEditModal(reopenedID) || len(reopenedID) > discordCustomIDMaxLength {
					t.Errorf("press %d: custom ID = %q, want a Create Poll form ID within the limit that differs from %q", press, reopenedID, initial.customID)
				}
				if got := fake.interactionRespondArg.Data.Title; got != initial.title {
					t.Errorf("press %d: title = %q, want the %s title %q", press, got, pressedIn, initial.title)
				}
				_, fields := shownModalFields(t, fake)
				if len(fields) != len(initial.fields) {
					t.Fatalf("press %d: %d fields, want %d", press, len(fields), len(initial.fields))
				}
				for i, field := range fields {
					shown, first := field.rawInput(t), initial.fields[i].rawInput(t)
					delete(shown, "value")
					if field.Label != initial.fields[i].Label || field.Description != initial.fields[i].Description || !reflect.DeepEqual(shown, first) {
						t.Errorf("press %d: field %d = %+v %v, want the %s form's %+v %v", press, i, field, shown, pressedIn, initial.fields[i], first)
					}
				}
			}
			if len(fake.interactionResponseEdits) != 0 || len(fake.followupMessageEdits) != 0 {
				t.Errorf("the notice was updated by the presses")
			}
		})
	}
}

func TestHandleFormRetryButton_CannotRestoreTheCreateForm(t *testing.T) {
	notice := func(t *testing.T) *discordgo.Message {
		t.Helper()
		fake := newGuildPollSession()
		submitCreateForm(t, fake, map[string]string{"title": "Team meetup", "days": "9"}, discordgo.EnglishUS)
		return assertCreateNotice(t, fake, GetI18n(discordgo.EnglishUS).PollCreateDaysInvalid)
	}
	tests := []struct {
		name   string
		tamper func(*discordgo.Interaction)
	}{
		{"the message did not arrive", func(i *discordgo.Interaction) { i.Message = nil }},
		{"the message has no embeds", func(i *discordgo.Interaction) { i.Message.Embeds = nil }},
		{"the title embed is missing", func(i *discordgo.Interaction) { i.Message.Embeds = i.Message.Embeds[:1] }},
		{"a field is missing", func(i *discordgo.Interaction) { i.Message.Embeds[0].Fields = i.Message.Embeds[0].Fields[1:] }},
		{"a value is not escaped", func(i *discordgo.Interaction) { i.Message.Embeds[0].Fields[0].Value = "**06/20**" }},
		{"a value ends in a lone backslash", func(i *discordgo.Interaction) { i.Message.Embeds[0].Fields[1].Value = "9\\" }},
		{"a value is longer than its field", func(i *discordgo.Interaction) { i.Message.Embeds[0].Fields[1].Value = strings.Repeat("9", 100) }},
		{"the title is longer than its field", func(i *discordgo.Interaction) { i.Message.Embeds[1].Description = strings.Repeat("a", 4000) }},
		{"the button names an unknown layout", func(i *discordgo.Interaction) {
			i.Data = discordgo.MessageComponentInteractionData{CustomID: createRetryButtonPrefix + "v0"}
		}},
	}
	for _, tt := range tests {
		for _, locale := range []discordgo.Locale{discordgo.EnglishUS, discordgo.Japanese} {
			t.Run(tt.name+"/"+string(locale), func(t *testing.T) {
				fake := &fakePollSession{}
				interaction := retryButtonInteraction(t, notice(t), locale)
				tt.tamper(interaction)

				pressRetryButton(t, fake, interaction)

				assertCalls(t, fake, "InteractionRespond")
				assertEphemeralRejection(t, fake, GetI18n(locale).PollFormRestoreFailed)
			})
		}
	}
}

func TestHandleCreateModal_ResubmittedForm(t *testing.T) {
	en := GetI18n(discordgo.EnglishUS)
	valid := map[string]string{"title": "Team meetup", "start-date": "06/20", "days": "2", "duration": "5", "time": "19:00-21:00"}
	rejected := withValues(valid, map[string]string{"days": "9"})

	t.Run("resubmitted as is it is checked again and the notice is replaced", func(t *testing.T) {
		fake := newGuildPollSession()
		form := reopenCreateFromNotice(t, fake, rejected, discordgo.EnglishUS)

		if err := form.resubmit(t, fake, form.values, discordgo.EnglishUS); err != nil {
			t.Fatalf("handleCreateModal returned unexpected error: %v", err)
		}

		assertCalls(t, fake, "InteractionRespond", "FollowupMessageCreate", "InteractionResponseEdit")
		assertDeferredNoticeUpdate(t, fake)
		next := assertCreateFollowupNotice(t, onlyFollowup(t, fake), en.PollCreateDaysInvalid)
		assertNoticeRetired(t, fake, en.PollFormNoticeSuperseded)

		if again := reopenCreateFormFrom(t, fake, next, discordgo.EnglishUS); !reflect.DeepEqual(again.values, rejected) {
			t.Errorf("restored = %q, want the latest values %q from the new notice", again.values, rejected)
		}
	})

	t.Run("the latest values are kept through every resubmission", func(t *testing.T) {
		fake := newGuildPollSession()
		form := reopenCreateFromNotice(t, fake, rejected, discordgo.EnglishUS)
		for round, days := range []string{"8", "1", "3"} {
			values := withValues(form.values, map[string]string{"days": days, "duration": "0"})
			if err := form.resubmit(t, fake, values, discordgo.EnglishUS); err != nil {
				t.Fatalf("round %d: handleCreateModal returned unexpected error: %v", round, err)
			}
			want := []string{en.PollCreateDurationInvalid}
			if days != "3" {
				want = append(want, en.PollCreateDaysInvalid)
			}
			notice := assertCreateFollowupNotice(t, onlyFollowup(t, fake), want...)
			assertNoticeRetired(t, fake, en.PollFormNoticeSuperseded)
			form = reopenCreateFormFrom(t, fake, notice, discordgo.EnglishUS)
			if !reflect.DeepEqual(form.values, values) {
				t.Fatalf("round %d: restored = %q, want %q", round, form.values, values)
			}
		}
	})

	t.Run("a valid resubmission creates the poll as a new form would", func(t *testing.T) {
		fake := newGuildPollSession()
		form := reopenCreateFromNotice(t, fake, rejected, discordgo.EnglishUS)

		if err := form.resubmit(t, fake, withValues(form.values, map[string]string{"days": "2"}), discordgo.EnglishUS); err != nil {
			t.Fatalf("handleCreateModal returned unexpected error: %v", err)
		}

		assertCalls(t, fake, "InteractionRespond", "RequestWithBucketID", "GuildScheduledEventCreate", "InteractionResponseEdit", "FollowupMessageEdit")
		viaNewForm := newGuildPollSession()
		submitCreateForm(t, viaNewForm, valid, discordgo.EnglishUS)
		fake.calls = fake.calls[:4]
		if got, want := creationJSON(t, fake), creationJSON(t, viaNewForm); got != want {
			t.Errorf("creation = %s\nwant the one of a new form %s", got, want)
		}
		assertNoticeRetiredByMessage(t, fake, form.notice.ID, en.PollFormNoticeSubmitted)
	})

	t.Run("a notice that cannot be updated does not affect a success", func(t *testing.T) {
		fake := newGuildPollSession()
		form := reopenCreateFromNotice(t, fake, rejected, discordgo.EnglishUS)
		fake.followupMessageEditErr = errors.New("unknown message")

		if err := form.resubmit(t, fake, valid, discordgo.EnglishUS); err != nil {
			t.Fatalf("handleCreateModal returned unexpected error: %v", err)
		}

		assertCalls(t, fake, "InteractionRespond", "RequestWithBucketID", "GuildScheduledEventCreate", "InteractionResponseEdit", "FollowupMessageEdit")
		if got, want := editedContent(t, fake), buildEventURL("guild-1", "event-1"); got != want {
			t.Errorf("public message = %q, want %q", got, want)
		}
	})

	t.Run("a poll posted without its event still retires the notice", func(t *testing.T) {
		fake := newGuildPollSession()
		form := reopenCreateFromNotice(t, fake, rejected, discordgo.EnglishUS)
		fake.guildScheduledEventCreateErr = errors.New("event create failed")

		if err := form.resubmit(t, fake, valid, discordgo.EnglishUS); err != nil {
			t.Fatalf("handleCreateModal returned unexpected error: %v", err)
		}

		assertCalls(t, fake, "InteractionRespond", "RequestWithBucketID", "GuildScheduledEventCreate", "InteractionResponseEdit", "FollowupMessageEdit")
		if got := editedContent(t, fake); got != en.PollEventCreateFailed {
			t.Errorf("public message = %q, want %q", got, en.PollEventCreateFailed)
		}
		assertNoticeRetiredByMessage(t, fake, form.notice.ID, en.PollFormNoticeSubmitted)
	})

	t.Run("a poll that cannot be posted offers the form again", func(t *testing.T) {
		fake := newGuildPollSession()
		form := reopenCreateFromNotice(t, fake, rejected, discordgo.EnglishUS)
		fake.requestWithBucketIDErr = errors.New("followup failed")

		if err := form.resubmit(t, fake, valid, discordgo.EnglishUS); err != nil {
			t.Fatalf("handleCreateModal returned unexpected error: %v", err)
		}

		assertCalls(t, fake, "InteractionRespond", "RequestWithBucketID", "InteractionResponseEdit", "FollowupMessageCreate", "FollowupMessageEdit")
		if response := fake.interactionRespondArg; response.Type != discordgo.InteractionResponseChannelMessageWithSource || response.Data.Flags&discordgo.MessageFlagsEphemeral != 0 {
			t.Errorf("initial response = %+v, want the public message", response)
		}
		if got := editedContent(t, fake); got != en.PollCreateFailed {
			t.Errorf("public message = %q, want %q", got, en.PollCreateFailed)
		}
		next := assertCreateFollowupNotice(t, onlyFollowup(t, fake), en.PollCreateFailed)
		assertNoticeRetiredByMessage(t, fake, form.notice.ID, en.PollFormNoticeSuperseded)
		if again := reopenCreateFormFrom(t, fake, next, discordgo.EnglishUS); !reflect.DeepEqual(again.values, valid) {
			t.Errorf("restored = %q, want %q", again.values, valid)
		}
	})

	t.Run("a notice that cannot be sent leaves the old one usable", func(t *testing.T) {
		fake := newGuildPollSession()
		form := reopenCreateFromNotice(t, fake, rejected, discordgo.EnglishUS)
		fake.followupMessageErr = errors.New("discord unavailable")

		if err := form.resubmit(t, fake, rejected, discordgo.EnglishUS); err == nil {
			t.Fatal("handleCreateModal returned no error, want the failed follow-up reported")
		}

		assertNoticeKept(t, fake)
		if len(fake.followupMessageEdits) != 0 {
			t.Errorf("notice updates = %+v, want the notice left usable", fake.followupMessageEdits)
		}
	})

	t.Run("a failure notice that cannot be sent leaves the old one usable", func(t *testing.T) {
		fake := newGuildPollSession()
		form := reopenCreateFromNotice(t, fake, rejected, discordgo.EnglishUS)
		fake.requestWithBucketIDErr = errors.New("followup failed")
		fake.followupMessageErr = errors.New("discord unavailable")

		if err := form.resubmit(t, fake, valid, discordgo.EnglishUS); err != nil {
			t.Fatalf("handleCreateModal returned unexpected error: %v", err)
		}

		if len(fake.followupMessageEdits) != 0 {
			t.Errorf("notice updates = %+v, want the notice left usable", fake.followupMessageEdits)
		}
	})

	t.Run("a notice that cannot be updated still gets its successor", func(t *testing.T) {
		fake := newGuildPollSession()
		form := reopenCreateFromNotice(t, fake, rejected, discordgo.EnglishUS)
		fake.interactionResponseEditErr = errors.New("unknown message")

		if err := form.resubmit(t, fake, rejected, discordgo.EnglishUS); err != nil {
			t.Fatalf("handleCreateModal returned unexpected error: %v", err)
		}

		assertCreateFollowupNotice(t, onlyFollowup(t, fake), en.PollCreateDaysInvalid)
	})

	t.Run("the notice is retired in the language of the resubmission", func(t *testing.T) {
		fake := newGuildPollSession()
		form := reopenCreateFromNotice(t, fake, rejected, discordgo.EnglishUS)
		ja := GetI18n(discordgo.Japanese)

		if err := form.resubmit(t, fake, rejected, discordgo.Japanese); err != nil {
			t.Fatalf("handleCreateModal returned unexpected error: %v", err)
		}

		assertCreateFollowupNotice(t, onlyFollowup(t, fake), ja.PollCreateDaysInvalid)
		assertNoticeRetired(t, fake, ja.PollFormNoticeSuperseded)
	})
}

func TestCreateFormRetry_IsNotMistakenForOtherComponents(t *testing.T) {
	fake := newGuildPollSession()
	submitCreateForm(t, fake, map[string]string{"days": "9"}, discordgo.EnglishUS)
	notice := assertCreateNotice(t, fake, GetI18n(discordgo.EnglishUS).PollCreateDaysInvalid)
	retry := messageButtons(t, notice.Components)[0].CustomID
	if len(retry) > discordCustomIDMaxLength || strings.HasPrefix(retry, editRetryButtonPrefix) {
		t.Errorf("retry button ID = %q, want a Create Poll retry ID within %d characters", retry, discordCustomIDMaxLength)
	}
	if !IsFormRetryButton(retry) || IsDeleteButton(retry) || IsEditModal(retry) || IsCreateModal(retry) {
		t.Errorf("retry button ID %q is mistaken for another component", retry)
	}

	reopened := reopenCreateFormFrom(t, fake, notice, discordgo.EnglishUS)
	if !IsCreateModal(reopened.customID) || IsEditModal(reopened.customID) || IsFormRetryButton(reopened.customID) || IsDeleteButton(reopened.customID) {
		t.Errorf("reopened form ID %q is mistaken for another component", reopened.customID)
	}

	editNotice, editFormID, _ := reopenFromNotice(t, editSessionWith(scheduledLinkedEvent()), map[string]string{"date": "12-20"}, discordgo.EnglishUS)
	editRetry := messageButtons(t, editNotice.Components)[0].CustomID
	for _, other := range []string{
		editFormID, editRetry,
		deleteCustomID(deleteModePoll, deleteActionConfirm, testPollMessageID),
		deleteCustomID(deleteModeEvent, deleteActionCancel, testPollMessageID),
	} {
		if IsCreateModal(other) || other == retry {
			t.Errorf("%q is mistaken for the Create Poll form or its retry button", other)
		}
	}

	pressRetryButton(t, fake, retryButtonInteraction(t, notice, discordgo.EnglishUS))
	if title := fake.interactionRespondArg.Data.Title; title != GetI18n(discordgo.EnglishUS).PollCreateModalTitle {
		t.Errorf("the Create Poll retry button opened %q", title)
	}
	encoded, err := json.Marshal(fake.interactionRespondArg)
	if err != nil {
		t.Fatalf("encode the response: %v", err)
	}
	if strings.Contains(string(encoded), "voice-channel") {
		t.Errorf("the Create Poll retry button opened %s, want the Create Poll form", encoded)
	}
}
