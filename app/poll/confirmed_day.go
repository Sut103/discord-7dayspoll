package poll

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
)

func resolveConfirmedDay(p *discordgo.Poll, i18n I18n, createdAt time.Time, location *time.Location, now time.Time) (time.Time, bool) {
	var confirmed time.Time
	found := false
	for _, day := range topVotedDays(p, i18n, createdAt, location) {
		if endOfDay(day).Before(now) {
			continue
		}
		if !found || day.Before(confirmed) {
			confirmed = day
			found = true
		}
	}
	return confirmed, found
}

func topVotedDays(p *discordgo.Poll, i18n I18n, createdAt time.Time, location *time.Location) []time.Time {
	if p == nil || p.Results == nil {
		return nil
	}

	votes := map[int]int{}
	for _, count := range p.Results.AnswerCounts {
		if count != nil {
			votes[count.ID] = count.Count
		}
	}

	var days []time.Time
	var counts []int
	maxVotes := 0
	for _, answer := range p.Answers {
		if answer.Media == nil || answer.Media.Text == i18n.Absence {
			continue
		}
		day, ok := parseChoiceDay(answer.Media.Text, i18n, createdAt, location)
		if !ok {
			continue
		}
		n := votes[answer.AnswerID]
		days = append(days, day)
		counts = append(counts, n)
		if n > maxVotes {
			maxVotes = n
		}
	}
	if maxVotes == 0 {
		return nil
	}

	var top []time.Time
	for i, day := range days {
		if counts[i] == maxVotes {
			top = append(top, day)
		}
	}
	return top
}

// Every candidate lies between the day before the poll was posted and a year and
// a week after it. Within that range a month and day occurs at most twice, a year
// apart and on different weekdays, so the weekday tells the candidate's year apart.
func parseChoiceDay(choice string, i18n I18n, createdAt time.Time, location *time.Location) (time.Time, bool) {
	monthDay, rest, found := strings.Cut(choice, " (")
	label, closed := strings.CutSuffix(rest, ")")
	weekday := slices.Index(i18n.Weekdays, label)
	if !found || !closed || weekday < 0 {
		return time.Time{}, false
	}
	var month, day int
	if _, err := fmt.Sscanf(monthDay, "%d/%d", &month, &day); err != nil {
		return time.Time{}, false
	}
	creationDay := midnight(createdAt.In(location))
	earliest, latest := creationDay.AddDate(0, 0, -1), creationDay.AddDate(1, 0, 6)
	for year := earliest.Year(); year <= latest.Year(); year++ {
		parsed := time.Date(year, time.Month(month), day, 0, 0, 0, 0, location)
		if int(parsed.Month()) != month || parsed.Day() != day || int(parsed.Weekday()) != weekday {
			continue
		}
		if !parsed.Before(earliest) && !parsed.After(latest) {
			return parsed, true
		}
	}
	return time.Time{}, false
}

func endOfDay(day time.Time) time.Time {
	return time.Date(day.Year(), day.Month(), day.Day(), 23, 59, 59, 0, day.Location())
}

func resolveCorrectedEventTimes(confirmedDay, currentStart time.Time, currentEnd *time.Time, now time.Time) (time.Time, time.Time) {
	location := confirmedDay.Location()
	start := onDayAt(confirmedDay, currentStart.In(location))
	if start.Before(now) {
		start = now.Add(1 * time.Minute)
	}
	end := endOfDay(confirmedDay)
	if currentEnd != nil {
		end = onDayAt(confirmedDay, currentEnd.In(location))
	}
	return start, end
}
