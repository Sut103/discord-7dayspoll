package poll

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"
)

const (
	scheduleNoticeTieJa = "最多票の日が複数あったため、そのうち経過済みでない最も早い日に設定しました。"
	scheduleNoticeTieEn = "Several days tied for the most votes, so the earliest of them that has not passed yet was chosen."
)

func scheduleNoticePoll(id, title string, p *discordgo.Poll) *discordgo.Message {
	message := newFinalizedPollMessage(id)
	message.Poll = p
	message.Poll.Question.Text = title
	return message
}

func scheduleSpanJa(start, end time.Time) string {
	return fmt.Sprintf("<t:%d:f> 〜 <t:%d:f>", start.Unix(), end.Unix())
}

func scheduleSpanEn(start, end time.Time) string {
	return fmt.Sprintf("<t:%d:f> – <t:%d:f>", start.Unix(), end.Unix())
}

func wantScheduleNoticeJa(t *testing.T, pollMessage *discordgo.Message, items []string, tied bool) string {
	t.Helper()
	lines := []string{fmt.Sprintf("投票「%s」（%s 投稿）の結果に合わせて、Bot がイベントの日時を設定しました。", pollMessage.Poll.Question.Text, postedAtOf(t, pollMessage.ID))}
	for _, item := range items {
		lines = append(lines, "- "+item)
	}
	if tied {
		lines = append(lines, scheduleNoticeTieJa)
	}
	lines = append(lines, "投票メッセージ: "+buildMessageURL(testGuildID, pollMessage.ChannelID, pollMessage.ID))
	return strings.Join(lines, "\n")
}

func wantScheduleNoticeEn(t *testing.T, pollMessage *discordgo.Message, items []string, tied bool) string {
	t.Helper()
	lines := []string{fmt.Sprintf("The bot set the event date and time to match the results of the poll \"%s\" (posted %s):", pollMessage.Poll.Question.Text, postedAtOf(t, pollMessage.ID))}
	for _, item := range items {
		lines = append(lines, "- "+item)
	}
	if tied {
		lines = append(lines, scheduleNoticeTieEn)
	}
	lines = append(lines, "Poll message: "+buildMessageURL(testGuildID, pollMessage.ChannelID, pollMessage.ID))
	return strings.Join(lines, "\n")
}

func scheduleNotices(fake *fakePollSession) []sentChannelMessage {
	return fake.channelMessageSendComplexArgs
}

func singleScheduleNotice(t *testing.T, fake *fakePollSession) sentChannelMessage {
	t.Helper()
	notices := scheduleNotices(fake)
	if len(notices) != 1 {
		t.Fatalf("posted %d channel messages (%+v), want exactly 1 schedule notice", len(notices), notices)
	}
	sent := notices[0]
	if sent.channelID != testPollChannelID {
		t.Errorf("notice channel = %q, want the poll's channel %q", sent.channelID, testPollChannelID)
	}
	if sent.data == nil {
		t.Fatal("notice has no data")
	}
	return sent
}

