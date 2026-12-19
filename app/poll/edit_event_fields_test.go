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

	"github.com/bwmarrin/discordgo"
)

const (
	testOtherVoiceChannelID = "777777777777777771"
	testMemberRoleID        = "888888888888888881"
	testAdminRoleID         = "888888888888888882"
)

func enFooter() string {
	return pollMessageFooter(GetI18n(discordgo.EnglishUS), pollMessageURL())
}

func voiceChannel(id string, overwrites ...*discordgo.PermissionOverwrite) *discordgo.Channel {
	return &discordgo.Channel{ID: id, GuildID: testGuildID, Type: discordgo.ChannelTypeGuildVoice, PermissionOverwrites: overwrites}
}

func memberDeny(userID string, deny int64) *discordgo.PermissionOverwrite {
	return &discordgo.PermissionOverwrite{ID: userID, Type: discordgo.PermissionOverwriteTypeMember, Deny: deny}
}

func everyoneDeny(deny int64) *discordgo.PermissionOverwrite {
	return &discordgo.PermissionOverwrite{ID: testGuildID, Type: discordgo.PermissionOverwriteTypeRole, Deny: deny}
}

func roleAllow(roleID string, allow int64) *discordgo.PermissionOverwrite {
	return &discordgo.PermissionOverwrite{ID: roleID, Type: discordgo.PermissionOverwriteTypeRole, Allow: allow}
}

func voiceGuild() *discordgo.Guild {
	return &discordgo.Guild{
		ID:      testGuildID,
		OwnerID: "owner-1",
		Roles: []*discordgo.Role{
			{ID: testGuildID, Permissions: discordgo.PermissionViewChannel | discordgo.PermissionVoiceConnect},
			{ID: testMemberRoleID},
			{ID: testAdminRoleID, Permissions: discordgo.PermissionAdministrator},
		},
	}
}

func withVoiceAccess(fake *fakePollSession) *fakePollSession {
	fake.channelResults = map[string]*discordgo.Channel{
		testVoiceChannelID:      voiceChannel(testVoiceChannelID),
		testOtherVoiceChannelID: voiceChannel(testOtherVoiceChannelID),
	}
	fake.guildResult = voiceGuild()
	fake.guildMembers = map[string]*discordgo.Member{testBotUserID: {User: &discordgo.User{ID: testBotUserID}}}
	return fake
}

func voiceLinkedEvent(end *time.Time) *discordgo.GuildScheduledEvent {
	event := voiceBotEvent(testEventID, testVoiceChannelID)
	event.Name = "(🗳️Voting)予定調整"
	event.Status = discordgo.GuildScheduledEventStatusScheduled
	event.ScheduledStartTime = editCurrentStart
	event.ScheduledEndTime = end
	event.Description = enFooter()
	return event
}

func editSessionWith(event *discordgo.GuildScheduledEvent) *fakePollSession {
	return withVoiceAccess(&fakePollSession{
		channelMessageResult:       newDeletablePollMessage(),
		guildScheduledEventsResult: []*discordgo.GuildScheduledEvent{event},
	})
}

func slashEdit(options ...*discordgo.ApplicationCommandInteractionDataOption) *discordgo.Interaction {
	return withEditSlashCommandData(inGuild(newCreatorInteraction()), testPollMessageID, options...)
}

func channelOption(name, channelID string) *discordgo.ApplicationCommandInteractionDataOption {
	return &discordgo.ApplicationCommandInteractionDataOption{Name: name, Type: discordgo.ApplicationCommandOptionChannel, Value: channelID}
}

func runSlashEdit(t *testing.T, fake *fakePollSession, interaction *discordgo.Interaction) {
	t.Helper()
	if err := editFromSlash(fake, interaction, testBotUserID, editNow); err != nil {
		t.Fatalf("editFromSlash returned unexpected error: %v", err)
	}
}

func runModalEdit(t *testing.T, fake *fakePollSession, interaction *discordgo.Interaction, now time.Time) {
	t.Helper()
	if err := handleEditModal(fake, interaction, testBotUserID, now); err != nil {
		t.Fatalf("handleEditModal returned unexpected error: %v", err)
	}
}

func onlyEditParams(t *testing.T, fake *fakePollSession) discordgo.GuildScheduledEventParams {
	t.Helper()
	if len(fake.guildScheduledEventEdits) != 1 {
		t.Fatalf("edits = %+v, want exactly one", fake.guildScheduledEventEdits)
	}
	edit := fake.guildScheduledEventEdits[0]
	if edit.guildID != testGuildID || edit.eventID != testEventID {
		t.Errorf("GuildScheduledEventEdit(%q, %q), want (%q, %q)", edit.guildID, edit.eventID, testGuildID, testEventID)
	}
	return *edit.params
}

func assertNotEdited(t *testing.T, fake *fakePollSession) {
	t.Helper()
	for _, call := range fake.calls {
		if call == "GuildScheduledEventEdit" {
			t.Fatalf("calls = %v, want the event left unchanged", fake.calls)
		}
	}
}

func successWith(i18n I18n, items ...string) string {
	return i18n.PollEditSuccess + "\n- " + strings.Join(items, "\n- ")
}

func timePtr(t time.Time) *time.Time {
	return &t
}

func TestEditFromSlash_Description(t *testing.T) {
	i18n := GetI18n(discordgo.EnglishUS)
	fake := editSessionWith(scheduledLinkedEvent())

	runSlashEdit(t, fake, slashEdit(stringOption("description", "Bring snacks")))

	want := discordgo.GuildScheduledEventParams{Description: "Bring snacks\n\n" + enFooter()}
	if got := onlyEditParams(t, fake); !reflect.DeepEqual(got, want) {
		t.Errorf("params = %+v, want %+v", got, want)
	}
	if got, want := editedContent(t, fake), successWith(i18n, i18n.PollEditChangedDescription); got != want {
		t.Errorf("content = %q, want %q", got, want)
	}
}

