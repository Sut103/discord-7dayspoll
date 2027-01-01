package poll

import (
	"7dayspoll/schedule"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"
)

func TestNativePoll_OutsideGuild_IsRejected(t *testing.T) {
	for _, tt := range []struct {
		name   string
		locale discordgo.Locale
		opts   []*discordgo.ApplicationCommandInteractionDataOption
	}{
		{"english", discordgo.EnglishUS, nil},
		{"japanese", discordgo.Japanese, nil},
		{"invalid options are not validated first", discordgo.EnglishUS, []*discordgo.ApplicationCommandInteractionDataOption{stringOption("start-date", "not-a-date")}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			fake := newGuildPollSession()
			interaction := newInteraction(tt.locale, tt.opts...)
			interaction.GuildID = ""

			if err := HandleCommand(fake, interaction, testBotUser); err != nil {
				t.Fatalf("HandleCommand returned unexpected error: %v", err)
			}

			if wantCalls := []string{"InteractionRespond"}; !reflect.DeepEqual(fake.calls, wantCalls) {
				t.Fatalf("calls = %v, want %v", fake.calls, wantCalls)
			}
			data := fake.interactionRespondArg.Data
			if data.Poll != nil {
				t.Error("a poll was posted")
			}
			if data.Flags != discordgo.MessageFlagsEphemeral {
				t.Errorf("Flags = %v, want ephemeral", data.Flags)
			}
			if want := GetI18n(tt.locale).PollGuildOnly; want == "" || data.Content != want {
				t.Errorf("Content = %q, want %q", data.Content, want)
			}
		})
	}
}

func TestNativePoll_RejectsInvalidStartDate(t *testing.T) {
	tests := []struct {
		name  string
		value string
		now   time.Time
	}{
		{"date in Japanese", "5月15日", time.Time{}},
		{"day not in the month", "06/31", time.Time{}},
		{"month 13", "13/01", time.Time{}},
		{"date with hyphens", "05-15", time.Time{}},
		{"date with a single digit month", "6/20", time.Time{}},
		{"date as text", "today", time.Time{}},
		{"leap day in a common year", "02/29", time.Date(2025, time.January, 10, 10, 0, 0, 0, time.UTC)},
		{"leap day rolling over to a common year", "02/29", time.Date(2028, time.March, 1, 10, 0, 0, 0, time.UTC)},
	}
	for _, locale := range []discordgo.Locale{discordgo.EnglishUS, discordgo.Japanese, discordgo.French} {
		for _, tt := range tests {
			t.Run(string(locale)+"/"+tt.name, func(t *testing.T) {
				now := tt.now
				if now.IsZero() {
					now = pollNow(t)
				}
				fake := newGuildPollSession()

				if err := nativePoll(fake, newGuildInteraction(locale, stringOption("start-date", tt.value)), now); err != nil {
					t.Fatalf("nativePoll returned unexpected error: %v", err)
				}

				assertCreateRejected(t, fake, GetI18n(locale).PollCreateDateInvalid)
			})
		}
	}
}

func newGuildInteraction(locale discordgo.Locale, opts ...*discordgo.ApplicationCommandInteractionDataOption) *discordgo.Interaction {
	interaction := newInteraction(locale, opts...)
	interaction.AppID = "app-1"
	interaction.Token = "token-1"
	interaction.GuildID = "guild-1"
	interaction.ChannelID = "chan-1"
	return interaction
}

func postedPoll(t *testing.T, fake *fakePollSession) discordgo.Poll {
	t.Helper()
	encoded, err := json.Marshal(fake.requestWithBucketIDData)
	if err != nil {
		t.Fatalf("failed to encode the poll follow-up body: %v", err)
	}
	var body struct {
		Poll *discordgo.Poll `json:"poll"`
	}
	if err := json.Unmarshal(encoded, &body); err != nil {
		t.Fatalf("failed to decode the poll follow-up body %s: %v", encoded, err)
	}
	if body.Poll == nil {
		t.Fatalf("poll follow-up body %s has no poll", encoded)
	}
	return *body.Poll
}