func TestScheduleNotice_AnnouncesSetEventInCreatorsLocale(t *testing.T) {
	const mentionTitle = "懇親会 @everyone <@&999999999999999999> <@888888888888888888>"
	englishNow := time.Date(2025, time.September, 1, 12, 0, 0, 0, time.Local)

	tests := []struct {
		name  string
		event func(t *testing.T) *discordgo.GuildScheduledEvent
		poll  *discordgo.Message
		now   time.Time
		want  func(t *testing.T, pollMessage *discordgo.Message) string
	}{
		{
			name: "japanese",
			event: func(t *testing.T) *discordgo.GuildScheduledEvent {
				e := newVotingEvent(t, testEventID, pollMessageURL())
				e.Name = "(🗳️投票期間中)" + mentionTitle
				return e
			},
			poll: scheduleNoticePoll(testPollMessageID, mentionTitle, newResultPoll(0, 3, 1, 5)),
			now:  tokyoDate(t, time.September, 1, 12, 0, 0),
			want: func(t *testing.T, pollMessage *discordgo.Message) string {
				span := scheduleSpanJa(tokyoDate(t, time.September, 3, 0, 0, 0), tokyoDate(t, time.September, 3, 23, 59, 59))
				return wantScheduleNoticeJa(t, pollMessage, []string{mentionTitle + "（" + span + "）"}, false)
			},
		},
		{
			name: "english",
			event: func(t *testing.T) *discordgo.GuildScheduledEvent {
				return newEnglishVotingEvent(t, testEventID, pollMessageURL())
			},
			poll: scheduleNoticePoll(testPollMessageID, "Team dinner @everyone", newEnglishResultPoll(0, 3, 1, 0)),
			now:  englishNow,
			want: func(t *testing.T, pollMessage *discordgo.Message) string {
				span := scheduleSpanEn(time.Date(2025, time.September, 2, 0, 0, 0, 0, time.Local), time.Date(2025, time.September, 2, 23, 59, 59, 0, time.Local))
				return wantScheduleNoticeEn(t, pollMessage, []string{"Team dinner (" + span + ")"}, false)
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := cancelNoticeSession(tt.poll, tt.event(t))

			if err := correctEventsFromResultMessage(fake, newPollResultMessage(), testBotUserID, tt.now); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			sent := singleScheduleNotice(t, fake)
			if want := tt.want(t, tt.poll); sent.data.Content != want {
				t.Errorf("notice = %q, want %q", sent.data.Content, want)
			}
			assertMentionsSuppressed(t, sent.data)
			if strings.Contains(sent.data.Content, testCreatorID) {
				t.Errorf("notice = %q, must not name the poll's organizer", sent.data.Content)
			}
			if last := fake.calls[len(fake.calls)-1]; last != "ChannelMessageSendComplex" {
				t.Errorf("calls = %v, want the notice posted after the event was set", fake.calls)
			}
		})
	}
}

func TestScheduleNotice_TimesMatchTheSetEvent(t *testing.T) {
	event := newVotingEvent(t, testEventID, pollMessageURL())
	event.ScheduledStartTime = tokyoDate(t, time.September, 7, 19, 0, 0).UTC()
	event.ScheduledEndTime = ptrTime(tokyoDate(t, time.September, 7, 21, 30, 0).UTC())
	pollMessage := scheduleNoticePoll(testPollMessageID, "懇親会", newResultPoll(0, 3, 1, 0))
	fake := cancelNoticeSession(pollMessage, event)

	if err := correctEventsFromResultMessage(fake, newPollResultMessage(), testBotUserID, tokyoDate(t, time.September, 1, 12, 0, 0)); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if len(fake.guildScheduledEventEdits) != 1 {
		t.Fatalf("edits = %+v, want exactly one", fake.guildScheduledEventEdits)
	}
	params := fake.guildScheduledEventEdits[0].params
	sent := singleScheduleNotice(t, fake)
	span := scheduleSpanJa(*params.ScheduledStartTime, *params.ScheduledEndTime)
	if !strings.Contains(sent.data.Content, span) {
		t.Errorf("notice = %q, want the set times %q", sent.data.Content, span)
	}
	if want := scheduleSpanJa(tokyoDate(t, time.September, 3, 19, 0, 0), tokyoDate(t, time.September, 3, 21, 30, 0)); span != want {
		t.Errorf("set span = %q, want %q", span, want)
	}
}

