package poll

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"
)

const testOtherPollMessageID = "1234567890123456789"

func expiredDeletablePollMessage() *discordgo.Message {
	message := newDeletablePollMessage()
	past := fixedNow.Add(-time.Second)
	message.Poll.Expiry = &past
	return message
}

func withPollID(message *discordgo.Message, id string) *discordgo.Message {
	message.ID = id
	return message
}

func namedLinkedEvent(id, name string, start time.Time, pollMessageID string) *discordgo.GuildScheduledEvent {
	event := botEvent(id, buildMessageURL(testGuildID, testPollChannelID, pollMessageID))
	event.Name = name
	event.ScheduledStartTime = start
	return event
}

func cancelNoticeSession(pollMessage *discordgo.Message, events ...*discordgo.GuildScheduledEvent) *fakePollSession {
	return &fakePollSession{
		channelMessageResult:       pollMessage,
		guildScheduledEventsResult: events,
	}
}

func pressCancelConfirm(t *testing.T, fake *fakePollSession, locale discordgo.Locale, mode deleteMode, messageID string) {
	t.Helper()
	creator := inGuild(newCreatorInteraction())
	creator.Locale = locale
	interaction := withButtonData(creator, deleteCustomID(mode, deleteActionConfirm, messageID))
	if err := handleDeleteButton(fake, interaction, testBotUserID, fixedNow); err != nil {
		t.Fatalf("handleDeleteButton returned unexpected error: %v", err)
	}
}

func postedAtOf(t *testing.T, messageID string) string {
	t.Helper()
	posted, err := discordgo.SnowflakeTimestamp(messageID)
	if err != nil {
		t.Fatalf("SnowflakeTimestamp(%q): %v", messageID, err)
	}
	return fmt.Sprintf("<t:%d:d> <t:%d:T>", posted.Unix(), posted.Unix())
}

func organizerMention() string {
	return "<@" + testCreatorID + ">"
}

func singleCancelNotice(t *testing.T, fake *fakePollSession) sentChannelMessage {
	t.Helper()
	if len(fake.channelMessageSendComplexArgs) != 1 {
		t.Fatalf("posted %d channel messages, want exactly 1 cancellation notice", len(fake.channelMessageSendComplexArgs))
	}
	sent := fake.channelMessageSendComplexArgs[0]
	if sent.channelID != testPollChannelID {
		t.Errorf("notice channel = %q, want the poll's channel %q", sent.channelID, testPollChannelID)
	}
	if sent.data == nil {
		t.Fatal("notice has no data")
	}
	return sent
}

func assertNoCancelNotice(t *testing.T, fake *fakePollSession) {
	t.Helper()
	if len(fake.channelMessageSendComplexArgs) != 0 {
		t.Errorf("posted %d channel messages (%+v), want no cancellation notice", len(fake.channelMessageSendComplexArgs), fake.channelMessageSendComplexArgs)
	}
}

func assertMentionsSuppressed(t *testing.T, data *discordgo.MessageSend) {
	t.Helper()
	allowed := data.AllowedMentions
	if allowed == nil {
		t.Fatal("AllowedMentions is nil, so Discord would parse @everyone, roles and users in the notice")
	}
	if allowed.Parse == nil || len(allowed.Parse) != 0 {
		t.Errorf("AllowedMentions.Parse = %#v, want an empty non-nil list", allowed.Parse)
	}
	if len(allowed.Users) != 0 || len(allowed.Roles) != 0 || allowed.RepliedUser {
		t.Errorf("AllowedMentions = %+v, want no users, roles or replied user", allowed)
	}
	encoded, err := json.Marshal(data)
	if err != nil {
		t.Fatalf("json.Marshal: %v", err)
	}
	if !strings.Contains(string(encoded), `"allowed_mentions":{"parse":[]`) {
		t.Errorf("payload %s does not send an empty allowed_mentions.parse", encoded)
	}
}