func TestPollCreation_OffersOnlyConsecutiveDates(t *testing.T) {
	english := []string{"06/20 (Fri)", "06/21 (Sat)", "06/22 (Sun)", "06/23 (Mon)", "06/24 (Tue)", "06/25 (Wed)", "06/26 (Thu)"}
	japanese := []string{"06/20 (金)", "06/21 (土)", "06/22 (日)", "06/23 (月)", "06/24 (火)", "06/25 (水)", "06/26 (木)"}
	emojis := []string{"1⃣", "2⃣", "3⃣", "4⃣", "5⃣", "6⃣", "7⃣"}
	routes := []struct {
		name   string
		create func(t *testing.T, fake *fakePollSession, locale discordgo.Locale, days int) error
	}{
		{"/poll", func(t *testing.T, fake *fakePollSession, locale discordgo.Locale, days int) error {
			interaction := newGuildInteraction(locale, stringOption("start-date", "06/20"), intOption("days", int64(days)))
			return nativePoll(fake, interaction, pollNow(t))
		}},
		{"Create Poll", func(t *testing.T, fake *fakePollSession, locale discordgo.Locale, days int) error {
			submission := createFormSubmission(t, locale, map[string]string{"start-date": "06/20", "days": strconv.Itoa(days)})
			return handleCreateModal(fake, submission, pollNow(t))
		}},
	}

	for _, route := range routes {
		for _, tt := range []struct {
			locale discordgo.Locale
			names  []string
		}{
			{discordgo.Japanese, japanese},
			{discordgo.EnglishUS, english},
			{discordgo.French, english},
		} {
			for days := minNumDays; days <= maxNumDays; days++ {
				t.Run(fmt.Sprintf("%s/%s/%d days", route.name, tt.locale, days), func(t *testing.T) {
					fake := newGuildPollSession()

					if err := route.create(t, fake, tt.locale, days); err != nil {
						t.Fatalf("creating the poll returned unexpected error: %v", err)
					}

					poll := postedPoll(t, fake)
					var got, want []Choice
					for _, answer := range poll.Answers {
						got = append(got, Choice{Emoji: answer.Media.Emoji.Name, Name: answer.Media.Text})
					}
					for i := range days {
						want = append(want, Choice{Emoji: emojis[i], Name: tt.names[i]})
					}
					if !slices.Equal(got, want) {
						t.Errorf("answers = %+v, want %+v", got, want)
					}
					if !poll.AllowMultiselect {
						t.Error("AllowMultiselect = false, want true")
					}
				})
			}
		}
	}
}

func TestNativePoll_InteractionRespondError(t *testing.T) {
	wantErr := errors.New("interaction respond failed")
	fake := newGuildPollSession()
	fake.interactionRespondErr = wantErr
	interaction := newGuildInteraction(discordgo.EnglishUS)

	err := HandleCommand(fake, interaction, testBotUser)
	if !errors.Is(err, wantErr) {
		t.Fatalf("err = %v, want %v", err, wantErr)
	}

	wantCalls := []string{"InteractionRespond"}
	if !reflect.DeepEqual(fake.calls, wantCalls) {
		t.Fatalf("calls = %v, want %v", fake.calls, wantCalls)
	}
}