func TestEditFromSlash_DescriptionKeepsExactlyOnePollLink(t *testing.T) {
	jaFooter := pollMessageFooter(GetI18n(discordgo.Japanese), pollMessageURL())
	tests := []struct {
		name    string
		current string
		input   string
		want    string
	}{
		{"replacing an edited description", "Old text\n\n" + enFooter(), "New text", "New text\n\n" + enFooter()},
		{"input that repeats the poll link", "Old text\n\n" + enFooter(), "New text\n\n" + enFooter(), "New text\n\n" + enFooter()},
		{"a description without the poll link", "Edited in Discord", "New text", "New text\n\n" + enFooter()},
		{"the link label of the creation language stays", "旧\n\n" + jaFooter, "New text", "New text\n\n" + jaFooter},
		{"surrounding spaces are trimmed", enFooter(), "  New text \n", "New text\n\n" + enFooter()},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			event := scheduledLinkedEvent()
			event.Description = tt.current
			fake := editSessionWith(event)

			runSlashEdit(t, fake, slashEdit(stringOption("description", tt.input)))

			if got := onlyEditParams(t, fake).Description; got != tt.want {
				t.Errorf("Description = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestEditFromSlash_LocationChanges(t *testing.T) {
	i18n := GetI18n(discordgo.EnglishUS)
	tests := []struct {
		name     string
		event    *discordgo.GuildScheduledEvent
		option   *discordgo.ApplicationCommandInteractionDataOption
		want     discordgo.GuildScheduledEventParams
		wantJSON []string
		wantItem string
	}{
		{
			name:     "text to another text",
			event:    scheduledLinkedEvent(),
			option:   stringOption("location", "Shibuya Station"),
			want:     discordgo.GuildScheduledEventParams{EntityType: discordgo.GuildScheduledEventEntityTypeExternal, EntityMetadata: &discordgo.GuildScheduledEventEntityMetadata{Location: "Shibuya Station"}},
			wantJSON: []string{`"channel_id":null`},
			wantItem: "Location: Shibuya Station",
		},
		{
			name:     "text to a voice channel",
			event:    scheduledLinkedEvent(),
			option:   channelOption("voice-channel", testVoiceChannelID),
			want:     discordgo.GuildScheduledEventParams{EntityType: discordgo.GuildScheduledEventEntityTypeVoice, ChannelID: testVoiceChannelID},
			wantJSON: []string{`"channel_id":"` + testVoiceChannelID + `"`},
			wantItem: "Location: <#" + testVoiceChannelID + ">",
		},
		{
			name:   "a voice channel to text keeps the end time Discord requires",
			event:  voiceLinkedEvent(timePtr(editCurrentEnd)),
			option: stringOption("location", "Shibuya Station"),
			want: discordgo.GuildScheduledEventParams{
				EntityType:       discordgo.GuildScheduledEventEntityTypeExternal,
				EntityMetadata:   &discordgo.GuildScheduledEventEntityMetadata{Location: "Shibuya Station"},
				ScheduledEndTime: timePtr(editCurrentEnd),
			},
			wantJSON: []string{`"channel_id":null`, `"scheduled_end_time":`},
			wantItem: "Location: Shibuya Station",
		},
		{
			name:     "a voice channel to another voice channel",
			event:    voiceLinkedEvent(nil),
			option:   channelOption("voice-channel", testOtherVoiceChannelID),
			want:     discordgo.GuildScheduledEventParams{EntityType: discordgo.GuildScheduledEventEntityTypeVoice, ChannelID: testOtherVoiceChannelID},
			wantJSON: []string{`"channel_id":"` + testOtherVoiceChannelID + `"`},
			wantItem: "Location: <#" + testOtherVoiceChannelID + ">",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := editSessionWith(tt.event)

			runSlashEdit(t, fake, slashEdit(tt.option))

			got := onlyEditParams(t, fake)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("params = %+v, want %+v", got, tt.want)
			}
			body, err := json.Marshal(got)
			if err != nil {
				t.Fatalf("marshal params: %v", err)
			}
			for _, want := range tt.wantJSON {
				if !strings.Contains(string(body), want) {
					t.Errorf("request body %s does not contain %s", body, want)
				}
			}
			if got, want := editedContent(t, fake), successWith(i18n, tt.wantItem); got != want {
				t.Errorf("content = %q, want %q", got, want)
			}
		})
	}
}

func TestEditFromSlash_TextLocationForEventWithoutEndTime(t *testing.T) {
	i18n := GetI18n(discordgo.EnglishUS)

	t.Run("without an end time", func(t *testing.T) {
		fake := editSessionWith(voiceLinkedEvent(nil))

		runSlashEdit(t, fake, slashEdit(stringOption("location", "Shibuya Station")))

		assertNotEdited(t, fake)
		assertDeferredRejection(t, fake, i18n.PollEditEndTimeRequired)
	})

	t.Run("with an end time", func(t *testing.T) {
		fake := editSessionWith(voiceLinkedEvent(nil))

		runSlashEdit(t, fake, slashEdit(stringOption("location", "Shibuya Station"), stringOption("end-time", "21:00")))

		got := onlyEditParams(t, fake)
		wantEnd := time.Date(2026, time.December, 10, 21, 0, 0, 0, time.Local)
		if got.ScheduledStartTime == nil || !got.ScheduledStartTime.Equal(editCurrentStart) {
			t.Errorf("ScheduledStartTime = %v, want %v", got.ScheduledStartTime, editCurrentStart)
		}
		if got.ScheduledEndTime == nil || !got.ScheduledEndTime.Equal(wantEnd) {
			t.Errorf("ScheduledEndTime = %v, want %v", got.ScheduledEndTime, wantEnd)
		}
		if got.EntityType != discordgo.GuildScheduledEventEntityTypeExternal || got.EntityMetadata == nil || got.EntityMetadata.Location != "Shibuya Station" {
			t.Errorf("params = %+v, want a text location", got)
		}
		want := successWith(i18n, "Location: Shibuya Station", "Date and time: 12/10 00:00–21:00")
		if content := editedContent(t, fake); content != want {
			t.Errorf("content = %q, want %q", content, want)
		}
	})
}

func TestEditFromSlash_InputRejectionsLeaveTheEventUntouched(t *testing.T) {
	i18n := GetI18n(discordgo.EnglishUS)
	tests := []struct {
		name    string
		options []*discordgo.ApplicationCommandInteractionDataOption
		want    string
	}{
		{"nothing to change", nil, i18n.PollEditNothingToChange},
		{"blank date and times", []*discordgo.ApplicationCommandInteractionDataOption{stringOption("date", " "), stringOption("start-time", "")}, i18n.PollEditNothingToChange},
		{"a voice channel and a text location", []*discordgo.ApplicationCommandInteractionDataOption{
			stringOption("location", "Shibuya Station"), channelOption("voice-channel", testVoiceChannelID),
		}, i18n.PollEditLocationConflict},
		{"a description of only spaces", []*discordgo.ApplicationCommandInteractionDataOption{stringOption("description", "  \n ")}, i18n.PollEditBlankText},
		{"a location of only full-width spaces", []*discordgo.ApplicationCommandInteractionDataOption{stringOption("location", "\u3000\u3000")}, i18n.PollEditBlankText},
		{"a location over the limit", []*discordgo.ApplicationCommandInteractionDataOption{stringOption("location", strings.Repeat("あ", 101))}, fmt.Sprintf(i18n.PollEditLocationTooLong, 100)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := editSessionWith(scheduledLinkedEvent())

			runSlashEdit(t, fake, slashEdit(tt.options...))

			if !reflect.DeepEqual(fake.calls, editPermissionRejectedCalls) {
				t.Fatalf("calls = %v, want %v", fake.calls, editPermissionRejectedCalls)
			}
			assertDeferredRejection(t, fake, tt.want)
		})
	}
}

func TestEditFromSlash_LocationAtTheLimit(t *testing.T) {
	location := strings.Repeat("あ", 100)
	fake := editSessionWith(scheduledLinkedEvent())

	runSlashEdit(t, fake, slashEdit(stringOption("location", location)))

	if got := onlyEditParams(t, fake).EntityMetadata; got == nil || got.Location != location {
		t.Errorf("EntityMetadata = %+v, want location %q", got, location)
	}
}

