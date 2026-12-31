package poll

import (
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"
)

func TestPollCreatorID(t *testing.T) {
	tests := []struct {
		name    string
		message *discordgo.Message
		want    string
	}{
		{
			name: "InteractionMetadata.User is the poll creator",
			message: &discordgo.Message{
				InteractionMetadata: &discordgo.MessageInteractionMetadata{User: &discordgo.User{ID: "creator-1"}},
			},
			want: "creator-1",
		},
		{
			name:    "missing InteractionMetadata yields empty string",
			message: &discordgo.Message{},
			want:    "",
		},
		{
			name: "InteractionMetadata without User yields empty string",
			message: &discordgo.Message{
				InteractionMetadata: &discordgo.MessageInteractionMetadata{},
			},
			want: "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := pollCreatorID(tt.message); got != tt.want {
				t.Errorf("pollCreatorID() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestIsFinalized(t *testing.T) {
	now := time.Date(2025, time.September, 1, 12, 0, 0, 0, time.UTC)
	past := now.Add(-1 * time.Hour)
	justPast := now.Add(-time.Nanosecond)
	exact := now
	future := now.Add(1 * time.Hour)

	tests := []struct {
		name string
		poll *discordgo.Poll
		want bool
	}{
		{
			name: "Results.Finalized is the primary signal",
			poll: &discordgo.Poll{Results: &discordgo.PollResults{Finalized: true}, Expiry: &future},
			want: true,
		},
		{
			name: "a passed Expiry is the fallback when Results is nil",
			poll: &discordgo.Poll{Expiry: &past},
			want: true,
		},
		{
			name: "an Expiry just before now counts as finalized",
			poll: &discordgo.Poll{Expiry: &justPast},
			want: true,
		},
		{
			name: "an Expiry equal to now means still running",
			poll: &discordgo.Poll{Expiry: &exact},
			want: false,
		},
		{
			name: "a future Expiry with no Results means still running",
			poll: &discordgo.Poll{Expiry: &future},
			want: false,
		},
		{
			name: "neither Results nor Expiry means still running",
			poll: &discordgo.Poll{},
			want: false,
		},
		{
			name: "a passed Expiry still counts when Results says not finalized",
			poll: &discordgo.Poll{Results: &discordgo.PollResults{Finalized: false}, Expiry: &past},
			want: true,
		},
		{
			name: "not finalized and Expiry equal to now means still running",
			poll: &discordgo.Poll{Results: &discordgo.PollResults{Finalized: false}, Expiry: &exact},
			want: false,
		},
		{
			name: "not finalized and not expired means still running",
			poll: &discordgo.Poll{Results: &discordgo.PollResults{Finalized: false}, Expiry: &future},
			want: false,
		},
		{
			name: "a nil poll is not finalized (callers guard for its absence separately)",
			poll: nil,
			want: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := isFinalized(tt.poll, now); got != tt.want {
				t.Errorf("isFinalized() = %v, want %v", got, tt.want)
			}
		})
	}
}