func TestNativePoll_Guild_HappyPath(t *testing.T) {
	fake := newGuildPollSession()
	// days=2 puts the event within the default 72h duration, forcing an actual clamp.
	interaction := newGuildInteraction(discordgo.EnglishUS, stringOption("title", "Team meetup"), intOption("days", 2))

	now := time.Now()
	err := HandleCommand(fake, interaction, testBotUser)
	if err != nil {
		t.Fatalf("HandleCommand returned unexpected error: %v", err)
	}

	wantCalls := []string{"InteractionRespond", "RequestWithBucketID", "GuildScheduledEventCreate", "InteractionResponseEdit"}
	if !reflect.DeepEqual(fake.calls, wantCalls) {
		t.Fatalf("calls = %v, want %v", fake.calls, wantCalls)
	}

	i18n := GetI18n(discordgo.EnglishUS)
	response := fake.interactionRespondArg
	if response.Type != discordgo.InteractionResponseChannelMessageWithSource {
		t.Errorf("response Type = %v, want %v", response.Type, discordgo.InteractionResponseChannelMessageWithSource)
	}
	if response.Data == nil {
		t.Fatal("response has no data")
	}
	if response.Data.Poll != nil {
		t.Error("the placeholder response must not contain the poll")
	}
	if response.Data.Flags&discordgo.MessageFlagsEphemeral != 0 {
		t.Errorf("response Flags = %v, want a public message", response.Data.Flags)
	}
	if want := i18n.PollEventPreparing; want == "" || response.Data.Content != want {
		t.Errorf("response Content = %q, want %q", response.Data.Content, want)
	}

	wantURL := discordgo.EndpointWebhookToken("app-1", "token-1") + "?wait=true"
	if fake.requestWithBucketIDMethod != http.MethodPost {
		t.Errorf("follow-up method = %q, want %q", fake.requestWithBucketIDMethod, http.MethodPost)
	}
	if fake.requestWithBucketIDURL != wantURL {
		t.Errorf("follow-up URL = %q, want %q", fake.requestWithBucketIDURL, wantURL)
	}
	if fake.requestWithBucketIDBucketID != wantURL {
		t.Errorf("follow-up bucketID = %q, want %q (as discordgo's WebhookExecute)", fake.requestWithBucketIDBucketID, wantURL)
	}

	opts, err := parsePollOptions(interaction, i18n, now)
	if err != nil {
		t.Fatalf("parsePollOptions returned unexpected error: %v", err)
	}
	wantEventStart := schedule.ResolveEventStartTime(schedule.FinalCandidateDay(opts.Start, opts.NumDays), now)
	wantDuration := schedule.ClampPollDurationToEvent(defaultDurationDays*24, wantEventStart, now)

	poll := postedPoll(t, fake)
	if poll.Question.Text != "Team meetup" {
		t.Errorf("Question = %q, want %q", poll.Question.Text, "Team meetup")
	}
	choices := getChoices(i18n, opts.Start, opts.NumDays)
	if len(poll.Answers) != len(choices) {
		t.Fatalf("Answers = %d, want %d", len(poll.Answers), len(choices))
	}
	for i, choice := range choices {
		if media := poll.Answers[i].Media; media == nil || media.Text != choice.Name {
			t.Errorf("Answers[%d] = %+v, want %q", i, media, choice.Name)
		}
	}
	if !poll.AllowMultiselect {
		t.Error("AllowMultiselect = false, want true")
	}
	if poll.Duration != wantDuration {
		t.Errorf("Duration = %d, want %d (clamped to the linked event's start)", poll.Duration, wantDuration)
	}
	if poll.Duration >= defaultDurationDays*24 {
		t.Errorf("Duration = %d, want it clamped below the unclamped default %d", poll.Duration, defaultDurationDays*24)
	}

	if fake.guildScheduledEventCreateGuildID != "guild-1" {
		t.Errorf("GuildScheduledEventCreate guildID = %q, want %q", fake.guildScheduledEventCreateGuildID, "guild-1")
	}
	params := fake.guildScheduledEventCreateParams
	if params == nil || params.ScheduledStartTime == nil || !params.ScheduledStartTime.Equal(wantEventStart) {
		t.Errorf("GuildScheduledEventCreate ScheduledStartTime = %v, want %v", params, wantEventStart)
	}
	wantMessageURL := buildMessageURL("guild-1", "chan-1", "msg-1")
	if params == nil || params.EntityMetadata == nil || params.EntityMetadata.Location != wantMessageURL {
		t.Errorf("event location = %+v, want %q", params, wantMessageURL)
	}
	if params == nil || !strings.Contains(params.Description, wantMessageURL) {
		t.Errorf("event description = %+v, want it to contain %q", params, wantMessageURL)
	}

	if got, want := editedContent(t, fake), buildEventURL("guild-1", "event-1"); got != want {
		t.Errorf("edited content = %q, want %q", got, want)
	}
}

func TestNativePoll_PollFollowupFailure_ReportsAndSkipsEvent(t *testing.T) {
	for _, tt := range []struct {
		name   string
		result []byte
		err    error
	}{
		{"request error", nil, errors.New("followup failed")},
		{"undecodable response", []byte("not json"), nil},
		{"response without message ID", []byte(`{"id":""}`), nil},
	} {
		for _, locale := range []discordgo.Locale{discordgo.EnglishUS, discordgo.Japanese} {
			t.Run(tt.name+"/"+string(locale), func(t *testing.T) {
				fake := newGuildPollSession()
				fake.requestWithBucketIDResult = tt.result
				fake.requestWithBucketIDErr = tt.err
				interaction := newGuildInteraction(locale)

				if err := HandleCommand(fake, interaction, testBotUser); err != nil {
					t.Fatalf("HandleCommand returned %v, want nil", err)
				}

				wantCalls := []string{"InteractionRespond", "RequestWithBucketID", "InteractionResponseEdit"}
				if !reflect.DeepEqual(fake.calls, wantCalls) {
					t.Fatalf("calls = %v, want %v (no event may be created)", fake.calls, wantCalls)
				}
				if got, want := editedContent(t, fake), GetI18n(locale).PollCreateFailed; want == "" || got != want {
					t.Errorf("edited content = %q, want %q", got, want)
				}
			})
		}
	}
}

func TestNativePoll_GuildScheduledEventCreateError_ReportsAndKeepsPoll(t *testing.T) {
	for _, locale := range []discordgo.Locale{discordgo.EnglishUS, discordgo.Japanese} {
		t.Run(string(locale), func(t *testing.T) {
			fake := newGuildPollSession()
			fake.guildScheduledEventCreateErr = errors.New("event create failed")
			interaction := newGuildInteraction(locale)

			if err := HandleCommand(fake, interaction, testBotUser); err != nil {
				t.Fatalf("HandleCommand returned %v, want nil", err)
			}

			wantCalls := []string{"InteractionRespond", "RequestWithBucketID", "GuildScheduledEventCreate", "InteractionResponseEdit"}
			if !reflect.DeepEqual(fake.calls, wantCalls) {
				t.Fatalf("calls = %v, want %v", fake.calls, wantCalls)
			}
			if got, want := editedContent(t, fake), GetI18n(locale).PollEventCreateFailed; want == "" || got != want {
				t.Errorf("edited content = %q, want %q", got, want)
			}
		})
	}
}

