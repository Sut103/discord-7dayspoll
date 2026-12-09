package poll

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"
)

const testVotingEventName = "(🗳️投票期間中)懇親会"

func tokyoDate(t *testing.T, month time.Month, day, hour, min, sec int) time.Time {
	t.Helper()
	return time.Date(2025, month, day, hour, min, sec, 0, mustLoadLocation(t, "Asia/Tokyo"))
}

func newVotingEvent(t *testing.T, id, location string) *discordgo.GuildScheduledEvent {
	t.Helper()
	event := botEvent(id, location)
	event.GuildID = testGuildID
	event.Name = testVotingEventName
	event.Status = discordgo.GuildScheduledEventStatusScheduled
	event.ScheduledStartTime = tokyoDate(t, time.September, 7, 0, 0, 0)
	end := tokyoDate(t, time.September, 7, 23, 59, 59)
	event.ScheduledEndTime = &end
	return event
}

func newResultPoll(votes ...int) *discordgo.Poll {
	choices := []string{"09/01 (月)", "09/03 (水)", "09/05 (金)", "欠席"}
	answers := make([]answerVotes, len(choices))
	for i, choice := range choices {
		answers[i] = answerVotes{text: choice}
		if i < len(votes) {
			answers[i].votes = votes[i]
		}
	}
	p := newPollWithVotes(answers)
	p.Results.Finalized = true
	return p
}

func newFinalizedPollMessage(id string) *discordgo.Message {
	message := newDeletablePollMessage()
	message.ID = id
	message.Poll = newResultPoll(0, 3, 1, 5)
	return message
}

func newPollResultMessage() *discordgo.Message {
	return &discordgo.Message{
		ID:        "123456789012345678",
		Type:      discordgo.MessageType(46),
		GuildID:   testGuildID,
		ChannelID: testPollChannelID,
		MessageReference: &discordgo.MessageReference{
			GuildID:   testGuildID,
			ChannelID: testPollChannelID,
			MessageID: testPollMessageID,
		},
	}
}

func assertEdit(t *testing.T, edit scheduledEventEdit, guildID, eventID, name string, start, end time.Time) {
	t.Helper()
	if edit.guildID != guildID || edit.eventID != eventID {
		t.Errorf("edited %s/%s, want %s/%s", edit.guildID, edit.eventID, guildID, eventID)
	}
	params := edit.params
	if params == nil {
		t.Fatal("edit params = nil")
	}
	if params.Name != name {
		t.Errorf("Name = %q, want %q", params.Name, name)
	}
	if params.ScheduledStartTime == nil || !params.ScheduledStartTime.Equal(start) {
		t.Errorf("ScheduledStartTime = %v, want %v", params.ScheduledStartTime, start)
	}
	if params.ScheduledEndTime == nil || !params.ScheduledEndTime.Equal(end) {
		t.Errorf("ScheduledEndTime = %v, want %v", params.ScheduledEndTime, end)
	}
	rest := *params
	rest.Name, rest.ScheduledStartTime, rest.ScheduledEndTime = "", nil, nil
	if !reflect.DeepEqual(rest, discordgo.GuildScheduledEventParams{}) {
		t.Errorf("only name and times must be sent, got %+v", rest)
	}
}

func TestCorrectLinkedEvents_EditsNameAndTimes(t *testing.T) {
	fake := &fakePollSession{}
	events := []*discordgo.GuildScheduledEvent{newVotingEvent(t, testEventID, pollMessageURL())}

	err := correctLinkedEvents(fake, testGuildID, events, newFinalizedPollMessage(testPollMessageID), testBotUserID, tokyoDate(t, time.September, 1, 12, 0, 0))

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(fake.guildScheduledEventEdits) != 1 {
		t.Fatalf("edits = %+v, want exactly one", fake.guildScheduledEventEdits)
	}
	assertEdit(t, fake.guildScheduledEventEdits[0], testGuildID, testEventID, "懇親会",
		tokyoDate(t, time.September, 3, 0, 0, 0), tokyoDate(t, time.September, 3, 23, 59, 59))
}

