package poll

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"
)

const testBotUserID = "bot-1"

func botPollMessage(id, title string) *discordgo.Message {
	return &discordgo.Message{
		ID:        id,
		ChannelID: testPollChannelID,
		Author:    &discordgo.User{ID: testBotUserID},
		Poll:      &discordgo.Poll{Question: discordgo.PollMedia{Text: title}},
	}
}

func newAutocompleteInteraction(query string) *discordgo.Interaction {
	return &discordgo.Interaction{
		Type:      discordgo.InteractionApplicationCommandAutocomplete,
		ChannelID: testPollChannelID,
		Locale:    discordgo.EnglishUS,
		Member:    &discordgo.Member{User: &discordgo.User{ID: testCreatorID}},
		Data: discordgo.ApplicationCommandInteractionData{
			Name:        "poll-end",
			CommandType: discordgo.ChatApplicationCommand,
			Options: []*discordgo.ApplicationCommandInteractionDataOption{
				{Name: "message", Type: discordgo.ApplicationCommandOptionString, Value: query},
			},
		},
	}
}

func autocompleteChoices(t *testing.T, fake *fakePollSession) []*discordgo.ApplicationCommandOptionChoice {
	t.Helper()
	if fake.interactionRespondArg == nil {
		t.Fatalf("no autocomplete response was sent")
	}
	if got := fake.interactionRespondArg.Type; got != discordgo.InteractionApplicationCommandAutocompleteResult {
		t.Fatalf("response type = %v, want an autocomplete result", got)
	}
	if fake.interactionRespondArg.Data == nil {
		t.Fatalf("autocomplete response has no data")
	}
	return fake.interactionRespondArg.Data.Choices
}

func choiceNames(choices []*discordgo.ApplicationCommandOptionChoice) []string {
	names := make([]string, 0, len(choices))
	for _, choice := range choices {
		names = append(names, choice.Name)
	}
	return names
}

