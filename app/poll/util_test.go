package poll

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"
)

func TestGetTimeZone(t *testing.T) {
	tests := []struct {
		name string
		lang discordgo.Locale
		want *time.Location
	}{
		{"japanese maps to Asia/Tokyo", discordgo.Japanese, mustLoadLocation(t, "Asia/Tokyo")},
		{"english (US) falls back to local", discordgo.EnglishUS, time.Local},
		{"unrecognized locale falls back to local", discordgo.Locale("xx-XX"), time.Local},
		{"empty locale falls back to local", discordgo.Locale(""), time.Local},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := GetTimeZone(tt.lang)
			if err != nil {
				t.Fatalf("GetTimeZone(%q) returned unexpected error: %v", tt.lang, err)
			}
			if got.String() != tt.want.String() {
				t.Errorf("GetTimeZone(%q) = %v, want %v", tt.lang, got, tt.want)
			}
		})
	}
}

func mustLoadLocation(t *testing.T, name string) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation(name)
	if err != nil {
		t.Fatalf("failed to load location %q for test setup: %v", name, err)
	}
	return loc
}

func TestGetI18n(t *testing.T) {
	enUS := I18n{
		Weekdays:                        []string{"Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"},
		Absence:                         "Absence",
		DefaultTitle:                    "Poll",
		VotingPeriod:                    "(🗳️Voting)",
		PollMessage:                     "Poll message",
		PollNotFound:                    "This message doesn't have a poll.",
		PollAlreadyEnded:                "This poll has already ended.",
		PollEndNoPermission:             "Only the poll's creator or a member with Manage Messages can end it.",
		PollEndFailed:                   "Failed to end the poll. Please try again.",
		PollEndSuccess:                  "The poll has been ended.",
		PollInvalidMessage:              "That doesn't look like a message in this channel. Use a message link or ID from this channel.",
		PollTargetNotFound:              "That poll message could not be found in this channel.",
		PollDeleteNoPermission:          "Only the poll's creator can cancel the event.",
		PollDeleteConfirm:               "Cancel the event for the poll \"%s\"? This deletes the poll message, its linked event, and the event link message.",
		PollEventDeleteConfirm:          "Cancel the event for the poll \"%s\"? This deletes the linked event and the event link message. The poll message and results will remain.",
		PollDeleteConfirmLabel:          "Delete",
		PollDeleteCancelLabel:           "Don't delete",
		PollDeleteCanceled:              "Nothing was deleted.",
		PollDeleteSuccess:               "The event has been canceled and the poll has been deleted.",
		PollEventDeleteSuccess:          "The event has been canceled. The poll message and results remain.",
		PollDeleteFailed:                "Failed to delete the poll. Please try again.",
		PollDeleteEventNotFound:         "This poll has no linked event.",
		PollDeleteEventFetchFailed:      "Failed to retrieve linked event information. Nothing was deleted. Please try again.",
		PollDeleteEventFailed:           "The linked event could not be deleted. Please delete it manually.",
		PollDeleteLinkFailed:            "The event link message could not be deleted. Please delete it manually.",
		PollEditNoPermission:            "Only the poll's creator can edit its event.",
		PollEditEventNotFound:           "This poll has no linked event.",
		PollEditEventNotScheduled:       "The linked event has already started or ended and can no longer be edited.",
		PollEditInvalidFormat:           "Enter the date as MM/DD and the times as HH:MM (24-hour).",
		PollEditInvalidRange:            "The start time must be earlier than the end time on the same day.",
		PollEditStartInPast:             "The start time must be in the future.",
		PollEditFailed:                  "Failed to update the event. Please try again.",
		PollTimeInvalidFormat:           "Enter the start and end times as HH:MM (24-hour).",
		PollTimeInvalidRange:            "The start time must be earlier than the end time.",
		PollEditSuccess:                 "The event has been updated:",
		PollEditModalTitle:              "Edit Event",
		PollEditDateLabel:               "Date (MM/DD)",
		PollEditStartTimeLabel:          "Start time (HH:MM)",
		PollEditEndTimeLabel:            "End time (HH:MM)",
		PollEditDescriptionLabel:        "Description",
		PollEditLocationLabel:           "Location (text)",
		PollEditNothingToChange:         "Specify at least one item to change.",
		PollEditLocationConflict:        "Specify either a voice channel or a text location, not both.",
		PollEditBlankText:               "The description and location cannot be only spaces.",
		PollEditLocationTooLong:         "The location must be %d characters or fewer.",
		PollEditDescriptionTooLong:      "The description must be %d characters or fewer so that the poll message link still fits.",
		PollEditEndTimeRequired:         "This event has no end time. Specify an end time to change the location to text.",
		PollEditVoiceChannelUnavailable: "Specify a voice channel in this server that both you and the bot can view and connect to.",
		PollEditVoiceChannelNoAccess:    "You can no longer view or connect to the event's voice channel. Specify a different location.",
		PollEditBotVoicePermission:      "The bot needs the View Channel and Connect permissions in the voice channel.",
		PollEditChangedDescription:      "Description",
		PollEditChangedLocation:         "Location: %s",
		PollEditChangedSchedule:         "Date and time: %s",
		PollGuildOnly:                   "This command can only be used in a server.",
		PollEventPreparing:              "Preparing the event…",
		PollCreateFailed:                "Failed to create the poll. Please try again.",
		PollEventCreateFailed:           "The poll was posted, but its event could not be created.",
	}
	japanese := I18n{
		Weekdays:                        []string{"日", "月", "火", "水", "木", "金", "土"},
		Absence:                         "欠席",
		DefaultTitle:                    "投票",
		VotingPeriod:                    "(🗳️投票期間中)",
		PollMessage:                     "投票メッセージ",
		PollNotFound:                    "このメッセージには投票がありません。",
		PollAlreadyEnded:                "この投票はすでに終了しています。",
		PollEndNoPermission:             "投票を終了できるのは投稿者か「メッセージの管理」権限を持つメンバーのみです。",
		PollEndFailed:                   "投票の終了に失敗しました。もう一度お試しください。",
		PollEndSuccess:                  "投票を終了しました。",
		PollInvalidMessage:              "このチャンネル内のメッセージとして認識できませんでした。このチャンネルのメッセージリンクかIDを指定してください。",
		PollTargetNotFound:              "このチャンネルでその投票メッセージを見つけられませんでした。",
		PollDeleteNoPermission:          "イベントを中止できるのは投票の投稿者のみです。",
		PollDeleteConfirm:               "投票「%s」のイベントを中止しますか？投票メッセージ、紐付くイベント、イベントリンクのメッセージを削除します。",
		PollEventDeleteConfirm:          "投票「%s」のイベントを中止しますか？紐付くイベントとイベントリンクのメッセージを削除します。投票メッセージと投票結果は残ります。",
		PollDeleteConfirmLabel:          "削除する",
		PollDeleteCancelLabel:           "削除しない",
		PollDeleteCanceled:              "何も削除していません。",
		PollDeleteSuccess:               "イベントを中止し、投票を削除しました。",
		PollEventDeleteSuccess:          "イベントを中止しました。投票メッセージと投票結果は残っています。",
		PollDeleteFailed:                "投票の削除に失敗しました。もう一度お試しください。",
		PollDeleteEventNotFound:         "この投票に紐付くイベントがありません。",
		PollDeleteEventFetchFailed:      "紐付くイベントの情報を取得できませんでした。何も削除されていません。もう一度お試しください。",
		PollDeleteEventFailed:           "紐付くイベントを削除できませんでした。手動で削除してください。",
		PollDeleteLinkFailed:            "イベントリンクのメッセージを削除できませんでした。手動で削除してください。",
		PollEditNoPermission:            "イベントを編集できるのは投票の投稿者のみです。",
		PollEditEventNotFound:           "この投票に紐付くイベントがありません。",
		PollEditEventNotScheduled:       "紐付くイベントはすでに開始または終了しているため、編集できません。",
		PollEditInvalidFormat:           "開催日はMM/DD、時刻はHH:MM（24時間制）の形式で入力してください。",
		PollEditInvalidRange:            "開始時刻は同じ日の終了時刻より前にしてください。",
		PollEditStartInPast:             "開始日時は現在より後にしてください。",
		PollEditFailed:                  "イベントの更新に失敗しました。もう一度お試しください。",
		PollTimeInvalidFormat:           "開始時刻・終了時刻はHH:MM（24時間制）の形式で入力してください。",
		PollTimeInvalidRange:            "開始時刻は終了時刻より前にしてください。",
		PollEditSuccess:                 "イベントを更新しました。",
		PollEditModalTitle:              "イベントを編集",
		PollEditDateLabel:               "開催日（MM/DD）",
		PollEditStartTimeLabel:          "開始時刻（HH:MM）",
		PollEditEndTimeLabel:            "終了時刻（HH:MM）",
		PollEditDescriptionLabel:        "説明",
		PollEditLocationLabel:           "開催場所（文字列）",
		PollEditNothingToChange:         "変更する項目を1つ以上指定してください。",
		PollEditLocationConflict:        "開催場所は、ボイスチャンネルと文字列のいずれか一方のみを指定してください。",
		PollEditBlankText:               "説明と開催場所に空白のみは指定できません。",
		PollEditLocationTooLong:         "開催場所は%d文字以内で入力してください。",
		PollEditDescriptionTooLong:      "投票メッセージのリンクを含めて上限に収めるため、説明は%d文字以内にしてください。",
		PollEditEndTimeRequired:         "このイベントには終了時刻がありません。開催場所を文字列に変更するには、終了時刻も指定してください。",
		PollEditVoiceChannelUnavailable: "このサーバーのボイスチャンネルのうち、あなたとBotの双方が閲覧・接続できるものを指定してください。",
		PollEditVoiceChannelNoAccess:    "イベントのボイスチャンネルを閲覧または接続できなくなりました。別の開催場所を指定してください。",
		PollEditBotVoicePermission:      "Botには、ボイスチャンネルの「チャンネルを見る」と「接続」の権限が必要です。",
		PollEditChangedDescription:      "説明",
		PollEditChangedLocation:         "開催場所: %s",
		PollEditChangedSchedule:         "日時: %s",
		PollGuildOnly:                   "このコマンドはサーバー内でのみ使用できます。",
		PollEventPreparing:              "イベントを準備しています…",
		PollCreateFailed:                "投票を作成できませんでした。もう一度お試しください。",
		PollEventCreateFailed:           "投票は投稿しましたが、イベントを作成できませんでした。",
	}

	tests := []struct {
		name string
		lang discordgo.Locale
		want I18n
	}{
		{"EnglishUS", discordgo.EnglishUS, enUS},
		{"Japanese", discordgo.Japanese, japanese},
		{"unrecognized locale falls back to EnglishUS set", discordgo.Locale("fr"), enUS},
		{"empty locale falls back to EnglishUS set", discordgo.Locale(""), enUS},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := GetI18n(tt.lang)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("GetI18n(%q) = %+v, want %+v", tt.lang, got, tt.want)
			}
		})
	}
}

