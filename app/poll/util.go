package poll

import (
	"time"

	"github.com/bwmarrin/discordgo"
)

type I18n struct {
	Weekdays                   []string
	Absence                    string
	DefaultTitle               string
	VotingPeriod               string
	PollMessage                string
	PollLinkNotice             string
	PollNotFound               string
	PollAlreadyEnded           string
	PollEndNoPermission        string
	PollEndFailed              string
	PollEndSuccess             string
	PollInvalidMessage         string
	PollTargetNotFound         string
	PollDeleteNoPermission     string
	PollDeleteConfirm          string
	PollEventDeleteConfirm     string
	PollDeleteConfirmLabel     string
	PollDeleteCancelLabel      string
	PollDeleteCanceled         string
	PollDeleteSuccess          string
	PollEventDeleteSuccess     string
	PollDeleteFailed           string
	PollDeleteEventNotFound    string
	PollDeleteEventFetchFailed string
	PollDeleteEventFailed      string
	PollDeleteLinkFailed       string
	PollEditNoPermission       string
	PollEditEventNotFound      string
	PollEditEventNotScheduled  string
	PollEditInvalidFormat      string
	PollEditInvalidRange       string
	PollEditStartInPast        string
	PollEditFailed             string
	PollTimeInvalidFormat      string
	PollTimeInvalidRange       string
	PollEditSuccess            string
	PollEditModalTitle         string
	PollEditDateLabel          string
	PollEditStartTimeLabel     string
	PollEditEndTimeLabel       string
	PollGuildOnly              string
	PollEventPreparing         string
	PollCreateFailed           string
	PollEventCreateFailed      string
}