func TestCorrectLinkedEvents_StripsEnglishPrefix(t *testing.T) {
	fake := &fakePollSession{}
	event := newVotingEvent(t, testEventID, pollMessageURL())
	event.Name = "(🗳️Voting)Team dinner"
	event.ScheduledStartTime = time.Date(2025, 9, 7, 0, 0, 0, 0, time.Local)
	englishEnd := time.Date(2025, 9, 7, 23, 59, 59, 0, time.Local)
	event.ScheduledEndTime = &englishEnd
	pollMessage := newFinalizedPollMessage(testPollMessageID)
	pollMessage.Poll = newPollWithVotes([]answerVotes{{"09/02 (Tue)", 2}, {"Absence", 4}})
	now := time.Date(2025, 9, 1, 12, 0, 0, 0, time.Local)

	if err := correctLinkedEvents(fake, testGuildID, []*discordgo.GuildScheduledEvent{event}, pollMessage, testBotUserID, now); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(fake.guildScheduledEventEdits) != 1 {
		t.Fatalf("edits = %+v, want exactly one", fake.guildScheduledEventEdits)
	}
	assertEdit(t, fake.guildScheduledEventEdits[0], testGuildID, testEventID, "Team dinner",
		time.Date(2025, 9, 2, 0, 0, 0, 0, time.Local), time.Date(2025, 9, 2, 23, 59, 59, 0, time.Local))
}

func TestCorrectLinkedEvents_PastMidnightStartsOneMinuteFromNow(t *testing.T) {
	fake := &fakePollSession{}
	events := []*discordgo.GuildScheduledEvent{newVotingEvent(t, testEventID, pollMessageURL())}

	err := correctLinkedEvents(fake, testGuildID, events, newFinalizedPollMessage(testPollMessageID), testBotUserID, tokyoDate(t, time.September, 3, 10, 30, 0))

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(fake.guildScheduledEventEdits) != 1 {
		t.Fatalf("edits = %+v, want exactly one", fake.guildScheduledEventEdits)
	}
	assertEdit(t, fake.guildScheduledEventEdits[0], testGuildID, testEventID, "懇親会",
		tokyoDate(t, time.September, 3, 10, 31, 0), tokyoDate(t, time.September, 3, 23, 59, 59))
}

func TestCorrectLinkedEvents_KeepsEditedClockTimes(t *testing.T) {
	tests := []struct {
		name  string
		start time.Time
		end   *time.Time
		now   time.Time
		want  [2]time.Time
	}{
		{"future day", tokyoDate(t, time.September, 7, 19, 0, 0), ptrTime(tokyoDate(t, time.September, 7, 21, 30, 0)),
			tokyoDate(t, time.September, 1, 12, 0, 0),
			[2]time.Time{tokyoDate(t, time.September, 3, 19, 0, 0), tokyoDate(t, time.September, 3, 21, 30, 0)}},
		{"stored in UTC", tokyoDate(t, time.September, 7, 19, 0, 0).UTC(), ptrTime(tokyoDate(t, time.September, 7, 21, 30, 0).UTC()),
			tokyoDate(t, time.September, 1, 12, 0, 0),
			[2]time.Time{tokyoDate(t, time.September, 3, 19, 0, 0), tokyoDate(t, time.September, 3, 21, 30, 0)}},
		{"confirmed day is today and start has passed", tokyoDate(t, time.September, 7, 19, 0, 0), ptrTime(tokyoDate(t, time.September, 7, 21, 30, 0)),
			tokyoDate(t, time.September, 3, 20, 0, 0),
			[2]time.Time{tokyoDate(t, time.September, 3, 20, 1, 0), tokyoDate(t, time.September, 3, 21, 30, 0)}},
		{"no end time falls back to the end of the day", tokyoDate(t, time.September, 7, 19, 0, 0), nil,
			tokyoDate(t, time.September, 1, 12, 0, 0),
			[2]time.Time{tokyoDate(t, time.September, 3, 19, 0, 0), tokyoDate(t, time.September, 3, 23, 59, 59)}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := &fakePollSession{}
			event := newVotingEvent(t, testEventID, pollMessageURL())
			event.ScheduledStartTime, event.ScheduledEndTime = tt.start, tt.end

			err := correctLinkedEvents(fake, testGuildID, []*discordgo.GuildScheduledEvent{event}, newFinalizedPollMessage(testPollMessageID), testBotUserID, tt.now)

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(fake.guildScheduledEventEdits) != 1 {
				t.Fatalf("edits = %+v, want exactly one", fake.guildScheduledEventEdits)
			}
			assertEdit(t, fake.guildScheduledEventEdits[0], testGuildID, testEventID, "懇親会", tt.want[0], tt.want[1])
		})
	}
}

