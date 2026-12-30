package poll

import (
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"
)

const secretChannelName = "secret-room"

func describedLinkedEvent() *discordgo.GuildScheduledEvent {
	event := scheduledLinkedEvent()
	event.Description = "Old text\n\n" + enFooter()
	return event
}

func submitFormValues(t *testing.T, fake *fakePollSession, customID string, values map[string]string, locale discordgo.Locale) {
	t.Helper()
	interaction := withEditModalValues(t, inGuild(newCreatorInteraction()), customID, values)
	interaction.Locale = locale
	runModalEdit(t, fake, interaction, editNow)
}

func retryButtonInteraction(t *testing.T, notice *discordgo.Message, locale discordgo.Locale) *discordgo.Interaction {
	t.Helper()
	buttons := messageButtons(t, notice.Components)
	if len(buttons) != 1 {
		t.Fatalf("buttons = %+v, want one", buttons)
	}
	interaction := inGuild(newCreatorInteraction())
	interaction.Locale = locale
	interaction.Type = discordgo.InteractionMessageComponent
	interaction.Data = discordgo.MessageComponentInteractionData{CustomID: buttons[0].CustomID, ComponentType: discordgo.ButtonComponent}
	interaction.Message = notice
	return interaction
}

func pressRetryButton(t *testing.T, fake *fakePollSession, interaction *discordgo.Interaction) {
	t.Helper()
	fake.calls = nil
	if err := handleFormRetryButton(fake, interaction, time.Now().Add(shownVoiceChannelTimeBudget)); err != nil {
		t.Fatalf("handleFormRetryButton returned unexpected error: %v", err)
	}
}

// Submits the form with values, which must be rejected, and reopens it from the notice.
func reopenFromNotice(t *testing.T, fake *fakePollSession, values map[string]string, locale discordgo.Locale) (*discordgo.Message, string, map[string]string) {
	t.Helper()
	customID, shown := openEditModal(t, fake, locale)
	for field, value := range values {
		shown[field] = value
	}
	submitFormValues(t, fake, customID, shown, locale)
	edit := fake.interactionResponseEditData
	if edit == nil || edit.Embeds == nil || edit.Components == nil {
		t.Fatalf("response edit = %+v, want a notice", edit)
	}
	notice := deliveredMessage(t, *edit.Content, *edit.Embeds, *edit.Components)
	pressRetryButton(t, fake, retryButtonInteraction(t, notice, locale))
	reopenedID, reopened := shownModal(t, fake)
	*fake = *resetRecords(fake)
	return notice, reopenedID, reopened
}

func resetRecords(fake *fakePollSession) *fakePollSession {
	fake.calls = nil
	fake.interactionRespondArg = nil
	fake.interactionResponseEditData = nil
	fake.interactionResponseEdits = nil
	fake.followupMessageArgs = nil
	fake.guildScheduledEventEdits = nil
	return fake
}

func resubmit(t *testing.T, fake *fakePollSession, notice *discordgo.Message, customID string, values map[string]string, locale discordgo.Locale) error {
	t.Helper()
	interaction := withEditModalValues(t, inGuild(newCreatorInteraction()), customID, values)
	interaction.Locale = locale
	interaction.Message = notice
	return handleEditModal(fake, interaction, testBotUserID, editNow)
}

func onlyFollowup(t *testing.T, fake *fakePollSession) *discordgo.WebhookParams {
	t.Helper()
	if len(fake.followupMessageArgs) != 1 {
		t.Fatalf("follow-ups = %+v, want exactly one", fake.followupMessageArgs)
	}
	return fake.followupMessageArgs[0]
}

func assertDeferredNoticeUpdate(t *testing.T, fake *fakePollSession) {
	t.Helper()
	if response := fake.interactionRespondArg; response == nil || response.Type != discordgo.InteractionResponseDeferredMessageUpdate {
		t.Fatalf("response = %+v, want a deferred update of the notice", response)
	}
}

func assertNoticeRetired(t *testing.T, fake *fakePollSession, wantContent string) {
	t.Helper()
	if len(fake.interactionResponseEdits) != 1 {
		t.Fatalf("notice updates = %d, want exactly one", len(fake.interactionResponseEdits))
	}
	edit := fake.interactionResponseEdits[0]
	if edit.Content == nil || *edit.Content != wantContent {
		t.Errorf("retired content = %v, want %q", edit.Content, wantContent)
	}
	if edit.Embeds != nil {
		t.Errorf("retired embeds = %+v, want the submitted values left as they were", *edit.Embeds)
	}
	if edit.Components == nil {
		t.Fatal("retired components were left as they were, want the button disabled")
	}
	for _, button := range messageButtons(t, *edit.Components) {
		if !button.Disabled {
			t.Errorf("button %+v is still enabled", button)
		}
	}
}

func assertNoticeKept(t *testing.T, fake *fakePollSession) {
	t.Helper()
	if len(fake.interactionResponseEdits) != 0 {
		t.Errorf("notice updates = %+v, want the notice left usable", fake.interactionResponseEdits)
	}
}