func TestCancelNotice_BeforePollEndsAnnouncesEventCancellationAndWithdrawnPoll(t *testing.T) {
	for _, locale := range []discordgo.Locale{discordgo.EnglishUS, discordgo.Japanese} {
		t.Run(string(locale), func(t *testing.T) {
			i18n := GetI18n(locale)
			fake := newConfirmSession()

			pressCancelConfirm(t, fake, locale, deleteModePoll, testPollMessageID)

			sent := singleCancelNotice(t, fake)
			want := fmt.Sprintf(i18n.PollCancelNoticeEventCanceled, organizerMention(), "予定調整", postedAtOf(t, testPollMessageID)) +
				"\n" + i18n.PollCancelNoticeAlsoWithdrawn
			if sent.data.Content != want {
				t.Errorf("notice = %q, want %q", sent.data.Content, want)
			}
			for _, part := range []string{organizerMention(), "予定調整"} {
				if !strings.Contains(sent.data.Content, part) {
					t.Errorf("notice = %q, want it to contain %q", sent.data.Content, part)
				}
			}
			assertMentionsSuppressed(t, sent.data)
			if got := editedContent(t, fake); got != i18n.PollDeleteSuccess {
				t.Errorf("reply = %q, want %q", got, i18n.PollDeleteSuccess)
			}
			wantCalls := []string{
				"ChannelMessage", "InteractionRespond",
				"ChannelMessageDelete", "GuildScheduledEvents", "GuildScheduledEventDelete",
				"ChannelMessages", "ChannelMessageDelete",
				"ChannelMessageSendComplex",
				"InteractionResponseEdit",
			}
			if !reflect.DeepEqual(fake.calls, wantCalls) {
				t.Errorf("calls = %v, want %v", fake.calls, wantCalls)
			}
		})
	}
}

func TestCancelNotice_AfterPollEndsAnnouncesEventCancellationAndKeptPoll(t *testing.T) {
	polls := map[string]func() *discordgo.Message{
		"ended early":        endedDeletablePollMessage,
		"voting period over": expiredDeletablePollMessage,
	}
	for name, poll := range polls {
		for _, locale := range []discordgo.Locale{discordgo.EnglishUS, discordgo.Japanese} {
			t.Run(name+"/"+string(locale), func(t *testing.T) {
				i18n := GetI18n(locale)
				fake := newConfirmSession()
				fake.channelMessageResult = poll()

				pressCancelConfirm(t, fake, locale, deleteModeEvent, testPollMessageID)

				sent := singleCancelNotice(t, fake)
				want := fmt.Sprintf(i18n.PollCancelNoticeEventCanceled, organizerMention(), "予定調整", postedAtOf(t, testPollMessageID)) +
					"\n" + fmt.Sprintf(i18n.PollCancelNoticePollKept, pollMessageURL())
				if sent.data.Content != want {
					t.Errorf("notice = %q, want %q", sent.data.Content, want)
				}
				if strings.Contains(sent.data.Content, i18n.PollCancelNoticeAlsoWithdrawn) {
					t.Errorf("notice = %q, must not say the kept poll was withdrawn", sent.data.Content)
				}
				assertMentionsSuppressed(t, sent.data)
				if got := editedContent(t, fake); got != i18n.PollEventDeleteSuccess {
					t.Errorf("reply = %q, want %q", got, i18n.PollEventDeleteSuccess)
				}
			})
		}
	}
}

func TestCancelNotice_DistinguishesPollsWithSameTitleAndOrganizer(t *testing.T) {
	tests := []struct {
		name string
		mode deleteMode
		poll func() *discordgo.Message
	}{
		{"before the poll ends", deleteModePoll, newDeletablePollMessage},
		{"after the poll ends", deleteModeEvent, endedDeletablePollMessage},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			notices := map[string]string{}
			for _, id := range []string{testPollMessageID, testOtherPollMessageID} {
				fake := cancelNoticeSession(withPollID(tt.poll(), id), namedLinkedEvent(testEventID, "予定調整", fixedNow.Add(24*time.Hour), id))

				pressCancelConfirm(t, fake, discordgo.EnglishUS, tt.mode, id)

				content := singleCancelNotice(t, fake).data.Content
				if !strings.Contains(content, postedAtOf(t, id)) {
					t.Errorf("notice for %s = %q, want it to show when the poll was posted (%q)", id, content, postedAtOf(t, id))
				}
				if tt.mode == deleteModeEvent {
					if url := buildMessageURL(testGuildID, testPollChannelID, id); !strings.Contains(content, url) {
						t.Errorf("notice for %s = %q, want it to link the kept poll %q", id, content, url)
					}
				}
				notices[id] = content
			}
			if notices[testPollMessageID] == notices[testOtherPollMessageID] {
				t.Errorf("both polls got the same notice %q, want them distinguishable", notices[testPollMessageID])
			}
		})
	}
}