func ptrTime(v time.Time) *time.Time { return &v }

func TestCorrectLinkedEvents_EmptyTitleFallsBackToDefault(t *testing.T) {
	tests := []struct {
		name      string
		eventName string
	}{
		{"prefix only", "(🗳️投票期間中)"},
		{"whitespace after prefix", "(🗳️投票期間中)   "},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := &fakePollSession{}
			event := newVotingEvent(t, testEventID, pollMessageURL())
			event.Name = tt.eventName

			err := correctLinkedEvents(fake, testGuildID, []*discordgo.GuildScheduledEvent{event}, newFinalizedPollMessage(testPollMessageID), testBotUserID, tokyoDate(t, time.September, 1, 12, 0, 0))

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(fake.guildScheduledEventEdits) != 1 {
				t.Fatalf("edits = %+v, want exactly one", fake.guildScheduledEventEdits)
			}
			if got, want := fake.guildScheduledEventEdits[0].params.Name, GetI18n(discordgo.Japanese).DefaultTitle; got != want {
				t.Errorf("Name = %q, want %q", got, want)
			}
		})
	}
}

func TestCorrectLinkedEvents_DoesNotEdit(t *testing.T) {
	humanEvent := func(t *testing.T) *discordgo.GuildScheduledEvent {
		event := newVotingEvent(t, testEventID, pollMessageURL())
		event.CreatorID = "human-1"
		return event
	}
	withStatus := func(status discordgo.GuildScheduledEventStatus) func(t *testing.T) *discordgo.GuildScheduledEvent {
		return func(t *testing.T) *discordgo.GuildScheduledEvent {
			event := newVotingEvent(t, testEventID, pollMessageURL())
			event.Status = status
			return event
		}
	}

	tests := []struct {
		name  string
		event func(t *testing.T) *discordgo.GuildScheduledEvent
		poll  *discordgo.Poll
		now   time.Time
	}{
		{name: "created by a human", event: humanEvent},
		{name: "another poll's event", event: func(t *testing.T) *discordgo.GuildScheduledEvent {
			return newVotingEvent(t, testEventID, buildMessageURL(testGuildID, testPollChannelID, "777777777777777777"))
		}},
		{name: "already active", event: withStatus(discordgo.GuildScheduledEventStatusActive)},
		{name: "already completed", event: withStatus(discordgo.GuildScheduledEventStatusCompleted)},
		{name: "canceled", event: withStatus(discordgo.GuildScheduledEventStatusCanceled)},
		{name: "title without the voting prefix", event: func(t *testing.T) *discordgo.GuildScheduledEvent {
			event := newVotingEvent(t, testEventID, pollMessageURL())
			event.Name = "懇親会"
			return event
		}},
		{name: "nil event", event: func(t *testing.T) *discordgo.GuildScheduledEvent { return nil }},
		{name: "no votes", poll: newResultPoll()},
		{name: "only absence votes", poll: newResultPoll(0, 0, 0, 4)},
		{name: "every top day has passed", now: tokyoDate(t, time.September, 4, 0, 0, 0)},
		{name: "start would pass the end of the confirmed day", now: tokyoDate(t, time.September, 3, 23, 59, 30)},
		{name: "start and end both passed on the confirmed day", event: func(t *testing.T) *discordgo.GuildScheduledEvent {
			event := newVotingEvent(t, testEventID, pollMessageURL())
			event.ScheduledStartTime = tokyoDate(t, time.September, 7, 19, 0, 0)
			event.ScheduledEndTime = ptrTime(tokyoDate(t, time.September, 7, 21, 30, 0))
			return event
		}, now: tokyoDate(t, time.September, 3, 22, 0, 0)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := &fakePollSession{}
			event := newVotingEvent(t, testEventID, pollMessageURL())
			if tt.event != nil {
				event = tt.event(t)
			}
			pollMessage := newFinalizedPollMessage(testPollMessageID)
			if tt.poll != nil {
				pollMessage.Poll = tt.poll
			}
			now := tt.now
			if now.IsZero() {
				now = tokyoDate(t, time.September, 1, 12, 0, 0)
			}

			if err := correctLinkedEvents(fake, testGuildID, []*discordgo.GuildScheduledEvent{event}, pollMessage, testBotUserID, now); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if len(fake.guildScheduledEventEdits) != 0 {
				t.Errorf("edits = %+v, want none", fake.guildScheduledEventEdits)
			}
		})
	}
}