func TestNativePoll_ResponseEditError_IsSwallowed(t *testing.T) {
	for _, tt := range []struct {
		name      string
		setup     func(*fakePollSession)
		wantCalls []string
	}{
		{
			"event link edit",
			func(*fakePollSession) {},
			[]string{"InteractionRespond", "RequestWithBucketID", "GuildScheduledEventCreate", "InteractionResponseEdit"},
		},
		{
			"poll failure notice",
			func(f *fakePollSession) { f.requestWithBucketIDErr = errors.New("followup failed") },
			[]string{"InteractionRespond", "RequestWithBucketID", "InteractionResponseEdit"},
		},
		{
			"event failure notice",
			func(f *fakePollSession) { f.guildScheduledEventCreateErr = errors.New("event create failed") },
			[]string{"InteractionRespond", "RequestWithBucketID", "GuildScheduledEventCreate", "InteractionResponseEdit"},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			fake := newGuildPollSession()
			fake.interactionResponseEditErr = errors.New("edit failed")
			tt.setup(fake)
			interaction := newGuildInteraction(discordgo.EnglishUS)

			if err := HandleCommand(fake, interaction, testBotUser); err != nil {
				t.Fatalf("HandleCommand returned %v, want nil (edit errors are logged and swallowed)", err)
			}

			if !reflect.DeepEqual(fake.calls, tt.wantCalls) {
				t.Fatalf("calls = %v, want %v", fake.calls, tt.wantCalls)
			}
		})
	}
}

func TestCreateScheduledEvent_Params(t *testing.T) {
	fake := &fakePollSession{
		guildScheduledEventCreateResult: &discordgo.GuildScheduledEvent{ID: "event-1"},
	}
	i18n := I18n{VotingPeriod: "(Voting) ", PollMessage: "Poll message"}
	title := strings.Repeat("a", 150) // long enough that Name truncation is exercised
	messageURL := "https://discord.com/channels/guild-1/chan-1/msg-1"
	eventStart := time.Date(2024, time.March, 3, 0, 0, 0, 0, time.UTC)

	eventEnd := time.Date(2024, time.March, 3, 23, 59, 59, 0, time.UTC)

	_, err := createScheduledEvent(fake, "guild-1", i18n, title, messageURL, eventStart, eventEnd)
	if err != nil {
		t.Fatalf("createScheduledEvent returned unexpected error: %v", err)
	}

	if fake.guildScheduledEventCreateGuildID != "guild-1" {
		t.Errorf("guildID = %q, want %q", fake.guildScheduledEventCreateGuildID, "guild-1")
	}

	got := fake.guildScheduledEventCreateParams
	if got == nil {
		t.Fatalf("GuildScheduledEventCreate was not called with params")
	}

	wantName := truncateRunes(i18n.VotingPeriod+title, discordEventNameMaxLength)
	if got.Name != wantName {
		t.Errorf("Name = %q, want %q", got.Name, wantName)
	}
	if n := len([]rune(got.Name)); n > discordEventNameMaxLength {
		t.Errorf("Name has %d runes, want <= %d", n, discordEventNameMaxLength)
	}

	wantDescription := fmt.Sprintf("%s: %s", i18n.PollMessage, messageURL)
	if got.Description != wantDescription {
		t.Errorf("Description = %q, want %q", got.Description, wantDescription)
	}

	if got.ScheduledStartTime == nil || !got.ScheduledStartTime.Equal(eventStart) {
		t.Errorf("ScheduledStartTime = %v, want %v", got.ScheduledStartTime, eventStart)
	}

	if got.ScheduledEndTime == nil || !got.ScheduledEndTime.Equal(eventEnd) {
		t.Errorf("ScheduledEndTime = %v, want %v", got.ScheduledEndTime, eventEnd)
	}

	if got.PrivacyLevel != discordgo.GuildScheduledEventPrivacyLevelGuildOnly {
		t.Errorf("PrivacyLevel = %v, want %v", got.PrivacyLevel, discordgo.GuildScheduledEventPrivacyLevelGuildOnly)
	}
	if got.EntityType != discordgo.GuildScheduledEventEntityTypeExternal {
		t.Errorf("EntityType = %v, want %v", got.EntityType, discordgo.GuildScheduledEventEntityTypeExternal)
	}
	if got.EntityMetadata == nil || got.EntityMetadata.Location != messageURL {
		t.Errorf("EntityMetadata.Location = %+v, want %q", got.EntityMetadata, messageURL)
	}
}