func TestScheduleNotice_TiedTopDays(t *testing.T) {
	englishNow := time.Date(2025, time.September, 1, 12, 0, 0, 0, time.Local)

	tests := []struct {
		name    string
		english bool
		votes   []int
		now     time.Time
		start   time.Time
		end     time.Time
		tied    bool
	}{
		{
			name:  "earliest tied day is still ahead",
			votes: []int{3, 3, 1, 0},
			now:   tokyoDate(t, time.September, 1, 12, 0, 0),
			start: tokyoDate(t, time.September, 1, 12, 1, 0),
			end:   tokyoDate(t, time.September, 1, 23, 59, 59),
			tied:  true,
		},
		{
			name:  "earliest tied day has passed",
			votes: []int{3, 3, 1, 0},
			now:   tokyoDate(t, time.September, 2, 12, 0, 0),
			start: tokyoDate(t, time.September, 3, 0, 0, 0),
			end:   tokyoDate(t, time.September, 3, 23, 59, 59),
			tied:  true,
		},
		{
			name:  "three-way tie",
			votes: []int{2, 2, 2, 0},
			now:   tokyoDate(t, time.September, 2, 12, 0, 0),
			start: tokyoDate(t, time.September, 3, 0, 0, 0),
			end:   tokyoDate(t, time.September, 3, 23, 59, 59),
			tied:  true,
		},
		{
			name:  "tie only below the top",
			votes: []int{1, 3, 1, 0},
			now:   tokyoDate(t, time.September, 1, 12, 0, 0),
			start: tokyoDate(t, time.September, 3, 0, 0, 0),
			end:   tokyoDate(t, time.September, 3, 23, 59, 59),
		},
		{
			name:  "absence ties with the top day",
			votes: []int{0, 3, 1, 3},
			now:   tokyoDate(t, time.September, 1, 12, 0, 0),
			start: tokyoDate(t, time.September, 3, 0, 0, 0),
			end:   tokyoDate(t, time.September, 3, 23, 59, 59),
		},
		{
			name:    "english tie",
			english: true,
			votes:   []int{2, 2, 0, 0},
			now:     englishNow,
			start:   englishNow.Add(time.Minute),
			end:     time.Date(2025, time.September, 1, 23, 59, 59, 0, time.Local),
			tied:    true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			event := newVotingEvent(t, testEventID, pollMessageURL())
			p := newResultPoll(tt.votes...)
			if tt.english {
				event = newEnglishVotingEvent(t, testEventID, pollMessageURL())
				p = newEnglishResultPoll(tt.votes...)
			}
			pollMessage := scheduleNoticePoll(testPollMessageID, "予定調整", p)
			fake := cancelNoticeSession(pollMessage, event)

			if err := correctEventsFromResultMessage(fake, newPollResultMessage(), testBotUserID, tt.now); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			sent := singleScheduleNotice(t, fake)
			var want string
			if tt.english {
				want = wantScheduleNoticeEn(t, pollMessage, []string{"Team dinner (" + scheduleSpanEn(tt.start, tt.end) + ")"}, tt.tied)
			} else {
				want = wantScheduleNoticeJa(t, pollMessage, []string{"懇親会（" + scheduleSpanJa(tt.start, tt.end) + "）"}, tt.tied)
			}
			if sent.data.Content != want {
				t.Errorf("notice = %q, want %q", sent.data.Content, want)
			}
		})
	}
}

func TestScheduleNotice_AnnouncedWhenScheduleIsUnchanged(t *testing.T) {
	event := newVotingEvent(t, testEventID, pollMessageURL())
	event.ScheduledStartTime = tokyoDate(t, time.September, 3, 0, 0, 0)
	event.ScheduledEndTime = ptrTime(tokyoDate(t, time.September, 3, 23, 59, 59))
	pollMessage := scheduleNoticePoll(testPollMessageID, "懇親会", newResultPoll(0, 3, 1, 0))
	fake := cancelNoticeSession(pollMessage, event)

	if err := correctEventsFromResultMessage(fake, newPollResultMessage(), testBotUserID, tokyoDate(t, time.September, 1, 12, 0, 0)); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	sent := singleScheduleNotice(t, fake)
	span := scheduleSpanJa(tokyoDate(t, time.September, 3, 0, 0, 0), tokyoDate(t, time.September, 3, 23, 59, 59))
	if want := wantScheduleNoticeJa(t, pollMessage, []string{"懇親会（" + span + "）"}, false); sent.data.Content != want {
		t.Errorf("notice = %q, want %q", sent.data.Content, want)
	}
}