func TestCancelNotice_SameNoticeFromMessageCommandAndSlashCommand(t *testing.T) {
	tests := []struct {
		name string
		mode deleteMode
		poll func() *discordgo.Message
	}{
		{"before the poll ends", deleteModePoll, newDeletablePollMessage},
		{"after the poll ends", deleteModeEvent, endedDeletablePollMessage},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fromMessage := newConfirmSession()
			fromMessage.channelMessageResult = tt.poll()
			command := withDeleteMessageCommandData(inGuild(newCreatorInteraction()), tt.poll())
			if err := deleteFromMessage(fromMessage, command, testBotUserID, fixedNow); err != nil {
				t.Fatalf("deleteFromMessage returned unexpected error: %v", err)
			}
			assertNoCancelNotice(t, fromMessage)
			pressCancelConfirm(t, fromMessage, discordgo.EnglishUS, tt.mode, testPollMessageID)

			fromSlash := newConfirmSession()
			fromSlash.channelMessageResult = tt.poll()
			slash := withDeleteSlashCommandData(inGuild(newCreatorInteraction()), testPollMessageID)
			if err := deleteFromSlash(fromSlash, slash, testBotUserID, fixedNow); err != nil {
				t.Fatalf("deleteFromSlash returned unexpected error: %v", err)
			}
			assertNoCancelNotice(t, fromSlash)
			pressCancelConfirm(t, fromSlash, discordgo.EnglishUS, tt.mode, testPollMessageID)

			viaMessage := singleCancelNotice(t, fromMessage).data.Content
			viaSlash := singleCancelNotice(t, fromSlash).data.Content
			if viaMessage != viaSlash {
				t.Errorf("message command notice = %q, slash command notice = %q, want the same", viaMessage, viaSlash)
			}
		})
	}
}

func TestCancelNotice_FollowsOrganizerLocale(t *testing.T) {
	english := GetI18n(discordgo.EnglishUS)
	japanese := GetI18n(discordgo.Japanese)
	tests := []struct {
		locale discordgo.Locale
		want   I18n
	}{
		{discordgo.Japanese, japanese},
		{discordgo.EnglishUS, english},
		{discordgo.EnglishGB, english},
		{discordgo.French, english},
	}
	for _, tt := range tests {
		t.Run(string(tt.locale), func(t *testing.T) {
			fake := newConfirmSession()

			pressCancelConfirm(t, fake, tt.locale, deleteModePoll, testPollMessageID)

			want := fmt.Sprintf(tt.want.PollCancelNoticeEventCanceled, organizerMention(), "予定調整", postedAtOf(t, testPollMessageID)) +
				"\n" + tt.want.PollCancelNoticeAlsoWithdrawn
			if got := singleCancelNotice(t, fake).data.Content; got != want {
				t.Errorf("notice = %q, want %q", got, want)
			}
		})
	}

	fields := map[string][2]string{
		"PollCancelNoticeEventCanceled": {english.PollCancelNoticeEventCanceled, japanese.PollCancelNoticeEventCanceled},
		"PollCancelNoticeSomeCanceled":  {english.PollCancelNoticeSomeCanceled, japanese.PollCancelNoticeSomeCanceled},
		"PollCancelNoticePollWithdrawn": {english.PollCancelNoticePollWithdrawn, japanese.PollCancelNoticePollWithdrawn},
		"PollCancelNoticeAlsoWithdrawn": {english.PollCancelNoticeAlsoWithdrawn, japanese.PollCancelNoticeAlsoWithdrawn},
		"PollCancelNoticePollKept":      {english.PollCancelNoticePollKept, japanese.PollCancelNoticePollKept},
		"PollCancelNoticeFailed":        {english.PollCancelNoticeFailed, japanese.PollCancelNoticeFailed},
	}
	for field, texts := range fields {
		if texts[0] == "" || texts[1] == "" || texts[0] == texts[1] {
			t.Errorf("%s = (en %q, ja %q), want both set and localized", field, texts[0], texts[1])
		}
	}
	if !strings.Contains(japanese.PollCancelNoticeEventCanceled, "中止") || !strings.Contains(english.PollCancelNoticeEventCanceled, "canceled") {
		t.Errorf("event cancellation notices (en %q, ja %q) do not read as a cancellation", english.PollCancelNoticeEventCanceled, japanese.PollCancelNoticeEventCanceled)
	}
}