func TestHandleEditModal_ReportsEveryProblemAtOnce(t *testing.T) {
	i18n := GetI18n(discordgo.EnglishUS)
	tooLong := fmt.Sprintf(i18n.PollEditDescriptionTooLong, descriptionTextMaxLength(enFooter()))
	tests := []struct {
		name   string
		event  func() *discordgo.GuildScheduledEvent
		setup  func(*fakePollSession)
		values map[string]string
		want   []string
	}{
		{
			name:   "every schedule field malformed",
			values: map[string]string{"date": "12-20", "start-time": "7pm", "end-time": "25:00"},
			want:   []string{i18n.PollEditDateInvalid, i18n.PollEditStartTimeInvalid, i18n.PollEditEndTimeInvalid},
		},
		{
			name:   "a malformed date still checks the order of entered times",
			values: map[string]string{"date": "13/01", "start-time": "21:00", "end-time": "19:00"},
			want:   []string{i18n.PollEditDateInvalid, i18n.PollEditInvalidRange},
		},
		{
			name:   "a malformed date still checks an entered end against the kept start",
			values: map[string]string{"date": "xx", "end-time": "00:00"},
			want:   []string{i18n.PollEditDateInvalid, i18n.PollEditInvalidRange},
		},
		{
			name:   "a malformed time skips the order of the times",
			values: map[string]string{"start-time": "7pm", "end-time": "00:00"},
			want:   []string{i18n.PollEditStartTimeInvalid},
		},
		{
			name:   "a start in the past that also comes after the end",
			values: map[string]string{"date": "12/01", "start-time": "11:00", "end-time": "10:00"},
			want:   []string{i18n.PollEditInvalidRange, i18n.PollEditStartInPast},
		},
		{
			name:   "a description of only spaces and a malformed date",
			values: map[string]string{"date": "12-20", "description": " \n\u3000 "},
			want:   []string{i18n.PollEditDateInvalid, i18n.PollEditBlankText},
		},
		{
			name:   "a description of only the poll link and a malformed end",
			values: map[string]string{"end-time": "9", "description": enFooter()},
			want:   []string{i18n.PollEditEndTimeInvalid, i18n.PollEditBlankText},
		},
		{
			name: "a description over the limit and a voice channel the invoker cannot view",
			setup: func(f *fakePollSession) {
				f.channelResults[testOtherVoiceChannelID] = voiceChannel(testOtherVoiceChannelID, memberDeny(testCreatorID, discordgo.PermissionViewChannel))
			},
			values: map[string]string{"description": strings.Repeat("あ", 1000), "voice-channel": testOtherVoiceChannelID},
			want:   []string{tooLong, i18n.PollEditVoiceChannelUnavailable},
		},
		{
			name:  "a kept voice channel the invoker lost and a malformed date",
			event: func() *discordgo.GuildScheduledEvent { return voiceLinkedEvent(timePtr(editCurrentEnd)) },
			setup: func(f *fakePollSession) {
				f.channelResults[testVoiceChannelID] = voiceChannel(testVoiceChannelID, memberDeny(testCreatorID, discordgo.PermissionVoiceConnect))
			},
			values: map[string]string{"date": "12-20"},
			want:   []string{i18n.PollEditDateInvalid, i18n.PollEditVoiceChannelNoAccess},
		},
		{
			name:   "a kept voice channel that was deleted and a malformed date",
			event:  func() *discordgo.GuildScheduledEvent { return voiceLinkedEvent(timePtr(editCurrentEnd)) },
			setup:  func(f *fakePollSession) { delete(f.channelResults, testVoiceChannelID) },
			values: map[string]string{"date": "12-20"},
			want:   []string{i18n.PollEditDateInvalid, i18n.PollEditVoiceChannelNoAccess},
		},
		{
			name:  "a kept voice channel the bot cannot see and a malformed date",
			event: func() *discordgo.GuildScheduledEvent { return voiceLinkedEvent(timePtr(editCurrentEnd)) },
			setup: func(f *fakePollSession) {
				f.channelErrs = map[string]error{testVoiceChannelID: restError(http.StatusForbidden, discordgo.ErrCodeMissingAccess, "Missing Access")}
			},
			values: map[string]string{"date": "12-20"},
			want:   []string{i18n.PollEditDateInvalid, i18n.PollEditVoiceChannelNoAccess},
		},
		{
			name:   "a kept voice channel now in another server and a malformed date",
			event:  func() *discordgo.GuildScheduledEvent { return voiceLinkedEvent(timePtr(editCurrentEnd)) },
			setup:  func(f *fakePollSession) { f.channelResults[testVoiceChannelID].GuildID = "999999999999999999" },
			values: map[string]string{"date": "12-20"},
			want:   []string{i18n.PollEditDateInvalid, i18n.PollEditVoiceChannelNoAccess},
		},
		{
			name:  "a kept channel that is no longer a voice channel and a malformed date",
			event: func() *discordgo.GuildScheduledEvent { return voiceLinkedEvent(timePtr(editCurrentEnd)) },
			setup: func(f *fakePollSession) {
				f.channelResults[testVoiceChannelID].Type = discordgo.ChannelTypeGuildStageVoice
			},
			values: map[string]string{"date": "12-20"},
			want:   []string{i18n.PollEditDateInvalid, i18n.PollEditVoiceChannelNoAccess},
		},
		{
			name: "a voice channel the bot cannot join and a start in the past",
			setup: func(f *fakePollSession) {
				f.channelResults[testOtherVoiceChannelID] = voiceChannel(testOtherVoiceChannelID, memberDeny(testBotUserID, discordgo.PermissionVoiceConnect))
			},
			values: map[string]string{"date": "12/01", "start-time": "11:00", "end-time": "13:00", "voice-channel": testOtherVoiceChannelID},
			want:   []string{i18n.PollEditStartInPast, i18n.PollEditBotVoicePermission},
		},
		{
			name: "a voice channel check that fails and a malformed start",
			setup: func(f *fakePollSession) {
				f.channelErrs = map[string]error{testOtherVoiceChannelID: errors.New("discord unavailable")}
			},
			values: map[string]string{"start-time": "7pm", "voice-channel": testOtherVoiceChannelID},
			want:   []string{i18n.PollEditStartTimeInvalid, i18n.PollEditFailed},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			event := scheduledLinkedEvent()
			if tt.event != nil {
				event = tt.event()
			}
			fake := editSessionWith(event)
			for _, channel := range fake.channelResults {
				channel.Name = secretChannelName
			}
			if tt.setup != nil {
				tt.setup(fake)
			}
			for _, channel := range fake.channelResults {
				channel.Name = secretChannelName
			}
			customID, values := openEditModal(t, fake, discordgo.EnglishUS)
			for field, value := range tt.values {
				values[field] = value
			}

			submitFormValues(t, fake, customID, values, discordgo.EnglishUS)

			assertNotEdited(t, fake)
			notice := assertEditNotice(t, fake, tt.want...)
			if text := fmt.Sprintf("%s %+v", notice.Content, notice.Embeds); strings.Contains(text, secretChannelName) {
				t.Errorf("notice %s reveals a channel name", text)
			}
		})
	}
}

