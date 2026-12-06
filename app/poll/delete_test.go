package poll

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/bwmarrin/discordgo"
)

func pollMessageURL() string {
	return buildMessageURL(testGuildID, testPollChannelID, testPollMessageID)
}

func botEvent(id, location string) *discordgo.GuildScheduledEvent {
	return &discordgo.GuildScheduledEvent{
		ID:             id,
		CreatorID:      testBotUserID,
		EntityMetadata: discordgo.GuildScheduledEventEntityMetadata{Location: location},
	}
}

func botMessage(id, content string, metadata *discordgo.MessageInteractionMetadata) *discordgo.Message {
	return &discordgo.Message{
		ID:                  id,
		ChannelID:           testPollChannelID,
		Author:              &discordgo.User{ID: testBotUserID},
		Content:             content,
		InteractionMetadata: metadata,
	}
}

func sameInteraction() *discordgo.MessageInteractionMetadata {
	return &discordgo.MessageInteractionMetadata{ID: testPollInteractionID}
}

func otherInteraction() *discordgo.MessageInteractionMetadata {
	return &discordgo.MessageInteractionMetadata{ID: "999999999999999999"}
}

func messageKey(id string) string {
	return testPollChannelID + "/" + id
}

func TestDeletePollWithEvent_DeletesOnlyTheBotsEventForThisPoll(t *testing.T) {
	otherPollURL := buildMessageURL(testGuildID, testPollChannelID, "777777777777777777")
	humanEvent := botEvent("event-by-human", pollMessageURL())
	humanEvent.CreatorID = "human-1"
	fake := &fakePollSession{
		guildScheduledEventsResult: []*discordgo.GuildScheduledEvent{
			botEvent("event-for-other-poll", otherPollURL),
			humanEvent,
			botEvent(testEventID, pollMessageURL()),
		},
	}

	result := deletePollWithEvent(fake, testGuildID, newDeletablePollMessage(), testBotUserID)

	if want := (deletionResult{pollDeleted: true}); result != want {
		t.Errorf("result = %+v, want %+v", result, want)
	}
	if fake.guildScheduledEventsGuildID != testGuildID {
		t.Errorf("GuildScheduledEvents guildID = %q, want %q", fake.guildScheduledEventsGuildID, testGuildID)
	}
	if want := []string{testGuildID + "/" + testEventID}; !reflect.DeepEqual(fake.guildScheduledEventDeleted, want) {
		t.Errorf("deleted events = %v, want %v", fake.guildScheduledEventDeleted, want)
	}
}

func TestDeletePollWithEvent_ScansMessagesAroundThePoll(t *testing.T) {
	fake := &fakePollSession{}

	deletePollWithEvent(fake, testGuildID, newDeletablePollMessage(), testBotUserID)

	if fake.channelMessagesChannelID != testPollChannelID {
		t.Errorf("ChannelMessages channelID = %q, want %q", fake.channelMessagesChannelID, testPollChannelID)
	}
	if fake.channelMessagesLimit != 100 {
		t.Errorf("ChannelMessages limit = %d, want 100", fake.channelMessagesLimit)
	}
	if fake.channelMessagesBeforeID != "" || fake.channelMessagesAfterID != "" || fake.channelMessagesAroundID != testPollMessageID {
		t.Errorf("ChannelMessages(before=%q, after=%q, around=%q), want only around=%q",
			fake.channelMessagesBeforeID, fake.channelMessagesAfterID, fake.channelMessagesAroundID, testPollMessageID)
	}
}

func TestDeletePollWithEvent_DeletesTheLinkOnEitherSideOfThePoll(t *testing.T) {
	eventURL := buildEventURL(testGuildID, testEventID)

	tests := []struct {
		name   string
		linkID string
	}{
		{"link posted before the poll", "111111111111111111"},
		{"link posted after the poll", testLinkMessageID},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := &fakePollSession{
				guildScheduledEventsResult: []*discordgo.GuildScheduledEvent{botEvent(testEventID, pollMessageURL())},
				channelMessagesResult: []*discordgo.Message{
					botMessage(tt.linkID, eventURL, sameInteraction()),
					botMessage("100000000000000002", "another poll's link", otherInteraction()),
				},
			}

			result := deletePollWithEvent(fake, testGuildID, newDeletablePollMessage(), testBotUserID)

			if want := (deletionResult{pollDeleted: true}); result != want {
				t.Errorf("result = %+v, want %+v", result, want)
			}
			want := []string{messageKey(testPollMessageID), messageKey(tt.linkID)}
			if !reflect.DeepEqual(fake.channelMessageDeleteDeleted, want) {
				t.Errorf("deleted messages = %v, want %v", fake.channelMessageDeleteDeleted, want)
			}
		})
	}
}