func TestScheduleNotice_EarlyEndedPollIsAnnounced(t *testing.T) {
	now := tokyoDate(t, time.September, 1, 12, 0, 0)
	futureExpiry := now.Add(48 * time.Hour)
	pollMessage := scheduleNoticePoll(testPollMessageID, "懇親会", newResultPoll(0, 3, 1, 0))
	pollMessage.Poll.Expiry = &futureExpiry
	fake := cancelNoticeSession(pollMessage, newVotingEvent(t, testEventID, pollMessageURL()))

	if err := correctEventsFromResultMessage(fake, newPollResultMessage(), testBotUserID, now); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	singleScheduleNotice(t, fake)
}

func TestScheduleNotice_ListsOnlyEventsThatWereSet(t *testing.T) {
	span := func(t *testing.T) string {
		return scheduleSpanJa(tokyoDate(t, time.September, 3, 0, 0, 0), tokyoDate(t, time.September, 3, 23, 59, 59))
	}
	namedVotingEvent := func(t *testing.T, id, name string) *discordgo.GuildScheduledEvent {
		e := newVotingEvent(t, id, pollMessageURL())
		e.Name = "(🗳️投票期間中)" + name
		return e
	}

	tests := []struct {
		name  string
		setup func(t *testing.T, fake *fakePollSession)
		want  []string
	}{
		{
			name:  "all set",
			setup: func(t *testing.T, fake *fakePollSession) {},
			want:  []string{"一次会", "二次会"},
		},
		{
			name: "first edit fails",
			setup: func(t *testing.T, fake *fakePollSession) {
				fake.guildScheduledEventEditErrs = map[string]error{"event-a": errors.New("edit failed")}
			},
			want: []string{"二次会"},
		},
		{
			name: "first already started",
			setup: func(t *testing.T, fake *fakePollSession) {
				fake.guildScheduledEventsResult[0].Status = discordgo.GuildScheduledEventStatusActive
			},
			want: []string{"二次会"},
		},
		{
			name: "first prefix already removed",
			setup: func(t *testing.T, fake *fakePollSession) {
				fake.guildScheduledEventsResult[0].Name = "一次会"
			},
			want: []string{"二次会"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pollMessage := scheduleNoticePoll(testPollMessageID, "懇親会", newResultPoll(0, 3, 1, 0))
			fake := cancelNoticeSession(pollMessage,
				namedVotingEvent(t, "event-a", "一次会"),
				namedVotingEvent(t, "event-b", "二次会"),
			)
			tt.setup(t, fake)

			_ = correctEventsFromResultMessage(fake, newPollResultMessage(), testBotUserID, tokyoDate(t, time.September, 1, 12, 0, 0))

			sent := singleScheduleNotice(t, fake)
			var items []string
			for _, name := range tt.want {
				items = append(items, name+"（"+span(t)+"）")
			}
			if want := wantScheduleNoticeJa(t, pollMessage, items, false); sent.data.Content != want {
				t.Errorf("notice = %q, want %q", sent.data.Content, want)
			}
		})
	}
}

