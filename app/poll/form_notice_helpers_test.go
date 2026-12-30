package poll

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/bwmarrin/discordgo"
)

const (
	editRetryButtonPrefix  = "poll-retry:edit:"
	discordButtonComponent = 2
)

type shownButton struct {
	Type     int    `json:"type"`
	Label    string `json:"label"`
	CustomID string `json:"custom_id"`
	Disabled bool   `json:"disabled"`
}

// Decoded the way Discord hands a message back on a button press: through JSON, with every embed
// string trimmed.
func deliveredMessage(t *testing.T, content string, embeds []*discordgo.MessageEmbed, components []discordgo.MessageComponent) *discordgo.Message {
	t.Helper()
	body, err := json.Marshal(map[string]any{"id": "999999999999999991", "content": content, "embeds": embeds, "components": components})
	if err != nil {
		t.Fatalf("marshal the notice: %v", err)
	}
	var message discordgo.Message
	if err := json.Unmarshal(body, &message); err != nil {
		t.Fatalf("decode the notice %s: %v", body, err)
	}
	for _, embed := range message.Embeds {
		embed.Title = strings.TrimSpace(embed.Title)
		embed.Description = strings.TrimSpace(embed.Description)
		for _, field := range embed.Fields {
			field.Name = strings.TrimSpace(field.Name)
			field.Value = strings.TrimSpace(field.Value)
		}
	}
	return &message
}

func messageButtons(t *testing.T, components []discordgo.MessageComponent) []shownButton {
	t.Helper()
	body, err := json.Marshal(components)
	if err != nil {
		t.Fatalf("marshal the components: %v", err)
	}
	var rows []struct {
		Type       int           `json:"type"`
		Components []shownButton `json:"components"`
	}
	if err := json.Unmarshal(body, &rows); err != nil {
		t.Fatalf("decode the components %s: %v", body, err)
	}
	var buttons []shownButton
	for _, row := range rows {
		buttons = append(buttons, row.Components...)
	}
	return buttons
}

func noticeReasons(content string) []string {
	var reasons []string
	for _, line := range strings.Split(content, "\n") {
		if reason, ok := strings.CutPrefix(line, "- "); ok {
			reasons = append(reasons, reason)
		}
	}
	return reasons
}

func assertNoticeMessage(t *testing.T, message *discordgo.Message, mentions *discordgo.MessageAllowedMentions, buttonPrefix string, want []string) {
	t.Helper()
	if mentions == nil || len(mentions.Parse) != 0 || len(mentions.Users) != 0 || len(mentions.Roles) != 0 {
		t.Errorf("AllowedMentions = %+v, want no mentions", mentions)
	}
	got := noticeReasons(message.Content)
	if !slices.Equal(slices.Sorted(slices.Values(got)), slices.Sorted(slices.Values(want))) {
		t.Errorf("reasons = %q, want %q (content %q)", got, want, message.Content)
	}
	if len(message.Embeds) == 0 {
		t.Errorf("the notice lists no submitted values")
	}
	buttons := messageButtons(t, message.Components)
	if len(buttons) != 1 || buttons[0].Type != discordButtonComponent || buttons[0].Disabled || buttons[0].Label == "" ||
		!strings.HasPrefix(buttons[0].CustomID, buttonPrefix) {
		t.Errorf("buttons = %+v, want one enabled retry button", buttons)
	}
}

// Returns the notice as Discord would hand it back when its button is pressed.
func assertEditNotice(t *testing.T, fake *fakePollSession, want ...string) *discordgo.Message {
	t.Helper()
	assertDeferredEphemeral(t, fake)
	edit := fake.interactionResponseEditData
	if edit == nil || edit.Content == nil || edit.Embeds == nil || edit.Components == nil {
		t.Fatalf("response edit = %+v, want a notice", edit)
	}
	message := deliveredMessage(t, *edit.Content, *edit.Embeds, *edit.Components)
	assertNoticeMessage(t, message, edit.AllowedMentions, editRetryButtonPrefix, want)
	return message
}

func assertFollowupNotice(t *testing.T, params *discordgo.WebhookParams, want ...string) *discordgo.Message {
	t.Helper()
	if params.Flags&discordgo.MessageFlagsEphemeral == 0 {
		t.Errorf("the notice is not ephemeral")
	}
	message := deliveredMessage(t, params.Content, params.Embeds, params.Components)
	assertNoticeMessage(t, message, params.AllowedMentions, editRetryButtonPrefix, want)
	return message
}

func assertPlainEditReply(t *testing.T, fake *fakePollSession, want string) {
	t.Helper()
	assertDeferredRejection(t, fake, want)
	edit := fake.interactionResponseEditData
	if (edit.Embeds != nil && len(*edit.Embeds) > 0) || (edit.Components != nil && len(*edit.Components) > 0) {
		t.Errorf("response edit = %+v, want neither submitted values nor a retry button", edit)
	}
}

func assertNoticeWithinDiscordLimits(t *testing.T, message noticeMessage) {
	t.Helper()
	if !withinDiscordLength(message.content, discordContentMaxLength) {
		t.Errorf("content is %d UTF-16 units, over %d", utf16Length(message.content), discordContentMaxLength)
	}
	total := 0
	for _, embed := range message.embeds {
		if !withinDiscordLength(embed.Title, 256) || !withinDiscordLength(embed.Description, 4096) || len(embed.Fields) > 25 {
			t.Errorf("embed %q is over Discord's limits", embed.Title)
		}
		total += utf16Length(embed.Title) + utf16Length(embed.Description)
		for _, field := range embed.Fields {
			if field.Name == "" || field.Value == "" || !withinDiscordLength(field.Name, 256) || !withinDiscordLength(field.Value, 1024) {
				t.Errorf("field %q = %q is empty or over Discord's limits", field.Name, field.Value)
			}
			total += utf16Length(field.Name) + utf16Length(field.Value)
		}
	}
	if total > 6000 || len(message.embeds) > 10 {
		t.Errorf("embeds hold %d UTF-16 units in %d embeds, over Discord's limits", total, len(message.embeds))
	}
	for _, button := range messageButtons(t, message.components) {
		if !withinDiscordLength(button.Label, 80) || len(button.CustomID) > 100 {
			t.Errorf("button %+v is over Discord's limits", button)
		}
	}
}