func TestHandleEditModal_TemporaryFailuresOfferTheForm(t *testing.T) {
	i18n := GetI18n(discordgo.EnglishUS)
	tests := []struct {
		name   string
		event  func() *discordgo.GuildScheduledEvent
		setup  func(*fakePollSession)
		edited bool
	}{
		{name: "the events cannot be listed", setup: func(f *fakePollSession) { f.guildScheduledEventsErr = errors.New("discord unavailable") }},
		{name: "the event cannot be fetched again", setup: func(f *fakePollSession) {
			f.scheduledEventFn = func(string, string) (*discordgo.GuildScheduledEvent, error) {
				return nil, errors.New("discord unavailable")
			}
		}},
		{
			name:  "the kept voice channel cannot be checked",
			event: func() *discordgo.GuildScheduledEvent { return voiceLinkedEvent(timePtr(editCurrentEnd)) },
			setup: func(f *fakePollSession) { f.guildErr = errors.New("discord unavailable") },
		},
		{name: "the bot member cannot be fetched", event: func() *discordgo.GuildScheduledEvent { return voiceLinkedEvent(timePtr(editCurrentEnd)) },
			setup: func(f *fakePollSession) { f.guildMemberErr = errors.New("discord unavailable") }},
		{name: "the event cannot be updated", setup: func(f *fakePollSession) { f.guildScheduledEventEditErr = errors.New("discord unavailable") }, edited: true},
	}
	for _, tt := range tests {
		for _, locale := range []discordgo.Locale{discordgo.EnglishUS, discordgo.Japanese} {
			t.Run(tt.name+"/"+string(locale), func(t *testing.T) {
				event := scheduledLinkedEvent()
				if tt.event != nil {
					event = tt.event()
				}
				fake := editSessionWith(event)
				customID, values := openEditModal(t, fake, locale)
				tt.setup(fake)
				values["date"] = "12/20"

				submitFormValues(t, fake, customID, values, locale)

				if !tt.edited {
					assertNotEdited(t, fake)
				}
				assertEditNotice(t, fake, GetI18n(locale).PollEditFailed)
			})
		}
	}
	if !strings.Contains(i18n.PollEditFailed, "try again") || !strings.Contains(GetI18n(discordgo.Japanese).PollEditFailed, "もう一度お試しください") {
		t.Errorf("PollEditFailed = %q, want it to ask to try again", i18n.PollEditFailed)
	}
}

func TestHandleEditModal_NoNoticeOutsideItsConditions(t *testing.T) {
	i18n := GetI18n(discordgo.EnglishUS)
	started := linkedEvent(testEventID, discordgo.GuildScheduledEventStatusActive, editCurrentStart, editCurrentEnd)
	tests := []struct {
		name   string
		fake   func() *fakePollSession
		submit func(t *testing.T, fake *fakePollSession) *discordgo.Interaction
		want   string
	}{
		{
			name: "a bystander with a malformed date",
			fake: func() *fakePollSession { return editSessionWith(scheduledLinkedEvent()) },
			submit: func(t *testing.T, fake *fakePollSession) *discordgo.Interaction {
				customID, values := openEditModal(t, fake, discordgo.EnglishUS)
				values["date"] = "12-20"
				return withEditModalValues(t, inGuild(newBystanderInteraction()), customID, values)
			},
			want: i18n.PollEditNoPermission,
		},
		{
			name: "nothing changed",
			fake: func() *fakePollSession { return editSessionWith(scheduledLinkedEvent()) },
			submit: func(t *testing.T, fake *fakePollSession) *discordgo.Interaction {
				customID, values := openEditModal(t, fake, discordgo.EnglishUS)
				return withEditModalValues(t, inGuild(newCreatorInteraction()), customID, values)
			},
			want: i18n.PollEditNothingToChange,
		},
		{
			name: "a form of an earlier layout with a malformed date",
			fake: func() *fakePollSession { return editSessionWith(scheduledLinkedEvent()) },
			submit: func(t *testing.T, _ *fakePollSession) *discordgo.Interaction {
				return withEditModalValues(t, inGuild(newCreatorInteraction()), "poll-edit:"+testPollMessageID+":"+legacyShownDigests,
					map[string]string{"date": "12-20"})
			},
			want: i18n.PollEditFormOutdated,
		},
		{
			name: "no linked event with a malformed date",
			fake: func() *fakePollSession { return editSessionWith(scheduledLinkedEvent()) },
			submit: func(t *testing.T, fake *fakePollSession) *discordgo.Interaction {
				customID, values := openEditModal(t, fake, discordgo.EnglishUS)
				fake.guildScheduledEventsResult = nil
				values["date"] = "12-20"
				return withEditModalValues(t, inGuild(newCreatorInteraction()), customID, values)
			},
			want: i18n.PollEditEventNotFound,
		},
		{
			name: "an event that started with a malformed date",
			fake: func() *fakePollSession { return editSessionWith(scheduledLinkedEvent()) },
			submit: func(t *testing.T, fake *fakePollSession) *discordgo.Interaction {
				customID, values := openEditModal(t, fake, discordgo.EnglishUS)
				fake.guildScheduledEventsResult = []*discordgo.GuildScheduledEvent{started}
				values["date"] = "12-20"
				return withEditModalValues(t, inGuild(newCreatorInteraction()), customID, values)
			},
			want: i18n.PollEditEventNotScheduled,
		},
		{
			name: "an event that ended just before the update with a malformed date",
			fake: func() *fakePollSession { return editSessionWith(scheduledLinkedEvent()) },
			submit: func(t *testing.T, fake *fakePollSession) *discordgo.Interaction {
				customID, values := openEditModal(t, fake, discordgo.EnglishUS)
				ended := scheduledLinkedEvent()
				ended.Status = discordgo.GuildScheduledEventStatusCompleted
				fake.guildScheduledEventResults = map[string]*discordgo.GuildScheduledEvent{testEventID: ended}
				values["date"] = "12-20"
				return withEditModalValues(t, inGuild(newCreatorInteraction()), customID, values)
			},
			want: i18n.PollEditEventNotScheduled,
		},
		{
			name: "an event deleted just before the update with a malformed date",
			fake: func() *fakePollSession { return editSessionWith(scheduledLinkedEvent()) },
			submit: func(t *testing.T, fake *fakePollSession) *discordgo.Interaction {
				customID, values := openEditModal(t, fake, discordgo.EnglishUS)
				fake.scheduledEventFn = func(string, string) (*discordgo.GuildScheduledEvent, error) {
					return nil, &discordgo.RESTError{Message: &discordgo.APIErrorMessage{Code: 10070, Message: "Unknown Guild Scheduled Event"}}
				}
				values["date"] = "12-20"
				return withEditModalValues(t, inGuild(newCreatorInteraction()), customID, values)
			},
			want: i18n.PollEditEventNotFound,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := tt.fake()
			interaction := tt.submit(t, fake)

			runModalEdit(t, fake, interaction, editNow)

			assertNotEdited(t, fake)
			assertPlainEditReply(t, fake, tt.want)
		})
	}

	t.Run("the poll message is gone", func(t *testing.T) {
		fake := editSessionWith(scheduledLinkedEvent())
		customID, values := openEditModal(t, fake, discordgo.EnglishUS)
		fake.channelMessageResult = nil
		fake.channelMessageErr = errors.New("unknown message")
		values["date"] = "12-20"

		runModalEdit(t, fake, withEditModalValues(t, inGuild(newCreatorInteraction()), customID, values), editNow)

		assertEphemeralRejection(t, fake, i18n.PollTargetNotFound)
	})
}

