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
		{"english (US) is UTC", discordgo.EnglishUS, time.UTC},
		{"unrecognized locale is UTC", discordgo.Locale("xx-XX"), time.UTC},
		{"empty locale is UTC", discordgo.Locale(""), time.UTC},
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
		PollDeleteNoPermission:          "Only the poll's creator can cancel its event.",
		PollDeleteConfirm:               "Cancel the event for the poll \"%s\"? The poll message, its linked event, and the event link message will be deleted, and a cancellation notice will be posted in this channel.",
		PollEventDeleteConfirm:          "Cancel the event for the poll \"%s\"? The linked event and the event link message will be deleted, and a cancellation notice will be posted in this channel. The poll message and results will be kept.",
		PollDeleteConfirmLabel:          "Delete",
		PollDeleteCancelLabel:           "Go back",
		PollDeleteCanceled:              "Nothing was deleted.",
		PollDeleteSuccess:               "The poll has been deleted.",
		PollEventDeleteSuccess:          "The linked event has been deleted.",
		PollDeleteFailed:                "Failed to delete the poll. Please try again.",
		PollDeleteEventNotFound:         "This poll has no linked event.",
		PollDeleteEventFetchFailed:      "Failed to retrieve linked event information. Nothing was deleted. Please try again.",
		PollDeleteEventFailed:           "The linked event could not be deleted. Please delete it manually.",
		PollDeleteLinkFailed:            "The event link message could not be deleted. Please delete it manually.",
		PollCancelNoticeEventCanceled:   "%s canceled the event for the poll \"%s\" (posted %s).",
		PollCancelNoticeSomeCanceled:    "%s canceled the following events for the poll \"%s\" (posted %s):",
		PollCancelNoticeEventItem:       "- %s (%s)",
		PollCancelNoticePollWithdrawn:   "%s withdrew the poll \"%s\" (posted %s).",
		PollCancelNoticeAlsoWithdrawn:   "The poll has been withdrawn as well.",
		PollCancelNoticePollKept:        "The poll message and its results remain: %s",
		PollCancelNoticeFailed:          "The announcement could not be posted in this channel.",
		PollScheduleNotice:              "Based on the poll results, \"%s\" has been scheduled for %s.",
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
		PollEditDateDescription:         "e.g. 08/31",
		PollEditStartTimeLabel:          "Start time (HH:MM)",
		PollEditStartTimeDescription:    "24-hour, e.g. 19:00",
		PollEditEndTimeLabel:            "End time (HH:MM)",
		PollEditEndTimeDescription:      "24-hour, e.g. 21:00",
		PollEditDescriptionLabel:        "Description",
		PollEditVoiceChannelLabel:       "Location (voice channel)",
		PollEditVoiceChannelHint:        "To set or change a text location, use /poll-edit.",
		PollEditVoiceChannelCurrentText: "Current text location: %s (change it with /poll-edit)",
		PollEditFormOutdated:            "This form is out of date. Open Edit Event again to edit the event.",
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
		PollCreateModalTitle:            "Create Poll",
		PollCreateTitleLabel:            "Poll title",
		PollCreateTitleDescription:      "Up to 300 characters. Leave blank for the default title.",
		PollCreateTitlePlaceholder:      "e.g. Team meetup",
		PollCreateDateLabel:             "First date option (MM/DD)",
		PollCreateDateDescription:       "Leave blank for today. A date already past this year means next year.",
		PollCreateDatePlaceholder:       "e.g. 08/31",
		PollCreateDaysLabel:             "Number of date options",
		PollCreateDaysDescription:       "2 to 7. Leave blank for 7.",
		PollCreateDaysPlaceholder:       "e.g. 3",
		PollCreateDurationLabel:         "Days the poll stays open",
		PollCreateDurationDescription:   "1 to 32. Leave blank for 3.",
		PollCreateDurationPlaceholder:   "e.g. 3",
		PollCreateTimeLabel:             "Event start and end time (HH:MM-HH:MM)",
		PollCreateTimeDescription:       "24-hour. Omit a side for 00:00 or 23:59, e.g. 19:00- or -21:00.",
		PollCreateTimePlaceholder:       "e.g. 19:00-21:00",
		PollCreateTitleInvalid:          "Poll title: enter %d characters or fewer.",
		PollCreateDateInvalid:           "First date option: enter a date that exists as MM/DD, e.g. 08/31. 02/29 that has passed this year cannot be used.",
		PollCreateDaysInvalid:           "Number of date options: enter a whole number from 2 to 7, e.g. 3.",
		PollCreateDurationInvalid:       "Days the poll stays open: enter a whole number from 1 to 32, e.g. 3.",
		PollCreateTimeInvalidFormat:     "Event start and end time: enter HH:MM-HH:MM in 24-hour time, e.g. 19:00-21:00, 19:00-, or -21:00.",
		PollCreateTimeInvalidRange:      "Event start and end time: the start time must be earlier than the end time on the same day, e.g. 19:00-21:00 (HH:MM-HH:MM).",
		PollCreateNotCreated:            "The poll was not created:",
		PollEditNotUpdated:              "The event was not updated:",
		PollEditDateInvalid:             "Date: enter a date from today on that exists, as MM/DD (e.g. 08/31).",
		PollEditStartTimeInvalid:        "Start time: enter a 24-hour time as HH:MM (e.g. 19:00).",
		PollEditEndTimeInvalid:          "End time: enter a 24-hour time as HH:MM (e.g. 21:00).",
		PollEditVoiceChannelReselect:    "Select the voice channel again. To set or change a text location, use /poll-edit.",
		PollFormRetryHint:               "Use the button below to reopen the form with your input, fix it, and submit again.",
		PollFormRetryButton:             "Reopen form",
		PollFormValuesHeading:           "Your input",
		PollFormEmptyValue:              "(empty)",
		PollFormRestoreFailed:           "Your input could not be restored. Open the form again from the message menu.",
		PollFormNoticeSubmitted:         "This input has been submitted.",
		PollFormNoticeSuperseded:        "Your latest input is in the newer message.",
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
		PollDeleteConfirm:               "投票「%s」のイベントを中止しますか？投票メッセージ、紐付くイベント、イベントリンクのメッセージを削除し、このチャンネルに中止を告知します。",
		PollEventDeleteConfirm:          "投票「%s」のイベントを中止しますか？紐付くイベントとイベントリンクのメッセージを削除し、このチャンネルに中止を告知します。投票メッセージと投票結果は残ります。",
		PollDeleteConfirmLabel:          "削除する",
		PollDeleteCancelLabel:           "取りやめる",
		PollDeleteCanceled:              "何も削除せずに取りやめました。",
		PollDeleteSuccess:               "投票を削除しました。",
		PollEventDeleteSuccess:          "紐付くイベントを削除しました。",
		PollDeleteFailed:                "投票の削除に失敗しました。もう一度お試しください。",
		PollDeleteEventNotFound:         "この投票に紐付くイベントがありません。",
		PollDeleteEventFetchFailed:      "紐付くイベントの情報を取得できませんでした。何も削除されていません。もう一度お試しください。",
		PollDeleteEventFailed:           "紐付くイベントを削除できませんでした。手動で削除してください。",
		PollDeleteLinkFailed:            "イベントリンクのメッセージを削除できませんでした。手動で削除してください。",
		PollCancelNoticeEventCanceled:   "%s さんが投票「%s」（%s 投稿）のイベントを中止しました。",
		PollCancelNoticeSomeCanceled:    "%s さんが投票「%s」（%s 投稿）に紐付くイベントのうち、次のイベントを中止しました。",
		PollCancelNoticeEventItem:       "- %s（%s）",
		PollCancelNoticePollWithdrawn:   "%s さんが投票「%s」（%s 投稿）を取り下げました。",
		PollCancelNoticeAlsoWithdrawn:   "投票も取り下げられました。",
		PollCancelNoticePollKept:        "投票メッセージと投票結果は残ります: %s",
		PollCancelNoticeFailed:          "このチャンネルに告知を投稿できませんでした。",
		PollScheduleNotice:              "投票の結果、「%s」を%sに設定しました。",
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
		PollEditDateLabel:               "日付（MM/DD）",
		PollEditDateDescription:         "例: 08/31",
		PollEditStartTimeLabel:          "開始時刻（HH:MM）",
		PollEditStartTimeDescription:    "24時間制。例: 19:00",
		PollEditEndTimeLabel:            "終了時刻（HH:MM）",
		PollEditEndTimeDescription:      "24時間制。例: 21:00",
		PollEditDescriptionLabel:        "説明",
		PollEditVoiceChannelLabel:       "開催場所（ボイスチャンネル）",
		PollEditVoiceChannelHint:        "文字列の開催場所は /poll-edit で指定・変更できます。",
		PollEditVoiceChannelCurrentText: "現在の文字列の開催場所: %s（/poll-edit で変更できます）",
		PollEditFormOutdated:            "このフォームは古い形式です。もう一度「イベントを編集」を開いてください。",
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
		PollCreateModalTitle:            "投票を作成",
		PollCreateTitleLabel:            "投票のタイトル",
		PollCreateTitleDescription:      "300文字以内。省略時は既定のタイトル",
		PollCreateTitlePlaceholder:      "例: 定例会",
		PollCreateDateLabel:             "候補の初日（MM/DD）",
		PollCreateDateDescription:       "省略時は今日。今年すでに過ぎた日付は来年として扱います",
		PollCreateDatePlaceholder:       "例: 08/31",
		PollCreateDaysLabel:             "候補の日数",
		PollCreateDaysDescription:       "2〜7。省略時は7",
		PollCreateDaysPlaceholder:       "例: 3",
		PollCreateDurationLabel:         "投票の受付日数",
		PollCreateDurationDescription:   "1〜32。省略時は3",
		PollCreateDurationPlaceholder:   "例: 3",
		PollCreateTimeLabel:             "イベントの開始・終了時刻（HH:MM-HH:MM）",
		PollCreateTimeDescription:       "24時間制。片側の省略時は 00:00 または 23:59（例: 19:00-、-21:00）",
		PollCreateTimePlaceholder:       "例: 19:00-21:00",
		PollCreateTitleInvalid:          "投票のタイトルは%d文字以内で入力してください。",
		PollCreateDateInvalid:           "候補の初日は、存在する日付をMM/DD（例: 08/31）の形式で入力してください。今年すでに過ぎた02/29は指定できません。",
		PollCreateDaysInvalid:           "候補の日数は、2〜7の半角数字（例: 3）で入力してください。",
		PollCreateDurationInvalid:       "投票の受付日数は、1〜32の半角数字（例: 3）で入力してください。",
		PollCreateTimeInvalidFormat:     "イベントの開始・終了時刻は、24時間制のHH:MM-HH:MM（例: 19:00-21:00、19:00-、-21:00）の形式で入力してください。",
		PollCreateTimeInvalidRange:      "イベントの開始・終了時刻は、開始時刻を同じ日の終了時刻より前にしてください（HH:MM-HH:MM。例: 19:00-21:00）。",
		PollCreateNotCreated:            "投票は作成していません。",
		PollEditNotUpdated:              "イベントは更新していません。",
		PollEditDateInvalid:             "日付: 本日以降の実在する日付を、MM/DD（例: 08/31）の形式で入力してください。",
		PollEditStartTimeInvalid:        "開始時刻: 24時間制のHH:MM（例: 19:00）の形式で入力してください。",
		PollEditEndTimeInvalid:          "終了時刻: 24時間制のHH:MM（例: 21:00）の形式で入力してください。",
		PollEditVoiceChannelReselect:    "ボイスチャンネルを選択し直してください。文字列の開催場所は /poll-edit で指定・変更できます。",
		PollFormRetryHint:               "下のボタンからフォームを開き直すと、入力した内容を修正して再送信できます。",
		PollFormRetryButton:             "フォームを開き直す",
		PollFormValuesHeading:           "送信した入力内容",
		PollFormEmptyValue:              "（未入力）",
		PollFormRestoreFailed:           "入力内容を復元できませんでした。メッセージメニューからフォームを開き直してください。",
		PollFormNoticeSubmitted:         "この入力内容は送信済みです。",
		PollFormNoticeSuperseded:        "最新の入力内容は、新しいメッセージに表示しています。",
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

func TestGetI18nPollDeleteMessages_DoNotNameLegacyCommands(t *testing.T) {
	legacy := []string{"Delete Poll or Event", "poll-delete", "投票またはイベントを削除"}
	for _, locale := range []discordgo.Locale{discordgo.EnglishUS, discordgo.Japanese} {
		i18n := GetI18n(locale)
		messages := map[string]string{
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
		for field, message := range messages {
			for _, name := range legacy {
				if strings.Contains(message, name) {
					t.Errorf("%s (%s) = %q, want no mention of the legacy name %q", field, locale, message, name)
				}
			}
		}
	}
}

func TestGetI18nPollDeleteCancelLabel_AvoidsTheCommandNameWord(t *testing.T) {
	tests := []struct {
		locale discordgo.Locale
		word   string
	}{
		{discordgo.EnglishUS, "Cancel"},
		{discordgo.Japanese, "中止"},
	}
	for _, tt := range tests {
		label := GetI18n(tt.locale).PollDeleteCancelLabel
		if strings.Contains(label, tt.word) {
			t.Errorf("PollDeleteCancelLabel (%s) = %q, want it to avoid %q", tt.locale, label, tt.word)
		}
	}
}