func TestDeletePollWithEvent_NothingLinkedStillSucceeds(t *testing.T) {
	fake := &fakePollSession{
		channelMessagesResult: []*discordgo.Message{
			botMessage("888888888888888888", "unrelated", otherInteraction()),
		},
	}

	result := deletePollWithEvent(fake, testGuildID, newDeletablePollMessage(), testBotUserID)

	if want := (deletionResult{pollDeleted: true}); result != want {
		t.Errorf("result = %+v, want %+v", result, want)
	}
	wantCalls := []string{"ChannelMessageDelete", "GuildScheduledEvents", "ChannelMessages"}
	if !reflect.DeepEqual(fake.calls, wantCalls) {
		t.Errorf("calls = %v, want %v", fake.calls, wantCalls)
	}
}

func TestDeletePollWithEvent_LinkMatching(t *testing.T) {
	eventURL := buildEventURL(testGuildID, testEventID)
	humanLink := botMessage("100000000000000001", eventURL, sameInteraction())
	humanLink.Author = &discordgo.User{ID: "human-1"}

	tests := []struct {
		name     string
		events   []*discordgo.GuildScheduledEvent
		messages []*discordgo.Message
		want     []string
	}{
		{
			name:   "the follow-up of the same interaction",
			events: []*discordgo.GuildScheduledEvent{botEvent(testEventID, pollMessageURL())},
			messages: []*discordgo.Message{
				botMessage(testLinkMessageID, eventURL, sameInteraction()),
				botMessage("100000000000000002", "another poll's link", otherInteraction()),
			},
			want: []string{messageKey(testLinkMessageID)},
		},
		{
			name: "matched by interaction even when the event is gone",
			messages: []*discordgo.Message{
				botMessage(testLinkMessageID, eventURL, sameInteraction()),
			},
			want: []string{messageKey(testLinkMessageID)},
		},
		{
			name:   "falls back to the event URL when no interaction matches",
			events: []*discordgo.GuildScheduledEvent{botEvent(testEventID, pollMessageURL())},
			messages: []*discordgo.Message{
				botMessage(testLinkMessageID, eventURL, nil),
				botMessage("100000000000000002", buildEventURL(testGuildID, "other-event"), nil),
			},
			want: []string{messageKey(testLinkMessageID)},
		},
		{
			name:   "the interaction match wins over the event URL",
			events: []*discordgo.GuildScheduledEvent{botEvent(testEventID, pollMessageURL())},
			messages: []*discordgo.Message{
				botMessage("100000000000000002", eventURL, otherInteraction()),
				botMessage(testLinkMessageID, eventURL, sameInteraction()),
			},
			want: []string{messageKey(testLinkMessageID)},
		},
		{
			name:     "messages by others are never deleted",
			events:   []*discordgo.GuildScheduledEvent{botEvent(testEventID, pollMessageURL())},
			messages: []*discordgo.Message{humanLink, nil},
		},
		{
			name: "no event URL fallback without a matching event",
			messages: []*discordgo.Message{
				botMessage(testLinkMessageID, eventURL, nil),
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := &fakePollSession{guildScheduledEventsResult: tt.events, channelMessagesResult: tt.messages}

			result := deletePollWithEvent(fake, testGuildID, newDeletablePollMessage(), testBotUserID)

			if want := (deletionResult{pollDeleted: true}); result != want {
				t.Errorf("result = %+v, want %+v", result, want)
			}
			want := append([]string{messageKey(testPollMessageID)}, tt.want...)
			if !reflect.DeepEqual(fake.channelMessageDeleteDeleted, want) {
				t.Errorf("deleted messages = %v, want %v", fake.channelMessageDeleteDeleted, want)
			}
		})
	}
}