func TestCorrectLinkedEvents_EditFailureDoesNotStopOtherEvents(t *testing.T) {
	editErr := errors.New("edit failed")
	fake := &fakePollSession{guildScheduledEventEditErrs: map[string]error{"event-a": editErr}}
	events := []*discordgo.GuildScheduledEvent{
		newVotingEvent(t, "event-a", pollMessageURL()),
		newVotingEvent(t, "event-b", pollMessageURL()),
	}

	err := correctLinkedEvents(fake, testGuildID, events, newFinalizedPollMessage(testPollMessageID), testBotUserID, tokyoDate(t, time.September, 1, 12, 0, 0))

	if !errors.Is(err, editErr) {
		t.Errorf("err = %v, want %v", err, editErr)
	}
	if len(fake.guildScheduledEventEdits) != 1 || fake.guildScheduledEventEdits[0].eventID != "event-b" {
		t.Errorf("edits = %+v, want only event-b", fake.guildScheduledEventEdits)
	}
}

func TestCorrectEventsFromResultMessage_EditsLinkedEvent(t *testing.T) {
	fake := &fakePollSession{
		channelMessageResult:       newFinalizedPollMessage(testPollMessageID),
		guildScheduledEventsResult: []*discordgo.GuildScheduledEvent{newVotingEvent(t, testEventID, pollMessageURL())},
	}

	err := correctEventsFromResultMessage(fake, newPollResultMessage(), testBotUserID, tokyoDate(t, time.September, 1, 12, 0, 0))

	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if fake.channelMessageChannelID != testPollChannelID || fake.channelMessageMessageID != testPollMessageID {
		t.Errorf("ChannelMessage(%q, %q), want (%q, %q)", fake.channelMessageChannelID, fake.channelMessageMessageID, testPollChannelID, testPollMessageID)
	}
	if fake.guildScheduledEventsGuildID != testGuildID {
		t.Errorf("GuildScheduledEvents guildID = %q, want %q", fake.guildScheduledEventsGuildID, testGuildID)
	}
	if len(fake.guildScheduledEventEdits) != 1 {
		t.Fatalf("edits = %+v, want exactly one", fake.guildScheduledEventEdits)
	}
	assertEdit(t, fake.guildScheduledEventEdits[0], testGuildID, testEventID, "懇親会",
		tokyoDate(t, time.September, 3, 0, 0, 0), tokyoDate(t, time.September, 3, 23, 59, 59))
}

func TestCorrectEventsFromResultMessage_IgnoresOtherMessages(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(m *discordgo.Message)
	}{
		{"a regular message", func(m *discordgo.Message) { m.Type = discordgo.MessageTypeDefault }},
		{"a reply", func(m *discordgo.Message) { m.Type = discordgo.MessageTypeReply }},
		{"a direct message", func(m *discordgo.Message) { m.GuildID = "" }},
		{"no message reference", func(m *discordgo.Message) { m.MessageReference = nil }},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := &fakePollSession{
				channelMessageResult:       newFinalizedPollMessage(testPollMessageID),
				guildScheduledEventsResult: []*discordgo.GuildScheduledEvent{newVotingEvent(t, testEventID, pollMessageURL())},
			}
			message := newPollResultMessage()
			tt.mutate(message)

			if err := correctEventsFromResultMessage(fake, message, testBotUserID, tokyoDate(t, time.September, 1, 12, 0, 0)); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if len(fake.calls) != 0 {
				t.Errorf("calls = %v, want none", fake.calls)
			}
		})
	}
}