var i18nByLocale = map[discordgo.Locale]I18n{
	discordgo.EnglishUS: {
		Weekdays:                   []string{"Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"},
		Absence:                    "Absence",
		DefaultTitle:               "Poll",
		VotingPeriod:               "(🗳️Voting)",
		PollMessage:                "Poll message",
		PollLinkNotice:             "⚠️ Keep the poll message link above as is. If it is removed or changed, the bot can no longer edit, delete, or auto-update this event.",
		PollNotFound:               "This message doesn't have a poll.",
		PollAlreadyEnded:           "This poll has already ended.",
		PollEndNoPermission:        "Only the poll's creator or a member with Manage Messages can end it.",
		PollEndFailed:              "Failed to end the poll. Please try again.",
		PollEndSuccess:             "The poll has been ended.",
		PollInvalidMessage:         "That doesn't look like a message in this channel. Use a message link or ID from this channel.",
		PollTargetNotFound:         "That poll message could not be found in this channel.",
		PollDeleteNoPermission:     "Only the poll's creator can delete the poll or its event.",
		PollDeleteConfirm:          "Delete the poll \"%s\"? Its linked event and event link message will also be deleted.",
		PollEventDeleteConfirm:     "Delete the linked event for the poll \"%s\"? Its event link message will also be deleted. The poll message and results will remain.",
		PollDeleteConfirmLabel:     "Delete",
		PollDeleteCancelLabel:      "Cancel",
		PollDeleteCanceled:         "Deletion canceled.",
		PollDeleteSuccess:          "The poll has been deleted.",
		PollEventDeleteSuccess:     "The linked event has been deleted.",
		PollDeleteFailed:           "Failed to delete the poll. Please try again.",
		PollDeleteEventNotFound:    "This poll has no linked event.",
		PollDeleteEventFetchFailed: "Failed to retrieve linked event information. Nothing was deleted. Please try again.",
		PollDeleteEventFailed:      "The linked event could not be deleted. Please delete it manually.",
		PollDeleteLinkFailed:       "The event link message could not be deleted. Please delete it manually.",
		PollEditNoPermission:       "Only the poll's creator can edit its event.",
		PollEditEventNotFound:      "This poll has no linked event.",
		PollEditEventNotScheduled:  "The linked event has already started or ended and can no longer be edited.",
		PollEditInvalidFormat:      "Enter the date as MM/DD and the times as HH:MM (24-hour).",
		PollEditInvalidRange:       "The start time must be earlier than the end time on the same day.",
		PollEditStartInPast:        "The start time must be in the future.",
		PollEditFailed:             "Failed to update the event. Please try again.",
		PollTimeInvalidFormat:      "Enter the start and end times as HH:MM (24-hour).",
		PollTimeInvalidRange:       "The start time must be earlier than the end time.",
		PollEditSuccess:            "The event has been rescheduled to %s.",
		PollEditModalTitle:         "Edit Event",
		PollEditDateLabel:          "Date (MM/DD)",
		PollEditStartTimeLabel:     "Start time (HH:MM)",
		PollEditEndTimeLabel:       "End time (HH:MM)",
		PollGuildOnly:              "This command can only be used in a server.",
		PollEventPreparing:         "Preparing the event…",
		PollCreateFailed:           "Failed to create the poll. Please try again.",
		PollEventCreateFailed:      "The poll was posted, but its event could not be created.",
	},
	discordgo.Japanese: {
		Weekdays:                   []string{"日", "月", "火", "水", "木", "金", "土"},
		Absence:                    "欠席",
		DefaultTitle:               "投票",
		VotingPeriod:               "(🗳️投票期間中)",
		PollMessage:                "投票メッセージ",
		PollLinkNotice:             "⚠️ 上の投票メッセージのリンクは削除・変更しないでください。削除・変更すると、Botがこのイベントを編集・削除・自動修正できなくなります。",
		PollNotFound:               "このメッセージには投票がありません。",
		PollAlreadyEnded:           "この投票はすでに終了しています。",
		PollEndNoPermission:        "投票を終了できるのは投稿者か「メッセージの管理」権限を持つメンバーのみです。",
		PollEndFailed:              "投票の終了に失敗しました。もう一度お試しください。",
		PollEndSuccess:             "投票を終了しました。",
		PollInvalidMessage:         "このチャンネル内のメッセージとして認識できませんでした。このチャンネルのメッセージリンクかIDを指定してください。",
		PollTargetNotFound:         "このチャンネルでその投票メッセージを見つけられませんでした。",
		PollDeleteNoPermission:     "投票またはイベントを削除できるのは投票の投稿者のみです。",
		PollDeleteConfirm:          "投票「%s」を削除しますか？紐付くイベントとイベントリンクのメッセージも削除されます。",
		PollEventDeleteConfirm:     "投票「%s」に紐付くイベントを削除しますか？イベントリンクのメッセージも削除されます。投票メッセージと投票結果は残ります。",
		PollDeleteConfirmLabel:     "削除する",
		PollDeleteCancelLabel:      "キャンセル",
		PollDeleteCanceled:         "削除をキャンセルしました。",
		PollDeleteSuccess:          "投票を削除しました。",
		PollEventDeleteSuccess:     "紐付くイベントを削除しました。",
		PollDeleteFailed:           "投票の削除に失敗しました。もう一度お試しください。",
		PollDeleteEventNotFound:    "この投票に紐付くイベントがありません。",
		PollDeleteEventFetchFailed: "紐付くイベントの情報を取得できませんでした。何も削除されていません。もう一度お試しください。",
		PollDeleteEventFailed:      "紐付くイベントを削除できませんでした。手動で削除してください。",
		PollDeleteLinkFailed:       "イベントリンクのメッセージを削除できませんでした。手動で削除してください。",
		PollEditNoPermission:       "イベントを編集できるのは投票の投稿者のみです。",
		PollEditEventNotFound:      "この投票に紐付くイベントがありません。",
		PollEditEventNotScheduled:  "紐付くイベントはすでに開始または終了しているため、編集できません。",
		PollEditInvalidFormat:      "開催日はMM/DD、時刻はHH:MM（24時間制）の形式で入力してください。",
		PollEditInvalidRange:       "開始時刻は同じ日の終了時刻より前にしてください。",
		PollEditStartInPast:        "開始日時は現在より後にしてください。",
		PollEditFailed:             "イベントの更新に失敗しました。もう一度お試しください。",
		PollTimeInvalidFormat:      "開始時刻・終了時刻はHH:MM（24時間制）の形式で入力してください。",
		PollTimeInvalidRange:       "開始時刻は終了時刻より前にしてください。",
		PollEditSuccess:            "イベントの日時を %s に変更しました。",
		PollEditModalTitle:         "イベントを編集",
		PollEditDateLabel:          "開催日（MM/DD）",
		PollEditStartTimeLabel:     "開始時刻（HH:MM）",
		PollEditEndTimeLabel:       "終了時刻（HH:MM）",
		PollGuildOnly:              "このコマンドはサーバー内でのみ使用できます。",
		PollEventPreparing:         "イベントを準備しています…",
		PollCreateFailed:           "投票を作成できませんでした。もう一度お試しください。",
		PollEventCreateFailed:      "投票は投稿しましたが、イベントを作成できませんでした。",
	},
}

func GetI18n(lang discordgo.Locale) I18n {
	if i18n, ok := i18nByLocale[lang]; ok {
		return i18n
	}
	return i18nByLocale[discordgo.EnglishUS]
}

func GetTimeZone(lang discordgo.Locale) (*time.Location, error) {
	timezone := map[discordgo.Locale]string{
		discordgo.Japanese: "Asia/Tokyo",
	}
	tz, ok := timezone[lang]
	if !ok {
		return time.Local, nil
	}
	// Can fail without host tzdata (e.g. a minimal self-hosted container);
	// too environment-dependent to reproduce in tests.
	return time.LoadLocation(tz)
}

func FloatPtr(v float64) *float64 {
	return &v
}

func truncateRunes(s string, maxLen int) string {
	r := []rune(s)
	if len(r) <= maxLen {
		return s
	}
	return string(r[:maxLen])
}
