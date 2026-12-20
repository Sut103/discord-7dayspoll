package poll

import (
	"fmt"
	"time"

	"github.com/bwmarrin/discordgo"
)

func resolveConfirmedDay(p *discordgo.Poll, i18n I18n, eventStart time.Time, location *time.Location, now time.Time) (time.Time, bool) {
	var confirmed time.Time
	found := false
	for _, day := range topVotedDays(p, i18n, eventStart, location) {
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

func hasTiedTopDays(p *discordgo.Poll, i18n I18n, eventStart time.Time, location *time.Location) bool {
	return len(topVotedDays(p, i18n, eventStart, location)) >= 2
}

func topVotedDays(p *discordgo.Poll, i18n I18n, eventStart time.Time, location *time.Location) []time.Time {
	if p == nil || p.Results == nil {
		return nil
	}

	votes := map[int]int{}
	for _, count := range p.Results.AnswerCounts {
		if count != nil {
			votes[count.ID] = count.Count
		}
	}

	startInLocation := eventStart.In(location)
	var days []time.Time
	var counts []int
	maxVotes := 0
	for _, answer := range p.Answers {
		if answer.Media == nil || answer.Media.Text == i18n.Absence {
			continue
		}
		day, ok := parseChoiceDay(answer.Media.Text, startInLocation, location)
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

func parseChoiceDay(choice string, eventStart time.Time, location *time.Location) (time.Time, bool) {
	var month, day int
	if _, err := fmt.Sscanf(choice, "%d/%d", &month, &day); err != nil {
		return time.Time{}, false
	}
	year := eventStart.Year()
	if time.Month(month) > eventStart.Month() {
		year--
	}
	parsed := time.Date(year, time.Month(month), day, 0, 0, 0, 0, location)
	if int(parsed.Month()) != month || parsed.Day() != day {
		return time.Time{}, false
	}
	return parsed, true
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
