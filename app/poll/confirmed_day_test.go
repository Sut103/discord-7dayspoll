package poll

import (
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"
)

type answerVotes struct {
	text  string
	votes int
}

func newPollWithVotes(answers []answerVotes) *discordgo.Poll {
	p := &discordgo.Poll{Results: &discordgo.PollResults{}}
	for i, a := range answers {
		id := i + 1
		p.Answers = append(p.Answers, discordgo.PollAnswer{
			AnswerID: id,
			Media:    &discordgo.PollMedia{Text: a.text},
		})
		if a.votes > 0 {
			p.Results.AnswerCounts = append(p.Results.AnswerCounts, &discordgo.PollAnswerCount{ID: id, Count: a.votes})
		}
	}
	return p
}

func TestResolveConfirmedDay(t *testing.T) {
	tokyo := mustLoadLocation(t, "Asia/Tokyo")
	en := GetI18n(discordgo.EnglishUS)
	ja := GetI18n(discordgo.Japanese)
	createdAt := time.Date(2025, 8, 25, 9, 0, 0, 0, tokyo)
	day := func(y int, m time.Month, d int) time.Time { return time.Date(y, m, d, 0, 0, 0, 0, tokyo) }

	candidates := func(a, b, c int) []answerVotes {
		return []answerVotes{
			{"08/28 (Thu)", a}, {"08/29 (Fri)", b}, {"08/30 (Sat)", c}, {"Absence", 0},
		}
	}

	tests := []struct {
		name       string
		poll       *discordgo.Poll
		i18n       I18n
		createdAt time.Time
		now       time.Time
		want      time.Time
		wantOK    bool
	}{
		{"single most voted day", newPollWithVotes(candidates(1, 3, 2)), en, createdAt, time.Date(2025, 8, 25, 12, 0, 0, 0, tokyo), day(2025, 8, 29), true},
		{"tie picks earliest day", newPollWithVotes(candidates(0, 2, 2)), en, createdAt, time.Date(2025, 8, 25, 12, 0, 0, 0, tokyo), day(2025, 8, 29), true},
		{"tie skips elapsed day", newPollWithVotes(candidates(2, 1, 2)), en, createdAt, time.Date(2025, 8, 28, 23, 59, 59, 1, tokyo), day(2025, 8, 30), true},
		{"today before 23:59:59 is not elapsed", newPollWithVotes(candidates(3, 1, 0)), en, createdAt, time.Date(2025, 8, 28, 23, 59, 58, 0, tokyo), day(2025, 8, 28), true},
		{"today at 23:59:59 is not elapsed", newPollWithVotes(candidates(3, 1, 0)), en, createdAt, time.Date(2025, 8, 28, 23, 59, 59, 0, tokyo), day(2025, 8, 28), true},
		{"single most voted day elapsed", newPollWithVotes(candidates(3, 1, 0)), en, createdAt, day(2025, 8, 29), time.Time{}, false},
		{"all tied days elapsed", newPollWithVotes(candidates(2, 2, 1)), en, createdAt, day(2025, 8, 30), time.Time{}, false},
		{"no votes", newPollWithVotes(candidates(0, 0, 0)), en, createdAt, day(2025, 8, 25), time.Time{}, false},
		{"results nil", &discordgo.Poll{Answers: newPollWithVotes(candidates(0, 0, 0)).Answers}, en, createdAt, day(2025, 8, 25), time.Time{}, false},
		{"nil poll", nil, en, createdAt, day(2025, 8, 25), time.Time{}, false},
		{"nil answer count entry is ignored", func() *discordgo.Poll {
			p := newPollWithVotes(candidates(0, 1, 0))
			p.Results.AnswerCounts = append([]*discordgo.PollAnswerCount{nil}, p.Results.AnswerCounts...)
			return p
		}(), en, createdAt, day(2025, 8, 25), day(2025, 8, 29), true},
		{"answer count for unknown id is ignored", func() *discordgo.Poll {
			p := newPollWithVotes(candidates(0, 1, 0))
			p.Results.AnswerCounts = append(p.Results.AnswerCounts, &discordgo.PollAnswerCount{ID: 99, Count: 10})
			return p
		}(), en, createdAt, day(2025, 8, 25), day(2025, 8, 29), true},
		{"absence with most votes is excluded", newPollWithVotes([]answerVotes{
			{"08/28 (Thu)", 1}, {"08/29 (Fri)", 0}, {"Absence", 5},
		}), en, createdAt, day(2025, 8, 25), day(2025, 8, 28), true},
		{"only absence voted", newPollWithVotes([]answerVotes{
			{"08/28 (Thu)", 0}, {"Absence", 5},
		}), en, createdAt, day(2025, 8, 25), time.Time{}, false},
		{"unparsable choice is excluded", newPollWithVotes([]answerVotes{
			{"Anything goes", 9}, {"08/29 (Fri)", 1},
		}), en, createdAt, day(2025, 8, 25), day(2025, 8, 29), true},
		{"japanese choices and absence", newPollWithVotes([]answerVotes{
			{"08/29 (金)", 2}, {"08/30 (土)", 1}, {"欠席", 4},
		}), ja, createdAt, day(2025, 8, 25), day(2025, 8, 29), true},
		{"choice before the year end stays in the creation year", newPollWithVotes([]answerVotes{
			{"12/30 (Tue)", 1}, {"12/31 (Wed)", 3}, {"01/01 (Thu)", 2}, {"01/02 (Fri)", 0},
		}), en, time.Date(2025, 12, 28, 9, 0, 0, 0, tokyo), time.Date(2025, 12, 28, 9, 0, 0, 0, tokyo), day(2025, 12, 31), true},
		{"choice after the year end belongs to the following year", newPollWithVotes([]answerVotes{
			{"12/30 (Tue)", 1}, {"01/01 (Thu)", 3}, {"01/02 (Fri)", 0},
		}), en, time.Date(2025, 12, 28, 9, 0, 0, 0, tokyo), time.Date(2025, 12, 28, 9, 0, 0, 0, tokyo), day(2026, 1, 1), true},
		{"creation time is interpreted in the given timezone", newPollWithVotes([]answerVotes{
			{"12/31 (Wed)", 0}, {"01/01 (Thu)", 1},
		}), en, time.Date(2025, 12, 31, 16, 0, 0, 0, time.UTC), time.Date(2026, 1, 1, 1, 0, 0, 0, tokyo), day(2026, 1, 1), true},
		{"date that does not exist in the year is excluded", newPollWithVotes([]answerVotes{
			{"02/28 (Sat)", 1}, {"02/29 (Sun)", 5}, {"03/01 (Sun)", 0},
		}), en, day(2026, 2, 20), day(2026, 2, 20), day(2026, 2, 28), true},
		{"choice whose weekday does not match its date is excluded", newPollWithVotes([]answerVotes{
			{"08/28 (Thu)", 1}, {"08/29 (Sat)", 5},
		}), en, createdAt, day(2025, 8, 25), day(2025, 8, 28), true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := resolveConfirmedDay(tt.poll, tt.i18n, tt.createdAt, tokyo, tt.now)
			if ok != tt.wantOK {
				t.Fatalf("ok = %v, want %v", ok, tt.wantOK)
			}
			if !got.Equal(tt.want) {
				t.Errorf("day = %v, want %v", got, tt.want)
			}
		})
	}
}