func TestCancelNotice_ConfirmationSaysANoticeWillBePosted(t *testing.T) {
	phrases := map[discordgo.Locale]string{
		discordgo.EnglishUS: "notice will be posted in this channel",
		discordgo.Japanese:  "このチャンネルに中止を告知します",
	}
	for locale, phrase := range phrases {
		i18n := GetI18n(locale)
		for name, template := range map[string]string{
			"before the poll ends": i18n.PollDeleteConfirm,
			"after the poll ends":  i18n.PollEventDeleteConfirm,
		} {
			t.Run(string(locale)+"/"+name, func(t *testing.T) {
				if !strings.Contains(template, phrase) {
					t.Errorf("confirmation = %q, want it to say %q", template, phrase)
				}
			})
		}

		t.Run(string(locale)+"/shown before the poll ends", func(t *testing.T) {
			fake := newConfirmSession()
			interaction := inGuild(newCreatorInteraction())
			interaction.Locale = locale
			if err := deleteFromMessage(fake, withDeleteMessageCommandData(interaction, newDeletablePollMessage()), testBotUserID, fixedNow); err != nil {
				t.Fatalf("deleteFromMessage returned unexpected error: %v", err)
			}
			if got := respondedContent(t, fake); !strings.Contains(got, phrase) {
				t.Errorf("confirmation = %q, want it to say %q", got, phrase)
			}
		})
		t.Run(string(locale)+"/shown after the poll ends", func(t *testing.T) {
			fake := newConfirmSession()
			interaction := inGuild(newCreatorInteraction())
			interaction.Locale = locale
			if err := deleteFromMessage(fake, withDeleteMessageCommandData(interaction, endedDeletablePollMessage()), testBotUserID, fixedNow); err != nil {
				t.Fatalf("deleteFromMessage returned unexpected error: %v", err)
			}
			if got := editedContent(t, fake); !strings.Contains(got, phrase) {
				t.Errorf("confirmation = %q, want it to say %q", got, phrase)
			}
		})
	}
}

func TestCancelNotice_NotPostedWhenNothingWasDeleted(t *testing.T) {
	failing := errors.New("boom")
	tests := []struct {
		name     string
		session  func() *fakePollSession
		who      func() *discordgo.Interaction
		customID string
	}{
		{
			name:     "go back before the poll ends",
			session:  newConfirmSession,
			who:      newCreatorInteraction,
			customID: deleteCustomID(deleteModePoll, deleteActionCancel, testPollMessageID),
		},
		{
			name: "go back after the poll ends",
			session: func() *fakePollSession {
				f := newConfirmSession()
				f.channelMessageResult = endedDeletablePollMessage()
				return f
			},
			who:      newCreatorInteraction,
			customID: deleteCustomID(deleteModeEvent, deleteActionCancel, testPollMessageID),
		},
		{
			name:     "confirmed by a non-creator before the poll ends",
			session:  newConfirmSession,
			who:      newModeratorInteraction,
			customID: deleteCustomID(deleteModePoll, deleteActionConfirm, testPollMessageID),
		},
		{
			name: "confirmed by a non-creator after the poll ends",
			session: func() *fakePollSession {
				f := newConfirmSession()
				f.channelMessageResult = endedDeletablePollMessage()
				return f
			},
			who:      newBystanderInteraction,
			customID: deleteCustomID(deleteModeEvent, deleteActionConfirm, testPollMessageID),
		},
		{
			name: "poll not found",
			session: func() *fakePollSession {
				return &fakePollSession{channelMessageErr: errors.New("unknown message")}
			},
			who:      newCreatorInteraction,
			customID: deleteCustomID(deleteModePoll, deleteActionConfirm, testPollMessageID),
		},
		{
			name: "poll ended after the pre-end confirmation",
			session: func() *fakePollSession {
				f := newConfirmSession()
				f.channelMessageResult = endedDeletablePollMessage()
				return f
			},
			who:      newCreatorInteraction,
			customID: deleteCustomID(deleteModePoll, deleteActionConfirm, testPollMessageID),
		},
		{
			name:     "poll still open on the post-end confirmation",
			session:  newConfirmSession,
			who:      newCreatorInteraction,
			customID: deleteCustomID(deleteModeEvent, deleteActionConfirm, testPollMessageID),
		},
		{
			name: "deleting the poll message fails",
			session: func() *fakePollSession {
				f := newConfirmSession()
				f.channelMessageDeleteErrs = map[string]error{testPollMessageID: failing}
				return f
			},
			who:      newCreatorInteraction,
			customID: deleteCustomID(deleteModePoll, deleteActionConfirm, testPollMessageID),
		},
		{
			name: "no linked event after the poll ends",
			session: func() *fakePollSession {
				f := newConfirmSession()
				f.channelMessageResult = endedDeletablePollMessage()
				f.guildScheduledEventsResult = nil
				return f
			},
			who:      newCreatorInteraction,
			customID: deleteCustomID(deleteModeEvent, deleteActionConfirm, testPollMessageID),
		},
		{
			name: "fetching the linked event fails after the poll ends",
			session: func() *fakePollSession {
				f := newConfirmSession()
				f.channelMessageResult = endedDeletablePollMessage()
				f.guildScheduledEventsErr = failing
				return f
			},
			who:      newCreatorInteraction,
			customID: deleteCustomID(deleteModeEvent, deleteActionConfirm, testPollMessageID),
		},
		{
			name: "deleting the linked event fails after the poll ends",
			session: func() *fakePollSession {
				f := newConfirmSession()
				f.channelMessageResult = endedDeletablePollMessage()
				f.guildScheduledEventDeleteErrs = map[string]error{testEventID: failing}
				return f
			},
			who:      newCreatorInteraction,
			customID: deleteCustomID(deleteModeEvent, deleteActionConfirm, testPollMessageID),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := tt.session()
			interaction := withButtonData(inGuild(tt.who()), tt.customID)

			if err := handleDeleteButton(fake, interaction, testBotUserID, fixedNow); err != nil {
				t.Fatalf("handleDeleteButton returned unexpected error: %v", err)
			}

			assertNoCancelNotice(t, fake)
			if strings.Contains(strings.Join(fake.calls, ","), "ChannelMessageSendComplex") {
				t.Errorf("calls = %v, want no channel message posted", fake.calls)
			}
		})
	}
}