func TestEditFromSlash_DescriptionLengthIncludesThePollLink(t *testing.T) {
	i18n := GetI18n(discordgo.EnglishUS)
	allowance := 1000 - len([]rune(enFooter())) - len("\n\n")
	tooLong := fmt.Sprintf(i18n.PollEditDescriptionTooLong, allowance)

	t.Run("at the limit", func(t *testing.T) {
		fake := editSessionWith(scheduledLinkedEvent())
		text := strings.Repeat("あ", allowance)

		runSlashEdit(t, fake, slashEdit(stringOption("description", text)))

		if got := onlyEditParams(t, fake).Description; len([]rune(got)) != 1000 || !strings.HasSuffix(got, enFooter()) {
			t.Errorf("Description has %d characters, want 1000 ending with the poll link", len([]rune(got)))
		}
	})

	t.Run("over the limit", func(t *testing.T) {
		fake := editSessionWith(scheduledLinkedEvent())

		runSlashEdit(t, fake, slashEdit(stringOption("description", strings.Repeat("あ", allowance+1))))

		assertNotEdited(t, fake)
		assertDeferredRejection(t, fake, tooLong)
	})

	t.Run("a location change that must restore the poll link", func(t *testing.T) {
		event := scheduledLinkedEvent()
		event.Description = strings.Repeat("あ", allowance+1)
		fake := editSessionWith(event)

		runSlashEdit(t, fake, slashEdit(stringOption("location", "Shibuya Station")))

		assertNotEdited(t, fake)
		assertDeferredRejection(t, fake, tooLong)
	})

	t.Run("a location change restores a missing poll link", func(t *testing.T) {
		event := scheduledLinkedEvent()
		event.Description = "Edited in Discord"
		fake := editSessionWith(event)

		runSlashEdit(t, fake, slashEdit(stringOption("location", "Shibuya Station")))

		if got, want := onlyEditParams(t, fake).Description, "Edited in Discord\n\n"+enFooter(); got != want {
			t.Errorf("Description = %q, want %q", got, want)
		}
	})
}

func TestEditEvent_WithoutScheduleIgnoresMissingEndTime(t *testing.T) {
	i18n := GetI18n(discordgo.EnglishUS)

	t.Run("slash", func(t *testing.T) {
		fake := editSessionWith(voiceLinkedEvent(nil))

		runSlashEdit(t, fake, slashEdit(stringOption("description", "Bring snacks")))

		want := discordgo.GuildScheduledEventParams{Description: "Bring snacks\n\n" + enFooter()}
		if got := onlyEditParams(t, fake); !reflect.DeepEqual(got, want) {
			t.Errorf("params = %+v, want %+v", got, want)
		}
	})

	t.Run("modal", func(t *testing.T) {
		fake := editSessionWith(voiceLinkedEvent(nil))
		interaction := withEditModalValues(inGuild(newCreatorInteraction()), "poll-edit:"+testPollMessageID,
			map[string]string{"description": "Bring snacks"})

		runModalEdit(t, fake, interaction, editNow)

		want := discordgo.GuildScheduledEventParams{Description: "Bring snacks\n\n" + enFooter()}
		if got := onlyEditParams(t, fake); !reflect.DeepEqual(got, want) {
			t.Errorf("params = %+v, want %+v", got, want)
		}
		if got, want := editedContent(t, fake), successWith(i18n, i18n.PollEditChangedDescription); got != want {
			t.Errorf("content = %q, want %q", got, want)
		}
	})
}

func TestEditEvent_DateStaysWhateverTheInvokerLanguage(t *testing.T) {
	tokyo, err := time.LoadLocation("Asia/Tokyo")
	if err != nil {
		t.Skipf("tzdata unavailable: %v", err)
	}
	start := time.Date(2026, time.December, 10, 0, 0, 0, 0, time.UTC)
	end := time.Date(2026, time.December, 10, 23, 59, 59, 0, time.UTC)
	now := time.Date(2026, time.December, 1, 12, 0, 0, 0, tokyo)
	newEvent := func() *discordgo.GuildScheduledEvent {
		return linkedEvent(testEventID, discordgo.GuildScheduledEventStatusScheduled, start, end)
	}

	t.Run("a start time alone keeps the day and the end", func(t *testing.T) {
		fake := editSessionWith(newEvent())
		interaction := slashEdit(stringOption("start-time", "10:00"))
		interaction.Locale = discordgo.Japanese

		if err := editFromSlash(fake, interaction, testBotUserID, now); err != nil {
			t.Fatalf("editFromSlash returned unexpected error: %v", err)
		}

		got := onlyEditParams(t, fake)
		if want := time.Date(2026, time.December, 10, 10, 0, 0, 0, tokyo); got.ScheduledStartTime == nil || !got.ScheduledStartTime.Equal(want) {
			t.Errorf("ScheduledStartTime = %v, want %v", got.ScheduledStartTime, want)
		}
		if got.ScheduledEndTime == nil || !got.ScheduledEndTime.Equal(end) {
			t.Errorf("ScheduledEndTime = %v, want the unchanged %v", got.ScheduledEndTime, end)
		}
	})

	t.Run("the menu with only the start time changed", func(t *testing.T) {
		fake := editSessionWith(newEvent())
		show := withEditMessageCommandData(inGuild(newCreatorInteraction()), newDeletablePollMessage())
		show.Locale = discordgo.Japanese
		if err := EditFromMessage(fake, show, testBotUserID); err != nil {
			t.Fatalf("EditFromMessage returned unexpected error: %v", err)
		}
		customID, values := shownModal(t, fake)
		values["start-time"] = "10:00"
		fake.calls = nil
		submit := withEditModalValues(inGuild(newCreatorInteraction()), customID, values)
		submit.Locale = discordgo.Japanese

		runModalEdit(t, fake, submit, now)

		got := onlyEditParams(t, fake)
		if want := time.Date(2026, time.December, 10, 10, 0, 0, 0, tokyo); got.ScheduledStartTime == nil || !got.ScheduledStartTime.Equal(want) {
			t.Errorf("ScheduledStartTime = %v, want %v", got.ScheduledStartTime, want)
		}
		if got.ScheduledEndTime == nil || !got.ScheduledEndTime.Equal(end) {
			t.Errorf("ScheduledEndTime = %v, want the unchanged %v", got.ScheduledEndTime, end)
		}
	})
}

func shownModal(t *testing.T, fake *fakePollSession) (string, map[string]string) {
	t.Helper()
	response := fake.interactionRespondArg
	if response == nil || response.Type != discordgo.InteractionResponseModal || response.Data == nil {
		t.Fatalf("response = %+v, want a modal", response)
	}
	values := map[string]string{}
	for _, input := range textInputsOf(t, response.Data.Components) {
		values[input.CustomID] = input.Value
	}
	return response.Data.CustomID, values
}

