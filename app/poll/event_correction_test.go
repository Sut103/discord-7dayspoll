package poll

import (
	"errors"
	"reflect"
	"strconv"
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

func newEnglishVotingEvent(t *testing.T, id, location string) *discordgo.GuildScheduledEvent {
	t.Helper()
	event := newVotingEvent(t, id, location)
	event.Name = "(🗳️Voting)Team dinner"
	event.ScheduledStartTime = time.Date(2025, time.September, 7, 0, 0, 0, 0, time.UTC)
	end := time.Date(2025, time.September, 7, 23, 59, 59, 0, time.UTC)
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

func newEnglishResultPoll(votes ...int) *discordgo.Poll {
	choices := []string{"09/01 (Mon)", "09/02 (Tue)", "09/05 (Fri)", "Absence"}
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

func newDateOnlyResultPoll(i18n I18n) *discordgo.Poll {
	p := newCandidatePoll(i18n, time.Date(2025, time.September, 1, 0, 0, 0, 0, time.UTC), 3)
	p.Results.Finalized = true
	return p
}

func newFinalizedPollMessage(id string) *discordgo.Message {
	message := newDeletablePollMessage()
	message.ID = id
	message.Timestamp = time.Date(2025, time.August, 31, 11, 0, 0, 0, time.UTC)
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

func assertNameOnlyEdit(t *testing.T, edit scheduledEventEdit, guildID, eventID, name string) {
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
	if params.ScheduledStartTime != nil {
		t.Errorf("ScheduledStartTime = %v, want nil", params.ScheduledStartTime)
	}
	if params.ScheduledEndTime != nil {
		t.Errorf("ScheduledEndTime = %v, want nil", params.ScheduledEndTime)
	}
	rest := *params
	rest.Name = ""
	if !reflect.DeepEqual(rest, discordgo.GuildScheduledEventParams{}) {
		t.Errorf("only name must be sent, got %+v", rest)
	}
}

func TestCorrectLinkedEvents_EditsNameAndTimes(t *testing.T) {
	fake := &fakePollSession{}
	events := []*discordgo.GuildScheduledEvent{newVotingEvent(t, testEventID, pollMessageURL())}

	err := correctLinkedEventsOnce(withListedEvents(fake, events), testGuildID, events, newFinalizedPollMessage(testPollMessageID), testBotUserID, tokyoDate(t, time.September, 1, 12, 0, 0), map[string]bool{})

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
	event.ScheduledStartTime = time.Date(2025, 9, 7, 0, 0, 0, 0, time.UTC)
	englishEnd := time.Date(2025, 9, 7, 23, 59, 59, 0, time.UTC)
	event.ScheduledEndTime = &englishEnd
	pollMessage := newFinalizedPollMessage(testPollMessageID)
	pollMessage.Poll = newPollWithVotes([]answerVotes{{"09/02 (Tue)", 2}, {"Absence", 4}})
	now := time.Date(2025, 9, 1, 12, 0, 0, 0, time.UTC)

	if err := correctLinkedEventsOnce(withListedEvents(fake, []*discordgo.GuildScheduledEvent{event}), testGuildID, []*discordgo.GuildScheduledEvent{event}, pollMessage, testBotUserID, now, map[string]bool{}); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(fake.guildScheduledEventEdits) != 1 {
		t.Fatalf("edits = %+v, want exactly one", fake.guildScheduledEventEdits)
	}
	assertEdit(t, fake.guildScheduledEventEdits[0], testGuildID, testEventID, "Team dinner",
		time.Date(2025, 9, 2, 0, 0, 0, 0, time.UTC), time.Date(2025, 9, 2, 23, 59, 59, 0, time.UTC))
}

func TestCorrectLinkedEvents_PastMidnightStartsOneMinuteFromNow(t *testing.T) {
	fake := &fakePollSession{}
	events := []*discordgo.GuildScheduledEvent{newVotingEvent(t, testEventID, pollMessageURL())}

	err := correctLinkedEventsOnce(withListedEvents(fake, events), testGuildID, events, newFinalizedPollMessage(testPollMessageID), testBotUserID, tokyoDate(t, time.September, 3, 10, 30, 0), map[string]bool{})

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

			err := correctLinkedEventsOnce(withListedEvents(fake, []*discordgo.GuildScheduledEvent{event}), testGuildID, []*discordgo.GuildScheduledEvent{event}, newFinalizedPollMessage(testPollMessageID), testBotUserID, tt.now, map[string]bool{})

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

func withListedEvents(fake *fakePollSession, events []*discordgo.GuildScheduledEvent) *fakePollSession {
	fake.guildScheduledEventsResult = append(fake.guildScheduledEventsResult, events...)
	return fake
}

func TestCorrectLinkedEvents_EmptyTitleFallsBackToDefault(t *testing.T) {
	tests := []struct {
		name      string
		event     func(t *testing.T) *discordgo.GuildScheduledEvent
		poll      *discordgo.Poll
		now       time.Time
		wantName  string
		nameOnly  bool
		wantStart time.Time
		wantEnd   time.Time
	}{
		{
			name: "japanese prefix only with confirmed day",
			event: func(t *testing.T) *discordgo.GuildScheduledEvent {
				e := newVotingEvent(t, testEventID, pollMessageURL())
				e.Name = "(🗳️投票期間中)"
				return e
			},
			poll:      newResultPoll(0, 3, 1, 5),
			now:       tokyoDate(t, time.September, 1, 12, 0, 0),
			wantName:  GetI18n(discordgo.Japanese).DefaultTitle,
			wantStart: tokyoDate(t, time.September, 3, 0, 0, 0),
			wantEnd:   tokyoDate(t, time.September, 3, 23, 59, 59),
		},
		{
			name: "japanese whitespace after prefix with confirmed day",
			event: func(t *testing.T) *discordgo.GuildScheduledEvent {
				e := newVotingEvent(t, testEventID, pollMessageURL())
				e.Name = "(🗳️投票期間中)   "
				return e
			},
			poll:      newResultPoll(0, 3, 1, 5),
			now:       tokyoDate(t, time.September, 1, 12, 0, 0),
			wantName:  GetI18n(discordgo.Japanese).DefaultTitle,
			wantStart: tokyoDate(t, time.September, 3, 0, 0, 0),
			wantEnd:   tokyoDate(t, time.September, 3, 23, 59, 59),
		},
		{
			name: "japanese prefix only without votes",
			event: func(t *testing.T) *discordgo.GuildScheduledEvent {
				e := newVotingEvent(t, testEventID, pollMessageURL())
				e.Name = "(🗳️投票期間中)"
				return e
			},
			poll:     newResultPoll(),
			now:      tokyoDate(t, time.September, 1, 12, 0, 0),
			wantName: GetI18n(discordgo.Japanese).DefaultTitle,
			nameOnly: true,
		},
		{
			name: "japanese whitespace after prefix without votes",
			event: func(t *testing.T) *discordgo.GuildScheduledEvent {
				e := newVotingEvent(t, testEventID, pollMessageURL())
				e.Name = "(🗳️投票期間中) \u3000 "
				return e
			},
			poll:     newResultPoll(),
			now:      tokyoDate(t, time.September, 1, 12, 0, 0),
			wantName: GetI18n(discordgo.Japanese).DefaultTitle,
			nameOnly: true,
		},
		{
			name: "english prefix only with confirmed day",
			event: func(t *testing.T) *discordgo.GuildScheduledEvent {
				e := newEnglishVotingEvent(t, testEventID, pollMessageURL())
				e.Name = "(🗳️Voting)"
				return e
			},
			poll:      newEnglishResultPoll(0, 2, 1, 4),
			now:       time.Date(2025, time.September, 1, 12, 0, 0, 0, time.UTC),
			wantName:  GetI18n(discordgo.EnglishUS).DefaultTitle,
			wantStart: time.Date(2025, time.September, 2, 0, 0, 0, 0, time.UTC),
			wantEnd:   time.Date(2025, time.September, 2, 23, 59, 59, 0, time.UTC),
		},
		{
			name: "english whitespace after prefix without votes",
			event: func(t *testing.T) *discordgo.GuildScheduledEvent {
				e := newEnglishVotingEvent(t, testEventID, pollMessageURL())
				e.Name = "(🗳️Voting)   "
				return e
			},
			poll:     newEnglishResultPoll(),
			now:      time.Date(2025, time.September, 1, 12, 0, 0, 0, time.UTC),
			wantName: GetI18n(discordgo.EnglishUS).DefaultTitle,
			nameOnly: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := &fakePollSession{}
			pollMessage := newFinalizedPollMessage(testPollMessageID)
			pollMessage.Poll = tt.poll

			err := correctLinkedEventsOnce(withListedEvents(fake, []*discordgo.GuildScheduledEvent{tt.event(t)}), testGuildID, []*discordgo.GuildScheduledEvent{tt.event(t)}, pollMessage, testBotUserID, tt.now, map[string]bool{})

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(fake.guildScheduledEventEdits) != 1 {
				t.Fatalf("edits = %+v, want exactly one", fake.guildScheduledEventEdits)
			}
			if tt.nameOnly {
				assertNameOnlyEdit(t, fake.guildScheduledEventEdits[0], testGuildID, testEventID, tt.wantName)
				return
			}
			assertEdit(t, fake.guildScheduledEventEdits[0], testGuildID, testEventID, tt.wantName, tt.wantStart, tt.wantEnd)
		})
	}
}

func TestCorrectLinkedEvents_StripsPrefixWithoutChangingTimes(t *testing.T) {
	pastExpiry := tokyoDate(t, time.September, 1, 11, 0, 0)
	englishPastExpiry := time.Date(2025, time.September, 1, 11, 0, 0, 0, time.UTC)

	tests := []struct {
		name     string
		event    func(t *testing.T) *discordgo.GuildScheduledEvent
		poll     *discordgo.Poll
		now      time.Time
		wantName string
	}{
		{
			name:     "japanese no votes",
			poll:     newResultPoll(),
			wantName: "懇親会",
		},
		{
			name: "japanese no votes with zero answer counts",
			poll: func() *discordgo.Poll {
				p := newResultPoll()
				p.Results.AnswerCounts = []*discordgo.PollAnswerCount{{ID: 1, Count: 0}, {ID: 2, Count: 0}}
				return p
			}(),
			wantName: "懇親会",
		},
		{
			name: "japanese no votes with nil results",
			poll: func() *discordgo.Poll {
				p := newResultPoll()
				p.Results = nil
				p.Expiry = &pastExpiry
				return p
			}(),
			wantName: "懇親会",
		},
		{
			name:     "japanese only absence votes",
			poll:     newResultPoll(0, 0, 0, 4),
			wantName: "懇親会",
		},
		{
			name:     "japanese single top day has passed",
			now:      tokyoDate(t, time.September, 4, 0, 0, 0),
			wantName: "懇親会",
		},
		{
			name:     "japanese all tied top days have passed",
			poll:     newResultPoll(2, 2, 1, 0),
			now:      tokyoDate(t, time.September, 4, 0, 0, 0),
			wantName: "懇親会",
		},
		{
			name:     "japanese start would pass the end of the confirmed day",
			now:      tokyoDate(t, time.September, 3, 23, 59, 30),
			wantName: "懇親会",
		},
		{
			name: "japanese bumped start equals end on the confirmed day",
			event: func(t *testing.T) *discordgo.GuildScheduledEvent {
				event := newVotingEvent(t, testEventID, pollMessageURL())
				event.ScheduledStartTime = tokyoDate(t, time.September, 7, 19, 0, 0)
				event.ScheduledEndTime = ptrTime(tokyoDate(t, time.September, 7, 21, 30, 0))
				return event
			},
			now:      tokyoDate(t, time.September, 3, 21, 29, 0),
			wantName: "懇親会",
		},
		{
			name: "japanese start and end both passed on the confirmed day",
			event: func(t *testing.T) *discordgo.GuildScheduledEvent {
				event := newVotingEvent(t, testEventID, pollMessageURL())
				event.ScheduledStartTime = tokyoDate(t, time.September, 7, 19, 0, 0)
				event.ScheduledEndTime = ptrTime(tokyoDate(t, time.September, 7, 21, 30, 0))
				return event
			},
			now:      tokyoDate(t, time.September, 3, 22, 0, 0),
			wantName: "懇親会",
		},
		{
			name: "english no votes",
			event: func(t *testing.T) *discordgo.GuildScheduledEvent {
				return newEnglishVotingEvent(t, testEventID, pollMessageURL())
			},
			poll:     newEnglishResultPoll(),
			now:      time.Date(2025, time.September, 1, 12, 0, 0, 0, time.UTC),
			wantName: "Team dinner",
		},
		{
			name: "english no votes with nil results",
			event: func(t *testing.T) *discordgo.GuildScheduledEvent {
				return newEnglishVotingEvent(t, testEventID, pollMessageURL())
			},
			poll: func() *discordgo.Poll {
				p := newEnglishResultPoll()
				p.Results = nil
				p.Expiry = &englishPastExpiry
				return p
			}(),
			now:      time.Date(2025, time.September, 1, 12, 0, 0, 0, time.UTC),
			wantName: "Team dinner",
		},
		{
			name: "english only absence votes",
			event: func(t *testing.T) *discordgo.GuildScheduledEvent {
				return newEnglishVotingEvent(t, testEventID, pollMessageURL())
			},
			poll:     newEnglishResultPoll(0, 0, 0, 4),
			now:      time.Date(2025, time.September, 1, 12, 0, 0, 0, time.UTC),
			wantName: "Team dinner",
		},
		{
			name: "english every top day has passed",
			event: func(t *testing.T) *discordgo.GuildScheduledEvent {
				return newEnglishVotingEvent(t, testEventID, pollMessageURL())
			},
			poll:     newEnglishResultPoll(0, 3, 1, 0),
			now:      time.Date(2025, time.September, 3, 0, 0, 0, 0, time.UTC),
			wantName: "Team dinner",
		},
		{
			name: "english bumped start reaches end on the confirmed day",
			event: func(t *testing.T) *discordgo.GuildScheduledEvent {
				event := newEnglishVotingEvent(t, testEventID, pollMessageURL())
				event.ScheduledStartTime = time.Date(2025, time.September, 7, 19, 0, 0, 0, time.UTC)
				event.ScheduledEndTime = ptrTime(time.Date(2025, time.September, 7, 21, 30, 0, 0, time.UTC))
				return event
			},
			poll:     newEnglishResultPoll(0, 3, 1, 0),
			now:      time.Date(2025, time.September, 2, 21, 29, 0, 0, time.UTC),
			wantName: "Team dinner",
		},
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

			if err := correctLinkedEventsOnce(withListedEvents(fake, []*discordgo.GuildScheduledEvent{event}), testGuildID, []*discordgo.GuildScheduledEvent{event}, pollMessage, testBotUserID, now, map[string]bool{}); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if len(fake.guildScheduledEventEdits) != 1 {
				t.Fatalf("edits = %+v, want exactly one", fake.guildScheduledEventEdits)
			}
			assertNameOnlyEdit(t, fake.guildScheduledEventEdits[0], testGuildID, testEventID, tt.wantName)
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

			if err := correctLinkedEventsOnce(withListedEvents(fake, []*discordgo.GuildScheduledEvent{event}), testGuildID, []*discordgo.GuildScheduledEvent{event}, pollMessage, testBotUserID, now, map[string]bool{}); err != nil {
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

	err := correctLinkedEventsOnce(withListedEvents(fake, events), testGuildID, events, newFinalizedPollMessage(testPollMessageID), testBotUserID, tokyoDate(t, time.September, 1, 12, 0, 0), map[string]bool{})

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

func TestCorrectEventsFromResultMessage_StripsPrefixWithoutChangingTimes(t *testing.T) {
	now := tokyoDate(t, time.September, 1, 12, 0, 0)
	pastExpiry := now.Add(-time.Hour)
	englishNow := time.Date(2025, time.September, 1, 12, 0, 0, 0, time.UTC)
	englishPastExpiry := englishNow.Add(-time.Hour)

	tests := []struct {
		name     string
		event    func(t *testing.T) *discordgo.GuildScheduledEvent
		poll     *discordgo.Poll
		now      time.Time
		wantName string
	}{
		{
			name:     "japanese no votes",
			poll:     newResultPoll(),
			now:      now,
			wantName: "懇親会",
		},
		{
			name: "japanese nil results with passed expiry",
			poll: func() *discordgo.Poll {
				p := newResultPoll()
				p.Results = nil
				p.Expiry = &pastExpiry
				return p
			}(),
			now:      now,
			wantName: "懇親会",
		},
		{
			name:     "japanese no votes on date-only choices",
			poll:     newDateOnlyResultPoll(GetI18n(discordgo.Japanese)),
			now:      now,
			wantName: "懇親会",
		},
		{
			name: "english no votes on date-only choices",
			event: func(t *testing.T) *discordgo.GuildScheduledEvent {
				return newEnglishVotingEvent(t, testEventID, pollMessageURL())
			},
			poll:     newDateOnlyResultPoll(GetI18n(discordgo.EnglishUS)),
			now:      englishNow,
			wantName: "Team dinner",
		},
		{
			name:     "japanese only absence votes",
			poll:     newResultPoll(0, 0, 0, 3),
			now:      now,
			wantName: "懇親会",
		},
		{
			name:     "japanese all top days elapsed",
			poll:     newResultPoll(0, 3, 1, 0),
			now:      tokyoDate(t, time.September, 4, 0, 0, 0),
			wantName: "懇親会",
		},
		{
			name:     "japanese confirmed today cannot keep start before end",
			poll:     newResultPoll(0, 3, 1, 0),
			now:      tokyoDate(t, time.September, 3, 23, 59, 30),
			wantName: "懇親会",
		},
		{
			name: "english only absence votes",
			event: func(t *testing.T) *discordgo.GuildScheduledEvent {
				return newEnglishVotingEvent(t, testEventID, pollMessageURL())
			},
			poll:     newEnglishResultPoll(0, 0, 0, 2),
			now:      englishNow,
			wantName: "Team dinner",
		},
		{
			name: "english nil results with passed expiry and prefix-only title",
			event: func(t *testing.T) *discordgo.GuildScheduledEvent {
				e := newEnglishVotingEvent(t, testEventID, pollMessageURL())
				e.Name = "(🗳️Voting)"
				return e
			},
			poll: func() *discordgo.Poll {
				p := newEnglishResultPoll()
				p.Results = nil
				p.Expiry = &englishPastExpiry
				return p
			}(),
			now:      englishNow,
			wantName: GetI18n(discordgo.EnglishUS).DefaultTitle,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			event := newVotingEvent(t, testEventID, pollMessageURL())
			if tt.event != nil {
				event = tt.event(t)
			}
			pollMessage := newFinalizedPollMessage(testPollMessageID)
			pollMessage.Poll = tt.poll
			fake := &fakePollSession{
				channelMessageResult:       pollMessage,
				guildScheduledEventsResult: []*discordgo.GuildScheduledEvent{event},
			}

			if err := correctEventsFromResultMessage(fake, newPollResultMessage(), testBotUserID, tt.now); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(fake.guildScheduledEventEdits) != 1 {
				t.Fatalf("edits = %+v, want exactly one", fake.guildScheduledEventEdits)
			}
			assertNameOnlyEdit(t, fake.guildScheduledEventEdits[0], testGuildID, testEventID, tt.wantName)
		})
	}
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

func TestCorrectEventsOnStartup_StripsPrefixWhenScheduleUnresolved(t *testing.T) {
	const (
		noVotesPollID     = "810000000000000001"
		nilResultsPollID  = "810000000000000002"
		absencePollID     = "810000000000000003"
		pastTopDayPollID  = "810000000000000004"
		todayLatePollID   = "810000000000000005"
		enAbsencePollID   = "810000000000000006"
		enBlankPollID     = "810000000000000007"
		validFuturePollID = "810000000000000008"
	)
	now := tokyoDate(t, time.September, 3, 23, 59, 30)
	pastExpiry := now.Add(-24 * time.Hour)
	urlFor := func(messageID string) string {
		return buildMessageURL(testGuildID, testPollChannelID, messageID)
	}
	pollMsg := func(id string, p *discordgo.Poll) *discordgo.Message {
		m := newFinalizedPollMessage(id)
		m.Poll = p
		return m
	}

	nilResultsPoll := newResultPoll()
	nilResultsPoll.Results = nil
	nilResultsPoll.Expiry = &pastExpiry

	enBlankEvent := newEnglishVotingEvent(t, "event-en-blank", urlFor(enBlankPollID))
	enBlankEvent.Name = "(🗳️Voting)  "

	activeNoVotesEvent := newVotingEvent(t, "event-active", urlFor(noVotesPollID))
	activeNoVotesEvent.Status = discordgo.GuildScheduledEventStatusActive
	humanNoVotesEvent := newVotingEvent(t, "event-human", urlFor(noVotesPollID))
	humanNoVotesEvent.CreatorID = "human-1"
	unprefixedNoVotesEvent := newVotingEvent(t, "event-unprefixed", urlFor(noVotesPollID))
	unprefixedNoVotesEvent.Name = "懇親会"

	fake := &fakePollSession{
		guildScheduledEventsResults: map[string][]*discordgo.GuildScheduledEvent{
			testGuildID: {
				newVotingEvent(t, "event-no-votes", urlFor(noVotesPollID)),
				newVotingEvent(t, "event-nil-results", urlFor(nilResultsPollID)),
				newVotingEvent(t, "event-absence", urlFor(absencePollID)),
				newVotingEvent(t, "event-past-top", urlFor(pastTopDayPollID)),
				newVotingEvent(t, "event-today-late", urlFor(todayLatePollID)),
				newEnglishVotingEvent(t, "event-en-absence", urlFor(enAbsencePollID)),
				enBlankEvent,
				newVotingEvent(t, "event-valid", urlFor(validFuturePollID)),
				activeNoVotesEvent,
				humanNoVotesEvent,
				unprefixedNoVotesEvent,
			},
		},
		channelMessageResults: map[string]*discordgo.Message{
			noVotesPollID:     pollMsg(noVotesPollID, newResultPoll()),
			nilResultsPollID:  pollMsg(nilResultsPollID, nilResultsPoll),
			absencePollID:     pollMsg(absencePollID, newResultPoll(0, 0, 0, 4)),
			pastTopDayPollID:  pollMsg(pastTopDayPollID, newResultPoll(3, 1, 0, 0)),
			todayLatePollID:   pollMsg(todayLatePollID, newResultPoll(0, 3, 1, 0)),
			enAbsencePollID:   pollMsg(enAbsencePollID, newEnglishResultPoll(0, 0, 0, 2)),
			enBlankPollID:     pollMsg(enBlankPollID, newEnglishResultPoll()),
			validFuturePollID: pollMsg(validFuturePollID, newResultPoll(0, 1, 3, 0)),
		},
	}

	if err := correctEventsOnStartup(fake, []string{testGuildID}, testBotUserID, now); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(fake.guildScheduledEventEdits) != 8 {
		t.Fatalf("edits count = %d (%+v), want 8", len(fake.guildScheduledEventEdits), fake.guildScheduledEventEdits)
	}
	wantNameOnly := []struct {
		eventID string
		name    string
	}{
		{"event-no-votes", "懇親会"},
		{"event-nil-results", "懇親会"},
		{"event-absence", "懇親会"},
		{"event-past-top", "懇親会"},
		{"event-today-late", "懇親会"},
		{"event-en-absence", "Team dinner"},
		{"event-en-blank", GetI18n(discordgo.EnglishUS).DefaultTitle},
	}
	for i, want := range wantNameOnly {
		assertNameOnlyEdit(t, fake.guildScheduledEventEdits[i], testGuildID, want.eventID, want.name)
	}
	assertEdit(t, fake.guildScheduledEventEdits[7], testGuildID, "event-valid", "懇親会",
		tokyoDate(t, time.September, 5, 0, 0, 0), tokyoDate(t, time.September, 5, 23, 59, 59))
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

func newVoiceVotingEvent(t *testing.T, id, description string) *discordgo.GuildScheduledEvent {
	t.Helper()
	event := newVotingEvent(t, id, "")
	event.EntityType = discordgo.GuildScheduledEventEntityTypeVoice
	event.ChannelID = testVoiceChannelID
	event.EntityMetadata = discordgo.GuildScheduledEventEntityMetadata{}
	event.Description = description
	return event
}

func TestCorrectEventsFromResultMessage_RelocatedEventsAndExclusiveLink(t *testing.T) {
	now := tokyoDate(t, time.September, 1, 12, 0, 0)
	eventURL := buildEventURL(testGuildID, testEventID)
	decoy := newVotingEvent(t, "555555555555555556", pollMessageURL())

	t.Run("edits event after location changed to custom text", func(t *testing.T) {
		pollMessage := withOriginalResponse(newFinalizedPollMessage(testPollMessageID), testLinkMessageID)
		target := newVotingEvent(t, testEventID, "渋谷駅ハチ公前")
		fake := &fakePollSession{
			channelMessageResults: map[string]*discordgo.Message{
				testPollMessageID: pollMessage,
				testLinkMessageID: botMessage(testLinkMessageID, eventURL, sameInteraction()),
			},
			guildScheduledEventsResult: []*discordgo.GuildScheduledEvent{decoy, target},
		}

		if err := correctEventsFromResultMessage(fake, newPollResultMessage(), testBotUserID, now); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(fake.guildScheduledEventEdits) != 1 {
			t.Fatalf("edits = %+v, want only target event", fake.guildScheduledEventEdits)
		}
		assertEdit(t, fake.guildScheduledEventEdits[0], testGuildID, testEventID, "懇親会",
			tokyoDate(t, time.September, 3, 0, 0, 0), tokyoDate(t, time.September, 3, 23, 59, 59))
	})

	t.Run("edits event after location changed to a voice channel", func(t *testing.T) {
		pollMessage := withOriginalResponse(newFinalizedPollMessage(testPollMessageID), testLinkMessageID)
		target := newVoiceVotingEvent(t, testEventID, "")
		fake := &fakePollSession{
			channelMessageResults: map[string]*discordgo.Message{
				testPollMessageID: pollMessage,
				testLinkMessageID: botMessage(testLinkMessageID, eventURL, sameInteraction()),
			},
			guildScheduledEventResults: map[string]*discordgo.GuildScheduledEvent{
				testEventID: target,
			},
		}

		if err := correctEventsFromResultMessage(fake, newPollResultMessage(), testBotUserID, now); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(fake.guildScheduledEventEdits) != 1 {
			t.Fatalf("edits = %+v, want exactly one", fake.guildScheduledEventEdits)
		}
		assertEdit(t, fake.guildScheduledEventEdits[0], testGuildID, testEventID, "懇親会",
			tokyoDate(t, time.September, 3, 0, 0, 0), tokyoDate(t, time.September, 3, 23, 59, 59))
	})

	t.Run("does not edit decoy by location when URL-referenced event is missing", func(t *testing.T) {
		pollMessage := withOriginalResponse(newFinalizedPollMessage(testPollMessageID), testLinkMessageID)
		fake := &fakePollSession{
			channelMessageResults: map[string]*discordgo.Message{
				testPollMessageID: pollMessage,
				testLinkMessageID: botMessage(testLinkMessageID, eventURL, sameInteraction()),
			},
			guildScheduledEventsResult: []*discordgo.GuildScheduledEvent{decoy},
		}

		if err := correctEventsFromResultMessage(fake, newPollResultMessage(), testBotUserID, now); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(fake.guildScheduledEventEdits) != 0 {
			t.Errorf("edits = %+v, want none", fake.guildScheduledEventEdits)
		}
	})

	t.Run("propagates link and single-event fetch failures", func(t *testing.T) {
		wantErr := errors.New("api failure")
		for name, setup := range map[string]func(*fakePollSession){
			"link fetch fails": func(f *fakePollSession) {
				f.channelMessageErrs = map[string]error{testLinkMessageID: wantErr}
			},
			"single event fetch fails": func(f *fakePollSession) {
				f.channelMessageResults[testLinkMessageID] = botMessage(testLinkMessageID, eventURL, sameInteraction())
				f.guildScheduledEventErrs = map[string]error{testEventID: wantErr}
			},
		} {
			t.Run(name, func(t *testing.T) {
				pollMessage := withOriginalResponse(newFinalizedPollMessage(testPollMessageID), testLinkMessageID)
				fake := &fakePollSession{
					channelMessageResults:      map[string]*discordgo.Message{testPollMessageID: pollMessage},
					guildScheduledEventsResult: []*discordgo.GuildScheduledEvent{decoy},
				}
				setup(fake)

				err := correctEventsFromResultMessage(fake, newPollResultMessage(), testBotUserID, now)
				if !errors.Is(err, wantErr) {
					t.Fatalf("err = %v, want %v", err, wantErr)
				}
				if len(fake.guildScheduledEventEdits) != 0 {
					t.Errorf("edits = %+v, want none", fake.guildScheduledEventEdits)
				}
			})
		}
	})
}

func TestCorrectEventsOnStartup_RelocatedEventsAndFreeTextDescriptions(t *testing.T) {
	const (
		pollTextLocID  = "820000000000000001"
		linkTextLocID  = "820000000000000101"
		eventTextLocID = "820000000000000201"

		pollVoiceID  = "820000000000000002"
		linkVoiceID  = "820000000000000102"
		eventVoiceID = "820000000000000202"

		pollLocKeptID  = "820000000000000003"
		linkLocKeptID  = "820000000000000103"
		eventLocKeptID = "820000000000000203"

		pollMultiURLID  = "820000000000000004"
		linkMultiURLID  = "820000000000000104"
		eventMultiURLID = "820000000000000204"

		runningOtherPollID = "820000000000000005"
	)
	now := tokyoDate(t, time.September, 1, 12, 0, 0)
	pollURL := func(id string) string { return buildMessageURL(testGuildID, testPollChannelID, id) }
	eventURL := func(id string) string { return buildEventURL(testGuildID, id) }

	eventTextLoc := newVotingEvent(t, eventTextLocID, "渋谷駅ハチ公前")
	eventTextLoc.Description = "投票メッセージ: " + pollURL(pollTextLocID)

	eventVoice := newVoiceVotingEvent(t, eventVoiceID, "Poll message: "+pollURL(pollVoiceID))

	eventLocKept := newVotingEvent(t, eventLocKeptID, "会場案内 "+pollURL(pollLocKeptID))
	eventLocKept.Description = "説明からURLは削除済み"

	eventMultiURL := newVotingEvent(t, eventMultiURLID, "オンライン")
	eventMultiURL.Description = strings.Join([]string{
		"案内地図: https://example.com/map",
		"別サーバーのURL: https://discord.com/channels/999999999999999999/" + testPollChannelID + "/820000000000000999",
		"関連投票: <" + pollURL(runningOtherPollID) + ">",
		"今回の投票は[こちら](" + pollURL(pollMultiURLID) + ")、確認お願いします。",
		"再掲: " + pollURL(pollMultiURLID) + ".",
	}, "\n")

	runningPoll := newFinalizedPollMessage(runningOtherPollID)
	runningPoll.Poll.Results.Finalized = false

	fake := &fakePollSession{
		guildScheduledEventsResults: map[string][]*discordgo.GuildScheduledEvent{
			testGuildID: {eventTextLoc, eventVoice, eventLocKept, eventMultiURL},
		},
		channelMessageResults: map[string]*discordgo.Message{
			pollTextLocID:      withOriginalResponse(newFinalizedPollMessage(pollTextLocID), linkTextLocID),
			linkTextLocID:      botMessage(linkTextLocID, eventURL(eventTextLocID), nil),
			pollVoiceID:        withOriginalResponse(newFinalizedPollMessage(pollVoiceID), linkVoiceID),
			linkVoiceID:        botMessage(linkVoiceID, eventURL(eventVoiceID), nil),
			pollLocKeptID:      withOriginalResponse(newFinalizedPollMessage(pollLocKeptID), linkLocKeptID),
			linkLocKeptID:      botMessage(linkLocKeptID, eventURL(eventLocKeptID), nil),
			pollMultiURLID:     withOriginalResponse(newFinalizedPollMessage(pollMultiURLID), linkMultiURLID),
			linkMultiURLID:     botMessage(linkMultiURLID, eventURL(eventMultiURLID), nil),
			runningOtherPollID: runningPoll,
		},
	}

	if err := correctEventsOnStartup(fake, []string{testGuildID}, testBotUserID, now); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	var gotEdited []string
	for _, edit := range fake.guildScheduledEventEdits {
		gotEdited = append(gotEdited, edit.eventID)
	}
	wantEdited := []string{eventTextLocID, eventVoiceID, eventLocKeptID, eventMultiURLID}
	if !reflect.DeepEqual(gotEdited, wantEdited) {
		t.Fatalf("edited events = %v, want %v", gotEdited, wantEdited)
	}
	for _, call := range fake.calls {
		if call == "ChannelMessages" {
			t.Errorf("calls = %v, must not scan surrounding messages", fake.calls)
		}
	}
}

func TestCorrectEventsOnStartup_IsolatesEventsFromForeignPollURLsAndMissingLinkedEvents(t *testing.T) {
	const (
		runningPollAID = "830000000000000001"
		linkAID        = "830000000000000101"
		eventAID       = "830000000000000201"

		endedPollBID = "830000000000000002"
		linkBID      = "830000000000000102"
		eventBID     = "830000000000000202"

		endedPollMissingEventID = "830000000000000003"
		linkMissingEventID      = "830000000000000103"
		deletedEventID          = "830000000000000203"

		legacyEndedPollID = "830000000000000004"

		decoyForMissingEventID = "830000000000000205"
	)
	now := tokyoDate(t, time.September, 1, 12, 0, 0)
	pollURL := func(id string) string { return buildMessageURL(testGuildID, testPollChannelID, id) }
	eventURL := func(id string) string { return buildEventURL(testGuildID, id) }

	runningPollA := withOriginalResponse(newFinalizedPollMessage(runningPollAID), linkAID)
	runningPollA.Poll.Results.Finalized = false

	// Event A belongs to still-running Poll A, but its Location was overwritten with ended Poll B's URL
	// and its Description mentions both Poll A, ended Poll B, and legacy ended Poll D.
	eventA := newVotingEvent(t, eventAID, pollURL(endedPollBID))
	eventA.Description = strings.Join([]string{
		"自身の投票: " + pollURL(runningPollAID),
		"前回の投票: " + pollURL(endedPollBID),
		"旧形式の終了済み投票: " + pollURL(legacyEndedPollID),
	}, "\n")

	// Event B is Poll B's true event, whose location was moved to a voice channel.
	eventB := newVoiceVotingEvent(t, eventBID, "投票メッセージ: "+pollURL(endedPollBID))

	// Decoy event has its Location set to endedPollMissingEventID's URL, while that poll's
	// link message still points to deletedEventID (which does not exist in guild events).
	decoyEvent := newVotingEvent(t, decoyForMissingEventID, pollURL(endedPollMissingEventID))

	fake := &fakePollSession{
		guildScheduledEventsResults: map[string][]*discordgo.GuildScheduledEvent{
			testGuildID: {eventA, eventB, decoyEvent},
		},
		channelMessageResults: map[string]*discordgo.Message{
			runningPollAID:          runningPollA,
			linkAID:                 botMessage(linkAID, eventURL(eventAID), nil),
			endedPollBID:            withOriginalResponse(newFinalizedPollMessage(endedPollBID), linkBID),
			linkBID:                 botMessage(linkBID, eventURL(eventBID), nil),
			endedPollMissingEventID: withOriginalResponse(newFinalizedPollMessage(endedPollMissingEventID), linkMissingEventID),
			linkMissingEventID:      botMessage(linkMissingEventID, eventURL(deletedEventID), nil),
			legacyEndedPollID:       newFinalizedPollMessage(legacyEndedPollID),
		},
	}

	if err := correctEventsOnStartup(fake, []string{testGuildID}, testBotUserID, now); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	var gotEdited []string
	for _, edit := range fake.guildScheduledEventEdits {
		gotEdited = append(gotEdited, edit.eventID)
	}
	if want := []string{eventBID}; !reflect.DeepEqual(gotEdited, want) {
		t.Fatalf("edited events = %v, want only %v (eventA and decoyEvent must remain untouched)", gotEdited, want)
	}
}

func TestCorrectEventsOnStartup_LinkFetchErrorIsReturnedWithoutLocationFallback(t *testing.T) {
	const (
		failingLinkPollID = "840000000000000001"
		failingLinkID     = "840000000000000101"
		eventWithExactLoc = "840000000000000201"

		healthyPollID  = "840000000000000002"
		healthyLinkID  = "840000000000000102"
		healthyEventID = "840000000000000202"
	)
	now := tokyoDate(t, time.September, 1, 12, 0, 0)
	pollURL := func(id string) string { return buildMessageURL(testGuildID, testPollChannelID, id) }
	linkErr := errors.New("link fetch timeout")

	healthyEvent := newVotingEvent(t, healthyEventID, "渋谷")
	healthyEvent.Description = "投票メッセージ: " + pollURL(healthyPollID)

	fake := &fakePollSession{
		guildScheduledEventsResults: map[string][]*discordgo.GuildScheduledEvent{
			testGuildID: {
				newVotingEvent(t, eventWithExactLoc, pollURL(failingLinkPollID)),
				healthyEvent,
			},
		},
		channelMessageResults: map[string]*discordgo.Message{
			failingLinkPollID: withOriginalResponse(newFinalizedPollMessage(failingLinkPollID), failingLinkID),
			healthyPollID:     withOriginalResponse(newFinalizedPollMessage(healthyPollID), healthyLinkID),
			healthyLinkID:     botMessage(healthyLinkID, buildEventURL(testGuildID, healthyEventID), nil),
		},
		channelMessageErrs: map[string]error{
			failingLinkID: linkErr,
		},
	}

	err := correctEventsOnStartup(fake, []string{testGuildID}, testBotUserID, now)
	if !errors.Is(err, linkErr) {
		t.Fatalf("err = %v, want it to wrap %v", err, linkErr)
	}
	var gotEdited []string
	for _, edit := range fake.guildScheduledEventEdits {
		gotEdited = append(gotEdited, edit.eventID)
	}
	if want := []string{healthyEventID}; !reflect.DeepEqual(gotEdited, want) {
		t.Fatalf("edited events = %v, want only %v", gotEdited, want)
	}
}

func snowflakeAt(createdAt time.Time) string {
	const discordEpochMillis = 1420070400000
	return strconv.FormatInt((createdAt.UnixMilli()-discordEpochMillis)<<22, 10)
}

func TestCorrectEvents_ConfirmsCandidateDayAsCreatedAfterEventDateChange(t *testing.T) {
	tokyo := mustLoadLocation(t, "Asia/Tokyo")
	inTokyo := func(y int, m time.Month, d, hour, min, sec int) time.Time {
		return time.Date(y, m, d, hour, min, sec, 0, tokyo)
	}
	inUTC := func(y int, m time.Month, d, hour, min, sec int) time.Time {
		return time.Date(y, m, d, hour, min, sec, 0, time.UTC)
	}

	tests := []struct {
		name       string
		english    bool
		idOnly     bool
		createdAt  time.Time
		firstDay   time.Time
		numDays    int
		votedDay   int
		eventStart time.Time
		eventEnd   time.Time
		now        time.Time
		wantStart  time.Time
		wantEnd    time.Time
	}{
		{name: "year-crossing poll moved within the old year",
			createdAt: inTokyo(2026, 12, 28, 10, 0, 0), firstDay: inTokyo(2026, 12, 28, 0, 0, 0), numDays: 7, votedDay: 4,
			eventStart: inTokyo(2026, 12, 31, 19, 0, 0), eventEnd: inTokyo(2026, 12, 31, 21, 0, 0), now: inTokyo(2026, 12, 30, 12, 0, 0),
			wantStart: inTokyo(2027, 1, 1, 19, 0, 0), wantEnd: inTokyo(2027, 1, 1, 21, 0, 0)},
		{name: "poll moved to the following year",
			createdAt: inTokyo(2026, 5, 28, 10, 0, 0), firstDay: inTokyo(2026, 5, 28, 0, 0, 0), numDays: 7, votedDay: 3,
			eventStart: inTokyo(2027, 5, 20, 0, 0, 0), eventEnd: inTokyo(2027, 5, 20, 23, 59, 59), now: inTokyo(2026, 5, 30, 12, 0, 0),
			wantStart: inTokyo(2026, 5, 31, 0, 0, 0), wantEnd: inTokyo(2026, 5, 31, 23, 59, 59)},
		{name: "english poll moved to a month before the candidates", english: true,
			createdAt: inUTC(2026, 12, 28, 10, 0, 0), firstDay: inUTC(2026, 12, 28, 0, 0, 0), numDays: 7, votedDay: 5,
			eventStart: inUTC(2026, 11, 15, 18, 0, 0), eventEnd: inUTC(2026, 11, 15, 20, 0, 0), now: inUTC(2026, 12, 30, 12, 0, 0),
			wantStart: inUTC(2027, 1, 2, 18, 0, 0), wantEnd: inUTC(2027, 1, 2, 20, 0, 0)},
		{name: "poll starting about a year ahead moved before its candidates",
			createdAt: inTokyo(2026, 12, 29, 10, 0, 0), firstDay: inTokyo(2027, 12, 28, 0, 0, 0), numDays: 7, votedDay: 0,
			eventStart: inTokyo(2027, 3, 1, 19, 0, 0), eventEnd: inTokyo(2027, 3, 1, 21, 0, 0), now: inTokyo(2026, 12, 30, 12, 0, 0),
			wantStart: inTokyo(2027, 12, 28, 19, 0, 0), wantEnd: inTokyo(2027, 12, 28, 21, 0, 0)},
		{name: "today's poll posted after midnight and moved later",
			createdAt: inTokyo(2027, 1, 1, 0, 0, 1), firstDay: inTokyo(2026, 12, 31, 0, 0, 0), numDays: 7, votedDay: 1,
			eventStart: inTokyo(2027, 2, 10, 19, 0, 0), eventEnd: inTokyo(2027, 2, 10, 21, 0, 0), now: inTokyo(2027, 1, 1, 8, 0, 0),
			wantStart: inTokyo(2027, 1, 1, 19, 0, 0), wantEnd: inTokyo(2027, 1, 1, 21, 0, 0)},
		{name: "english leap day poll moved to the next year", english: true,
			createdAt: inUTC(2027, 3, 1, 10, 0, 0), firstDay: inUTC(2028, 2, 26, 0, 0, 0), numDays: 7, votedDay: 3,
			eventStart: inUTC(2029, 1, 10, 19, 0, 0), eventEnd: inUTC(2029, 1, 10, 21, 0, 0), now: inUTC(2027, 3, 5, 12, 0, 0),
			wantStart: inUTC(2028, 2, 29, 19, 0, 0), wantEnd: inUTC(2028, 2, 29, 21, 0, 0)},
		{name: "japanese poll created when UTC is still in the old year",
			createdAt: inUTC(2026, 12, 31, 15, 30, 0), firstDay: inTokyo(2027, 12, 31, 0, 0, 0), numDays: 7, votedDay: 0,
			eventStart: inTokyo(2027, 6, 1, 19, 0, 0), eventEnd: inTokyo(2027, 6, 1, 21, 0, 0), now: inTokyo(2027, 1, 1, 1, 0, 0),
			wantStart: inTokyo(2027, 12, 31, 19, 0, 0), wantEnd: inTokyo(2027, 12, 31, 21, 0, 0)},
		{name: "english poll created when Tokyo is already in the new year", english: true,
			createdAt: inUTC(2026, 12, 31, 20, 0, 0), firstDay: inUTC(2026, 12, 31, 0, 0, 0), numDays: 7, votedDay: 0,
			eventStart: inUTC(2027, 1, 20, 19, 0, 0), eventEnd: inUTC(2027, 1, 20, 23, 0, 0), now: inUTC(2026, 12, 31, 21, 0, 0),
			wantStart: inUTC(2026, 12, 31, 21, 1, 0), wantEnd: inUTC(2026, 12, 31, 23, 0, 0)},
		{name: "creation time is taken from the message ID when the timestamp is missing", idOnly: true,
			createdAt: inTokyo(2026, 12, 28, 10, 0, 0), firstDay: inTokyo(2026, 12, 28, 0, 0, 0), numDays: 7, votedDay: 4,
			eventStart: inTokyo(2026, 12, 31, 19, 0, 0), eventEnd: inTokyo(2026, 12, 31, 21, 0, 0), now: inTokyo(2026, 12, 30, 12, 0, 0),
			wantStart: inTokyo(2027, 1, 1, 19, 0, 0), wantEnd: inTokyo(2027, 1, 1, 21, 0, 0)},
	}

	paths := []struct {
		name    string
		correct func(fake *fakePollSession, now time.Time) error
	}{
		{"result message", func(fake *fakePollSession, now time.Time) error {
			return correctEventsFromResultMessage(fake, newPollResultMessage(), testBotUserID, now)
		}},
		{"startup scan", func(fake *fakePollSession, now time.Time) error {
			return correctEventsOnStartup(fake, []string{testGuildID}, testBotUserID, now)
		}},
	}

	for _, tt := range tests {
		for _, path := range paths {
			t.Run(tt.name+"/"+path.name, func(t *testing.T) {
				i18n, wantName := GetI18n(discordgo.Japanese), "懇親会"
				if tt.english {
					i18n, wantName = GetI18n(discordgo.EnglishUS), "Team dinner"
				}
				pollMessage := newFinalizedPollMessage(testPollMessageID)
				pollMessage.Timestamp = tt.createdAt
				if tt.idOnly {
					pollMessage.ID = snowflakeAt(tt.createdAt)
					pollMessage.Timestamp = time.Time{}
				}
				pollMessage.Poll = newCandidatePoll(i18n, tt.firstDay, tt.numDays, tt.votedDay)
				pollMessage.Poll.Results.Finalized = true

				messageURL := buildMessageURL(testGuildID, testPollChannelID, pollMessage.ID)
				event := newVotingEvent(t, testEventID, messageURL)
				if tt.english {
					event = newEnglishVotingEvent(t, testEventID, messageURL)
				}
				event.ScheduledStartTime, event.ScheduledEndTime = tt.eventStart, ptrTime(tt.eventEnd)
				fake := &fakePollSession{
					channelMessageResult:       pollMessage,
					guildScheduledEventsResult: []*discordgo.GuildScheduledEvent{event},
				}

				if err := path.correct(fake, tt.now); err != nil {
					t.Fatalf("unexpected error: %v", err)
				}

				if len(fake.guildScheduledEventEdits) != 1 {
					t.Fatalf("edits = %+v, want exactly one", fake.guildScheduledEventEdits)
				}
				assertEdit(t, fake.guildScheduledEventEdits[0], testGuildID, testEventID, wantName, tt.wantStart, tt.wantEnd)
				if len(fake.channelMessageSendComplexArgs) != 1 {
					t.Errorf("posted %d channel messages, want exactly 1 schedule notice", len(fake.channelMessageSendComplexArgs))
				}
			})
		}
	}
}