func TestI18nByLocaleFieldsAreFilled(t *testing.T) {
	if _, ok := i18nByLocale[discordgo.EnglishUS]; !ok {
		t.Fatalf("i18nByLocale has no %q entry, which is the fallback locale", discordgo.EnglishUS)
	}

	for locale, i18n := range i18nByLocale {
		t.Run(string(locale), func(t *testing.T) {
			v := reflect.ValueOf(i18n)
			for i := 0; i < v.NumField(); i++ {
				checkFilled(t, v.Type().Field(i).Name, v.Field(i))
			}

			if got := len(i18n.Weekdays); got != 7 {
				t.Errorf("Weekdays has %d elements, want 7 (indexed by time.Weekday)", got)
			}
		})
	}
}

func checkFilled(t *testing.T, path string, v reflect.Value) {
	t.Helper()
	switch v.Kind() {
	case reflect.String:
		if v.String() == "" {
			t.Errorf("%s is empty", path)
		}
	case reflect.Slice:
		if v.Len() == 0 {
			t.Errorf("%s has no elements", path)
		}
		for i := 0; i < v.Len(); i++ {
			checkFilled(t, fmt.Sprintf("%s[%d]", path, i), v.Index(i))
		}
	default:
		t.Errorf("%s has kind %s, which checkFilled does not support; extend it", path, v.Kind())
	}
}