func TestEditFromSlash_NewVoiceChannelAccess(t *testing.T) {
	i18n := GetI18n(discordgo.EnglishUS)
	unavailable := i18n.PollEditVoiceChannelUnavailable
	timedOut := editNow.Add(time.Hour)

	tests := []struct {
		name        string
		setup       func(*fakePollSession, *discordgo.Interaction)
		want        string
		wantSuccess bool
	}{
		{name: "the invoker and the bot can join", wantSuccess: true},
		{
			name: "the invoker cannot view it",
			setup: func(f *fakePollSession, _ *discordgo.Interaction) {
				f.channelResults[testOtherVoiceChannelID] = voiceChannel(testOtherVoiceChannelID, memberDeny(testCreatorID, discordgo.PermissionViewChannel))
			},
			want: unavailable,
		},
		{
			name: "the invoker cannot connect",
			setup: func(f *fakePollSession, _ *discordgo.Interaction) {
				f.channelResults[testOtherVoiceChannelID] = voiceChannel(testOtherVoiceChannelID, memberDeny(testCreatorID, discordgo.PermissionVoiceConnect))
			},
			want: unavailable,
		},
		{
			name: "the channel does not exist",
			setup: func(f *fakePollSession, _ *discordgo.Interaction) {
				delete(f.channelResults, testOtherVoiceChannelID)
			},
			want: unavailable,
		},
		{
			name: "the bot cannot see the channel",
			setup: func(f *fakePollSession, _ *discordgo.Interaction) {
				f.channelErrs = map[string]error{testOtherVoiceChannelID: restError(http.StatusForbidden, discordgo.ErrCodeMissingAccess, "Missing Access")}
			},
			want: unavailable,
		},
		{
			name: "a channel of another server",
			setup: func(f *fakePollSession, _ *discordgo.Interaction) {
				f.channelResults[testOtherVoiceChannelID].GuildID = "999999999999999999"
			},
			want: unavailable,
		},
		{
			name: "a text channel",
			setup: func(f *fakePollSession, _ *discordgo.Interaction) {
				f.channelResults[testOtherVoiceChannelID].Type = discordgo.ChannelTypeGuildText
			},
			want: unavailable,
		},
		{
			name: "the invoker is timed out",
			setup: func(_ *fakePollSession, interaction *discordgo.Interaction) {
				interaction.Member.CommunicationDisabledUntil = &timedOut
			},
			want: unavailable,
		},
		{
			name: "the bot cannot connect",
			setup: func(f *fakePollSession, _ *discordgo.Interaction) {
				f.channelResults[testOtherVoiceChannelID] = voiceChannel(testOtherVoiceChannelID, memberDeny(testBotUserID, discordgo.PermissionVoiceConnect))
			},
			want: i18n.PollEditBotVoicePermission,
		},
		{
			name: "a role overwrite grants what everyone is denied",
			setup: func(f *fakePollSession, interaction *discordgo.Interaction) {
				f.channelResults[testOtherVoiceChannelID] = voiceChannel(testOtherVoiceChannelID,
					everyoneDeny(voiceChannelAccess), roleAllow(testMemberRoleID, voiceChannelAccess))
				interaction.Member.Roles = []string{testMemberRoleID}
				f.guildMembers[testBotUserID].Roles = []string{testMemberRoleID}
			},
			wantSuccess: true,
		},
		{
			name: "everyone is denied and the invoker has no granting role",
			setup: func(f *fakePollSession, _ *discordgo.Interaction) {
				f.channelResults[testOtherVoiceChannelID] = voiceChannel(testOtherVoiceChannelID,
					everyoneDeny(voiceChannelAccess), roleAllow(testMemberRoleID, voiceChannelAccess))
				f.guildMembers[testBotUserID].Roles = []string{testMemberRoleID}
			},
			want: unavailable,
		},
		{
			name: "an administrator invoker",
			setup: func(f *fakePollSession, interaction *discordgo.Interaction) {
				f.channelResults[testOtherVoiceChannelID] = voiceChannel(testOtherVoiceChannelID,
					everyoneDeny(voiceChannelAccess), roleAllow(testMemberRoleID, voiceChannelAccess))
				interaction.Member.Roles = []string{testAdminRoleID}
				f.guildMembers[testBotUserID].Roles = []string{testMemberRoleID}
			},
			wantSuccess: true,
		},
		{
			name: "the channel cannot be fetched",
			setup: func(f *fakePollSession, _ *discordgo.Interaction) {
				f.channelErrs = map[string]error{testOtherVoiceChannelID: errors.New("discord unavailable")}
			},
			want: i18n.PollEditFailed,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := editSessionWith(scheduledLinkedEvent())
			interaction := slashEdit(channelOption("voice-channel", testOtherVoiceChannelID))
			if tt.setup != nil {
				tt.setup(fake, interaction)
			}

			runSlashEdit(t, fake, interaction)

			if tt.wantSuccess {
				if got := onlyEditParams(t, fake).ChannelID; got != testOtherVoiceChannelID {
					t.Errorf("ChannelID = %q, want %q", got, testOtherVoiceChannelID)
				}
				return
			}
			assertNotEdited(t, fake)
			assertDeferredRejection(t, fake, tt.want)
		})
	}
}

func TestEditEvent_KeptVoiceChannelAccess(t *testing.T) {
	i18n := GetI18n(discordgo.EnglishUS)
	lostConnect := func(userID string) func(*fakePollSession) {
		return func(f *fakePollSession) {
			f.channelResults[testVoiceChannelID] = voiceChannel(testVoiceChannelID, memberDeny(userID, discordgo.PermissionVoiceConnect))
		}
	}
	tests := []struct {
		name        string
		setup       func(*fakePollSession)
		options     []*discordgo.ApplicationCommandInteractionDataOption
		want        string
		wantSuccess bool
	}{
		{"a date change with access", nil, []*discordgo.ApplicationCommandInteractionDataOption{stringOption("date", "12/20")}, "", true},
		{"a date change after the invoker lost access", lostConnect(testCreatorID),
			[]*discordgo.ApplicationCommandInteractionDataOption{stringOption("date", "12/20")}, i18n.PollEditVoiceChannelNoAccess, false},
		{"a description change after the bot lost access", lostConnect(testBotUserID),
			[]*discordgo.ApplicationCommandInteractionDataOption{stringOption("description", "Bring snacks")}, i18n.PollEditBotVoicePermission, false},
		{"moving to text after the invoker lost access", lostConnect(testCreatorID),
			[]*discordgo.ApplicationCommandInteractionDataOption{stringOption("location", "Shibuya Station")}, "", true},
		{"moving to another voice channel after the invoker lost access", lostConnect(testCreatorID),
			[]*discordgo.ApplicationCommandInteractionDataOption{channelOption("voice-channel", testOtherVoiceChannelID)}, "", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := editSessionWith(voiceLinkedEvent(timePtr(editCurrentEnd)))
			if tt.setup != nil {
				tt.setup(fake)
			}

			runSlashEdit(t, fake, slashEdit(tt.options...))

			if tt.wantSuccess {
				onlyEditParams(t, fake)
				return
			}
			assertNotEdited(t, fake)
			assertDeferredRejection(t, fake, tt.want)
		})
	}
}

func TestEditEvent_CreatorIsCheckedBeforeAnythingElse(t *testing.T) {
	i18n := GetI18n(discordgo.EnglishUS)
	inputs := map[string][]*discordgo.ApplicationCommandInteractionDataOption{
		"a voice channel":         {channelOption("voice-channel", testOtherVoiceChannelID)},
		"conflicting locations":   {stringOption("location", "x"), channelOption("voice-channel", testVoiceChannelID)},
		"nothing to change":       nil,
		"a blank description":     {stringOption("description", " ")},
		"a description and dates": {stringOption("description", "x"), stringOption("date", "12/20")},
	}
	for name, options := range inputs {
		t.Run(name, func(t *testing.T) {
			fake := editSessionWith(voiceLinkedEvent(nil))

			runSlashEdit(t, fake, withEditSlashCommandData(inGuild(newBystanderInteraction()), testPollMessageID, options...))

			if !reflect.DeepEqual(fake.calls, editPermissionRejectedCalls) {
				t.Fatalf("calls = %v, want %v", fake.calls, editPermissionRejectedCalls)
			}
			assertDeferredRejection(t, fake, i18n.PollEditNoPermission)
		})
	}
}

