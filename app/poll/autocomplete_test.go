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

var testBotUser = &discordgo.User{ID: testBotUserID}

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

func TestAutocomplete_PollVotersOffersPollsOfAnyCreatorAndState(t *testing.T) {
	messages, _ := eventStateFixture()
	otherApp := creatorPollMessage("400000000000000011", "other app", testCreatorID)
	otherApp.Author = &discordgo.User{ID: "other-app"}
	fake := &fakePollSession{channelMessagesResult: append(messages, otherApp)}
	interaction := guildAutocompleteInteraction("poll-voters", "bystander-1", "")
	// The commands share one cache for the whole process, so the channel must not be used elsewhere.
	interaction.ChannelID = "111111111111111135"

	if err := HandleAutocomplete(fake, interaction, testBotUser); err != nil {
		t.Fatalf("HandleAutocomplete returned unexpected error: %v", err)
	}

	want := []string{
		openScheduled, openInactive, openNoEvent, endedScheduled, endedInactive,
		endedNoEvent, openMixed, endedCompleted, endedCanceled, othersScheduled,
	}
	if got := choiceValues(t, fake); !reflect.DeepEqual(got, want) {
		t.Errorf("choices = %v, want every poll of this bot %v", got, want)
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

func guildAutocompleteInteraction(command, executorID, query string) *discordgo.Interaction {
	interaction := newAutocompleteInteraction(query)
	interaction.GuildID = testGuildID
	interaction.Member = &discordgo.Member{User: &discordgo.User{ID: executorID}}
	interaction.Data = discordgo.ApplicationCommandInteractionData{
		Name:        command,
		CommandType: discordgo.ChatApplicationCommand,
		Options:     []*discordgo.ApplicationCommandInteractionDataOption{focusedOption("message", query)},
	}
	return interaction
}

func respondFor(cache *candidateCache, fake *fakePollSession, interaction *discordgo.Interaction) error {
	switch interaction.ApplicationCommandData().Name {
	case "poll-edit":
		return cache.editAutocomplete(fake, interaction, testBotUserID)
	case "poll-cancel":
		return cache.deleteAutocomplete(fake, interaction, testBotUserID)
	default:
		return cache.autocomplete(fake, interaction, testBotUserID)
	}
}

func choiceValues(t *testing.T, fake *fakePollSession) []string {
	t.Helper()
	choices := autocompleteChoices(t, fake)
	values := make([]string, 0, len(choices))
	for _, choice := range choices {
		values = append(values, fmt.Sprint(choice.Value))
	}
	return values
}

func countCalls(fake *fakePollSession, name string) int {
	count := 0
	for _, call := range fake.calls {
		if call == name {
			count++
		}
	}
	return count
}

func linkedPollEvent(id, messageID string, status discordgo.GuildScheduledEventStatus) *discordgo.GuildScheduledEvent {
	url := buildMessageURL(testGuildID, testPollChannelID, messageID)
	return &discordgo.GuildScheduledEvent{
		ID:          id,
		GuildID:     testGuildID,
		CreatorID:   testBotUserID,
		Status:      status,
		Description: "メモ\n\n" + pollMessageFooter(GetI18n(discordgo.Japanese), url),
	}
}

func endedCreatorPoll(id, title, creatorID string) *discordgo.Message {
	message := creatorPollMessage(id, title, creatorID)
	message.Poll.Results = &discordgo.PollResults{Finalized: true}
	return message
}

const (
	openScheduled   = "400000000000000001"
	openInactive    = "400000000000000002"
	openNoEvent     = "400000000000000003"
	endedScheduled  = "400000000000000004"
	endedInactive   = "400000000000000005"
	endedNoEvent    = "400000000000000006"
	openMixed       = "400000000000000007"
	endedCompleted  = "400000000000000008"
	endedCanceled   = "400000000000000009"
	othersScheduled = "400000000000000010"
)

func eventStateFixture() ([]*discordgo.Message, []*discordgo.GuildScheduledEvent) {
	messages := []*discordgo.Message{
		creatorPollMessage(openScheduled, "open scheduled", testCreatorID),
		creatorPollMessage(openInactive, "open inactive", testCreatorID),
		creatorPollMessage(openNoEvent, "open no event", testCreatorID),
		endedCreatorPoll(endedScheduled, "ended scheduled", testCreatorID),
		endedCreatorPoll(endedInactive, "ended inactive", testCreatorID),
		endedCreatorPoll(endedNoEvent, "ended no event", testCreatorID),
		creatorPollMessage(openMixed, "open mixed", testCreatorID),
		endedCreatorPoll(endedCompleted, "ended completed", testCreatorID),
		endedCreatorPoll(endedCanceled, "ended canceled", testCreatorID),
		creatorPollMessage(othersScheduled, "others scheduled", "someone-else"),
	}
	events := []*discordgo.GuildScheduledEvent{
		linkedPollEvent("500000000000000001", openScheduled, discordgo.GuildScheduledEventStatusScheduled),
		linkedPollEvent("500000000000000002", openInactive, discordgo.GuildScheduledEventStatusActive),
		linkedPollEvent("500000000000000003", openInactive, discordgo.GuildScheduledEventStatusCanceled),
		linkedPollEvent("500000000000000004", endedScheduled, discordgo.GuildScheduledEventStatusScheduled),
		linkedPollEvent("500000000000000005", endedInactive, discordgo.GuildScheduledEventStatusActive),
		linkedPollEvent("500000000000000006", openMixed, discordgo.GuildScheduledEventStatusCompleted),
		linkedPollEvent("500000000000000007", openMixed, discordgo.GuildScheduledEventStatusScheduled),
		linkedPollEvent("500000000000000008", endedCompleted, discordgo.GuildScheduledEventStatusCompleted),
		linkedPollEvent("500000000000000009", endedCanceled, discordgo.GuildScheduledEventStatusCanceled),
		linkedPollEvent("500000000000000010", othersScheduled, discordgo.GuildScheduledEventStatusScheduled),
	}
	return messages, events
}

var (
	wantEditByEventState   = []string{openScheduled, endedScheduled, openMixed}
	wantCancelByEventState = []string{openScheduled, openInactive, openNoEvent, endedScheduled, endedInactive, openMixed, endedCompleted, endedCanceled}
)

func TestEventFilteredAutocomplete_FollowsEventState(t *testing.T) {
	tests := []struct {
		command string
		want    []string
	}{
		{"poll-edit", wantEditByEventState},
		{"poll-cancel", wantCancelByEventState},
	}
	for _, tt := range tests {
		t.Run(tt.command, func(t *testing.T) {
			messages, events := eventStateFixture()
			fake := &fakePollSession{channelMessagesResult: messages, guildScheduledEventsResult: events}
			cache := newCandidateCache(time.Minute)

			if err := respondFor(cache, fake, guildAutocompleteInteraction(tt.command, testCreatorID, "")); err != nil {
				t.Fatalf("autocomplete returned unexpected error: %v", err)
			}

			if got := choiceValues(t, fake); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("choices = %v, want %v", got, tt.want)
			}
			if fake.guildScheduledEventsGuildID != testGuildID {
				t.Errorf("events were listed for guild %q, want %q", fake.guildScheduledEventsGuildID, testGuildID)
			}
		})
	}
}

func TestEventFilteredAutocomplete_LinksOnlyThisBotsFooterOrLocation(t *testing.T) {
	const (
		footerLinked     = "400000000000000101"
		locationLinked   = "400000000000000102"
		otherCreator     = "400000000000000103"
		midDescription   = "400000000000000104"
		footerElsewhere  = "400000000000000105"
		trailingSpace    = "400000000000000106"
		englishFooter    = "400000000000000107"
		unrelatedFooter  = "400000000000000108"
		locationMismatch = "400000000000000109"
	)
	url := func(messageID string) string { return buildMessageURL(testGuildID, testPollChannelID, messageID) }
	ja := GetI18n(discordgo.Japanese)
	en := GetI18n(discordgo.EnglishUS)

	var messages []*discordgo.Message
	for _, id := range []string{footerLinked, locationLinked, otherCreator, midDescription, footerElsewhere, trailingSpace, englishFooter, locationMismatch} {
		messages = append(messages, creatorPollMessage(id, "poll "+id, testCreatorID))
	}
	scheduled := func(id, description, location string) *discordgo.GuildScheduledEvent {
		return &discordgo.GuildScheduledEvent{
			ID:             id,
			CreatorID:      testBotUserID,
			Status:         discordgo.GuildScheduledEventStatusScheduled,
			Description:    description,
			EntityMetadata: discordgo.GuildScheduledEventEntityMetadata{Location: location},
		}
	}
	foreign := scheduled("500000000000000103", pollMessageFooter(ja, url(otherCreator)), url(otherCreator))
	foreign.CreatorID = "someone-else"
	events := []*discordgo.GuildScheduledEvent{
		scheduled("500000000000000101", pollMessageFooter(ja, url(footerLinked)), ""),
		scheduled("500000000000000102", "自由記述", url(locationLinked)),
		foreign,
		scheduled("500000000000000104", "参考: "+url(midDescription)+" を参照\n最後の行", ""),
		scheduled("500000000000000105", pollMessageFooter(ja, url(unrelatedFooter)), url(footerElsewhere)),
		scheduled("500000000000000106", "メモ\n\n"+pollMessageFooter(ja, url(trailingSpace))+"\n  \n", ""),
		scheduled("500000000000000107", pollMessageFooter(en, url(englishFooter)), ""),
		scheduled("500000000000000108", pollMessageFooter(ja, url(midDescription))+"\n追記", url(locationMismatch)+"/extra"),
	}

	fake := &fakePollSession{channelMessagesResult: messages, guildScheduledEventsResult: events}
	cache := newCandidateCache(time.Minute)

	if err := cache.editAutocomplete(fake, guildAutocompleteInteraction("poll-edit", testCreatorID, ""), testBotUserID); err != nil {
		t.Fatalf("editAutocomplete returned unexpected error: %v", err)
	}

	want := []string{footerLinked, locationLinked, trailingSpace, englishFooter}
	if got := choiceValues(t, fake); !reflect.DeepEqual(got, want) {
		t.Errorf("choices = %v, want %v", got, want)
	}
}

func TestEventFilteredAutocomplete_EmptyEventListMeansNoEvent(t *testing.T) {
	messages, _ := eventStateFixture()
	tests := []struct {
		command string
		want    []string
	}{
		{"poll-edit", []string{}},
		{"poll-cancel", []string{openScheduled, openInactive, openNoEvent, openMixed}},
	}
	for _, tt := range tests {
		t.Run(tt.command, func(t *testing.T) {
			fake := &fakePollSession{channelMessagesResult: messages, guildScheduledEventsResult: []*discordgo.GuildScheduledEvent{}}
			cache := newCandidateCache(time.Minute)

			if err := respondFor(cache, fake, guildAutocompleteInteraction(tt.command, testCreatorID, "")); err != nil {
				t.Fatalf("autocomplete returned unexpected error: %v", err)
			}

			if got := choiceValues(t, fake); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("choices = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestEventFilteredAutocomplete_ListFailureFallsBackWithoutCaching(t *testing.T) {
	allOwn := []string{openScheduled, openInactive, openNoEvent, endedScheduled, endedInactive, endedNoEvent, openMixed, endedCompleted, endedCanceled}
	tests := []struct {
		command    string
		wantAfter  []string
		queryMatch []string
	}{
		{"poll-edit", wantEditByEventState, []string{endedScheduled, endedInactive, endedNoEvent, endedCompleted, endedCanceled}},
		{"poll-cancel", wantCancelByEventState, []string{endedScheduled, endedInactive, endedNoEvent, endedCompleted, endedCanceled}},
	}
	for _, tt := range tests {
		t.Run(tt.command, func(t *testing.T) {
			messages, events := eventStateFixture()
			fake := &fakePollSession{channelMessagesResult: messages, guildScheduledEventsErr: errors.New("list events failed")}
			cache := newCandidateCache(time.Minute)

			if err := respondFor(cache, fake, guildAutocompleteInteraction(tt.command, testCreatorID, "")); err != nil {
				t.Fatalf("autocomplete returned unexpected error: %v", err)
			}
			if got := choiceValues(t, fake); !reflect.DeepEqual(got, allOwn) {
				t.Errorf("choices after a failed listing = %v, want every own poll %v", got, allOwn)
			}

			if err := respondFor(cache, fake, guildAutocompleteInteraction(tt.command, testCreatorID, "ENDED")); err != nil {
				t.Fatalf("autocomplete returned unexpected error: %v", err)
			}
			if got := choiceValues(t, fake); !reflect.DeepEqual(got, tt.queryMatch) {
				t.Errorf("choices with a query after a failed listing = %v, want %v", got, tt.queryMatch)
			}

			fake.guildScheduledEventsErr = nil
			fake.guildScheduledEventsResult = events
			if err := respondFor(cache, fake, guildAutocompleteInteraction(tt.command, testCreatorID, "")); err != nil {
				t.Fatalf("autocomplete returned unexpected error: %v", err)
			}
			if got := choiceValues(t, fake); !reflect.DeepEqual(got, tt.wantAfter) {
				t.Errorf("choices after a successful listing = %v, want %v", got, tt.wantAfter)
			}
			if got := countCalls(fake, "GuildScheduledEvents"); got != 3 {
				t.Errorf("GuildScheduledEvents was called %d times, want a retry on every response after a failure", got)
			}
		})
	}
}

func TestEventFilteredAutocomplete_ListFailureAppliesLimit(t *testing.T) {
	var messages []*discordgo.Message
	for i := range 30 {
		messages = append(messages, endedCreatorPoll(fmt.Sprintf("4000000000000002%02d", i), strings.Repeat("あ", 150), testCreatorID))
	}
	fake := &fakePollSession{channelMessagesResult: messages, guildScheduledEventsErr: errors.New("list events failed")}
	cache := newCandidateCache(time.Minute)

	if err := cache.editAutocomplete(fake, guildAutocompleteInteraction("poll-edit", testCreatorID, ""), testBotUserID); err != nil {
		t.Fatalf("editAutocomplete returned unexpected error: %v", err)
	}

	choices := autocompleteChoices(t, fake)
	if len(choices) != choiceLimit {
		t.Fatalf("choices = %d, want %d", len(choices), choiceLimit)
	}
	if got := len([]rune(choices[0].Name)); got != nameLengthLimit {
		t.Errorf("name length = %d runes, want %d", got, nameLengthLimit)
	}
}

func TestEventFilteredAutocomplete_QueryAndLimitApplyAfterEventFilter(t *testing.T) {
	var messages []*discordgo.Message
	var events []*discordgo.GuildScheduledEvent
	var wantLinked []string
	for i := range 30 {
		messages = append(messages, endedCreatorPoll(fmt.Sprintf("4000000000000003%02d", i), fmt.Sprintf("unlinked %d", i), testCreatorID))
	}
	for i := range 30 {
		id := fmt.Sprintf("4000000000000004%02d", i)
		messages = append(messages, endedCreatorPoll(id, fmt.Sprintf("linked %d", i), testCreatorID))
		events = append(events, linkedPollEvent(fmt.Sprintf("5000000000000004%02d", i), id, discordgo.GuildScheduledEventStatusScheduled))
		if len(wantLinked) < choiceLimit {
			wantLinked = append(wantLinked, id)
		}
	}

	for _, command := range []string{"poll-edit", "poll-cancel"} {
		t.Run(command, func(t *testing.T) {
			fake := &fakePollSession{channelMessagesResult: messages, guildScheduledEventsResult: events}
			cache := newCandidateCache(time.Minute)

			if err := respondFor(cache, fake, guildAutocompleteInteraction(command, testCreatorID, "")); err != nil {
				t.Fatalf("autocomplete returned unexpected error: %v", err)
			}
			if got := choiceValues(t, fake); !reflect.DeepEqual(got, wantLinked) {
				t.Errorf("choices = %v, want the first %d linked polls %v", got, choiceLimit, wantLinked)
			}

			if err := respondFor(cache, fake, guildAutocompleteInteraction(command, testCreatorID, "1")); err != nil {
				t.Fatalf("autocomplete returned unexpected error: %v", err)
			}
			for _, name := range choiceNames(autocompleteChoices(t, fake)) {
				if !strings.HasPrefix(name, "linked ") {
					t.Errorf("choice %q survived the event filter", name)
				}
			}
		})
	}
}

func TestEventFilteredAutocomplete_ReusesEventListWithinTTL(t *testing.T) {
	messages, events := eventStateFixture()
	fake := &fakePollSession{channelMessagesResult: messages, guildScheduledEventsResult: events}
	cache := newCandidateCache(time.Minute)

	for _, command := range []string{"poll-edit", "poll-cancel", "poll-edit", "poll-cancel"} {
		if err := respondFor(cache, fake, guildAutocompleteInteraction(command, testCreatorID, "")); err != nil {
			t.Fatalf("autocomplete returned unexpected error: %v", err)
		}
	}

	if got := countCalls(fake, "GuildScheduledEvents"); got != 1 {
		t.Errorf("GuildScheduledEvents was called %d times, want 1 within the TTL", got)
	}
	if got := countCalls(fake, "ChannelMessages"); got != 1 {
		t.Errorf("ChannelMessages was called %d times, want 1 within the TTL", got)
	}
}

func TestEventFilteredAutocomplete_EventListExpiresWithCandidates(t *testing.T) {
	messages, events := eventStateFixture()
	fake := &fakePollSession{channelMessagesResult: messages, guildScheduledEventsResult: events}
	cache := newCandidateCache(time.Nanosecond)

	if err := cache.editAutocomplete(fake, guildAutocompleteInteraction("poll-edit", testCreatorID, ""), testBotUserID); err != nil {
		t.Fatalf("editAutocomplete returned unexpected error: %v", err)
	}
	time.Sleep(time.Millisecond)
	fake.guildScheduledEventsResult = nil
	if err := cache.editAutocomplete(fake, guildAutocompleteInteraction("poll-edit", testCreatorID, ""), testBotUserID); err != nil {
		t.Fatalf("editAutocomplete returned unexpected error: %v", err)
	}

	if got := countCalls(fake, "GuildScheduledEvents"); got != 2 {
		t.Errorf("GuildScheduledEvents was called %d times, want a refetch once the TTL passed", got)
	}
	if got := choiceValues(t, fake); len(got) != 0 {
		t.Errorf("choices = %v, want none from the refetched empty event list", got)
	}
}

func TestEventFilteredAutocomplete_PollEndDoesNotListEvents(t *testing.T) {
	messages, events := eventStateFixture()
	fake := &fakePollSession{channelMessagesResult: messages, guildScheduledEventsResult: events}
	cache := newCandidateCache(time.Minute)

	if err := cache.autocomplete(fake, guildAutocompleteInteraction("poll-end", testCreatorID, ""), testBotUserID); err != nil {
		t.Fatalf("autocomplete returned unexpected error: %v", err)
	}

	want := []string{openScheduled, openInactive, openNoEvent, openMixed, othersScheduled}
	if got := choiceValues(t, fake); !reflect.DeepEqual(got, want) {
		t.Errorf("choices = %v, want every unfinished poll %v", got, want)
	}
	if got := countCalls(fake, "GuildScheduledEvents"); got != 0 {
		t.Errorf("GuildScheduledEvents was called %d times, want 0 for poll-end", got)
	}
}

func TestEventFilteredAutocomplete_ChannelMessagesErrorReturnsNothing(t *testing.T) {
	_, events := eventStateFixture()
	for _, command := range []string{"poll-edit", "poll-cancel"} {
		t.Run(command, func(t *testing.T) {
			fake := &fakePollSession{channelMessagesErr: errors.New("channel messages failed"), guildScheduledEventsResult: events}
			cache := newCandidateCache(time.Minute)

			if err := respondFor(cache, fake, guildAutocompleteInteraction(command, testCreatorID, "")); err != nil {
				t.Fatalf("autocomplete returned unexpected error: %v", err)
			}
			if got := autocompleteChoices(t, fake); len(got) != 0 {
				t.Errorf("choices = %v, want none when the message fetch fails", choiceNames(got))
			}
		})
	}
}

func TestEventFilteredAutocomplete_MixedUsersAndCommandsMatchStandalone(t *testing.T) {
	messages, events := eventStateFixture()
	interactions := []*discordgo.Interaction{
		guildAutocompleteInteraction("poll-end", testCreatorID, ""),
		guildAutocompleteInteraction("poll-edit", "someone-else", ""),
		guildAutocompleteInteraction("poll-cancel", testCreatorID, ""),
		guildAutocompleteInteraction("poll-end", "someone-else", ""),
		guildAutocompleteInteraction("poll-edit", testCreatorID, ""),
		guildAutocompleteInteraction("poll-cancel", "someone-else", ""),
		guildAutocompleteInteraction("poll-edit", testCreatorID, "SCHEDULED"),
	}

	standalone := make([][]string, len(interactions))
	for i, interaction := range interactions {
		fake := &fakePollSession{channelMessagesResult: messages, guildScheduledEventsResult: events}
		if err := respondFor(newCandidateCache(time.Minute), fake, interaction); err != nil {
			t.Fatalf("autocomplete returned unexpected error: %v", err)
		}
		standalone[i] = choiceValues(t, fake)
	}

	if got, want := standalone[1], []string{othersScheduled}; !reflect.DeepEqual(got, want) {
		t.Errorf("standalone poll-edit for another member = %v, want %v", got, want)
	}

	for _, order := range [][]int{{0, 1, 2, 3, 4, 5, 6}, {6, 5, 4, 3, 2, 1, 0}, {2, 0, 4, 1, 3, 6, 5}} {
		shared := newCandidateCache(time.Minute)
		for _, i := range order {
			fake := &fakePollSession{channelMessagesResult: messages, guildScheduledEventsResult: events}
			if err := respondFor(shared, fake, interactions[i]); err != nil {
				t.Fatalf("autocomplete returned unexpected error: %v", err)
			}
			if got := choiceValues(t, fake); !reflect.DeepEqual(got, standalone[i]) {
				t.Errorf("order %v: interaction %d choices = %v, want the standalone %v", order, i, got, standalone[i])
			}
		}
	}

	shared := newCandidateCache(time.Minute)
	fakes := make([]*fakePollSession, len(interactions))
	var wg sync.WaitGroup
	for i, interaction := range interactions {
		fakes[i] = &fakePollSession{channelMessagesResult: messages, guildScheduledEventsResult: events}
		wg.Add(1)
		go func(fake *fakePollSession, interaction *discordgo.Interaction) {
			defer wg.Done()
			_ = respondFor(shared, fake, interaction)
		}(fakes[i], interaction)
	}
	wg.Wait()
	eventLists := 0
	for i, fake := range fakes {
		eventLists += countCalls(fake, "GuildScheduledEvents")
		if got := choiceValues(t, fake); !reflect.DeepEqual(got, standalone[i]) {
			t.Errorf("concurrent interaction %d choices = %v, want the standalone %v", i, got, standalone[i])
		}
	}
	if eventLists != 1 {
		t.Errorf("GuildScheduledEvents was called %d times in total, want 1 shared listing", eventLists)
	}
}