func TestTruncateRunes(t *testing.T) {
	tests := []struct {
		name   string
		s      string
		maxLen int
		want   string
	}{
		{"ascii under maxLen is unchanged", "hello", 10, "hello"},
		{"ascii exactly at maxLen is unchanged", "hello", 5, "hello"},
		{"ascii over maxLen is truncated", "hello world", 5, "hello"},
		{"empty string is unchanged", "", 5, ""},
		{"maxLen zero on non-empty string truncates to empty", "hello", 0, ""},
		{
			name:   "japanese string exactly at maxLen (rune count) is unchanged",
			s:      "こんにちは", // 5 runes, 15 bytes
			maxLen: 5,
			want:   "こんにちは",
		},
		{
			name:   "japanese string over maxLen truncates by rune count without corrupting characters",
			s:      "こんにちは世界", // 7 runes, 21 bytes
			maxLen: 5,
			want:   "こんにちは",
		},
		{
			name:   "mixed ascii+japanese truncates by rune count",
			s:      "Hi こんにちは", // 8 runes: H,i,' ',こ,ん,に,ち,は
			maxLen: 3,
			want:   "Hi ",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := truncateRunes(tt.s, tt.maxLen)
			if got != tt.want {
				t.Errorf("truncateRunes(%q, %d) = %q, want %q", tt.s, tt.maxLen, got, tt.want)
			}
			if gotRunes := len([]rune(got)); gotRunes > tt.maxLen && tt.maxLen >= 0 {
				t.Errorf("truncateRunes(%q, %d) returned %d runes, want <= %d", tt.s, tt.maxLen, gotRunes, tt.maxLen)
			}
			if !utf8ValidRunesRoundTrip(got) {
				t.Errorf("truncateRunes(%q, %d) = %q is not valid UTF-8 (character corrupted)", tt.s, tt.maxLen, got)
			}
		})
	}
}

