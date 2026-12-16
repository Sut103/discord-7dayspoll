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

func newEnglishVotingEvent(t *testing.T, id, location string) *discordgo.GuildScheduledEvent {
	t.Helper()
	event := newVotingEvent(t, id, location)
	event.Name = "(🗳️Voting)Team dinner"
	event.ScheduledStartTime = time.Date(2025, time.September, 7, 0, 0, 0, 0, time.Local)
	end := time.Date(2025, time.September, 7, 23, 59, 59, 0, time.Local)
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
			now:       time.Date(2025, time.September, 1, 12, 0, 0, 0, time.Local),
			wantName:  GetI18n(discordgo.EnglishUS).DefaultTitle,
			wantStart: time.Date(2025, time.September, 2, 0, 0, 0, 0, time.Local),
			wantEnd:   time.Date(2025, time.September, 2, 23, 59, 59, 0, time.Local),
		},
		{
			name: "english whitespace after prefix without votes",
			event: func(t *testing.T) *discordgo.GuildScheduledEvent {
				e := newEnglishVotingEvent(t, testEventID, pollMessageURL())
				e.Name = "(🗳️Voting)   "
				return e
			},
			poll:     newEnglishResultPoll(),
			now:      time.Date(2025, time.September, 1, 12, 0, 0, 0, time.Local),
			wantName: GetI18n(discordgo.EnglishUS).DefaultTitle,
			nameOnly: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := &fakePollSession{}
			pollMessage := newFinalizedPollMessage(testPollMessageID)
			pollMessage.Poll = tt.poll

			err := correctLinkedEvents(fake, testGuildID, []*discordgo.GuildScheduledEvent{tt.event(t)}, pollMessage, testBotUserID, tt.now)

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
	englishPastExpiry := time.Date(2025, time.September, 1, 11, 0, 0, 0, time.Local)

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
			now:      time.Date(2025, time.September, 1, 12, 0, 0, 0, time.Local),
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
			now:      time.Date(2025, time.September, 1, 12, 0, 0, 0, time.Local),
			wantName: "Team dinner",
		},
		{
			name: "english only absence votes",
			event: func(t *testing.T) *discordgo.GuildScheduledEvent {
				return newEnglishVotingEvent(t, testEventID, pollMessageURL())
			},
			poll:     newEnglishResultPoll(0, 0, 0, 4),
			now:      time.Date(2025, time.September, 1, 12, 0, 0, 0, time.Local),
			wantName: "Team dinner",
		},
		{
			name: "english every top day has passed",
			event: func(t *testing.T) *discordgo.GuildScheduledEvent {
				return newEnglishVotingEvent(t, testEventID, pollMessageURL())
			},
			poll:     newEnglishResultPoll(0, 3, 1, 0),
			now:      time.Date(2025, time.September, 3, 0, 0, 0, 0, time.Local),
			wantName: "Team dinner",
		},
		{
			name: "english bumped start reaches end on the confirmed day",
			event: func(t *testing.T) *discordgo.GuildScheduledEvent {
				event := newEnglishVotingEvent(t, testEventID, pollMessageURL())
				event.ScheduledStartTime = time.Date(2025, time.September, 7, 19, 0, 0, 0, time.Local)
				event.ScheduledEndTime = ptrTime(time.Date(2025, time.September, 7, 21, 30, 0, 0, time.Local))
				return event
			},
			poll:     newEnglishResultPoll(0, 3, 1, 0),
			now:      time.Date(2025, time.September, 2, 21, 29, 0, 0, time.Local),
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

			if err := correctLinkedEvents(fake, testGuildID, []*discordgo.GuildScheduledEvent{event}, pollMessage, testBotUserID, now); err != nil {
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
	failingEventID := snowflakeAfter(testPollMessageID, time.Second)
	fake := &fakePollSession{guildScheduledEventEditErrs: map[string]error{failingEventID: editErr}}
	events := []*discordgo.GuildScheduledEvent{
		newVotingEvent(t, failingEventID, pollMessageURL()),
		newVotingEvent(t, testEventID, pollMessageURL()),
	}

	err := correctLinkedEvents(fake, testGuildID, events, newFinalizedPollMessage(testPollMessageID), testBotUserID, tokyoDate(t, time.September, 1, 12, 0, 0))

	if !errors.Is(err, editErr) {
		t.Errorf("err = %v, want %v", err, editErr)
	}
	if len(fake.guildScheduledEventEdits) != 1 || fake.guildScheduledEventEdits[0].eventID != testEventID {
		t.Errorf("edits = %+v, want only %s", fake.guildScheduledEventEdits, testEventID)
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
	englishNow := time.Date(2025, time.September, 1, 12, 0, 0, 0, time.Local)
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
		otherGuildID     = "900000000000000001"
		failingGuildID   = "900000000000000002"
		finishedPollID   = "800000000000000001"
		runningPollID    = "800000000000000002"
		missingPollID    = "800000000000000003"
		otherGuildPoll   = "800000000000000004"
		unprefixedPoll   = "800000000000000005"
		foreignGuildPoll = "800000000000000006"
		foreignGuildURL  = "https://discord.com/channels/999999999999999999/111111111111111111/" + foreignGuildPoll
	)
	urlIn := func(guildID, messageID string) string {
		return buildMessageURL(guildID, testPollChannelID, messageID)
	}
	finishedEvent1 := snowflakeAfter(finishedPollID, time.Second)
	finishedEvent2 := snowflakeAfter(finishedPollID, 2*time.Second)
	otherGuildEvent := snowflakeAfter(otherGuildPoll, time.Second)
	humanEvent := newVotingEvent(t, snowflakeAfter(finishedPollID, 3*time.Second), urlIn(testGuildID, finishedPollID))
	humanEvent.CreatorID = "human-1"
	activeEvent := newVotingEvent(t, snowflakeAfter(finishedPollID, 4*time.Second), urlIn(testGuildID, finishedPollID))
	activeEvent.Status = discordgo.GuildScheduledEventStatusActive
	unprefixedEvent := newVotingEvent(t, snowflakeAfter(unprefixedPoll, time.Second), urlIn(testGuildID, unprefixedPoll))
	unprefixedEvent.Name = "懇親会"

	runningPoll := newFinalizedPollMessage(runningPollID)
	runningPoll.Poll.Results.Finalized = false

	fake := &fakePollSession{
		guildScheduledEventsResults: map[string][]*discordgo.GuildScheduledEvent{
			testGuildID: {
				newVotingEvent(t, finishedEvent1, urlIn(testGuildID, finishedPollID)),
				newVotingEvent(t, snowflakeAfter(runningPollID, time.Second), urlIn(testGuildID, runningPollID)),
				newVotingEvent(t, snowflakeAfter(missingPollID, time.Second), urlIn(testGuildID, missingPollID)),
				newVotingEvent(t, finishedEvent2, urlIn(testGuildID, finishedPollID)),
				newVotingEvent(t, snowflakeAfter(foreignGuildPoll, time.Second), foreignGuildURL),
				newVotingEvent(t, snowflakeAfter(finishedPollID, 5*time.Second), "Tokyo station"),
				humanEvent,
				activeEvent,
				unprefixedEvent,
				nil,
			},
			otherGuildID: {
				newVotingEvent(t, otherGuildEvent, urlIn(otherGuildID, otherGuildPoll)),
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
		testGuildID + "/" + finishedEvent1,
		testGuildID + "/" + finishedEvent2,
		otherGuildID + "/" + otherGuildEvent,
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

	eventFor := func(pollID string) string {
		return snowflakeAfter(pollID, time.Second)
	}

	enBlankEvent := newEnglishVotingEvent(t, eventFor(enBlankPollID), urlFor(enBlankPollID))
	enBlankEvent.Name = "(🗳️Voting)  "

	activeNoVotesEvent := newVotingEvent(t, snowflakeAfter(noVotesPollID, 2*time.Second), urlFor(noVotesPollID))
	activeNoVotesEvent.Status = discordgo.GuildScheduledEventStatusActive
	humanNoVotesEvent := newVotingEvent(t, snowflakeAfter(noVotesPollID, 3*time.Second), urlFor(noVotesPollID))
	humanNoVotesEvent.CreatorID = "human-1"
	unprefixedNoVotesEvent := newVotingEvent(t, snowflakeAfter(noVotesPollID, 4*time.Second), urlFor(noVotesPollID))
	unprefixedNoVotesEvent.Name = "懇親会"

	fake := &fakePollSession{
		guildScheduledEventsResults: map[string][]*discordgo.GuildScheduledEvent{
			testGuildID: {
				newVotingEvent(t, eventFor(noVotesPollID), urlFor(noVotesPollID)),
				newVotingEvent(t, eventFor(nilResultsPollID), urlFor(nilResultsPollID)),
				newVotingEvent(t, eventFor(absencePollID), urlFor(absencePollID)),
				newVotingEvent(t, eventFor(pastTopDayPollID), urlFor(pastTopDayPollID)),
				newVotingEvent(t, eventFor(todayLatePollID), urlFor(todayLatePollID)),
				newEnglishVotingEvent(t, eventFor(enAbsencePollID), urlFor(enAbsencePollID)),
				enBlankEvent,
				newVotingEvent(t, eventFor(validFuturePollID), urlFor(validFuturePollID)),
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
		{eventFor(noVotesPollID), "懇親会"},
		{eventFor(nilResultsPollID), "懇親会"},
		{eventFor(absencePollID), "懇親会"},
		{eventFor(pastTopDayPollID), "懇親会"},
		{eventFor(todayLatePollID), "懇親会"},
		{eventFor(enAbsencePollID), "Team dinner"},
		{eventFor(enBlankPollID), GetI18n(discordgo.EnglishUS).DefaultTitle},
	}
	for i, want := range wantNameOnly {
		assertNameOnlyEdit(t, fake.guildScheduledEventEdits[i], testGuildID, want.eventID, want.name)
	}
	assertEdit(t, fake.guildScheduledEventEdits[7], testGuildID, eventFor(validFuturePollID), "懇親会",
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