func TestCorrectEventsFromResultMessage_IgnoresPollsItCannotCorrect(t *testing.T) {
	tests := []struct {
		name    string
		message func() *discordgo.Message
	}{
		{"another author's poll", func() *discordgo.Message {
			m := newFinalizedPollMessage(testPollMessageID)
			m.Author = &discordgo.User{ID: "other-bot"}
			return m
		}},
		{"no author", func() *discordgo.Message {
			m := newFinalizedPollMessage(testPollMessageID)
			m.Author = nil
			return m
		}},
		{"not a poll", func() *discordgo.Message {
			m := newFinalizedPollMessage(testPollMessageID)
			m.Poll = nil
			return m
		}},
		{"a poll still running", func() *discordgo.Message {
			m := newFinalizedPollMessage(testPollMessageID)
			m.Poll.Results.Finalized = false
			return m
		}},
		{"nil message", func() *discordgo.Message { return nil }},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := &fakePollSession{
				channelMessageResult:       tt.message(),
				guildScheduledEventsResult: []*discordgo.GuildScheduledEvent{newVotingEvent(t, testEventID, pollMessageURL())},
			}

			if err := correctEventsFromResultMessage(fake, newPollResultMessage(), testBotUserID, tokyoDate(t, time.September, 1, 12, 0, 0)); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if want := []string{"ChannelMessage"}; !reflect.DeepEqual(fake.calls, want) {
				t.Errorf("calls = %v, want %v", fake.calls, want)
			}
		})
	}
}

func TestCorrectEventsFromResultMessage_Errors(t *testing.T) {
	fetchErr := errors.New("fetch failed")
	listErr := errors.New("list failed")
	tests := []struct {
		name    string
		fake    *fakePollSession
		wantErr error
	}{
		{"poll message fetch fails", &fakePollSession{channelMessageErr: fetchErr}, fetchErr},
		{"event listing fails", &fakePollSession{
			channelMessageResult:    newFinalizedPollMessage(testPollMessageID),
			guildScheduledEventsErr: listErr,
		}, listErr},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := correctEventsFromResultMessage(tt.fake, newPollResultMessage(), testBotUserID, tokyoDate(t, time.September, 1, 12, 0, 0))

			if !errors.Is(err, tt.wantErr) {
				t.Errorf("err = %v, want %v", err, tt.wantErr)
			}
			if len(tt.fake.guildScheduledEventEdits) != 0 {
				t.Errorf("edits = %+v, want none", tt.fake.guildScheduledEventEdits)
			}
		})
	}
}

func TestCorrectEventsOnStartup(t *testing.T) {
	const (
		otherGuildID    = "900000000000000001"
		failingGuildID  = "900000000000000002"
		finishedPollID  = "800000000000000001"
		runningPollID   = "800000000000000002"
		missingPollID   = "800000000000000003"
		otherGuildPoll  = "800000000000000004"
		unprefixedPoll  = "800000000000000005"
		foreignGuildURL = "https://discord.com/channels/999999999999999999/111111111111111111/800000000000000006"
	)
	urlIn := func(guildID, messageID string) string {
		return buildMessageURL(guildID, testPollChannelID, messageID)
	}
	humanEvent := newVotingEvent(t, "event-human", urlIn(testGuildID, finishedPollID))
	humanEvent.CreatorID = "human-1"
	activeEvent := newVotingEvent(t, "event-active", urlIn(testGuildID, finishedPollID))
	activeEvent.Status = discordgo.GuildScheduledEventStatusActive
	unprefixedEvent := newVotingEvent(t, "event-unprefixed", urlIn(testGuildID, unprefixedPoll))
	unprefixedEvent.Name = "懇親会"

	runningPoll := newFinalizedPollMessage(runningPollID)
	runningPoll.Poll.Results.Finalized = false

	fake := &fakePollSession{
		guildScheduledEventsResults: map[string][]*discordgo.GuildScheduledEvent{
			testGuildID: {
				newVotingEvent(t, "event-finished-1", urlIn(testGuildID, finishedPollID)),
				newVotingEvent(t, "event-running", urlIn(testGuildID, runningPollID)),
				newVotingEvent(t, "event-missing", urlIn(testGuildID, missingPollID)),
				newVotingEvent(t, "event-finished-2", urlIn(testGuildID, finishedPollID)),
				newVotingEvent(t, "event-foreign", foreignGuildURL),
				newVotingEvent(t, "event-not-a-url", "Tokyo station"),
				humanEvent,
				activeEvent,
				unprefixedEvent,
				nil,
			},
			otherGuildID: {
				newVotingEvent(t, "event-other-guild", urlIn(otherGuildID, otherGuildPoll)),
			},
		},
		guildScheduledEventsErrs: map[string]error{failingGuildID: errors.New("list failed")},
		channelMessageResults: map[string]*discordgo.Message{
			finishedPollID: newFinalizedPollMessage(finishedPollID),
			runningPollID:  runningPoll,
			otherGuildPoll: newFinalizedPollMessage(otherGuildPoll),
		},
		channelMessageErrs: map[string]error{missingPollID: errors.New("unknown message")},
	}

	err := correctEventsOnStartup(fake, []string{testGuildID, failingGuildID, otherGuildID}, testBotUserID, tokyoDate(t, time.September, 1, 12, 0, 0))

	if err == nil || !strings.Contains(err.Error(), "list failed") || !strings.Contains(err.Error(), "unknown message") {
		t.Errorf("err = %v, want both the listing and the fetch failure", err)
	}
	if want := []string{testGuildID, failingGuildID, otherGuildID}; !reflect.DeepEqual(fake.guildScheduledEventsRequested, want) {
		t.Errorf("GuildScheduledEvents requested %v, want %v", fake.guildScheduledEventsRequested, want)
	}
	wantFetched := []string{
		testPollChannelID + "/" + finishedPollID,
		testPollChannelID + "/" + runningPollID,
		testPollChannelID + "/" + missingPollID,
		testPollChannelID + "/" + otherGuildPoll,
	}
	if !reflect.DeepEqual(fake.channelMessageRequested, wantFetched) {
		t.Errorf("ChannelMessage requested %v, want %v", fake.channelMessageRequested, wantFetched)
	}
	var edited []string
	for _, edit := range fake.guildScheduledEventEdits {
		edited = append(edited, edit.guildID+"/"+edit.eventID)
	}
	wantEdited := []string{
		testGuildID + "/event-finished-1",
		testGuildID + "/event-finished-2",
		otherGuildID + "/event-other-guild",
	}
	if !reflect.DeepEqual(edited, wantEdited) {
		t.Errorf("edited %v, want %v", edited, wantEdited)
	}
}