func TestEditNotice_FitsDiscordLimits(t *testing.T) {
	longestValues := map[string]string{
		"date":          strings.Repeat("_", scheduleInputMaxLength),
		"start-time":    strings.Repeat("😀", scheduleInputMaxLength),
		"end-time":      strings.Repeat("*", scheduleInputMaxLength),
		"voice-channel": "12345678901234567890",
		"description":   strings.Repeat("😀", eventDescriptionMaxLength/2) + strings.Repeat("`", eventDescriptionMaxLength/2),
	}

	for _, locale := range []discordgo.Locale{discordgo.EnglishUS, discordgo.Japanese} {
		i18n := GetI18n(locale)
		t.Run("every reason at once/"+string(locale), func(t *testing.T) {
			reasons := []string{
				i18n.PollEditDateInvalid, i18n.PollEditStartTimeInvalid, i18n.PollEditEndTimeInvalid,
				i18n.PollEditInvalidRange, i18n.PollEditStartInPast, i18n.PollEditBlankText,
				fmt.Sprintf(i18n.PollEditDescriptionTooLong, eventDescriptionMaxLength),
				i18n.PollEditVoiceChannelUnavailable, i18n.PollEditVoiceChannelNoAccess, i18n.PollEditBotVoicePermission, i18n.PollEditFailed,
			}
			digests := map[string]string{}
			for _, field := range editModalShownValues {
				digests[field] = shownValueDigest("")
			}
			form := editFormSubmission{submitted: longestValues, retryID: editRetryButtonID("12345678901234567890", digests)}

			message, isNotice := editFormReply(eventEditOutcome{reasons: reasons, retryable: true}, form, i18n)

			if !isNotice {
				t.Fatal("the notice was replaced by plain reasons")
			}
			assertNoticeWithinDiscordLimits(t, message)
		})

		t.Run("the longest input of the form/"+string(locale), func(t *testing.T) {
			fake := editSessionWith(scheduledLinkedEvent())
			customID, values := openEditModal(t, fake, locale)
			for field, value := range longestValues {
				values[field] = value
			}
			values["voice-channel"] = testOtherVoiceChannelID

			submitFormValues(t, fake, customID, values, locale)

			assertEditNotice(t, fake, i18n.PollEditDateInvalid, i18n.PollEditStartTimeInvalid, i18n.PollEditEndTimeInvalid,
				fmt.Sprintf(i18n.PollEditDescriptionTooLong, descriptionTextMaxLength(enFooter())))
			edit := fake.interactionResponseEditData
			assertNoticeWithinDiscordLimits(t, noticeMessage{content: *edit.Content, embeds: *edit.Embeds, components: *edit.Components})
		})
	}
}