func TestCancelNotice_BeforePollEndsWithoutCanceledEventOnlyAnnouncesWithdrawal(t *testing.T) {
	failing := errors.New("boom")
	tests := []struct {
		name  string
		setup func(*fakePollSession)
	}{
		{"no linked event", func(f *fakePollSession) { f.guildScheduledEventsResult = nil }},
		{"fetching linked events fails", func(f *fakePollSession) { f.guildScheduledEventsErr = failing }},
		{"deleting the linked event fails", func(f *fakePollSession) {
			f.guildScheduledEventDeleteErrs = map[string]error{testEventID: failing}
		}},
	}
	for _, tt := range tests {
		for _, locale := range []discordgo.Locale{discordgo.EnglishUS, discordgo.Japanese} {
			t.Run(tt.name+"/"+string(locale), func(t *testing.T) {
				i18n := GetI18n(locale)
				fake := newConfirmSession()
				tt.setup(fake)

				pressCancelConfirm(t, fake, locale, deleteModePoll, testPollMessageID)

				sent := singleCancelNotice(t, fake)
				want := fmt.Sprintf(i18n.PollCancelNoticePollWithdrawn, organizerMention(), "予定調整", postedAtOf(t, testPollMessageID))
				if sent.data.Content != want {
					t.Errorf("notice = %q, want %q", sent.data.Content, want)
				}
				for _, word := range []string{"イベント", "event", "Event"} {
					if strings.Contains(sent.data.Content, word) {
						t.Errorf("notice = %q, must not mention an event (%q)", sent.data.Content, word)
					}
				}
				assertMentionsSuppressed(t, sent.data)
			})
		}
	}
}

func TestCancelNotice_PartialEventDeletionNamesOnlyCanceledEvents(t *testing.T) {
	start := time.Date(2025, time.June, 20, 19, 0, 0, 0, time.UTC)
	tests := []struct {
		name       string
		mode       deleteMode
		poll       func() *discordgo.Message
		pollStatus func(I18n) string
	}{
		{"before the poll ends", deleteModePoll, newDeletablePollMessage, func(i18n I18n) string { return i18n.PollCancelNoticeAlsoWithdrawn }},
		{"after the poll ends", deleteModeEvent, endedDeletablePollMessage, func(i18n I18n) string {
			return fmt.Sprintf(i18n.PollCancelNoticePollKept, pollMessageURL())
		}},
	}
	for _, tt := range tests {
		for _, locale := range []discordgo.Locale{discordgo.EnglishUS, discordgo.Japanese} {
			t.Run(tt.name+"/"+string(locale), func(t *testing.T) {
				i18n := GetI18n(locale)
				canceled := namedLinkedEvent("700000000000000001", "Day one", start, testPollMessageID)
				remaining := namedLinkedEvent("700000000000000002", "Day two", start.Add(24*time.Hour), testPollMessageID)
				fake := cancelNoticeSession(tt.poll(), canceled, remaining)
				fake.guildScheduledEventDeleteErrs = map[string]error{remaining.ID: errors.New("boom")}

				pressCancelConfirm(t, fake, locale, tt.mode, testPollMessageID)

				sent := singleCancelNotice(t, fake)
				want := strings.Join([]string{
					fmt.Sprintf(i18n.PollCancelNoticeSomeCanceled, organizerMention(), "予定調整", postedAtOf(t, testPollMessageID)),
					fmt.Sprintf(i18n.PollCancelNoticeEventItem, "Day one", fmt.Sprintf("<t:%d:f>", start.Unix())),
					tt.pollStatus(i18n),
				}, "\n")
				if sent.data.Content != want {
					t.Errorf("notice = %q, want %q", sent.data.Content, want)
				}
				if strings.Contains(sent.data.Content, "Day two") {
					t.Errorf("notice = %q, must not name the event that was not deleted", sent.data.Content)
				}
				everything := fmt.Sprintf(i18n.PollCancelNoticeEventCanceled, organizerMention(), "予定調整", postedAtOf(t, testPollMessageID))
				if strings.Contains(sent.data.Content, everything) {
					t.Errorf("notice = %q, must not claim every linked event was canceled", sent.data.Content)
				}
				assertMentionsSuppressed(t, sent.data)
			})
		}
	}
}

