package schedule

import (
	"testing"
	"time"
)

func mustLoadLocation(t *testing.T, name string) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation(name)
	if err != nil {
		t.Fatalf("failed to load location %q for test setup: %v", name, err)
	}
	return loc
}

func TestFinalCandidateDay(t *testing.T) {
	tests := []struct {
		name    string
		start   time.Time
		numDays int
		want    time.Time
	}{
		{
			name:    "multi-day range midnight of last day",
			start:   time.Date(2024, time.March, 1, 15, 30, 0, 0, time.UTC),
			numDays: 5,
			want:    time.Date(2024, time.March, 5, 0, 0, 0, 0, time.UTC),
		},
		{
			name:    "single day midnight of that same day",
			start:   time.Date(2024, time.March, 1, 15, 30, 0, 0, time.UTC),
			numDays: 1,
			want:    time.Date(2024, time.March, 1, 0, 0, 0, 0, time.UTC),
		},
		{
			name:    "range spanning a month boundary",
			start:   time.Date(2024, time.January, 30, 8, 0, 0, 0, time.UTC),
			numDays: 3,
			want:    time.Date(2024, time.February, 1, 0, 0, 0, 0, time.UTC),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := FinalCandidateDay(tt.start, tt.numDays)
			if !got.Equal(tt.want) {
				t.Errorf("FinalCandidateDay = %v, want %v", got, tt.want)
			}
			if got.Location().String() != tt.start.Location().String() {
				t.Errorf("FinalCandidateDay location = %v, want %v", got.Location(), tt.start.Location())
			}
		})
	}
}

func TestResolveEventStartTime(t *testing.T) {
	tests := []struct {
		name    string
		start   time.Time
		numDays int
		now     time.Time
		want    time.Time
	}{
		{
			name:    "midnight still in the future is used as-is",
			start:   time.Date(2024, time.June, 20, 8, 0, 0, 0, time.UTC),
			numDays: 1,
			now:     time.Date(2024, time.June, 15, 12, 0, 0, 0, time.UTC),
			want:    time.Date(2024, time.June, 20, 0, 0, 0, 0, time.UTC),
		},
		{
			name:    "midnight already passed is bumped to now+1 minute",
			start:   time.Date(2024, time.June, 1, 8, 0, 0, 0, time.UTC),
			numDays: 3, // final candidate day June 3, well before now (June 15)
			now:     time.Date(2024, time.June, 15, 12, 0, 0, 0, time.UTC),
			want:    time.Date(2024, time.June, 15, 12, 1, 0, 0, time.UTC),
		},
		{
			name:    "midnight exactly equal to now is not bumped (strict Before check)",
			start:   time.Date(2024, time.June, 10, 5, 0, 0, 0, time.UTC),
			numDays: 1, // final candidate day midnight == 2024-06-10T00:00:00Z
			now:     time.Date(2024, time.June, 10, 0, 0, 0, 0, time.UTC),
			want:    time.Date(2024, time.June, 10, 0, 0, 0, 0, time.UTC),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ResolveEventStartTime(FinalCandidateDay(tt.start, tt.numDays), tt.now)
			if !got.Equal(tt.want) {
				t.Errorf("ResolveEventStartTime = %v, want %v", got, tt.want)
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
			start, end := ResolveCorrectedEventTimes(confirmed, tt.currentStart, tt.currentEnd, tt.now)
			if !start.Equal(tt.wantStart) {
				t.Errorf("start = %v, want %v", start, tt.wantStart)
			}
			if !end.Equal(tt.wantEnd) {
				t.Errorf("end = %v, want %v", end, tt.wantEnd)
			}
		})
	}
}