func TestScheduleNotice_NotPostedWhenNothingIsSet(t *testing.T) {
	now := tokyoDate(t, time.September, 1, 12, 0, 0)

	tests := []struct {
		name   string
		poll   *discordgo.Poll
		now    time.Time
		events func(t *testing.T) []*discordgo.GuildScheduledEvent
		fake   func(fake *fakePollSession)
	}{
		{name: "no votes", poll: newResultPoll()},
		{name: "only absence", poll: newResultPoll(0, 0, 0, 3)},
		{name: "all top days have passed", poll: newResultPoll(0, 3, 1, 0), now: tokyoDate(t, time.September, 4, 0, 0, 0)},
		{name: "start cannot be kept before end", poll: newResultPoll(0, 3, 1, 0), now: tokyoDate(t, time.September, 3, 23, 59, 30)},
		{name: "no linked event", events: func(t *testing.T) []*discordgo.GuildScheduledEvent { return nil }},
		{name: "event already started", events: func(t *testing.T) []*discordgo.GuildScheduledEvent {
			e := newVotingEvent(t, testEventID, pollMessageURL())
			e.Status = discordgo.GuildScheduledEventStatusActive
			return []*discordgo.GuildScheduledEvent{e}
		}},
		{name: "event canceled", events: func(t *testing.T) []*discordgo.GuildScheduledEvent {
			e := newVotingEvent(t, testEventID, pollMessageURL())
			e.Status = discordgo.GuildScheduledEventStatusCanceled
			return []*discordgo.GuildScheduledEvent{e}
		}},
		{name: "voting prefix already removed", events: func(t *testing.T) []*discordgo.GuildScheduledEvent {
			e := newVotingEvent(t, testEventID, pollMessageURL())
			e.Name = "懇親会"
			return []*discordgo.GuildScheduledEvent{e}
		}},
		{name: "edit fails", fake: func(fake *fakePollSession) { fake.guildScheduledEventEditErr = errors.New("edit failed") }},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := tt.poll
			if p == nil {
				p = newResultPoll(0, 3, 1, 0)
			}
			events := []*discordgo.GuildScheduledEvent{newVotingEvent(t, testEventID, pollMessageURL())}
			if tt.events != nil {
				events = tt.events(t)
			}
			at := tt.now
			if at.IsZero() {
				at = now
			}
			fake := cancelNoticeSession(scheduleNoticePoll(testPollMessageID, "懇親会", p), events...)
			if tt.fake != nil {
				tt.fake(fake)
			}

			_ = correctEventsFromResultMessage(fake, newPollResultMessage(), testBotUserID, at)

			if notices := scheduleNotices(fake); len(notices) != 0 {
				t.Errorf("posted %+v, want no schedule notice", notices)
			}
		})
	}
}

func TestScheduleNotice_PostFailureKeepsTheSetSchedule(t *testing.T) {
	pollMessage := scheduleNoticePoll(testPollMessageID, "懇親会", newResultPoll(0, 3, 1, 0))
	fake := cancelNoticeSession(pollMessage, newVotingEvent(t, testEventID, pollMessageURL()))
	fake.channelMessageSendComplexErr = errors.New("missing access")

	_ = correctEventsFromResultMessage(fake, newPollResultMessage(), testBotUserID, tokyoDate(t, time.September, 1, 12, 0, 0))

	if len(fake.channelMessageSendComplexArgs) != 1 {
		t.Fatalf("notice attempts = %d, want 1", len(fake.channelMessageSendComplexArgs))
	}
	if len(fake.guildScheduledEventEdits) != 1 {
		t.Fatalf("edits = %+v, want only the original setting", fake.guildScheduledEventEdits)
	}
	assertEdit(t, fake.guildScheduledEventEdits[0], testGuildID, testEventID, "懇親会",
		tokyoDate(t, time.September, 3, 0, 0, 0), tokyoDate(t, time.September, 3, 23, 59, 59))
	if last := fake.calls[len(fake.calls)-1]; last != "ChannelMessageSendComplex" {
		t.Errorf("calls = %v, want nothing after the failed notice", fake.calls)
	}
}