func TestEditEvent_SendsEveryChangeInOneRequest(t *testing.T) {
	options := []*discordgo.ApplicationCommandInteractionDataOption{
		stringOption("description", "Bring snacks"),
		channelOption("voice-channel", testVoiceChannelID),
		stringOption("date", "12/20"),
		stringOption("start-time", "19:00"),
	}

	t.Run("success", func(t *testing.T) {
		i18n := GetI18n(discordgo.EnglishUS)
		fake := editSessionWith(scheduledLinkedEvent())

		runSlashEdit(t, fake, slashEdit(options...))

		got := onlyEditParams(t, fake)
		wantStart := time.Date(2026, time.December, 20, 19, 0, 0, 0, time.Local)
		wantEnd := time.Date(2026, time.December, 20, 23, 59, 59, 0, time.Local)
		if got.Description != "Bring snacks\n\n"+enFooter() || got.ChannelID != testVoiceChannelID ||
			got.ScheduledStartTime == nil || !got.ScheduledStartTime.Equal(wantStart) ||
			got.ScheduledEndTime == nil || !got.ScheduledEndTime.Equal(wantEnd) {
			t.Errorf("params = %+v, want every change in one request", got)
		}
		want := successWith(i18n, i18n.PollEditChangedDescription, "Location: <#"+testVoiceChannelID+">", "Date and time: 12/20 19:00–23:59")
		if content := editedContent(t, fake); content != want {
			t.Errorf("content = %q, want %q", content, want)
		}
	})

	t.Run("failure", func(t *testing.T) {
		i18n := GetI18n(discordgo.EnglishUS)
		fake := editSessionWith(scheduledLinkedEvent())
		fake.guildScheduledEventEditErr = errors.New("discord unavailable")

		runSlashEdit(t, fake, slashEdit(options...))

		attempts := 0
		for _, call := range fake.calls {
			if call == "GuildScheduledEventEdit" {
				attempts++
			}
		}
		if attempts != 1 {
			t.Errorf("GuildScheduledEventEdit attempts = %d, want 1", attempts)
		}
		assertDeferredRejection(t, fake, i18n.PollEditFailed)
	})
}

func TestEditEvent_ResponseInJapaneseDisablesMentions(t *testing.T) {
	i18n := GetI18n(discordgo.Japanese)
	fake := editSessionWith(scheduledLinkedEvent())
	interaction := slashEdit(stringOption("location", "@everyone 集合"))
	interaction.Locale = discordgo.Japanese

	runSlashEdit(t, fake, interaction)

	if got, want := editedContent(t, fake), successWith(i18n, "開催場所: @everyone 集合"); got != want {
		t.Errorf("content = %q, want %q", got, want)
	}
	mentions := fake.interactionResponseEditData.AllowedMentions
	if mentions == nil || len(mentions.Parse) != 0 || len(mentions.Users) != 0 || len(mentions.Roles) != 0 {
		t.Errorf("AllowedMentions = %+v, want no mentions", mentions)
	}
}

func TestHandleEditModal_OnlyFieldsChangedFromTheShownValues(t *testing.T) {
	i18n := GetI18n(discordgo.EnglishUS)
	showModal := func(t *testing.T, event *discordgo.GuildScheduledEvent) (*fakePollSession, string, map[string]string) {
		t.Helper()
		fake := editSessionWith(event)
		if err := EditFromMessage(fake, withEditMessageCommandData(inGuild(newCreatorInteraction()), newDeletablePollMessage()), testBotUserID); err != nil {
			t.Fatalf("EditFromMessage returned unexpected error: %v", err)
		}
		customID, values := shownModal(t, fake)
		fake.calls = nil
		return fake, customID, values
	}
	describedEvent := func() *discordgo.GuildScheduledEvent {
		event := scheduledLinkedEvent()
		event.Description = "Old text\n\n" + enFooter()
		return event
	}

	t.Run("the description is shown without the poll link", func(t *testing.T) {
		_, _, values := showModal(t, describedEvent())
		if values["description"] != "Old text" {
			t.Errorf("description = %q, want %q", values["description"], "Old text")
		}
	})

	t.Run("nothing changed", func(t *testing.T) {
		fake, customID, values := showModal(t, describedEvent())

		runModalEdit(t, fake, withEditModalValues(inGuild(newCreatorInteraction()), customID, values), editNow)

		if !reflect.DeepEqual(fake.calls, editPermissionRejectedCalls) {
			t.Fatalf("calls = %v, want %v", fake.calls, editPermissionRejectedCalls)
		}
		assertDeferredRejection(t, fake, i18n.PollEditNothingToChange)
	})

	t.Run("everything blank", func(t *testing.T) {
		fake, customID, _ := showModal(t, describedEvent())

		runModalEdit(t, fake, withEditModalValues(inGuild(newCreatorInteraction()), customID, map[string]string{}), editNow)

		assertNotEdited(t, fake)
		assertDeferredRejection(t, fake, i18n.PollEditNothingToChange)
	})

	t.Run("only the start time changed", func(t *testing.T) {
		fake, customID, values := showModal(t, describedEvent())
		values["start-time"] = "19:00"

		runModalEdit(t, fake, withEditModalValues(inGuild(newCreatorInteraction()), customID, values), editNow)

		assertEventEdited(t, fake, time.Date(2026, time.December, 10, 19, 0, 0, 0, time.Local), editCurrentEnd)
		if got, want := editedContent(t, fake), scheduleSuccess(i18n, "12/10 19:00–23:59"); got != want {
			t.Errorf("content = %q, want %q", got, want)
		}
	})

	t.Run("only the description changed", func(t *testing.T) {
		fake, customID, values := showModal(t, describedEvent())
		values["description"] = "New text"

		runModalEdit(t, fake, withEditModalValues(inGuild(newCreatorInteraction()), customID, values), editNow)

		want := discordgo.GuildScheduledEventParams{Description: "New text\n\n" + enFooter()}
		if got := onlyEditParams(t, fake); !reflect.DeepEqual(got, want) {
			t.Errorf("params = %+v, want %+v", got, want)
		}
	})

	t.Run("a blank description keeps the current one", func(t *testing.T) {
		fake, customID, values := showModal(t, describedEvent())
		values["description"] = ""
		values["date"] = "12/20"

		runModalEdit(t, fake, withEditModalValues(inGuild(newCreatorInteraction()), customID, values), editNow)

		if got := onlyEditParams(t, fake).Description; got != "" {
			t.Errorf("Description = %q, want it left unchanged", got)
		}
	})

	t.Run("a description of only spaces", func(t *testing.T) {
		fake, customID, values := showModal(t, describedEvent())
		values["description"] = "   "

		runModalEdit(t, fake, withEditModalValues(inGuild(newCreatorInteraction()), customID, values), editNow)

		assertNotEdited(t, fake)
		assertDeferredRejection(t, fake, i18n.PollEditBlankText)
	})

	t.Run("an end time the event did not have", func(t *testing.T) {
		fake, customID, values := showModal(t, voiceLinkedEvent(nil))
		if values["end-time"] != "" {
			t.Fatalf("end-time = %q, want blank for an event without an end time", values["end-time"])
		}
		values["end-time"] = "21:00"

		runModalEdit(t, fake, withEditModalValues(inGuild(newCreatorInteraction()), customID, values), editNow)

		assertEventEdited(t, fake, editCurrentStart, time.Date(2026, time.December, 10, 21, 0, 0, 0, time.Local))
	})

	t.Run("values changed by someone else while the modal was open are kept", func(t *testing.T) {
		fake, customID, values := showModal(t, describedEvent())
		moved := describedEvent()
		moved.ScheduledStartTime = time.Date(2026, time.December, 15, 19, 0, 0, 0, time.Local)
		moved.ScheduledEndTime = timePtr(time.Date(2026, time.December, 15, 21, 0, 0, 0, time.Local))
		fake.guildScheduledEventsResult = []*discordgo.GuildScheduledEvent{moved}
		values["description"] = "New text"

		runModalEdit(t, fake, withEditModalValues(inGuild(newCreatorInteraction()), customID, values), editNow)

		want := discordgo.GuildScheduledEventParams{Description: "New text\n\n" + enFooter()}
		if got := onlyEditParams(t, fake); !reflect.DeepEqual(got, want) {
			t.Errorf("params = %+v, want only the description %+v", got, want)
		}
	})
}