func TestCorrectEventsOnStartup_IgnoresPollsOfOtherAuthors(t *testing.T) {
	foreignPoll := newFinalizedPollMessage(testPollMessageID)
	foreignPoll.Author = &discordgo.User{ID: "other-bot"}
	fake := &fakePollSession{
		guildScheduledEventsResult: []*discordgo.GuildScheduledEvent{newVotingEvent(t, testEventID, pollMessageURL())},
		channelMessageResult:       foreignPoll,
	}

	if err := correctEventsOnStartup(fake, []string{testGuildID}, testBotUserID, tokyoDate(t, time.September, 1, 12, 0, 0)); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(fake.guildScheduledEventEdits) != 0 {
		t.Errorf("edits = %+v, want none", fake.guildScheduledEventEdits)
	}
}

func TestCorrectEventsFromResultMessage_ExpiryBoundary(t *testing.T) {
	now := tokyoDate(t, time.September, 1, 12, 0, 0)
	past := now.Add(-time.Second)
	exact := now

	pollWithExpiry := func(expiry *time.Time) *discordgo.Message {
		m := newFinalizedPollMessage(testPollMessageID)
		m.Poll.Results.Finalized = false
		m.Poll.Expiry = expiry
		return m
	}

	t.Run("passed Expiry relative to now edits the linked event", func(t *testing.T) {
		fake := &fakePollSession{
			channelMessageResult:       pollWithExpiry(&past),
			guildScheduledEventsResult: []*discordgo.GuildScheduledEvent{newVotingEvent(t, testEventID, pollMessageURL())},
		}

		if err := correctEventsFromResultMessage(fake, newPollResultMessage(), testBotUserID, now); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(fake.guildScheduledEventEdits) != 1 {
			t.Fatalf("edits = %+v, want exactly one", fake.guildScheduledEventEdits)
		}
	})

	t.Run("Expiry equal to now is treated as still running", func(t *testing.T) {
		fake := &fakePollSession{
			channelMessageResult:       pollWithExpiry(&exact),
			guildScheduledEventsResult: []*discordgo.GuildScheduledEvent{newVotingEvent(t, testEventID, pollMessageURL())},
		}

		if err := correctEventsFromResultMessage(fake, newPollResultMessage(), testBotUserID, now); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(fake.guildScheduledEventEdits) != 0 {
			t.Errorf("edits = %+v, want none", fake.guildScheduledEventEdits)
		}
	})
}