func newCandidatePoll(i18n I18n, firstDay time.Time, numDays int, votedDays ...int) *discordgo.Poll {
	var answers []answerVotes
	for _, choice := range getChoices(i18n, firstDay, numDays) {
		answers = append(answers, answerVotes{text: choice.Name})
	}
	for _, index := range votedDays {
		answers[index].votes++
	}
	return newPollWithVotes(answers)
}

func TestResolveConfirmedDay_UsesCandidateYearsAsCreated(t *testing.T) {
	tokyo := mustLoadLocation(t, "Asia/Tokyo")
	en := GetI18n(discordgo.EnglishUS)
	ja := GetI18n(discordgo.Japanese)
	inTokyo := func(y int, m time.Month, d, hour, min, sec int) time.Time {
		return time.Date(y, m, d, hour, min, sec, 0, tokyo)
	}
	inUTC := func(y int, m time.Month, d, hour, min, sec int) time.Time {
		return time.Date(y, m, d, hour, min, sec, 0, time.UTC)
	}

	tests := []struct {
		name      string
		i18n      I18n
		location  *time.Location
		firstDay  time.Time
		numDays   int
		votedDays []int
		createdAt time.Time
		now       time.Time
		want      time.Time
		wantOK    bool
	}{
		{"year-crossing poll picks the new year's day", ja, tokyo,
			inTokyo(2026, 12, 28, 0, 0, 0), 7, []int{4}, inTokyo(2026, 12, 28, 9, 0, 0), inTokyo(2026, 12, 30, 12, 0, 0),
			inTokyo(2027, 1, 1, 0, 0, 0), true},
		{"poll within one year stays in that year", ja, tokyo,
			inTokyo(2026, 5, 28, 0, 0, 0), 7, []int{3}, inTokyo(2026, 5, 28, 9, 0, 0), inTokyo(2026, 5, 29, 12, 0, 0),
			inTokyo(2026, 5, 31, 0, 0, 0), true},
		{"poll starting about a year ahead keeps its first day", ja, tokyo,
			inTokyo(2027, 12, 28, 0, 0, 0), 7, []int{0}, inTokyo(2026, 12, 29, 9, 0, 0), inTokyo(2027, 1, 5, 12, 0, 0),
			inTokyo(2027, 12, 28, 0, 0, 0), true},
		{"poll starting about a year ahead reaches two years after its creation", ja, tokyo,
			inTokyo(2027, 12, 28, 0, 0, 0), 7, []int{4}, inTokyo(2026, 12, 29, 9, 0, 0), inTokyo(2027, 1, 5, 12, 0, 0),
			inTokyo(2028, 1, 1, 0, 0, 0), true},
		{"today's poll posted after midnight keeps the new year's day", ja, tokyo,
			inTokyo(2026, 12, 31, 0, 0, 0), 7, []int{1}, inTokyo(2027, 1, 1, 0, 0, 1), inTokyo(2027, 1, 1, 8, 0, 0),
			inTokyo(2027, 1, 1, 0, 0, 0), true},
		{"today's poll posted after midnight treats the last year's day as elapsed", ja, tokyo,
			inTokyo(2026, 12, 31, 0, 0, 0), 7, []int{0}, inTokyo(2027, 1, 1, 0, 0, 1), inTokyo(2027, 1, 1, 8, 0, 0),
			time.Time{}, false},
		{"poll starting a year ahead on the posting day before is told apart by weekday", ja, tokyo,
			inTokyo(2027, 12, 31, 0, 0, 0), 7, []int{0}, inTokyo(2027, 1, 1, 0, 0, 1), inTokyo(2027, 1, 1, 8, 0, 0),
			inTokyo(2027, 12, 31, 0, 0, 0), true},
		{"today's leap day poll posted after midnight treats the leap day as elapsed", ja, tokyo,
			inTokyo(2028, 2, 29, 0, 0, 0), 7, []int{0}, inTokyo(2028, 3, 1, 0, 0, 1), inTokyo(2028, 3, 1, 8, 0, 0),
			time.Time{}, false},
		{"today's leap day poll posted after midnight keeps the next day", ja, tokyo,
			inTokyo(2028, 2, 29, 0, 0, 0), 7, []int{1}, inTokyo(2028, 3, 1, 0, 0, 1), inTokyo(2028, 3, 1, 8, 0, 0),
			inTokyo(2028, 3, 1, 0, 0, 0), true},
		{"leap day in the following year", en, time.UTC,
			inUTC(2028, 2, 26, 0, 0, 0), 7, []int{3}, inUTC(2027, 3, 1, 9, 0, 0), inUTC(2027, 3, 5, 12, 0, 0),
			inUTC(2028, 2, 29, 0, 0, 0), true},
		{"english poll created when Tokyo is already in the new year", en, time.UTC,
			inUTC(2026, 12, 31, 0, 0, 0), 7, []int{0}, inUTC(2026, 12, 31, 20, 0, 0), inUTC(2026, 12, 31, 21, 0, 0),
			inUTC(2026, 12, 31, 0, 0, 0), true},
		{"english poll ended when Tokyo is already in the new year", en, time.UTC,
			inUTC(2026, 12, 28, 0, 0, 0), 7, []int{3}, inUTC(2026, 12, 28, 9, 0, 0), inUTC(2026, 12, 31, 20, 0, 0),
			inUTC(2026, 12, 31, 0, 0, 0), true},
		{"japanese poll created when UTC is still in the old year", ja, tokyo,
			inTokyo(2027, 12, 31, 0, 0, 0), 7, []int{0}, inUTC(2026, 12, 31, 15, 30, 0), inUTC(2026, 12, 31, 16, 0, 0),
			inTokyo(2027, 12, 31, 0, 0, 0), true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := newCandidatePoll(tt.i18n, tt.firstDay, tt.numDays, tt.votedDays...)
			got, ok := resolveConfirmedDay(p, tt.i18n, tt.createdAt, tt.location, tt.now)
			if ok != tt.wantOK {
				t.Fatalf("ok = %v, want %v (day = %v)", ok, tt.wantOK, got)
			}
			if !got.Equal(tt.want) {
				t.Errorf("day = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestResolveCorrectedEventTimes(t *testing.T) {
	tokyo := mustLoadLocation(t, "Asia/Tokyo")
	at := func(day, hour, min, sec int) time.Time {
		return time.Date(2025, 8, day, hour, min, sec, 0, tokyo)
	}
	ptr := func(v time.Time) *time.Time { return &v }
	confirmed := at(29, 0, 0, 0)

	tests := []struct {
		name         string
		currentStart time.Time
		currentEnd   *time.Time
		now          time.Time
		wantStart    time.Time
		wantEnd      time.Time
	}{
		{"default full day keeps full day", at(25, 0, 0, 0), ptr(at(25, 23, 59, 59)), at(25, 12, 0, 0), at(29, 0, 0, 0), at(29, 23, 59, 59)},
		{"start equal to now is kept", at(25, 0, 0, 0), ptr(at(25, 23, 59, 59)), confirmed, at(29, 0, 0, 0), at(29, 23, 59, 59)},
		{"edited clock times are kept", at(25, 19, 0, 0), ptr(at(25, 21, 30, 0)), at(25, 12, 0, 0), at(29, 19, 0, 0), at(29, 21, 30, 0)},
		{"clock times held in another zone are read in the confirmed day's zone", at(25, 19, 0, 0).UTC(), ptr(at(25, 21, 30, 0).UTC()), at(25, 12, 0, 0), at(29, 19, 0, 0), at(29, 21, 30, 0)},
		{"past start today is bumped to now plus one minute", at(25, 0, 0, 0), ptr(at(25, 23, 59, 59)), at(29, 10, 30, 0), at(29, 10, 31, 0), at(29, 23, 59, 59)},
		{"past start today keeps the edited end", at(25, 19, 0, 0), ptr(at(25, 21, 30, 0)), at(29, 20, 0, 0), at(29, 20, 1, 0), at(29, 21, 30, 0)},
		{"start already past and end also past yields start after end", at(25, 19, 0, 0), ptr(at(25, 21, 30, 0)), at(29, 21, 45, 0), at(29, 21, 46, 0), at(29, 21, 30, 0)},
		{"missing end falls back to the end of the confirmed day", at(25, 19, 0, 0), nil, at(25, 12, 0, 0), at(29, 19, 0, 0), at(29, 23, 59, 59)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			start, end := resolveCorrectedEventTimes(confirmed, tt.currentStart, tt.currentEnd, tt.now)
			if !start.Equal(tt.wantStart) {
				t.Errorf("start = %v, want %v", start, tt.wantStart)
			}
			if !end.Equal(tt.wantEnd) {
				t.Errorf("end = %v, want %v", end, tt.wantEnd)
			}
		})
	}
}
