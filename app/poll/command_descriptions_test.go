package poll

import (
	"testing"
	"unicode/utf8"

	"github.com/bwmarrin/discordgo"
)

const (
	messageOptionDescription   = "e.g. https://discord.com/channels/... or 123456789012345678 — Poll message link or ID"
	messageOptionDescriptionJa = "例: https://discord.com/channels/... または 123456789012345678 — 投票メッセージのリンクまたはID"
	maxDescriptionLength       = 100
)

type descriptionCase struct {
	name string
	en   string
	ja   string
}

func assertDescription(t *testing.T, en string, localizations map[discordgo.Locale]string, want descriptionCase) {
	t.Helper()
	if en != want.en {
		t.Errorf("Description = %q, want %q", en, want.en)
	}
	ja := localizations[discordgo.Japanese]
	if ja != want.ja {
		t.Errorf("Japanese description = %q, want %q", ja, want.ja)
	}
	for _, s := range []string{en, ja} {
		if n := utf8.RuneCountInString(s); n > maxDescriptionLength {
			t.Errorf("description %q has %d characters, max %d", s, n, maxDescriptionLength)
		}
	}
}

func assertCommandDescriptions(t *testing.T, cmd *discordgo.ApplicationCommand, command descriptionCase, options []descriptionCase) {
	t.Helper()
	var commandLocalizations map[discordgo.Locale]string
	if cmd.DescriptionLocalizations != nil {
		commandLocalizations = *cmd.DescriptionLocalizations
	}
	assertDescription(t, cmd.Description, commandLocalizations, command)
	if len(cmd.Options) != len(options) {
		t.Fatalf("option count = %d, want %d", len(cmd.Options), len(options))
	}
	for i, want := range options {
		opt := cmd.Options[i]
		if opt.Name != want.name {
			t.Fatalf("option[%d] name = %q, want %q", i, opt.Name, want.name)
		}
		t.Run(opt.Name, func(t *testing.T) {
			assertDescription(t, opt.Description, opt.DescriptionLocalizations, want)
		})
	}
}

func TestSlashCommandDescriptions(t *testing.T) {
	messageOption := descriptionCase{"message", messageOptionDescription, messageOptionDescriptionJa}
	tests := []struct {
		name    string
		cmd     *discordgo.ApplicationCommand
		command descriptionCase
		options []descriptionCase
	}{
		{
			name:    "poll",
			cmd:     GetNativePollCommand(),
			command: descriptionCase{"poll", "Create a date poll", "日程調整の投票を作成する"},
			options: []descriptionCase{
				{"title", "e.g. Team meetup — Poll title", "例: 定例会 — 投票のタイトル"},
				{"start-date", "e.g. 08/31 — First date option", "例: 08/31 — 候補の初日"},
				{"days", "e.g. 3 — Number of date options", "例: 3 — 候補の日数"},
				{"duration", "e.g. 3 — Days the poll stays open", "例: 3 — 投票の受付日数"},
				{"start-time", "e.g. 19:00 — Event start time (default 00:00)", "例: 19:00 — イベントの開始時刻（省略時は 00:00）"},
				{"end-time", "e.g. 21:00 — Event end time (default 23:59)", "例: 21:00 — イベントの終了時刻（省略時は 23:59）"},
			},
		},
		{
			name:    "poll-end",
			cmd:     EndSlashCommand(),
			command: descriptionCase{"poll-end", "End a poll early", "投票を早期終了する"},
			options: []descriptionCase{messageOption},
		},
		{
			name:    "poll-cancel",
			cmd:     DeleteSlashCommand(),
			command: descriptionCase{"poll-cancel", "Cancel your event by deleting the poll and its event, or just the event after the poll ends", "イベントを中止する（投票の終了前は投票とイベントを、終了後はイベントのみ削除）"},
			options: []descriptionCase{messageOption},
		},
		{
			name:    "poll-edit",
			cmd:     EditSlashCommand(),
			command: descriptionCase{"poll-edit", "Change the description, location, or date and time of your poll's event", "投票のイベントの説明・開催場所・日時を変更する"},
			options: []descriptionCase{
				messageOption,
				{"description", "e.g. Bring snacks — New event description (omit to keep current)", "例: お菓子持参 — イベントの新しい説明（省略時は現在の値）"},
				{"location", "e.g. Shibuya Station — New location as text (omit to keep current)", "例: 渋谷駅 — 文字列で指定する新しい開催場所（省略時は現在の値）"},
				{"voice-channel", "e.g. General — New location as a voice channel (omit to keep current)", "例: 雑談 — ボイスチャンネルで指定する新しい開催場所（省略時は現在の値）"},
				{"date", "e.g. 08/31 — New event date (omit to keep current)", "例: 08/31 — イベントの新しい開催日（省略時は現在の値）"},
				{"start-time", "e.g. 19:00 — New start time (omit to keep current)", "例: 19:00 — 新しい開始時刻（省略時は現在の値）"},
				{"end-time", "e.g. 21:00 — New end time (omit to keep current)", "例: 21:00 — 新しい終了時刻（省略時は現在の値）"},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assertCommandDescriptions(t, tt.cmd, tt.command, tt.options)
		})
	}
}