func TestHandleFormRetryButton_RestoresTheSubmittedValues(t *testing.T) {
	description := "  Line one  with  inner  spaces\n\n**Date (MM/DD)**: 12/20\n- item _x_ `code` ~~s~~ ||spoiler||\n> quote # heading\n" +
		"<@123456789012345678> <#777777777777777770> @everyone https://example.com/a_b?c=d&e=f\n😀👍🏽 \\ back\\slash *(empty)*\n\n\t "
	values := map[string]string{
		"date":          "  12/2O ",
		"start-time":    "",
		"end-time":      "*(empty)*",
		"voice-channel": testOtherVoiceChannelID,
		"description":   description,
	}
	want := map[string]string{
		"date":          "12/2O",
		"start-time":    "",
		"end-time":      "*(empty)*",
		"voice-channel": testOtherVoiceChannelID,
		"description":   strings.TrimSpace(description),
	}
	for _, locales := range [][2]discordgo.Locale{
		{discordgo.EnglishUS, discordgo.EnglishUS},
		{discordgo.Japanese, discordgo.Japanese},
		{discordgo.Japanese, discordgo.EnglishUS},
		{discordgo.EnglishUS, discordgo.Japanese},
		{discordgo.French, discordgo.Japanese},
	} {
		shownIn, pressedIn := locales[0], locales[1]
		t.Run(string(shownIn)+" to "+string(pressedIn), func(t *testing.T) {
			fake := editSessionWith(scheduledLinkedEvent())
			customID, shown := openEditModal(t, fake, shownIn)
			for field, value := range values {
				shown[field] = value
			}
			submitFormValues(t, fake, customID, shown, shownIn)
			i18n := GetI18n(shownIn)
			notice := assertEditNotice(t, fake, i18n.PollEditDateInvalid, i18n.PollEditEndTimeInvalid)

			for press := range 2 {
				pressRetryButton(t, fake, retryButtonInteraction(t, notice, pressedIn))

				if !reflect.DeepEqual(fake.calls, []string{"Channel", "Guild", "InteractionRespond"}) {
					t.Errorf("press %d: calls = %v, want only the voice channel check before the form", press, fake.calls)
				}
				reopenedID, restored := shownModal(t, fake)
				if !reflect.DeepEqual(restored, want) {
					t.Errorf("press %d: restored = %q, want %q", press, restored, want)
				}
				if reopenedID == customID || !IsEditModal(reopenedID) || len(reopenedID) > discordCustomIDMaxLength {
					t.Errorf("press %d: custom ID = %q, want an edit form ID within the limit that differs from %q", press, reopenedID, customID)
				}
				if fake.interactionRespondArg.Data.Title != GetI18n(pressedIn).PollEditModalTitle {
					t.Errorf("press %d: title = %q, want the %s title", press, fake.interactionRespondArg.Data.Title, pressedIn)
				}
				if label := shownModalFieldByID(t, fake, "date").Label; label != GetI18n(pressedIn).PollEditDateLabel {
					t.Errorf("press %d: date label = %q, want the %s label", press, label, pressedIn)
				}
			}
			if len(fake.interactionResponseEdits) != 1 {
				t.Errorf("notice updates = %d, want the notice left as it was by the presses", len(fake.interactionResponseEdits)-1)
			}
		})
	}
}

func TestHandleFormRetryButton_KeepsLongestInputs(t *testing.T) {
	for name, description := range map[string]string{
		"1000 characters":        strings.Repeat("あ", eventDescriptionMaxLength),
		"1000 marks":             strings.Repeat("*", eventDescriptionMaxLength),
		"1000 emoji":             strings.Repeat("😀", eventDescriptionMaxLength),
		"500 lines of marks":     strings.Repeat("_\n", eventDescriptionMaxLength/2),
		"a backslash at the end": strings.Repeat("a", eventDescriptionMaxLength-1) + "\\",
	} {
		t.Run(name, func(t *testing.T) {
			fake := editSessionWith(scheduledLinkedEvent())
			_, _, restored := reopenFromNotice(t, fake, map[string]string{"description": description, "date": "!!!!!!!!!!"}, discordgo.EnglishUS)

			if restored["description"] != strings.TrimSpace(description) || restored["date"] != "!!!!!!!!!!" {
				t.Errorf("restored = %q, want the description and date as submitted", restored)
			}
		})
	}
}

func TestHandleFormRetryButton_VoiceChannel(t *testing.T) {
	tests := []struct {
		name      string
		selected  string
		setup     func(*fakePollSession)
		wantShown string
		reselect  bool
	}{
		{name: "nothing selected"},
		{name: "a voice channel the invoker can join", selected: testOtherVoiceChannelID, wantShown: testOtherVoiceChannelID},
		{name: "a voice channel the invoker can no longer view", selected: testOtherVoiceChannelID, reselect: true, setup: func(f *fakePollSession) {
			f.channelResults[testOtherVoiceChannelID] = voiceChannel(testOtherVoiceChannelID, memberDeny(testCreatorID, discordgo.PermissionViewChannel))
		}},
		{name: "a deleted voice channel", selected: testOtherVoiceChannelID, reselect: true, setup: func(f *fakePollSession) {
			delete(f.channelResults, testOtherVoiceChannelID)
		}},
		{name: "a voice channel that cannot be checked", selected: testOtherVoiceChannelID, reselect: true, setup: func(f *fakePollSession) {
			f.channelErrs = map[string]error{testOtherVoiceChannelID: errors.New("discord unavailable")}
		}},
	}
	locales := []discordgo.Locale{discordgo.EnglishUS, discordgo.Japanese}
	descriptions := map[discordgo.Locale]map[bool]string{}
	for _, tt := range tests {
		for _, locale := range locales {
			t.Run(tt.name+"/"+string(locale), func(t *testing.T) {
				fake := editSessionWith(scheduledLinkedEvent())
				customID, values := openEditModal(t, fake, locale)
				values["date"], values["voice-channel"] = "12-20", tt.selected
				submitFormValues(t, fake, customID, values, locale)
				notice := assertEditNotice(t, fake, GetI18n(locale).PollEditDateInvalid)
				for _, channel := range fake.channelResults {
					channel.Name = secretChannelName
				}
				if tt.setup != nil {
					tt.setup(fake)
				}

				pressRetryButton(t, fake, retryButtonInteraction(t, notice, locale))

				_, restored := shownModal(t, fake)
				if restored["voice-channel"] != tt.wantShown {
					t.Errorf("voice channel shown = %q, want %q", restored["voice-channel"], tt.wantShown)
				}
				description := shownModalFieldByID(t, fake, "voice-channel").Description
				if !strings.Contains(description, "/poll-edit") || !withinDiscordLength(description, discordLabelDescriptionMaxLength) {
					t.Errorf("description = %q, want /poll-edit within the limit", description)
				}
				if strings.Contains(description, testOtherVoiceChannelID) || strings.Contains(description, secretChannelName) {
					t.Errorf("description = %q reveals the channel", description)
				}
				if descriptions[locale] == nil {
					descriptions[locale] = map[bool]string{}
				}
				if previous, seen := descriptions[locale][tt.reselect]; seen && previous != description {
					t.Errorf("description = %q, want the same %q for every such case", description, previous)
				}
				descriptions[locale][tt.reselect] = description
			})
		}
	}
	for _, locale := range locales {
		if descriptions[locale][true] == descriptions[locale][false] {
			t.Errorf("%s: description %q does not ask to select the channel again", locale, descriptions[locale][true])
		}
		if descriptions[locale][false] != GetI18n(locale).PollEditVoiceChannelHint {
			t.Errorf("%s: description = %q, want the /poll-edit hint without the current location", locale, descriptions[locale][false])
		}
	}

	t.Run("a check that hangs leaves the channel unselected in time", func(t *testing.T) {
		fake := editSessionWith(scheduledLinkedEvent())
		customID, values := openEditModal(t, fake, discordgo.EnglishUS)
		values["date"], values["voice-channel"] = "12-20", testOtherVoiceChannelID
		submitFormValues(t, fake, customID, values, discordgo.EnglishUS)
		notice := assertEditNotice(t, fake, GetI18n(discordgo.EnglishUS).PollEditDateInvalid)
		release := make(chan struct{})
		t.Cleanup(func() { close(release) })
		fake.channelFn = func(string) (*discordgo.Channel, error) {
			<-release
			return nil, errors.New("too late")
		}

		started := time.Now()
		if err := HandleFormRetryButton(fake, retryButtonInteraction(t, notice, discordgo.EnglishUS)); err != nil {
			t.Fatalf("HandleFormRetryButton returned unexpected error: %v", err)
		}

		if elapsed := time.Since(started); elapsed > 2500*time.Millisecond {
			t.Errorf("the form took %v, want it well within Discord's 3-second window", elapsed)
		}
		_, restored := shownModal(t, fake)
		if restored["voice-channel"] != "" || restored["date"] != "12-20" {
			t.Errorf("restored = %q, want the values without a voice channel", restored)
		}
	})
}