func openEditModal(t *testing.T, fake *fakePollSession, locale discordgo.Locale) (string, map[string]string) {
	t.Helper()
	interaction := withEditMessageCommandData(inGuild(newCreatorInteraction()), newDeletablePollMessage())
	interaction.Locale = locale
	if err := EditFromMessage(fake, interaction, testBotUserID); err != nil {
		t.Fatalf("EditFromMessage returned unexpected error: %v", err)
	}
	customID, values := shownModal(t, fake)
	fake.calls = nil
	return customID, values
}

func textLocatedEvent(location string) *discordgo.GuildScheduledEvent {
	event := scheduledLinkedEvent()
	event.EntityMetadata.Location = location
	return event
}

func TestHandleEditModal_Location(t *testing.T) {
	i18n := GetI18n(discordgo.EnglishUS)
	submit := func(t *testing.T, fake *fakePollSession, customID string, values map[string]string) {
		t.Helper()
		runModalEdit(t, fake, withEditModalValues(inGuild(newCreatorInteraction()), customID, values), editNow)
	}
	textLocation := func(location string) *discordgo.GuildScheduledEventEntityMetadata {
		return &discordgo.GuildScheduledEventEntityMetadata{Location: location}
	}

	t.Run("the current text location is shown", func(t *testing.T) {
		_, values := openEditModal(t, editSessionWith(textLocatedEvent("Shibuya Station")), discordgo.EnglishUS)
		if values["location"] != "Shibuya Station" {
			t.Errorf("location = %q, want %q", values["location"], "Shibuya Station")
		}
	})

	t.Run("a voice channel event shows a blank location", func(t *testing.T) {
		_, values := openEditModal(t, editSessionWith(voiceLinkedEvent(timePtr(editCurrentEnd))), discordgo.EnglishUS)
		if values["location"] != "" {
			t.Errorf("location = %q, want blank", values["location"])
		}
	})

	t.Run("the location input is labeled in each language", func(t *testing.T) {
		label := func(locale discordgo.Locale) string {
			fake := editSessionWith(textLocatedEvent("Shibuya Station"))
			openEditModal(t, fake, locale)
			for _, input := range textInputsOf(t, fake.interactionRespondArg.Data.Components) {
				if input.CustomID == "location" {
					return input.Label
				}
			}
			t.Fatalf("no location input for locale %q", locale)
			return ""
		}
		english, japanese := label(discordgo.EnglishUS), label(discordgo.Japanese)
		if english == "" || japanese == "" || english == japanese {
			t.Errorf("labels = %q (en) and %q (ja), want both set and localized", english, japanese)
		}
	})

	t.Run("text to another text", func(t *testing.T) {
		fake := editSessionWith(textLocatedEvent("Shibuya Station"))
		customID, values := openEditModal(t, fake, discordgo.EnglishUS)
		values["location"] = "  Shinjuku Station "

		submit(t, fake, customID, values)

		got := onlyEditParams(t, fake)
		want := discordgo.GuildScheduledEventParams{EntityType: discordgo.GuildScheduledEventEntityTypeExternal, EntityMetadata: textLocation("Shinjuku Station")}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("params = %+v, want %+v", got, want)
		}
		body, err := json.Marshal(got)
		if err != nil {
			t.Fatalf("marshal params: %v", err)
		}
		if !strings.Contains(string(body), `"channel_id":null`) {
			t.Errorf("request body %s does not clear channel_id", body)
		}
		if got, want := editedContent(t, fake), successWith(i18n, "Location: Shinjuku Station"); got != want {
			t.Errorf("content = %q, want %q", got, want)
		}
	})

	t.Run("a voice channel to text keeps the end time Discord requires", func(t *testing.T) {
		fake := editSessionWith(voiceLinkedEvent(timePtr(editCurrentEnd)))
		customID, values := openEditModal(t, fake, discordgo.EnglishUS)
		values["location"] = "Shibuya Station"

		submit(t, fake, customID, values)

		want := discordgo.GuildScheduledEventParams{
			EntityType:       discordgo.GuildScheduledEventEntityTypeExternal,
			EntityMetadata:   textLocation("Shibuya Station"),
			ScheduledEndTime: timePtr(editCurrentEnd),
		}
		if got := onlyEditParams(t, fake); !reflect.DeepEqual(got, want) {
			t.Errorf("params = %+v, want %+v", got, want)
		}
		if got, want := editedContent(t, fake), successWith(i18n, "Location: Shibuya Station"); got != want {
			t.Errorf("content = %q, want %q", got, want)
		}
	})

	t.Run("a voice channel without an end time to text needs an end time", func(t *testing.T) {
		fake := editSessionWith(voiceLinkedEvent(nil))
		customID, values := openEditModal(t, fake, discordgo.EnglishUS)
		values["location"] = "Shibuya Station"

		submit(t, fake, customID, values)

		assertNotEdited(t, fake)
		assertDeferredRejection(t, fake, i18n.PollEditEndTimeRequired)
	})

	t.Run("a voice channel without an end time to text with an end time", func(t *testing.T) {
		fake := editSessionWith(voiceLinkedEvent(nil))
		customID, values := openEditModal(t, fake, discordgo.EnglishUS)
		values["location"] = "Shibuya Station"
		values["end-time"] = "21:00"

		submit(t, fake, customID, values)

		got := onlyEditParams(t, fake)
		wantEnd := time.Date(2026, time.December, 10, 21, 0, 0, 0, time.Local)
		if got.ScheduledEndTime == nil || !got.ScheduledEndTime.Equal(wantEnd) {
			t.Errorf("ScheduledEndTime = %v, want %v", got.ScheduledEndTime, wantEnd)
		}
		if got.EntityType != discordgo.GuildScheduledEventEntityTypeExternal || !reflect.DeepEqual(got.EntityMetadata, textLocation("Shibuya Station")) {
			t.Errorf("params = %+v, want a text location", got)
		}
	})

	t.Run("moving to text after the invoker lost access to the voice channel", func(t *testing.T) {
		fake := editSessionWith(voiceLinkedEvent(timePtr(editCurrentEnd)))
		customID, values := openEditModal(t, fake, discordgo.EnglishUS)
		fake.channelResults[testVoiceChannelID] = voiceChannel(testVoiceChannelID, memberDeny(testCreatorID, discordgo.PermissionVoiceConnect))
		values["location"] = "Shibuya Station"

		submit(t, fake, customID, values)

		if got := onlyEditParams(t, fake); got.EntityType != discordgo.GuildScheduledEventEntityTypeExternal {
			t.Errorf("params = %+v, want a text location", got)
		}
	})

	t.Run("a blank or unchanged location keeps the current one", func(t *testing.T) {
		for _, location := range []string{"", "Shibuya Station"} {
			fake := editSessionWith(textLocatedEvent("Shibuya Station"))
			customID, values := openEditModal(t, fake, discordgo.EnglishUS)
			values["location"] = location
			values["date"] = "12/20"

			submit(t, fake, customID, values)

			got := onlyEditParams(t, fake)
			if got.EntityType != 0 || got.EntityMetadata != nil || got.ChannelID != "" {
				t.Errorf("location %q: params = %+v, want the location left unchanged", location, got)
			}
		}
	})

	t.Run("a location changed by someone else while the modal was open is kept", func(t *testing.T) {
		fake := editSessionWith(textLocatedEvent("Shibuya Station"))
		customID, values := openEditModal(t, fake, discordgo.EnglishUS)
		fake.guildScheduledEventsResult = []*discordgo.GuildScheduledEvent{textLocatedEvent("Ikebukuro Station")}
		values["description"] = "New text"

		submit(t, fake, customID, values)

		want := discordgo.GuildScheduledEventParams{Description: "New text\n\n" + enFooter()}
		if got := onlyEditParams(t, fake); !reflect.DeepEqual(got, want) {
			t.Errorf("params = %+v, want only the description %+v", got, want)
		}
	})

	rejections := []struct {
		name     string
		location string
		want     string
	}{
		{"a location of only spaces", "   ", i18n.PollEditBlankText},
		{"a location of only full-width spaces", "\u3000\u3000", i18n.PollEditBlankText},
		{"a location over the limit", strings.Repeat("あ", 101), fmt.Sprintf(i18n.PollEditLocationTooLong, 100)},
	}
	for _, tt := range rejections {
		t.Run(tt.name, func(t *testing.T) {
			fake := editSessionWith(voiceLinkedEvent(nil))
			customID, values := openEditModal(t, fake, discordgo.EnglishUS)
			values["location"] = tt.location

			submit(t, fake, customID, values)

			if !reflect.DeepEqual(fake.calls, editPermissionRejectedCalls) {
				t.Fatalf("calls = %v, want %v", fake.calls, editPermissionRejectedCalls)
			}
			assertDeferredRejection(t, fake, tt.want)
		})
	}

	t.Run("a bystander submitting a crafted location", func(t *testing.T) {
		fake := editSessionWith(voiceLinkedEvent(nil))
		interaction := withEditModalValues(inGuild(newBystanderInteraction()), "poll-edit:"+testPollMessageID,
			map[string]string{"location": "Shibuya Station"})

		runModalEdit(t, fake, interaction, editNow)

		if !reflect.DeepEqual(fake.calls, editPermissionRejectedCalls) {
			t.Fatalf("calls = %v, want %v", fake.calls, editPermissionRejectedCalls)
		}
		assertDeferredRejection(t, fake, i18n.PollEditNoPermission)
	})
}

