package poll

import (
	"testing"

	"github.com/bwmarrin/discordgo"
)

// Calls go through pollSession, not the fake, so the interface itself must expose these.
func TestPollSessionExposesPollEndMethods(t *testing.T) {
	wantMessage := &discordgo.Message{ID: "message-1"}
	fake := &fakePollSession{
		pollExpireResult:              wantMessage,
		channelMessageResult:          wantMessage,
		channelMessagesResult:         []*discordgo.Message{wantMessage},
		interactionResponseEditResult: wantMessage,
	}
	var session pollSession = fake
	interaction := &discordgo.Interaction{}

	if got, err := session.PollExpire("channel-1", "message-1"); err != nil || got != wantMessage {
		t.Fatalf("PollExpire() = (%v, %v), want (%v, nil)", got, err, wantMessage)
	}
	if fake.pollExpireChannelID != "channel-1" || fake.pollExpireMessageID != "message-1" {
		t.Errorf("PollExpire recorded (%q, %q), want (%q, %q)", fake.pollExpireChannelID, fake.pollExpireMessageID, "channel-1", "message-1")
	}

	if got, err := session.ChannelMessage("channel-1", "message-1"); err != nil || got != wantMessage {
		t.Fatalf("ChannelMessage() = (%v, %v), want (%v, nil)", got, err, wantMessage)
	}
	if fake.channelMessageChannelID != "channel-1" || fake.channelMessageMessageID != "message-1" {
		t.Errorf("ChannelMessage recorded (%q, %q), want (%q, %q)", fake.channelMessageChannelID, fake.channelMessageMessageID, "channel-1", "message-1")
	}

	if got, err := session.ChannelMessages("channel-1", 100, "", "", ""); err != nil || len(got) != 1 {
		t.Fatalf("ChannelMessages() = (%v, %v), want 1 message and no error", got, err)
	}
	if fake.channelMessagesChannelID != "channel-1" || fake.channelMessagesLimit != 100 {
		t.Errorf("ChannelMessages recorded (%q, %d), want (%q, %d)", fake.channelMessagesChannelID, fake.channelMessagesLimit, "channel-1", 100)
	}

	content := "edited"
	if got, err := session.InteractionResponseEdit(interaction, &discordgo.WebhookEdit{Content: &content}); err != nil || got != wantMessage {
		t.Fatalf("InteractionResponseEdit() = (%v, %v), want (%v, nil)", got, err, wantMessage)
	}
	if fake.interactionResponseEditData == nil || fake.interactionResponseEditData.Content == nil || *fake.interactionResponseEditData.Content != content {
		t.Errorf("InteractionResponseEdit recorded %+v, want Content %q", fake.interactionResponseEditData, content)
	}

	wantCalls := []string{"PollExpire", "ChannelMessage", "ChannelMessages", "InteractionResponseEdit"}
	if len(fake.calls) != len(wantCalls) {
		t.Fatalf("calls = %v, want %v", fake.calls, wantCalls)
	}
	for i, want := range wantCalls {
		if fake.calls[i] != want {
			t.Fatalf("calls = %v, want %v", fake.calls, wantCalls)
		}
	}
}

func TestHasManageMessages(t *testing.T) {
	tests := []struct {
		name        string
		interaction *discordgo.Interaction
		want        bool
	}{
		{
			name: "member with the Manage Messages bit",
			interaction: &discordgo.Interaction{
				Member: &discordgo.Member{Permissions: discordgo.PermissionManageMessages},
			},
			want: true,
		},
		{
			name: "member with Manage Messages among other permissions",
			interaction: &discordgo.Interaction{
				Member: &discordgo.Member{Permissions: discordgo.PermissionManageMessages | discordgo.PermissionSendMessages},
			},
			want: true,
		},
		{
			name: "member without the bit",
			interaction: &discordgo.Interaction{
				Member: &discordgo.Member{Permissions: discordgo.PermissionSendMessages},
			},
			want: false,
		},
		{
			name:        "no Member, so never true",
			interaction: &discordgo.Interaction{User: &discordgo.User{ID: "dm-user-1"}},
			want:        false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := hasManageMessages(tt.interaction); got != tt.want {
				t.Errorf("hasManageMessages() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestCanEndPoll(t *testing.T) {
	pollByCreator := &discordgo.Message{
		InteractionMetadata: &discordgo.MessageInteractionMetadata{User: &discordgo.User{ID: "creator-1"}},
	}

	tests := []struct {
		name        string
		interaction *discordgo.Interaction
		message     *discordgo.Message
		want        bool
	}{
		{
			name: "the poll's creator can end it without any permission",
			interaction: &discordgo.Interaction{
				Member: &discordgo.Member{User: &discordgo.User{ID: "creator-1"}},
			},
			message: pollByCreator,
			want:    true,
		},
		{
			name: "a member with Manage Messages can end someone else's poll",
			interaction: &discordgo.Interaction{
				Member: &discordgo.Member{
					User:        &discordgo.User{ID: "moderator-1"},
					Permissions: discordgo.PermissionManageMessages,
				},
			},
			message: pollByCreator,
			want:    true,
		},
		{
			name: "a member who is neither cannot end it",
			interaction: &discordgo.Interaction{
				Member: &discordgo.Member{
					User:        &discordgo.User{ID: "bystander-1"},
					Permissions: discordgo.PermissionSendMessages,
				},
			},
			message: pollByCreator,
			want:    false,
		},
		{
			name:        "the creator identified only by User cannot end it",
			interaction: &discordgo.Interaction{User: &discordgo.User{ID: "creator-1"}},
			message:     pollByCreator,
			want:        false,
		},
		{
			name:        "an unidentifiable invoker can never end a poll",
			interaction: &discordgo.Interaction{},
			message:     pollByCreator,
			want:        false,
		},
		{
			name: "an unknown creator does not match an unidentifiable invoker",
			interaction: &discordgo.Interaction{
				Member: &discordgo.Member{User: &discordgo.User{ID: "bystander-1"}},
			},
			message: &discordgo.Message{},
			want:    false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := canEndPoll(tt.interaction, tt.message); got != tt.want {
				t.Errorf("canEndPoll() = %v, want %v", got, tt.want)
			}
		})
	}
}