func TestDeletePollWithEvent_PartialFailures(t *testing.T) {
	eventURL := buildEventURL(testGuildID, testEventID)
	linked := func() *fakePollSession {
		return &fakePollSession{
			guildScheduledEventsResult: []*discordgo.GuildScheduledEvent{botEvent(testEventID, pollMessageURL())},
			channelMessagesResult:      []*discordgo.Message{botMessage(testLinkMessageID, eventURL, nil)},
		}
	}

	tests := []struct {
		name        string
		setup       func(*fakePollSession)
		want        deletionResult
		wantDeleted []string
	}{
		{
			name:        "listing events fails",
			setup:       func(f *fakePollSession) { f.guildScheduledEventsErr = errors.New("boom") },
			want:        deletionResult{pollDeleted: true, eventFailed: true},
			wantDeleted: []string{messageKey(testPollMessageID)},
		},
		{
			name: "deleting the event fails",
			setup: func(f *fakePollSession) {
				f.guildScheduledEventDeleteErrs = map[string]error{testEventID: errors.New("boom")}
			},
			want:        deletionResult{pollDeleted: true, eventFailed: true},
			wantDeleted: []string{messageKey(testPollMessageID), messageKey(testLinkMessageID)},
		},
		{
			name:        "listing messages fails",
			setup:       func(f *fakePollSession) { f.channelMessagesErr = errors.New("boom") },
			want:        deletionResult{pollDeleted: true, linkFailed: true},
			wantDeleted: []string{messageKey(testPollMessageID)},
		},
		{
			name: "deleting the link fails",
			setup: func(f *fakePollSession) {
				f.channelMessageDeleteErrs = map[string]error{testLinkMessageID: errors.New("boom")}
			},
			want:        deletionResult{pollDeleted: true, linkFailed: true},
			wantDeleted: []string{messageKey(testPollMessageID)},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := linked()
			tt.setup(fake)

			result := deletePollWithEvent(fake, testGuildID, newDeletablePollMessage(), testBotUserID)

			if result != tt.want {
				t.Errorf("result = %+v, want %+v", result, tt.want)
			}
			if !reflect.DeepEqual(fake.channelMessageDeleteDeleted, tt.wantDeleted) {
				t.Errorf("deleted messages = %v, want %v", fake.channelMessageDeleteDeleted, tt.wantDeleted)
			}
		})
	}
}

func TestDeletePollWithEvent_PollDeleteFailureStopsEverything(t *testing.T) {
	fake := &fakePollSession{
		channelMessageDeleteErrs:   map[string]error{testPollMessageID: errors.New("boom")},
		guildScheduledEventsResult: []*discordgo.GuildScheduledEvent{botEvent(testEventID, pollMessageURL())},
	}

	result := deletePollWithEvent(fake, testGuildID, newDeletablePollMessage(), testBotUserID)

	if result.pollDeleted {
		t.Error("pollDeleted = true, want false")
	}
	if wantCalls := []string{"ChannelMessageDelete"}; !reflect.DeepEqual(fake.calls, wantCalls) {
		t.Errorf("calls = %v, want %v", fake.calls, wantCalls)
	}
}

func TestDeletionResultNotice(t *testing.T) {
	i18n := GetI18n(discordgo.EnglishUS)

	tests := []struct {
		name    string
		result  deletionResult
		want    []string
		notWant []string
	}{
		{"poll not deleted", deletionResult{}, []string{i18n.PollDeleteFailed}, []string{i18n.PollDeleteSuccess}},
		{"everything deleted", deletionResult{pollDeleted: true}, []string{i18n.PollDeleteSuccess}, []string{i18n.PollDeleteEventFailed, i18n.PollDeleteLinkFailed}},
		{"event left behind", deletionResult{pollDeleted: true, eventFailed: true}, []string{i18n.PollDeleteSuccess, i18n.PollDeleteEventFailed}, []string{i18n.PollDeleteLinkFailed}},
		{"link left behind", deletionResult{pollDeleted: true, linkFailed: true}, []string{i18n.PollDeleteSuccess, i18n.PollDeleteLinkFailed}, []string{i18n.PollDeleteEventFailed}},
		{"both left behind", deletionResult{pollDeleted: true, eventFailed: true, linkFailed: true}, []string{i18n.PollDeleteSuccess, i18n.PollDeleteEventFailed, i18n.PollDeleteLinkFailed}, nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			notice := tt.result.notice(i18n)
			for _, want := range tt.want {
				if !strings.Contains(notice, want) {
					t.Errorf("notice = %q, want it to contain %q", notice, want)
				}
			}
			for _, notWant := range tt.notWant {
				if strings.Contains(notice, notWant) {
					t.Errorf("notice = %q, must not contain %q", notice, notWant)
				}
			}
		})
	}
}

func TestPollSessionExposesPollDeleteMethods(t *testing.T) {
	wantEvents := []*discordgo.GuildScheduledEvent{{ID: testEventID}}
	fake := &fakePollSession{guildScheduledEventsResult: wantEvents}
	var session pollSession = fake

	if err := session.ChannelMessageDelete("channel-1", "message-1"); err != nil {
		t.Fatalf("ChannelMessageDelete() = %v, want nil", err)
	}
	if got, err := session.GuildScheduledEvents("guild-1", false); err != nil || !reflect.DeepEqual(got, wantEvents) {
		t.Fatalf("GuildScheduledEvents() = (%v, %v), want (%v, nil)", got, err, wantEvents)
	}
	if err := session.GuildScheduledEventDelete("guild-1", "event-1"); err != nil {
		t.Fatalf("GuildScheduledEventDelete() = %v, want nil", err)
	}

	wantCalls := []string{"ChannelMessageDelete", "GuildScheduledEvents", "GuildScheduledEventDelete"}
	if !reflect.DeepEqual(fake.calls, wantCalls) {
		t.Errorf("calls = %v, want %v", fake.calls, wantCalls)
	}
}