func TestEditEvent_BuildsOnTheLatestEventState(t *testing.T) {
	stale := scheduledLinkedEvent()
	latest := scheduledLinkedEvent()
	latest.ScheduledStartTime = time.Date(2026, time.December, 15, 19, 0, 0, 0, time.Local)
	latest.ScheduledEndTime = timePtr(time.Date(2026, time.December, 15, 21, 0, 0, 0, time.Local))
	fake := editSessionWith(stale)
	fake.scheduledEventFn = func(guildID, eventID string) (*discordgo.GuildScheduledEvent, error) {
		return latest, nil
	}

	runSlashEdit(t, fake, slashEdit(stringOption("end-time", "22:00")))

	got := onlyEditParams(t, fake)
	if !got.ScheduledStartTime.Equal(latest.ScheduledStartTime) {
		t.Errorf("ScheduledStartTime = %v, want the latest %v", got.ScheduledStartTime, latest.ScheduledStartTime)
	}
	if want := time.Date(2026, time.December, 15, 22, 0, 0, 0, time.Local); !got.ScheduledEndTime.Equal(want) {
		t.Errorf("ScheduledEndTime = %v, want %v", got.ScheduledEndTime, want)
	}
}

func TestEditEvent_LatestStateRejections(t *testing.T) {
	i18n := GetI18n(discordgo.EnglishUS)
	started := scheduledLinkedEvent()
	started.Status = discordgo.GuildScheduledEventStatusActive
	tests := []struct {
		name  string
		fetch func(guildID, eventID string) (*discordgo.GuildScheduledEvent, error)
		want  string
	}{
		{"deleted meanwhile", func(string, string) (*discordgo.GuildScheduledEvent, error) {
			return nil, restError(http.StatusNotFound, unknownScheduledEventErrorCode, "Unknown Guild Scheduled Event")
		}, i18n.PollEditEventNotFound},
		{"started meanwhile", func(string, string) (*discordgo.GuildScheduledEvent, error) { return started, nil }, i18n.PollEditEventNotScheduled},
		{"cannot be fetched", func(string, string) (*discordgo.GuildScheduledEvent, error) { return nil, errors.New("boom") }, i18n.PollEditFailed},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := editSessionWith(scheduledLinkedEvent())
			fake.scheduledEventFn = tt.fetch

			runSlashEdit(t, fake, slashEdit(stringOption("description", "x")))

			assertNotEdited(t, fake)
			assertDeferredRejection(t, fake, tt.want)
		})
	}
}

func TestEditEvent_WaitsForAnotherUpdateOfTheSameEvent(t *testing.T) {
	fake := editSessionWith(scheduledLinkedEvent())
	unlock := scheduledEventLocks.lock(testEventID)
	done := make(chan error, 1)
	go func() {
		done <- editFromSlash(fake, slashEdit(stringOption("description", "x")), testBotUserID, editNow)
	}()

	select {
	case <-done:
		unlock()
		t.Fatal("edit finished while another update held the event")
	case <-time.After(50 * time.Millisecond):
	}
	unlock()
	if err := <-done; err != nil {
		t.Fatalf("editFromSlash returned unexpected error: %v", err)
	}
	onlyEditParams(t, fake)
}

func TestEventLocks(t *testing.T) {
	locks := newEventLocks()
	unlockA := locks.lock("a")

	otherDone := make(chan struct{})
	go func() {
		locks.lock("b")()
		close(otherDone)
	}()
	select {
	case <-otherDone:
	case <-time.After(time.Second):
		t.Fatal("a different event waited for an unrelated lock")
	}

	sameDone := make(chan struct{})
	go func() {
		locks.lock("a")()
		close(sameDone)
	}()
	select {
	case <-sameDone:
		t.Fatal("the same event was locked twice at once")
	case <-time.After(50 * time.Millisecond):
	}
	unlockA()
	<-sameDone

	locks.mu.Lock()
	defer locks.mu.Unlock()
	if len(locks.entries) != 0 {
		t.Errorf("entries = %v, want none once every lock is released", locks.entries)
	}
}