func TestScheduleNotice_StartupAnnouncesOncePerPollInItsChannel(t *testing.T) {
	const (
		otherChannelID = "121212121212121212"
		pollAID        = "820000000000000001"
		pollBID        = "820000000000000002"
	)
	pollA := scheduleNoticePoll(pollAID, "懇親会", newResultPoll(0, 3, 1, 0))
	pollB := scheduleNoticePoll(pollBID, "定例会", newResultPoll(3, 3, 0, 0))
	pollB.ChannelID = otherChannelID

	eventA1 := newVotingEvent(t, "event-a1", buildMessageURL(testGuildID, testPollChannelID, pollAID))
	eventA1.Name = "(🗳️投票期間中)一次会"
	eventA2 := newVotingEvent(t, "event-a2", buildMessageURL(testGuildID, testPollChannelID, pollAID))
	eventA2.Name = "(🗳️投票期間中)二次会"
	eventB := newVotingEvent(t, "event-b", buildMessageURL(testGuildID, otherChannelID, pollBID))
	eventB.Name = "(🗳️投票期間中)定例会"

	fake := &fakePollSession{
		guildScheduledEventsResult: []*discordgo.GuildScheduledEvent{eventA1, eventB, eventA2},
		channelMessageResults:      map[string]*discordgo.Message{pollAID: pollA, pollBID: pollB},
	}
	now := tokyoDate(t, time.September, 2, 12, 0, 0)

	if err := correctEventsOnStartup(fake, []string{testGuildID}, testBotUserID, now); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	notices := scheduleNotices(fake)
	if len(notices) != 2 {
		t.Fatalf("posted %d notices (%+v), want one per poll", len(notices), notices)
	}
	spanA := scheduleSpanJa(tokyoDate(t, time.September, 3, 0, 0, 0), tokyoDate(t, time.September, 3, 23, 59, 59))
	wantA := wantScheduleNoticeJa(t, pollA, []string{"一次会（" + spanA + "）", "二次会（" + spanA + "）"}, false)
	if notices[0].channelID != testPollChannelID || notices[0].data.Content != wantA {
		t.Errorf("first notice = %s %q, want %s %q", notices[0].channelID, notices[0].data.Content, testPollChannelID, wantA)
	}
	spanB := spanA
	wantB := wantScheduleNoticeJa(t, pollB, []string{"定例会（" + spanB + "）"}, true)
	if notices[1].channelID != otherChannelID || notices[1].data.Content != wantB {
		t.Errorf("second notice = %s %q, want %s %q", notices[1].channelID, notices[1].data.Content, otherChannelID, wantB)
	}
	for _, notice := range notices {
		assertMentionsSuppressed(t, notice.data)
	}
}

func TestScheduleNotice_NotRepeatedForTheSameSetting(t *testing.T) {
	now := tokyoDate(t, time.September, 1, 12, 0, 0)
	event := newVotingEvent(t, testEventID, pollMessageURL())
	pollMessage := scheduleNoticePoll(testPollMessageID, "懇親会", newResultPoll(0, 3, 1, 0))
	fake := cancelNoticeSession(pollMessage, event)
	fake.channelMessageResults = map[string]*discordgo.Message{testPollMessageID: pollMessage}
	fake.scheduledEventFn = func(guildID, eventID string) (*discordgo.GuildScheduledEvent, error) {
		return event, nil
	}
	applyEdits := func() {
		for _, edit := range fake.guildScheduledEventEdits {
			event.Name = edit.params.Name
			if edit.params.ScheduledStartTime != nil {
				event.ScheduledStartTime = *edit.params.ScheduledStartTime
				event.ScheduledEndTime = edit.params.ScheduledEndTime
			}
		}
	}

	if err := correctEventsFromResultMessage(fake, newPollResultMessage(), testBotUserID, now); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	applyEdits()
	if err := correctEventsOnStartup(fake, []string{testGuildID}, testBotUserID, now.Add(time.Hour)); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if err := correctEventsFromResultMessage(fake, newPollResultMessage(), testBotUserID, now.Add(2*time.Hour)); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	singleScheduleNotice(t, fake)
}