// A byte-level cut mid-character would surface as U+FFFD here.
func utf8ValidRunesRoundTrip(s string) bool {
	return !strings.ContainsRune(s, '�')
}

func TestGetI18nPollEndMessages(t *testing.T) {
	messages := func(i18n I18n) map[string]string {
		return map[string]string{
			"PollNotFound":        i18n.PollNotFound,
			"PollAlreadyEnded":    i18n.PollAlreadyEnded,
			"PollEndNoPermission": i18n.PollEndNoPermission,
			"PollEndFailed":       i18n.PollEndFailed,
			"PollEndSuccess":      i18n.PollEndSuccess,
			"PollInvalidMessage":  i18n.PollInvalidMessage,
			"PollTargetNotFound":  i18n.PollTargetNotFound,
		}
	}

	locales := []discordgo.Locale{discordgo.EnglishUS, discordgo.Japanese, discordgo.Locale("xx-XX")}
	for _, locale := range locales {
		t.Run(string(locale), func(t *testing.T) {
			for field, message := range messages(GetI18n(locale)) {
				if message == "" {
					t.Errorf("%s is empty for locale %q", field, locale)
				}
			}
		})
	}

	english := messages(GetI18n(discordgo.EnglishUS))
	japanese := messages(GetI18n(discordgo.Japanese))
	for field, message := range japanese {
		if message == english[field] {
			t.Errorf("%s is not localized: japanese and english are both %q", field, message)
		}
	}

	fallback := messages(GetI18n(discordgo.Locale("xx-XX")))
	for field, message := range fallback {
		if message != english[field] {
			t.Errorf("%s falls back to %q, want the english %q", field, message, english[field])
		}
	}
}

func TestGetI18nPollDeleteMessages(t *testing.T) {
	messages := func(i18n I18n) map[string]string {
		return map[string]string{
			"PollDeleteNoPermission":     i18n.PollDeleteNoPermission,
			"PollDeleteConfirm":          i18n.PollDeleteConfirm,
			"PollEventDeleteConfirm":     i18n.PollEventDeleteConfirm,
			"PollDeleteConfirmLabel":     i18n.PollDeleteConfirmLabel,
			"PollDeleteCancelLabel":      i18n.PollDeleteCancelLabel,
			"PollDeleteCanceled":         i18n.PollDeleteCanceled,
			"PollDeleteSuccess":          i18n.PollDeleteSuccess,
			"PollEventDeleteSuccess":     i18n.PollEventDeleteSuccess,
			"PollDeleteFailed":           i18n.PollDeleteFailed,
			"PollDeleteEventNotFound":    i18n.PollDeleteEventNotFound,
			"PollDeleteEventFetchFailed": i18n.PollDeleteEventFetchFailed,
			"PollDeleteEventFailed":      i18n.PollDeleteEventFailed,
			"PollDeleteLinkFailed":       i18n.PollDeleteLinkFailed,
		}
	}

	locales := []discordgo.Locale{discordgo.EnglishUS, discordgo.Japanese, discordgo.Locale("xx-XX")}
	for _, locale := range locales {
		t.Run(string(locale), func(t *testing.T) {
			for field, message := range messages(GetI18n(locale)) {
				if message == "" {
					t.Errorf("%s is empty for locale %q", field, locale)
				}
			}
		})
	}

	english := messages(GetI18n(discordgo.EnglishUS))
	japanese := messages(GetI18n(discordgo.Japanese))
	for field, message := range japanese {
		if message == english[field] {
			t.Errorf("%s is not localized: japanese and english are both %q", field, message)
		}
	}

	fallback := messages(GetI18n(discordgo.Locale("xx-XX")))
	for field, message := range fallback {
		if message != english[field] {
			t.Errorf("%s falls back to %q, want the english %q", field, message, english[field])
		}
	}
}