func TestCancelNotice_PostFailureKeepsDeletionsAndTellsOrganizer(t *testing.T) {
	tests := []struct {
		name        string
		mode        deleteMode
		poll        func() *discordgo.Message
		success     func(I18n) string
		wantDeleted []string
	}{
		{"before the poll ends", deleteModePoll, newDeletablePollMessage, func(i18n I18n) string { return i18n.PollDeleteSuccess },
			[]string{testPollChannelID + "/" + testPollMessageID, testPollChannelID + "/" + testLinkMessageID}},
		{"after the poll ends", deleteModeEvent, endedDeletablePollMessage, func(i18n I18n) string { return i18n.PollEventDeleteSuccess },
			[]string{testPollChannelID + "/" + testLinkMessageID}},
	}
	for _, tt := range tests {
		for _, locale := range []discordgo.Locale{discordgo.EnglishUS, discordgo.Japanese} {
			t.Run(tt.name+"/"+string(locale), func(t *testing.T) {
				i18n := GetI18n(locale)
				fake := newConfirmSession()
				fake.channelMessageResult = tt.poll()
				fake.channelMessageSendComplexErr = errors.New("missing access")

				pressCancelConfirm(t, fake, locale, tt.mode, testPollMessageID)

				if len(fake.channelMessageSendComplexArgs) != 1 {
					t.Fatalf("notice attempts = %d, want 1", len(fake.channelMessageSendComplexArgs))
				}
				if !reflect.DeepEqual(fake.channelMessageDeleteDeleted, tt.wantDeleted) {
					t.Errorf("deleted messages = %v, want %v", fake.channelMessageDeleteDeleted, tt.wantDeleted)
				}
				if want := []string{testGuildID + "/" + testEventID}; !reflect.DeepEqual(fake.guildScheduledEventDeleted, want) {
					t.Errorf("deleted events = %v, want %v", fake.guildScheduledEventDeleted, want)
				}
				want := tt.success(i18n) + "\n" + i18n.PollCancelNoticeFailed
				if got := editedContent(t, fake); got != want {
					t.Errorf("reply = %q, want %q", got, want)
				}
				if fake.interactionResponseEditData.Components == nil {
					t.Fatal("confirmation buttons were left active")
				}
			})
		}
	}
}

func TestCancelNotice_SuppressesMentionsInUserText(t *testing.T) {
	const title = "@everyone @here <@&987654321098765432> <@123456789012345678>"
	tests := []struct {
		name string
		mode deleteMode
		poll func() *discordgo.Message
	}{
		{"before the poll ends", deleteModePoll, newDeletablePollMessage},
		{"after the poll ends", deleteModeEvent, endedDeletablePollMessage},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			poll := tt.poll()
			poll.Poll.Question.Text = title
			fake := newConfirmSession()
			fake.channelMessageResult = poll

			pressCancelConfirm(t, fake, discordgo.EnglishUS, tt.mode, testPollMessageID)

			sent := singleCancelNotice(t, fake)
			if !strings.Contains(sent.data.Content, title) {
				t.Errorf("notice = %q, want it to show the poll title %q", sent.data.Content, title)
			}
			assertMentionsSuppressed(t, sent.data)
		})
	}
}
