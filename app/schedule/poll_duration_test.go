package schedule

import (
	"testing"
	"time"
)

func TestClampPollDurationToEvent(t *testing.T) {
	now := time.Date(2024, time.June, 15, 0, 0, 0, 0, time.UTC)

	tests := []struct {
		name          string
		durationHours int
		eventStart    time.Time
		want          int
	}{
		{
			name:          "plenty of remaining time: duration unchanged",
			durationHours: 24,
			eventStart:    now.Add(100 * time.Hour),
			want:          24,
		},
		{
			name:          "insufficient remaining time: floored to remaining whole hours",
			durationHours: 24,
			eventStart:    now.Add(5 * time.Hour),
			want:          5,
		},
		{
			name:          "fractional remaining hours truncate toward zero (floor)",
			durationHours: 24,
			eventStart:    now.Add(2*time.Hour + 30*time.Minute),
			want:          2,
		},
		{
			name:          "eventStart already in the past: floors at minPollDurationHours, not 0 or negative",
			durationHours: 24,
			eventStart:    now.Add(-10 * time.Hour),
			want:          1,
		},
		{
			name:          "eventStart exactly now: floors at minPollDurationHours",
			durationHours: 24,
			eventStart:    now,
			want:          1,
		},
		{
			name:          "duration already below remaining time is left untouched",
			durationHours: 3,
			eventStart:    now.Add(1000 * time.Hour),
			want:          3,
		},
		{
			name:          "duration exactly equal to remaining time is left untouched",
			durationHours: 10,
			eventStart:    now.Add(10 * time.Hour),
			want:          10,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ClampPollDurationToEvent(tt.durationHours, tt.eventStart, now)
			if got != tt.want {
				t.Errorf("ClampPollDurationToEvent(%d, %v, %v) = %d, want %d", tt.durationHours, tt.eventStart, now, got, tt.want)
			}
			if got < minPollDurationHours {
				t.Errorf("ClampPollDurationToEvent returned %d, which is below minPollDurationHours (%d)", got, minPollDurationHours)
			}
		})
	}
}