func TestHandleFormRetryButton_OpensAfterThePollAndEventAreGone(t *testing.T) {
	fake := editSessionWith(scheduledLinkedEvent())
	customID, values := openEditModal(t, fake, discordgo.EnglishUS)
	values["date"], values["description"] = "12-20", "Bring snacks"
	submitFormValues(t, fake, customID, values, discordgo.EnglishUS)
	notice := assertEditNotice(t, fake, GetI18n(discordgo.EnglishUS).PollEditDateInvalid)
	gone := &fakePollSession{channelMessageErr: errors.New("unknown message"), guildScheduledEventsErr: errors.New("unknown")}

	pressRetryButton(t, gone, retryButtonInteraction(t, notice, discordgo.EnglishUS))

	if !reflect.DeepEqual(gone.calls, []string{"InteractionRespond"}) {
		t.Errorf("calls = %v, want only the form", gone.calls)
	}
	if _, restored := shownModal(t, gone); restored["date"] != "12-20" || restored["description"] != "Bring snacks" {
		t.Errorf("restored = %q, want the submitted values", restored)
	}
}

func TestHandleFormRetryButton_CannotRestore(t *testing.T) {
	notice := func(t *testing.T) *discordgo.Message {
		t.Helper()
		fake := editSessionWith(scheduledLinkedEvent())
		customID, values := openEditModal(t, fake, discordgo.EnglishUS)
		values["date"] = "12-20"
		submitFormValues(t, fake, customID, values, discordgo.EnglishUS)
		return assertEditNotice(t, fake, GetI18n(discordgo.EnglishUS).PollEditDateInvalid)
	}
	tests := []struct {
		name   string
		tamper func(*discordgo.Interaction)
	}{
		{"the message did not arrive", func(i *discordgo.Interaction) { i.Message = nil }},
		{"the message has no embeds", func(i *discordgo.Interaction) { i.Message.Embeds = nil }},
		{"the description embed is missing", func(i *discordgo.Interaction) { i.Message.Embeds = i.Message.Embeds[:1] }},
		{"a field is missing", func(i *discordgo.Interaction) { i.Message.Embeds[0].Fields = i.Message.Embeds[0].Fields[1:] }},
		{"a value is not escaped", func(i *discordgo.Interaction) { i.Message.Embeds[0].Fields[0].Value = "**12/20**" }},
		{"a value ends in a lone backslash", func(i *discordgo.Interaction) { i.Message.Embeds[0].Fields[1].Value = "19\\" }},
		{"the voice channel is not a mention", func(i *discordgo.Interaction) { i.Message.Embeds[0].Fields[3].Value = "General" }},
		{"a value is longer than its field", func(i *discordgo.Interaction) { i.Message.Embeds[0].Fields[0].Value = strings.Repeat("1", 11) }},
		{"the button names a form of an earlier layout", func(i *discordgo.Interaction) {
			i.Data = discordgo.MessageComponentInteractionData{CustomID: "poll-retry:edit:v1:" + testPollMessageID + ":" + legacyShownDigests}
		}},
		{"the button names no message", func(i *discordgo.Interaction) {
			i.Data = discordgo.MessageComponentInteractionData{CustomID: "poll-retry:edit:v1:v3:not-a-message:" + legacyShownDigests}
		}},
		{"the button names no notice layout", func(i *discordgo.Interaction) {
			i.Data = discordgo.MessageComponentInteractionData{CustomID: "poll-retry:edit:v3:" + testPollMessageID + ":" + legacyShownDigests}
		}},
		{"the button names an unknown notice layout", func(i *discordgo.Interaction) {
			i.Data = discordgo.MessageComponentInteractionData{CustomID: "poll-retry:edit:v0:v3:" + testPollMessageID + ":" + legacyShownDigests}
		}},
		{"the button names an unknown form", func(i *discordgo.Interaction) {
			i.Data = discordgo.MessageComponentInteractionData{CustomID: "poll-retry:unknown:" + testPollMessageID}
		}},
	}
	for _, tt := range tests {
		for _, locale := range []discordgo.Locale{discordgo.EnglishUS, discordgo.Japanese} {
			t.Run(tt.name+"/"+string(locale), func(t *testing.T) {
				fake := &fakePollSession{}
				interaction := retryButtonInteraction(t, notice(t), locale)
				tt.tamper(interaction)

				pressRetryButton(t, fake, interaction)

				if !reflect.DeepEqual(fake.calls, []string{"InteractionRespond"}) {
					t.Errorf("calls = %v, want only the reply, leaving the notice as it was", fake.calls)
				}
				assertEphemeralRejection(t, fake, GetI18n(locale).PollFormRestoreFailed)
			})
		}
	}
}