func TestCorrectLinkedEvents_BuildsOnTheLatestEventState(t *testing.T) {
	now := tokyoDate(t, time.September, 1, 12, 0, 0)
	stale := newVotingEvent(t, testEventID, pollMessageURL())
	latest := newVotingEvent(t, testEventID, pollMessageURL())
	latest.ScheduledStartTime = tokyoDate(t, time.September, 7, 19, 0, 0)
	latest.ScheduledEndTime = ptrTime(tokyoDate(t, time.September, 7, 21, 30, 0))

	t.Run("edited meanwhile", func(t *testing.T) {
		fake := &fakePollSession{guildScheduledEventResults: map[string]*discordgo.GuildScheduledEvent{testEventID: latest}}

		if err := correctLinkedEventsOnce(fake, testGuildID, []*discordgo.GuildScheduledEvent{stale}, newFinalizedPollMessage(testPollMessageID), testBotUserID, now, map[string]bool{}); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}

		if len(fake.guildScheduledEventEdits) != 1 {
			t.Fatalf("edits = %+v, want exactly one", fake.guildScheduledEventEdits)
		}
		assertEdit(t, fake.guildScheduledEventEdits[0], testGuildID, testEventID, "懇親会",
			tokyoDate(t, time.September, 3, 19, 0, 0), tokyoDate(t, time.September, 3, 21, 30, 0))
	})

	t.Run("deleted meanwhile", func(t *testing.T) {
		fake := &fakePollSession{}

		if err := correctLinkedEventsOnce(fake, testGuildID, []*discordgo.GuildScheduledEvent{stale}, newFinalizedPollMessage(testPollMessageID), testBotUserID, now, map[string]bool{}); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(fake.guildScheduledEventEdits) != 0 {
			t.Errorf("edits = %+v, want none", fake.guildScheduledEventEdits)
		}
	})

	t.Run("started meanwhile", func(t *testing.T) {
		started := newVotingEvent(t, testEventID, pollMessageURL())
		started.Status = discordgo.GuildScheduledEventStatusActive
		fake := &fakePollSession{guildScheduledEventResults: map[string]*discordgo.GuildScheduledEvent{testEventID: started}}

		if err := correctLinkedEventsOnce(fake, testGuildID, []*discordgo.GuildScheduledEvent{stale}, newFinalizedPollMessage(testPollMessageID), testBotUserID, now, map[string]bool{}); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(fake.guildScheduledEventEdits) != 0 {
			t.Errorf("edits = %+v, want none", fake.guildScheduledEventEdits)
		}
	})
}

func TestCorrectLinkedEvents_WaitsForAnEditOfTheSameEvent(t *testing.T) {
	now := tokyoDate(t, time.September, 1, 12, 0, 0)
	event := newVotingEvent(t, testEventID, pollMessageURL())
	fake := withListedEvents(&fakePollSession{}, []*discordgo.GuildScheduledEvent{event})
	unlock := scheduledEventLocks.lock(testEventID)
	done := make(chan error, 1)
	go func() {
		done <- correctLinkedEventsOnce(fake, testGuildID, []*discordgo.GuildScheduledEvent{event}, newFinalizedPollMessage(testPollMessageID), testBotUserID, now, map[string]bool{})
	}()

	select {
	case <-done:
		unlock()
		t.Fatal("correction finished while an edit held the event")
	case <-time.After(50 * time.Millisecond):
	}
	unlock()
	if err := <-done; err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(fake.guildScheduledEventEdits) != 1 {
		t.Errorf("edits = %+v, want exactly one", fake.guildScheduledEventEdits)
	}
}

func TestCandidatePollMessageRefs_OnlyTheTrailingPollLinkOfAnEditedEvent(t *testing.T) {
	otherPollURL := buildMessageURL(testGuildID, testPollChannelID, "777777777777777777")
	thisPoll := []pollMessageRef{{channelID: testPollChannelID, messageID: testPollMessageID}}

	t.Run("edited event", func(t *testing.T) {
		event := botEvent(testEventID, otherPollURL)
		event.Description = "Same as " + otherPollURL + "\n\n" + enFooter()

		if got := candidatePollMessageRefs(event, testGuildID); !reflect.DeepEqual(got, thisPoll) {
			t.Errorf("refs = %+v, want only %+v", got, thisPoll)
		}
	})

	t.Run("event created before editing existed", func(t *testing.T) {
		event := botEvent(testEventID, pollMessageURL())
		event.Description = enFooter()

		if got := candidatePollMessageRefs(event, testGuildID); !reflect.DeepEqual(got, thisPoll) {
			t.Errorf("refs = %+v, want only %+v", got, thisPoll)
		}
	})
}

func TestCorrectEventsOnStartup_EditedEventIsNotTakenByAnotherPoll(t *testing.T) {
	now := tokyoDate(t, time.September, 1, 12, 0, 0)
	otherPollID := "777777777777777777"
	otherPollURL := buildMessageURL(testGuildID, testPollChannelID, otherPollID)
	event := newVotingEvent(t, testEventID, otherPollURL)
	event.Description = "Same as " + otherPollURL + "\n\n" + pollMessageFooter(GetI18n(discordgo.Japanese), pollMessageURL())
	fake := &fakePollSession{
		channelMessageResults: map[string]*discordgo.Message{
			testPollMessageID: newFinalizedPollMessage(testPollMessageID),
			otherPollID:       newFinalizedPollMessage(otherPollID),
		},
		guildScheduledEventsResults: map[string][]*discordgo.GuildScheduledEvent{testGuildID: {event}},
	}

	if err := correctEventsOnStartup(fake, []string{testGuildID}, testBotUserID, now); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	for _, requested := range fake.channelMessageRequested {
		if requested == testPollChannelID+"/"+otherPollID {
			t.Errorf("ChannelMessage requested %v, must not treat the event as the other poll's", fake.channelMessageRequested)
		}
	}
	if len(fake.guildScheduledEventEdits) != 1 {
		t.Fatalf("edits = %+v, want exactly one for this poll", fake.guildScheduledEventEdits)
	}
	assertEdit(t, fake.guildScheduledEventEdits[0], testGuildID, testEventID, "懇親会",
		tokyoDate(t, time.September, 3, 0, 0, 0), tokyoDate(t, time.September, 3, 23, 59, 59))
}

func TestLinkedEvents_AnotherPollLinkInEditedFieldsDoesNotLinkTheEvent(t *testing.T) {
	otherPoll := newDeletablePollMessage()
	otherPoll.ID = "777777777777777777"
	otherPollURL := buildMessageURL(testGuildID, testPollChannelID, otherPoll.ID)
	event := scheduledLinkedEvent()
	event.EntityMetadata.Location = otherPollURL
	event.Description = "Same as " + otherPollURL + "\n\n" + enFooter()
	fake := &fakePollSession{guildScheduledEventsResult: []*discordgo.GuildScheduledEvent{event}}

	gotOther, err := linkedEvents(fake, testGuildID, otherPoll, testBotUserID)
	if err != nil {
		t.Fatalf("linkedEvents returned unexpected error: %v", err)
	}
	if len(gotOther) != 0 {
		t.Errorf("linkedEvents(other poll) = %+v, want none", gotOther)
	}

	gotThis, err := linkedEvents(fake, testGuildID, newDeletablePollMessage(), testBotUserID)
	if err != nil {
		t.Fatalf("linkedEvents returned unexpected error: %v", err)
	}
	if len(gotThis) != 1 || gotThis[0].ID != testEventID {
		t.Errorf("linkedEvents(this poll) = %+v, want the edited event", gotThis)
	}
}

func TestDeletePollWithEvent_DeletesEventWhoseLocationWasEdited(t *testing.T) {
	event := voiceLinkedEvent(nil)
	fake := &fakePollSession{guildScheduledEventsResult: []*discordgo.GuildScheduledEvent{event}}

	result := deletePollWithEvent(fake, testGuildID, newDeletablePollMessage(), testBotUserID)

	if want := []string{testGuildID + "/" + testEventID}; !reflect.DeepEqual(fake.guildScheduledEventDeleted, want) || result.eventFailed {
		t.Errorf("deleted events = %v (result %+v), want %v", fake.guildScheduledEventDeleted, result, want)
	}
}
