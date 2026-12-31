package schedule

import (
	"testing"
	"time"
)

func TestGetDays(t *testing.T) {
	tests := []struct {
		name    string
		day     time.Time
		numDays int
		want    []time.Time
	}{
		{
			name:    "three consecutive days within a month",
			day:     time.Date(2024, time.March, 10, 9, 30, 0, 0, time.UTC),
			numDays: 3,
			want: []time.Time{
				time.Date(2024, time.March, 10, 9, 30, 0, 0, time.UTC),
				time.Date(2024, time.March, 11, 9, 30, 0, 0, time.UTC),
				time.Date(2024, time.March, 12, 9, 30, 0, 0, time.UTC),
			},
		},
		{
			name:    "spans a month boundary",
			day:     time.Date(2024, time.January, 30, 0, 0, 0, 0, time.UTC),
			numDays: 4,
			want: []time.Time{
				time.Date(2024, time.January, 30, 0, 0, 0, 0, time.UTC),
				time.Date(2024, time.January, 31, 0, 0, 0, 0, time.UTC),
				time.Date(2024, time.February, 1, 0, 0, 0, 0, time.UTC),
				time.Date(2024, time.February, 2, 0, 0, 0, 0, time.UTC),
			},
		},
		{
			name:    "single day",
			day:     time.Date(2024, time.July, 4, 12, 0, 0, 0, time.UTC),
			numDays: 1,
			want: []time.Time{
				time.Date(2024, time.July, 4, 12, 0, 0, 0, time.UTC),
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := GetDays(tt.day, tt.numDays)
			if len(got) != tt.numDays {
				t.Fatalf("GetDays returned %d days, want %d", len(got), tt.numDays)
			}
			for i := range got {
				if !got[i].Equal(tt.want[i]) {
					t.Errorf("GetDays[%d] = %v, want %v", i, got[i], tt.want[i])
				}
			}
		})
	}
}