func TestHandleEditModal_ResubmittedForm(t *testing.T) {
	en := GetI18n(discordgo.EnglishUS)

	t.Run("resubmitted as is it is checked again and the notice is replaced", func(t *testing.T) {
		fake := editSessionWith(scheduledLinkedEvent())
		notice, customID, values := reopenFromNotice(t, fake, map[string]string{"date": "12-20", "description": "Bring snacks"}, discordgo.EnglishUS)

		if err := resubmit(t, fake, notice, customID, values, discordgo.EnglishUS); err != nil {
			t.Fatalf("handleEditModal returned unexpected error: %v", err)
		}

		assertDeferredNoticeUpdate(t, fake)
		assertNotEdited(t, fake)
		next := assertFollowupNotice(t, onlyFollowup(t, fake), en.PollEditDateInvalid)
		assertNoticeRetired(t, fake, en.PollFormNoticeSuperseded)

		pressRetryButton(t, fake, retryButtonInteraction(t, next, discordgo.EnglishUS))
		if _, restored := shownModal(t, fake); restored["date"] != "12-20" || restored["description"] != "Bring snacks" {
			t.Errorf("restored = %q, want the latest values from the new notice", restored)
		}
	})

	t.Run("the latest values are kept through every resubmission", func(t *testing.T) {
		fake := editSessionWith(scheduledLinkedEvent())
		notice, customID, values := reopenFromNotice(t, fake, map[string]string{"date": "12-20"}, discordgo.EnglishUS)
		for round, date := range []string{"12/2", "1220", "12/20"} {
			values["date"] = date
			values["start-time"] = "7pm"
			*fake = *resetRecords(fake)
			if err := resubmit(t, fake, notice, customID, values, discordgo.EnglishUS); err != nil {
				t.Fatalf("round %d: handleEditModal returned unexpected error: %v", round, err)
			}
			want := []string{en.PollEditStartTimeInvalid}
			if date != "12/20" {
				want = append(want, en.PollEditDateInvalid)
			}
			notice = assertFollowupNotice(t, onlyFollowup(t, fake), want...)
			assertNoticeRetired(t, fake, en.PollFormNoticeSuperseded)
			pressRetryButton(t, fake, retryButtonInteraction(t, notice, discordgo.EnglishUS))
			customID, values = shownModal(t, fake)
			if values["date"] != date {
				t.Fatalf("round %d: restored date = %q, want %q", round, values["date"], date)
			}
		}
	})

	t.Run("only the fields changed from the first values are updated", func(t *testing.T) {
		fake := editSessionWith(describedLinkedEvent())
		notice, customID, values := reopenFromNotice(t, fake, map[string]string{"date": "12-20", "description": "Bring snacks", "end-time": ""}, discordgo.EnglishUS)
		values["date"], values["description"], values["start-time"] = "12/20", "Old text", "19:00"

		if err := resubmit(t, fake, notice, customID, values, discordgo.EnglishUS); err != nil {
			t.Fatalf("handleEditModal returned unexpected error: %v", err)
		}

		assertEventEdited(t, fake,
			time.Date(2026, time.December, 20, 19, 0, 0, 0, time.UTC),
			time.Date(2026, time.December, 20, 23, 59, 59, 0, time.UTC))
		followup := onlyFollowup(t, fake)
		if want := scheduleSuccess(en, "12/20 19:00–23:59"); followup.Content != want || len(followup.Embeds) != 0 || len(followup.Components) != 0 {
			t.Errorf("follow-up = %+v, want only %q", followup, want)
		}
		if followup.Flags&discordgo.MessageFlagsEphemeral == 0 || followup.AllowedMentions == nil {
			t.Errorf("follow-up = %+v, want it ephemeral without mentions", followup)
		}
		assertNoticeRetired(t, fake, en.PollFormNoticeSubmitted)
	})

	t.Run("changes made meanwhile by others are kept", func(t *testing.T) {
		fake := editSessionWith(scheduledLinkedEvent())
		notice, customID, values := reopenFromNotice(t, fake, map[string]string{"start-time": "7pm"}, discordgo.EnglishUS)
		moved := scheduledLinkedEvent()
		moved.ScheduledStartTime = time.Date(2026, time.December, 15, 19, 0, 0, 0, time.UTC)
		moved.ScheduledEndTime = timePtr(time.Date(2026, time.December, 15, 21, 0, 0, 0, time.UTC))
		moved.Description = "Changed by someone else\n\n" + enFooter()
		fake.guildScheduledEventsResult = []*discordgo.GuildScheduledEvent{moved}
		values["start-time"] = "10:00"

		if err := resubmit(t, fake, notice, customID, values, discordgo.EnglishUS); err != nil {
			t.Fatalf("handleEditModal returned unexpected error: %v", err)
		}

		assertEventEdited(t, fake,
			time.Date(2026, time.December, 15, 10, 0, 0, 0, time.UTC),
			time.Date(2026, time.December, 15, 21, 0, 0, 0, time.UTC))
	})

	t.Run("values put back to the first ones change nothing", func(t *testing.T) {
		fake := editSessionWith(describedLinkedEvent())
		notice, customID, values := reopenFromNotice(t, fake, map[string]string{"date": "12-20", "description": "  Old text  "}, discordgo.EnglishUS)
		if values["description"] != "Old text" {
			t.Fatalf("restored description = %q, want it without the surrounding spaces", values["description"])
		}
		values["date"] = "12/10"

		if err := resubmit(t, fake, notice, customID, values, discordgo.EnglishUS); err != nil {
			t.Fatalf("handleEditModal returned unexpected error: %v", err)
		}

		assertNotEdited(t, fake)
		if followup := onlyFollowup(t, fake); followup.Content != en.PollEditNothingToChange || len(followup.Embeds) != 0 || len(followup.Components) != 0 {
			t.Errorf("follow-up = %+v, want only %q", followup, en.PollEditNothingToChange)
		}
		assertNoticeKept(t, fake)
	})

	t.Run("a bystander resubmitting learns nothing", func(t *testing.T) {
		fake := editSessionWith(scheduledLinkedEvent())
		notice, customID, values := reopenFromNotice(t, fake, map[string]string{"date": "12-20"}, discordgo.EnglishUS)
		interaction := withEditModalValues(t, inGuild(newBystanderInteraction()), customID, values)
		interaction.Message = notice

		runModalEdit(t, fake, interaction, editNow)

		if want := []string{"ChannelMessage", "InteractionRespond", "FollowupMessageCreate"}; !reflect.DeepEqual(fake.calls, want) {
			t.Errorf("calls = %v, want %v", fake.calls, want)
		}
		if followup := onlyFollowup(t, fake); followup.Content != en.PollEditNoPermission || len(followup.Embeds) != 0 || len(followup.Components) != 0 {
			t.Errorf("follow-up = %+v, want only %q", followup, en.PollEditNoPermission)
		}
		assertNoticeKept(t, fake)
	})

	t.Run("a notice that cannot be updated still gets its successor", func(t *testing.T) {
		fake := editSessionWith(scheduledLinkedEvent())
		notice, customID, values := reopenFromNotice(t, fake, map[string]string{"date": "12-20"}, discordgo.EnglishUS)
		fake.interactionResponseEditErr = errors.New("unknown message")

		if err := resubmit(t, fake, notice, customID, values, discordgo.EnglishUS); err != nil {
			t.Fatalf("handleEditModal returned unexpected error: %v", err)
		}

		assertFollowupNotice(t, onlyFollowup(t, fake), en.PollEditDateInvalid)
	})

	t.Run("a notice that cannot be updated does not affect a success", func(t *testing.T) {
		fake := editSessionWith(scheduledLinkedEvent())
		notice, customID, values := reopenFromNotice(t, fake, map[string]string{"date": "12-20"}, discordgo.EnglishUS)
		fake.interactionResponseEditErr = errors.New("unknown message")
		values["date"] = "12/20"

		if err := resubmit(t, fake, notice, customID, values, discordgo.EnglishUS); err != nil {
			t.Fatalf("handleEditModal returned unexpected error: %v", err)
		}

		if len(fake.guildScheduledEventEdits) != 1 {
			t.Fatalf("edits = %+v, want the event updated", fake.guildScheduledEventEdits)
		}
		if followup := onlyFollowup(t, fake); followup.Content != scheduleSuccess(en, "12/20 00:00–23:59") {
			t.Errorf("follow-up = %q, want the success", followup.Content)
		}
	})

	t.Run("a result that cannot be sent leaves the notice usable", func(t *testing.T) {
		fake := editSessionWith(scheduledLinkedEvent())
		notice, customID, values := reopenFromNotice(t, fake, map[string]string{"date": "12-20"}, discordgo.EnglishUS)
		fake.followupMessageErr = errors.New("discord unavailable")

		if err := resubmit(t, fake, notice, customID, values, discordgo.EnglishUS); err == nil {
			t.Fatal("handleEditModal returned no error, want the failed follow-up reported")
		}

		assertNoticeKept(t, fake)
	})

	t.Run("the notice is retired in the language of the resubmission", func(t *testing.T) {
		fake := editSessionWith(scheduledLinkedEvent())
		notice, customID, values := reopenFromNotice(t, fake, map[string]string{"date": "12-20"}, discordgo.EnglishUS)
		ja := GetI18n(discordgo.Japanese)

		if err := resubmit(t, fake, notice, customID, values, discordgo.Japanese); err != nil {
			t.Fatalf("handleEditModal returned unexpected error: %v", err)
		}

		assertFollowupNotice(t, onlyFollowup(t, fake), ja.PollEditDateInvalid)
		assertNoticeRetired(t, fake, ja.PollFormNoticeSuperseded)
	})
}

func TestFormRetryButton_IsNotMistakenForOtherComponents(t *testing.T) {
	digests := map[string]string{}
	for _, field := range editModalShownValues {
		digests[field] = shownValueDigest("")
	}
	retry := editRetryButtonID("12345678901234567890", digests)
	if len(retry) > 100 || !strings.HasPrefix(retry, editRetryButtonPrefix+"v1:") {
		t.Errorf("retry button ID = %q, want an Edit Event retry ID of the current notice layout within 100 characters", retry)
	}
	if !IsFormRetryButton(retry) || IsDeleteButton(retry) || IsEditModal(retry) || IsCreateModal(retry) {
		t.Errorf("retry button ID %q is mistaken for another component", retry)
	}
	for _, other := range []string{
		deleteCustomID(deleteModePoll, deleteActionConfirm, testPollMessageID),
		deleteCustomID(deleteModeEvent, deleteActionCancel, testPollMessageID),
		editModalCustomID(testPollMessageID, map[string]string{}),
		createModalCustomID,
	} {
		if IsFormRetryButton(other) {
			t.Errorf("IsFormRetryButton(%q) = true, want false", other)
		}
	}
}