func TestCandidates_Filters(t *testing.T) {
	otherAuthor := botPollMessage("300000000000000001", "他人の投票")
	otherAuthor.Author = &discordgo.User{ID: "someone-else"}

	notAPoll := botPollMessage("300000000000000002", "")
	notAPoll.Poll = nil

	ended := botPollMessage("300000000000000003", "終了済み")
	ended.Poll.Results = &discordgo.PollResults{Finalized: true}

	missingAuthor := botPollMessage("300000000000000004", "投稿者不明")
	missingAuthor.Author = nil

	wanted := botPollMessage(testPollMessageID, "予定調整")

	fake := &fakePollSession{channelMessagesResult: []*discordgo.Message{otherAuthor, notAPoll, ended, missingAuthor, wanted}}
	cache := newCandidateCache(time.Minute)

	got, err := cache.candidates(fake, testPollChannelID, testBotUserID)
	if err != nil {
		t.Fatalf("candidates returned unexpected error: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("candidates = %+v, want this bot's two polls", got)
	}
	if got[0].messageID != "300000000000000003" || !got[0].finalized {
		t.Errorf("candidate = %+v, want the ended poll kept and flagged as finalized", got[0])
	}
	if got[1].messageID != testPollMessageID || got[1].title != "予定調整" || got[1].finalized {
		t.Errorf("candidate = %+v, want unfinished message %q titled %q", got[1], testPollMessageID, "予定調整")
	}
	if fake.channelMessagesLimit != scanLimit {
		t.Errorf("limit = %d, want %d", fake.channelMessagesLimit, scanLimit)
	}
}

// A nil element in the slice discordgo returns must not take the bot down.
func TestCandidates_SkipsNilMessages(t *testing.T) {
	wanted := botPollMessage(testPollMessageID, "予定調整")
	fake := &fakePollSession{channelMessagesResult: []*discordgo.Message{nil, wanted}}
	cache := newCandidateCache(time.Minute)

	got, err := cache.candidates(fake, testPollChannelID, testBotUserID)
	if err != nil {
		t.Fatalf("candidates returned unexpected error: %v", err)
	}
	if len(got) != 1 || got[0].messageID != testPollMessageID {
		t.Errorf("candidates = %+v, want only the non-nil poll", got)
	}
}

func TestCandidates_CacheHit(t *testing.T) {
	fake := &fakePollSession{channelMessagesResult: []*discordgo.Message{botPollMessage(testPollMessageID, "予定調整")}}
	cache := newCandidateCache(time.Minute)

	for range 3 {
		if _, err := cache.candidates(fake, testPollChannelID, testBotUserID); err != nil {
			t.Fatalf("candidates returned unexpected error: %v", err)
		}
	}

	if got := len(fake.calls); got != 1 {
		t.Errorf("ChannelMessages was called %d times, want 1 within the TTL", got)
	}
}

func TestCandidates_CacheExpiry(t *testing.T) {
	fake := &fakePollSession{channelMessagesResult: []*discordgo.Message{botPollMessage(testPollMessageID, "予定調整")}}
	cache := newCandidateCache(time.Nanosecond)

	if _, err := cache.candidates(fake, testPollChannelID, testBotUserID); err != nil {
		t.Fatalf("candidates returned unexpected error: %v", err)
	}
	time.Sleep(time.Millisecond)
	if _, err := cache.candidates(fake, testPollChannelID, testBotUserID); err != nil {
		t.Fatalf("candidates returned unexpected error: %v", err)
	}

	if got := len(fake.calls); got != 2 {
		t.Errorf("ChannelMessages was called %d times, want 2 once the TTL passed", got)
	}
}

func TestCandidates_CachesPerChannel(t *testing.T) {
	fake := &fakePollSession{channelMessagesResult: []*discordgo.Message{botPollMessage(testPollMessageID, "予定調整")}}
	cache := newCandidateCache(time.Minute)

	if _, err := cache.candidates(fake, testPollChannelID, testBotUserID); err != nil {
		t.Fatalf("candidates returned unexpected error: %v", err)
	}
	if _, err := cache.candidates(fake, "999999999999999999", testBotUserID); err != nil {
		t.Fatalf("candidates returned unexpected error: %v", err)
	}

	if got := len(fake.calls); got != 2 {
		t.Errorf("ChannelMessages was called %d times, want one per channel", got)
	}
}

func TestCandidates_EvictsStaleChannels(t *testing.T) {
	fake := &fakePollSession{channelMessagesResult: []*discordgo.Message{botPollMessage(testPollMessageID, "予定調整")}}
	cache := newCandidateCache(time.Nanosecond)

	if _, err := cache.candidates(fake, "999999999999999999", testBotUserID); err != nil {
		t.Fatalf("candidates returned unexpected error: %v", err)
	}
	time.Sleep(time.Millisecond)
	if _, err := cache.candidates(fake, testPollChannelID, testBotUserID); err != nil {
		t.Fatalf("candidates returned unexpected error: %v", err)
	}

	if got := cache.size(); got != 1 {
		t.Errorf("cache holds %d channels, want the long-idle one dropped", got)
	}
}

func TestCandidates_ChannelMessagesError(t *testing.T) {
	wantErr := errors.New("channel messages failed")
	fake := &fakePollSession{channelMessagesErr: wantErr}
	cache := newCandidateCache(time.Minute)

	if _, err := cache.candidates(fake, testPollChannelID, testBotUserID); !errors.Is(err, wantErr) {
		t.Fatalf("err = %v, want %v", err, wantErr)
	}
	if _, err := cache.candidates(fake, testPollChannelID, testBotUserID); !errors.Is(err, wantErr) {
		t.Fatalf("err = %v, want %v (a failure must not be cached)", err, wantErr)
	}
	if got := len(fake.calls); got != 2 {
		t.Errorf("ChannelMessages was called %d times, want a retry after the failure", got)
	}
}

func TestAutocomplete_FiltersByQuery(t *testing.T) {
	fake := &fakePollSession{channelMessagesResult: []*discordgo.Message{
		botPollMessage("300000000000000001", "Sprint Planning"),
		botPollMessage("300000000000000002", "忘年会の日程"),
		botPollMessage("300000000000000003", "sprint retro"),
	}}

	cache := newCandidateCache(time.Minute)

	if err := cache.autocomplete(fake, newAutocompleteInteraction("SPRINT"), testBotUserID); err != nil {
		t.Fatalf("autocomplete returned unexpected error: %v", err)
	}

	choices := autocompleteChoices(t, fake)
	if len(choices) != 2 {
		t.Fatalf("choices = %v, want the two case-insensitive matches", choiceNames(choices))
	}
	for _, choice := range choices {
		if !strings.Contains(strings.ToLower(choice.Name), "sprint") {
			t.Errorf("choice %q does not match the query", choice.Name)
		}
	}
	if choices[0].Value != "300000000000000001" {
		t.Errorf("value = %v, want the message ID", choices[0].Value)
	}
}

func TestAutocomplete_EmptyQueryReturnsAll(t *testing.T) {
	fake := &fakePollSession{channelMessagesResult: []*discordgo.Message{
		botPollMessage("300000000000000001", "Sprint Planning"),
		botPollMessage("300000000000000002", "忘年会の日程"),
	}}

	cache := newCandidateCache(time.Minute)

	if err := cache.autocomplete(fake, newAutocompleteInteraction("  "), testBotUserID); err != nil {
		t.Fatalf("autocomplete returned unexpected error: %v", err)
	}

	if got := len(autocompleteChoices(t, fake)); got != 2 {
		t.Errorf("choices = %d, want all candidates", got)
	}
}

func TestAutocomplete_LimitsToDiscordMaximum(t *testing.T) {
	messages := make([]*discordgo.Message, 0, 30)
	for i := range 30 {
		messages = append(messages, botPollMessage(fmt.Sprintf("3000000000000000%02d", i), fmt.Sprintf("投票 %d", i)))
	}
	fake := &fakePollSession{channelMessagesResult: messages}
	cache := newCandidateCache(time.Minute)

	if err := cache.autocomplete(fake, newAutocompleteInteraction(""), testBotUserID); err != nil {
		t.Fatalf("autocomplete returned unexpected error: %v", err)
	}

	if got := len(autocompleteChoices(t, fake)); got != choiceLimit {
		t.Errorf("choices = %d, want %d", got, choiceLimit)
	}
}

func TestAutocomplete_TruncatesLongTitle(t *testing.T) {
	title := strings.Repeat("あ", 150)
	fake := &fakePollSession{channelMessagesResult: []*discordgo.Message{botPollMessage(testPollMessageID, title)}}
	cache := newCandidateCache(time.Minute)

	if err := cache.autocomplete(fake, newAutocompleteInteraction(""), testBotUserID); err != nil {
		t.Fatalf("autocomplete returned unexpected error: %v", err)
	}

	choices := autocompleteChoices(t, fake)
	if len(choices) != 1 {
		t.Fatalf("choices = %d, want 1", len(choices))
	}
	if got := len([]rune(choices[0].Name)); got != nameLengthLimit {
		t.Errorf("name length = %d runes, want %d", got, nameLengthLimit)
	}
}

func TestAutocomplete_ChannelMessagesError(t *testing.T) {
	fake := &fakePollSession{channelMessagesErr: errors.New("channel messages failed")}
	cache := newCandidateCache(time.Minute)

	if err := cache.autocomplete(fake, newAutocompleteInteraction("sprint"), testBotUserID); err != nil {
		t.Fatalf("autocomplete returned unexpected error: %v", err)
	}

	if got := autocompleteChoices(t, fake); len(got) != 0 {
		t.Errorf("choices = %v, want none when the fetch fails", choiceNames(got))
	}
}

func TestAutocomplete_MissingOption(t *testing.T) {
	fake := &fakePollSession{channelMessagesResult: []*discordgo.Message{botPollMessage(testPollMessageID, "予定調整")}}
	interaction := newAutocompleteInteraction("")
	interaction.Data = discordgo.ApplicationCommandInteractionData{
		Name:        "poll-end",
		CommandType: discordgo.ChatApplicationCommand,
	}

	cache := newCandidateCache(time.Minute)

	if err := cache.autocomplete(fake, interaction, testBotUserID); err != nil {
		t.Fatalf("autocomplete returned unexpected error: %v", err)
	}

	if got := autocompleteChoices(t, fake); len(got) != 0 {
		t.Errorf("choices = %v, want none", choiceNames(got))
	}
}

func creatorPollMessage(id, title, creatorID string) *discordgo.Message {
	message := botPollMessage(id, title)
	message.InteractionMetadata = &discordgo.MessageInteractionMetadata{User: &discordgo.User{ID: creatorID}}
	return message
}

func TestDeleteAutocomplete_ExecutorsPollsIncludingEnded(t *testing.T) {
	own := creatorPollMessage("300000000000000001", "自分の投票", testCreatorID)

	others := creatorPollMessage("300000000000000002", "他人の投票", "someone-else")

	ended := creatorPollMessage("300000000000000003", "自分の終了済み投票", testCreatorID)
	ended.Poll.Results = &discordgo.PollResults{Finalized: true}

	expiredTime := time.Now().Add(-time.Hour)
	expired := creatorPollMessage("300000000000000004", "自分の期限切れ投票", testCreatorID)
	expired.Poll.Expiry = &expiredTime

	othersEnded := creatorPollMessage("300000000000000005", "他人の終了済み投票", "someone-else")
	othersEnded.Poll.Results = &discordgo.PollResults{Finalized: true}

	otherApp := creatorPollMessage("300000000000000006", "他アプリの投票", testCreatorID)
	otherApp.Author = &discordgo.User{ID: "other-app"}

	unknownCreator := botPollMessage("300000000000000007", "作成者不明")

	fake := &fakePollSession{channelMessagesResult: []*discordgo.Message{own, others, ended, expired, othersEnded, otherApp, unknownCreator}}
	cache := newCandidateCache(time.Minute)

	if err := cache.deleteAutocomplete(fake, newAutocompleteInteraction(""), testBotUserID); err != nil {
		t.Fatalf("deleteAutocomplete returned unexpected error: %v", err)
	}

	choices := autocompleteChoices(t, fake)
	want := []string{"自分の投票", "自分の終了済み投票", "自分の期限切れ投票"}
	if got := choiceNames(choices); !reflect.DeepEqual(got, want) {
		t.Fatalf("choices = %v, want %v", got, want)
	}
	if choices[0].Value != "300000000000000001" || choices[1].Value != "300000000000000003" || choices[2].Value != "300000000000000004" {
		t.Errorf("choices = %+v, want the executor's unfinished and ended poll IDs", choices)
	}
}

func TestDeleteAutocomplete_FiltersByQuery(t *testing.T) {
	fake := &fakePollSession{channelMessagesResult: []*discordgo.Message{
		creatorPollMessage("300000000000000001", "Sprint Planning", testCreatorID),
		creatorPollMessage("300000000000000002", "忘年会の日程", testCreatorID),
		creatorPollMessage("300000000000000003", "sprint retro", "someone-else"),
	}}
	cache := newCandidateCache(time.Minute)

	if err := cache.deleteAutocomplete(fake, newAutocompleteInteraction("SPRINT"), testBotUserID); err != nil {
		t.Fatalf("deleteAutocomplete returned unexpected error: %v", err)
	}

	choices := autocompleteChoices(t, fake)
	if len(choices) != 1 || choices[0].Name != "Sprint Planning" {
		t.Errorf("choices = %v, want only the executor's matching poll", choiceNames(choices))
	}
}

func TestDeleteAutocomplete_UserOnlyExecutorGetsNoChoices(t *testing.T) {
	fake := &fakePollSession{channelMessagesResult: []*discordgo.Message{
		creatorPollMessage(testPollMessageID, "予定調整", testCreatorID),
	}}
	interaction := newAutocompleteInteraction("")
	interaction.Member = nil
	interaction.User = &discordgo.User{ID: testCreatorID}
	cache := newCandidateCache(time.Minute)

	if err := cache.deleteAutocomplete(fake, interaction, testBotUserID); err != nil {
		t.Fatalf("deleteAutocomplete returned unexpected error: %v", err)
	}

	if got := autocompleteChoices(t, fake); len(got) != 0 {
		t.Errorf("choices = %v, want none without Member", choiceNames(got))
	}
}

func TestDeleteAutocomplete_UnknownExecutorGetsNoChoices(t *testing.T) {
	fake := &fakePollSession{channelMessagesResult: []*discordgo.Message{
		botPollMessage(testPollMessageID, "作成者不明"),
		creatorPollMessage("300000000000000001", "他人の投票", "someone-else"),
	}}
	interaction := newAutocompleteInteraction("")
	interaction.Member = nil
	cache := newCandidateCache(time.Minute)

	if err := cache.deleteAutocomplete(fake, interaction, testBotUserID); err != nil {
		t.Fatalf("deleteAutocomplete returned unexpected error: %v", err)
	}

	if got := autocompleteChoices(t, fake); len(got) != 0 {
		t.Errorf("choices = %v, want none without an executor ID", choiceNames(got))
	}
}

func TestDeleteAutocomplete_SharesCacheWithPollEnd(t *testing.T) {
	fake := &fakePollSession{channelMessagesResult: []*discordgo.Message{
		creatorPollMessage(testPollMessageID, "予定調整", testCreatorID),
	}}
	cache := newCandidateCache(time.Minute)

	if err := cache.autocomplete(fake, newAutocompleteInteraction(""), testBotUserID); err != nil {
		t.Fatalf("autocomplete returned unexpected error: %v", err)
	}
	if err := cache.deleteAutocomplete(fake, newAutocompleteInteraction(""), testBotUserID); err != nil {
		t.Fatalf("deleteAutocomplete returned unexpected error: %v", err)
	}

	fetches := 0
	for _, call := range fake.calls {
		if call == "ChannelMessages" {
			fetches++
		}
	}
	if fetches != 1 {
		t.Errorf("ChannelMessages was called %d times, want 1 shared fetch", fetches)
	}
}

func TestDeleteAutocomplete_ChannelMessagesError(t *testing.T) {
	fake := &fakePollSession{channelMessagesErr: errors.New("channel messages failed")}
	cache := newCandidateCache(time.Minute)

	if err := cache.deleteAutocomplete(fake, newAutocompleteInteraction(""), testBotUserID); err != nil {
		t.Fatalf("deleteAutocomplete returned unexpected error: %v", err)
	}

	if got := autocompleteChoices(t, fake); len(got) != 0 {
		t.Errorf("choices = %v, want none when the fetch fails", choiceNames(got))
	}
}

func TestAutocomplete_PollEndOffersPollsOfAnyCreator(t *testing.T) {
	fake := &fakePollSession{channelMessagesResult: []*discordgo.Message{
		creatorPollMessage("300000000000000001", "自分の投票", testCreatorID),
		creatorPollMessage("300000000000000002", "他人の投票", "someone-else"),
	}}
	cache := newCandidateCache(time.Minute)

	if err := cache.autocomplete(fake, newAutocompleteInteraction(""), testBotUserID); err != nil {
		t.Fatalf("autocomplete returned unexpected error: %v", err)
	}

	if got := autocompleteChoices(t, fake); len(got) != 2 {
		t.Errorf("choices = %v, want both polls", choiceNames(got))
	}
}

func TestAutocomplete_PollEndExcludesEndedPolls(t *testing.T) {
	ended := botPollMessage("300000000000000001", "終了済み")
	ended.Poll.Results = &discordgo.PollResults{Finalized: true}
	fake := &fakePollSession{channelMessagesResult: []*discordgo.Message{ended, botPollMessage(testPollMessageID, "予定調整")}}
	cache := newCandidateCache(time.Minute)

	if err := cache.autocomplete(fake, newAutocompleteInteraction(""), testBotUserID); err != nil {
		t.Fatalf("autocomplete returned unexpected error: %v", err)
	}

	choices := autocompleteChoices(t, fake)
	if len(choices) != 1 || choices[0].Value != testPollMessageID {
		t.Errorf("choices = %v, want only the unfinished poll", choiceNames(choices))
	}
}

func newEditAutocompleteInteraction(options ...*discordgo.ApplicationCommandInteractionDataOption) *discordgo.Interaction {
	interaction := newAutocompleteInteraction("")
	interaction.Data = discordgo.ApplicationCommandInteractionData{
		Name:        "poll-edit",
		CommandType: discordgo.ChatApplicationCommand,
		Options:     options,
	}
	return interaction
}

func focusedOption(name, value string) *discordgo.ApplicationCommandInteractionDataOption {
	option := stringOption(name, value)
	option.Focused = true
	return option
}

func TestEditAutocomplete_ExecutorsPollsIncludingEnded(t *testing.T) {
	own := creatorPollMessage("300000000000000001", "自分の投票", testCreatorID)

	ownEnded := creatorPollMessage("300000000000000002", "自分の終了済み投票", testCreatorID)
	ownEnded.Poll.Results = &discordgo.PollResults{Finalized: true}

	othersEnded := creatorPollMessage("300000000000000003", "他人の終了済み投票", "someone-else")
	othersEnded.Poll.Results = &discordgo.PollResults{Finalized: true}

	otherApp := creatorPollMessage("300000000000000004", "他アプリの投票", testCreatorID)
	otherApp.Author = &discordgo.User{ID: "other-app"}

	unknownCreator := botPollMessage("300000000000000005", "作成者不明")

	fake := &fakePollSession{channelMessagesResult: []*discordgo.Message{own, ownEnded, othersEnded, otherApp, unknownCreator}}
	cache := newCandidateCache(time.Minute)

	if err := cache.editAutocomplete(fake, newEditAutocompleteInteraction(focusedOption("message", "")), testBotUserID); err != nil {
		t.Fatalf("editAutocomplete returned unexpected error: %v", err)
	}

	choices := autocompleteChoices(t, fake)
	want := []string{"自分の投票", "自分の終了済み投票"}
	if got := choiceNames(choices); !reflect.DeepEqual(got, want) {
		t.Errorf("choices = %v, want %v", got, want)
	}
}

func TestEditAutocomplete_ReadsTheMessageOptionAmongOthers(t *testing.T) {
	messages := []*discordgo.Message{
		creatorPollMessage("300000000000000001", "Sprint Planning", testCreatorID),
		creatorPollMessage("300000000000000002", "忘年会の日程", testCreatorID),
	}

	tests := []struct {
		name    string
		options []*discordgo.ApplicationCommandInteractionDataOption
	}{
		{"focused message after another option", []*discordgo.ApplicationCommandInteractionDataOption{
			stringOption("date", "忘年会"), focusedOption("message", "sprint"), stringOption("start-time", "19:00"),
		}},
		{"message last without the focused flag", []*discordgo.ApplicationCommandInteractionDataOption{
			stringOption("end-time", "忘年会"), stringOption("message", "sprint"),
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := &fakePollSession{channelMessagesResult: messages}
			cache := newCandidateCache(time.Minute)

			if err := cache.editAutocomplete(fake, newEditAutocompleteInteraction(tt.options...), testBotUserID); err != nil {
				t.Fatalf("editAutocomplete returned unexpected error: %v", err)
			}

			choices := autocompleteChoices(t, fake)
			if got, want := choiceNames(choices), []string{"Sprint Planning"}; !reflect.DeepEqual(got, want) {
				t.Errorf("choices = %v, want %v (the query must come from the message option)", got, want)
			}
		})
	}
}

func TestEditAutocomplete_WithoutMessageOption(t *testing.T) {
	fake := &fakePollSession{channelMessagesResult: []*discordgo.Message{
		creatorPollMessage(testPollMessageID, "予定調整", testCreatorID),
	}}
	cache := newCandidateCache(time.Minute)

	if err := cache.editAutocomplete(fake, newEditAutocompleteInteraction(stringOption("date", "")), testBotUserID); err != nil {
		t.Fatalf("editAutocomplete returned unexpected error: %v", err)
	}

	if got := autocompleteChoices(t, fake); len(got) != 0 {
		t.Errorf("choices = %v, want none", choiceNames(got))
	}
}

func TestEditAutocomplete_UserOnlyExecutorGetsNoChoices(t *testing.T) {
	fake := &fakePollSession{channelMessagesResult: []*discordgo.Message{
		creatorPollMessage(testPollMessageID, "予定調整", testCreatorID),
	}}
	interaction := newEditAutocompleteInteraction(focusedOption("message", ""))
	interaction.Member = nil
	interaction.User = &discordgo.User{ID: testCreatorID}
	cache := newCandidateCache(time.Minute)

	if err := cache.editAutocomplete(fake, interaction, testBotUserID); err != nil {
		t.Fatalf("editAutocomplete returned unexpected error: %v", err)
	}

	if got := autocompleteChoices(t, fake); len(got) != 0 {
		t.Errorf("choices = %v, want none without Member", choiceNames(got))
	}
}

func TestEditAutocomplete_SharesCacheWithPollEndAndDelete(t *testing.T) {
	ended := creatorPollMessage("300000000000000001", "終了済み", testCreatorID)
	ended.Poll.Results = &discordgo.PollResults{Finalized: true}
	fake := &fakePollSession{channelMessagesResult: []*discordgo.Message{
		ended, creatorPollMessage(testPollMessageID, "予定調整", testCreatorID),
	}}
	cache := newCandidateCache(time.Minute)

	if err := cache.autocomplete(fake, newAutocompleteInteraction(""), testBotUserID); err != nil {
		t.Fatalf("autocomplete returned unexpected error: %v", err)
	}
	if got := len(autocompleteChoices(t, fake)); got != 1 {
		t.Errorf("poll-end choices = %d, want 1 unfinished poll", got)
	}
	if err := cache.deleteAutocomplete(fake, newAutocompleteInteraction(""), testBotUserID); err != nil {
		t.Fatalf("deleteAutocomplete returned unexpected error: %v", err)
	}
	if got := len(autocompleteChoices(t, fake)); got != 2 {
		t.Errorf("poll-cancel choices = %d, want both polls from the shared cache", got)
	}
	if err := cache.editAutocomplete(fake, newEditAutocompleteInteraction(focusedOption("message", "")), testBotUserID); err != nil {
		t.Fatalf("editAutocomplete returned unexpected error: %v", err)
	}
	if got := len(autocompleteChoices(t, fake)); got != 2 {
		t.Errorf("poll-edit choices = %d, want both polls from the shared cache", got)
	}

	fetches := 0
	for _, call := range fake.calls {
		if call == "ChannelMessages" {
			fetches++
		}
	}
	if fetches != 1 {
		t.Errorf("ChannelMessages was called %d times, want 1 shared fetch", fetches)
	}
}

func TestCandidates_ConcurrentCommandsShareOneFetch(t *testing.T) {
	ended := creatorPollMessage("300000000000000001", "終了済み", testCreatorID)
	ended.Poll.Results = &discordgo.PollResults{Finalized: true}
	messages := []*discordgo.Message{ended, creatorPollMessage(testPollMessageID, "予定調整", testCreatorID)}
	cache := newCandidateCache(time.Minute)

	const workers = 12
	fakes := make([]*fakePollSession, workers)
	var wg sync.WaitGroup
	for i := range workers {
		fakes[i] = &fakePollSession{channelMessagesResult: messages}
		wg.Add(1)
		go func(fake *fakePollSession, kind int) {
			defer wg.Done()
			switch kind {
			case 0:
				_ = cache.autocomplete(fake, newAutocompleteInteraction(""), testBotUserID)
			case 1:
				_ = cache.deleteAutocomplete(fake, newAutocompleteInteraction(""), testBotUserID)
			default:
				_ = cache.editAutocomplete(fake, newEditAutocompleteInteraction(focusedOption("message", "")), testBotUserID)
			}
		}(fakes[i], i%3)
	}
	wg.Wait()

	fetches := 0
	for i, fake := range fakes {
		for _, call := range fake.calls {
			if call == "ChannelMessages" {
				fetches++
			}
		}
		want := 1
		if i%3 != 0 {
			want = 2
		}
		if got := len(autocompleteChoices(t, fake)); got != want {
			t.Errorf("worker %d got %d choices, want %d", i, got, want)
		}
	}
	if fetches != 1 {
		t.Errorf("ChannelMessages was called %d times in total, want 1", fetches)
	}
}
