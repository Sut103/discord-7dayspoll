package poll

import "testing"

func TestResolveMessageID(t *testing.T) {
	const currentChannel = "111111111111111111"

	tests := []struct {
		name    string
		input   string
		want    string
		wantErr bool
	}{
		{
			name:  "a bare 19-digit ID passes through",
			input: "222222222222222222",
			want:  "222222222222222222",
		},
		{
			name:  "the shortest accepted ID (17 digits)",
			input: "12345678901234567",
			want:  "12345678901234567",
		},
		{
			name:  "the longest accepted ID (20 digits)",
			input: "12345678901234567890",
			want:  "12345678901234567890",
		},
		{
			name:  "surrounding whitespace is trimmed",
			input: "  222222222222222222  ",
			want:  "222222222222222222",
		},
		{
			name:  "a discord.com message link in this channel",
			input: "https://discord.com/channels/999999999999999999/" + currentChannel + "/222222222222222222",
			want:  "222222222222222222",
		},
		{
			name:  "a canary.discord.com link",
			input: "https://canary.discord.com/channels/999999999999999999/" + currentChannel + "/222222222222222222",
			want:  "222222222222222222",
		},
		{
			name:  "a ptb.discord.com link",
			input: "https://ptb.discord.com/channels/999999999999999999/" + currentChannel + "/222222222222222222",
			want:  "222222222222222222",
		},
		{
			name:  "a legacy discordapp.com link",
			input: "https://discordapp.com/channels/999999999999999999/" + currentChannel + "/222222222222222222",
			want:  "222222222222222222",
		},
		{
			name:    "a link with @me in place of a guild ID is rejected",
			input:   "https://discord.com/channels/@me/" + currentChannel + "/222222222222222222",
			wantErr: true,
		},
		{
			name:    "a link pointing at another channel is rejected",
			input:   "https://discord.com/channels/999999999999999999/333333333333333333/222222222222222222",
			wantErr: true,
		},
		{
			name:    "an ID that is too short is rejected",
			input:   "1234567890123456",
			wantErr: true,
		},
		{
			name:    "an ID that is too long is rejected",
			input:   "123456789012345678901",
			wantErr: true,
		},
		{
			name:    "a non-numeric string is rejected",
			input:   "not-a-message",
			wantErr: true,
		},
		{
			name:    "an empty string is rejected",
			input:   "",
			wantErr: true,
		},
		{
			name:    "a non-Discord host is rejected",
			input:   "https://example.com/channels/999999999999999999/" + currentChannel + "/222222222222222222",
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := resolveMessageID(tt.input, currentChannel)
			if tt.wantErr {
				if err == nil {
					t.Fatalf("resolveMessageID(%q) = %q, want an error", tt.input, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("resolveMessageID(%q) returned unexpected error: %v", tt.input, err)
			}
			if got != tt.want {
				t.Errorf("resolveMessageID(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}
