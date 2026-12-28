package poll

import (
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"
)

func TestParseVotingEventTitle(t *testing.T) {
	tokyo := mustLoadLocation(t, "Asia/Tokyo")
	tests := []struct {
		name      string
		eventName string
		wantOK    bool
		wantTitle string
		wantI18n  I18n
		wantTZ    *time.Location
	}{
		{"english prefix", "(🗳️Voting)Team dinner", true, "Team dinner", GetI18n(discordgo.EnglishUS), time.UTC},
		{"japanese prefix", "(🗳️投票期間中)懇親会", true, "懇親会", GetI18n(discordgo.Japanese), tokyo},
		{"prefix only leaves empty title", "(🗳️投票期間中)", true, "", GetI18n(discordgo.Japanese), tokyo},
		{"no prefix", "Team dinner", false, "", I18n{}, nil},
		{"prefix in the middle", "Team (🗳️Voting)dinner", false, "", I18n{}, nil},
		{"empty name", "", false, "", I18n{}, nil},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok, err := parseVotingEventTitle(tt.eventName)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if ok != tt.wantOK {
				t.Fatalf("ok = %v, want %v", ok, tt.wantOK)
			}
			if !ok {
				return
			}
			if got.Title != tt.wantTitle {
				t.Errorf("Title = %q, want %q", got.Title, tt.wantTitle)
			}
			if got.I18n.VotingPeriod != tt.wantI18n.VotingPeriod {
				t.Errorf("I18n.VotingPeriod = %q, want %q", got.I18n.VotingPeriod, tt.wantI18n.VotingPeriod)
			}
			if got.Location.String() != tt.wantTZ.String() {
				t.Errorf("Location = %v, want %v", got.Location, tt.wantTZ)
			}
		})
	}
}
