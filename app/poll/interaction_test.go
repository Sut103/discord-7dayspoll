package poll

import (
	"testing"

	"github.com/bwmarrin/discordgo"
)

func TestUserID(t *testing.T) {
	tests := []struct {
		name        string
		interaction *discordgo.Interaction
		want        string
	}{
		{
			name:        "guild interaction uses Member.User.ID",
			interaction: &discordgo.Interaction{Member: &discordgo.Member{User: &discordgo.User{ID: "member-1"}}},
			want:        "member-1",
		},
		{
			name:        "an interaction with only User yields empty string",
			interaction: &discordgo.Interaction{User: &discordgo.User{ID: "dm-user-1"}},
			want:        "",
		},
		{
			name: "Member is used when both are set",
			interaction: &discordgo.Interaction{
				Member: &discordgo.Member{User: &discordgo.User{ID: "member-1"}},
				User:   &discordgo.User{ID: "dm-user-1"},
			},
			want: "member-1",
		},
		{
			name: "Member without User yields empty string even when User is set",
			interaction: &discordgo.Interaction{
				Member: &discordgo.Member{},
				User:   &discordgo.User{ID: "dm-user-1"},
			},
			want: "",
		},
		{
			name:        "neither set yields empty string",
			interaction: &discordgo.Interaction{},
			want:        "",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := userID(tt.interaction); got != tt.want {
				t.Errorf("userID() = %q, want %q", got, tt.want)
			}
		})
	}
}
