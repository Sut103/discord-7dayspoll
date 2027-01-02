package poll

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/bwmarrin/discordgo"
)

const (
	endingTestToken       = "ending-interaction-token"
	endingTestOtherPollID = "222222222222222223"
	endingTestOtherEvent  = "555555555555555556"
)

// shownReply is an edit of the command's reply, timed from the moment the poll ended.
type shownReply struct {
	after           time.Duration
	Content         *string          `json:"content"`
	AllowedMentions *json.RawMessage `json:"allowed_mentions"`
	Components      []struct {
		Components []discordgo.Button `json:"components"`
	} `json:"components"`
}

// endingDiscord stands in for Discord at the HTTP level, so that the real discordgo session's rate
// limit buckets and retries take part, and may be used by several handlers at once.
type endingDiscord struct {
	mu          sync.Mutex
	messages    map[string]*discordgo.Message
	events      []*discordgo.GuildScheduledEvent
	endedAt     time.Time
	replies     []shownReply
	followUps   []string
	requests    []string
	correctedAt map[string]time.Duration

	// intercept runs before a request is handled; a non-nil result or error replaces the handling.
	intercept func(request *http.Request, path string) (*http.Response, error)
}

func endingTest(t *testing.T, run func(t *testing.T, discord *endingDiscord, session *discordgo.Session)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		time.Sleep(time.Until(time.Date(2026, time.March, 1, 12, 0, 0, 0, time.UTC)))
		discord := &endingDiscord{messages: map[string]*discordgo.Message{}, correctedAt: map[string]time.Duration{}}
		discord.addPoll(testPollMessageID, testEventID)
		session, err := discordgo.New("Bot test-token")
		if err != nil {
			t.Fatalf("discordgo.New() error = %v", err)
		}
		session.Client = &http.Client{Transport: discord}
		run(t, discord, session)
	})
}

func (d *endingDiscord) addPoll(pollID, eventID string) {
	linkID := "9" + pollID[1:]
	message := newDeletablePollMessage()
	message.ID = pollID
	message.Timestamp = time.Now().Add(-time.Hour)
	message.InteractionMetadata.OriginalResponseMessageID = linkID
	expiry := time.Now().Add(72 * time.Hour)
	message.Poll.Expiry = &expiry
	message.Poll.Answers = []discordgo.PollAnswer{{
		AnswerID: 1,
		Media:    &discordgo.PollMedia{Text: getChoices(GetI18n(discordgo.EnglishUS), time.Date(2026, time.March, 8, 0, 0, 0, 0, time.UTC), 1)[0].Name},
	}}
	message.Poll.Results = &discordgo.PollResults{AnswerCounts: []*discordgo.PollAnswerCount{{ID: 1, Count: 1}}}
	d.messages[pollID] = message
	d.messages[linkID] = botMessage(linkID, buildEventURL(testGuildID, eventID), nil)
	d.addEvent(pollID, eventID)
}

func (d *endingDiscord) addEvent(pollID, eventID string) {
	end := time.Date(2026, time.March, 11, 23, 59, 59, 0, time.UTC)
	event := botEvent(eventID, buildMessageURL(testGuildID, testPollChannelID, pollID))
	event.GuildID = testGuildID
	event.Name = "(🗳️Voting)Team dinner"
	event.Status = discordgo.GuildScheduledEventStatusScheduled
	event.ScheduledStartTime = time.Date(2026, time.March, 11, 0, 0, 0, 0, time.UTC)
	event.ScheduledEndTime = &end
	d.events = append(d.events, event)
}

// Only events found through their locations let a poll have several of them.
func (d *endingDiscord) linkEventsByLocation() {
	for _, message := range d.messages {
		if message.InteractionMetadata != nil {
			message.InteractionMetadata.OriginalResponseMessageID = ""
		}
	}
}

func (d *endingDiscord) update(change func()) {
	d.mu.Lock()
	defer d.mu.Unlock()
	change()
}

func (d *endingDiscord) event(eventID string) *discordgo.GuildScheduledEvent {
	index := slices.IndexFunc(d.events, func(event *discordgo.GuildScheduledEvent) bool { return event.ID == eventID })
	if index < 0 {
		return nil
	}
	return d.events[index]
}

func (d *endingDiscord) shownReplies() []shownReply {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.replies)
}

func (d *endingDiscord) requestsMatching(fragment string) int {
	d.mu.Lock()
	defer d.mu.Unlock()
	count := 0
	for _, request := range d.requests {
		if strings.Contains(request, fragment) {
			count++
		}
	}
	return count
}

func (d *endingDiscord) RoundTrip(request *http.Request) (*http.Response, error) {
	if err := request.Context().Err(); err != nil {
		return nil, err
	}
	path := strings.TrimPrefix(request.URL.Path, "/api/v"+discordgo.APIVersion+"/")
	d.mu.Lock()
	d.requests = append(d.requests, request.Method+" "+path)
	intercept := d.intercept
	d.mu.Unlock()
	if intercept != nil {
		if response, err := intercept(request, path); response != nil || err != nil {
			return response, err
		}
	}

	d.mu.Lock()
	defer d.mu.Unlock()
	parts := strings.Split(path, "/")
	switch {
	case request.Method == http.MethodPost && parts[0] == "interactions":
		return jsonResponse(http.StatusOK, struct{}{}), nil
	case request.Method == http.MethodPost && strings.HasSuffix(path, "/expire"):
		message := d.messages[parts[3]]
		d.endedAt = time.Now()
		ended := d.endedAt
		message.Poll.Expiry = &ended
		message.Poll.Results.Finalized = true
		return jsonResponse(http.StatusOK, message), nil
	case request.Method == http.MethodPatch && parts[0] == "webhooks":
		reply := shownReply{after: time.Since(d.endedAt)}
		if err := json.NewDecoder(request.Body).Decode(&reply); err != nil {
			return nil, err
		}
		d.replies = append(d.replies, reply)
		return jsonResponse(http.StatusOK, map[string]any{"id": "1"}), nil
	case request.Method == http.MethodPost && parts[0] == "webhooks":
		d.followUps = append(d.followUps, path)
		return jsonResponse(http.StatusOK, map[string]any{"id": "2"}), nil
	case request.Method == http.MethodPost && parts[0] == "channels":
		return jsonResponse(http.StatusOK, map[string]any{"id": "3"}), nil
	case request.Method == http.MethodGet && parts[0] == "channels":
		if message := d.messages[parts[3]]; message != nil {
			return jsonResponse(http.StatusOK, message), nil
		}
		return unknownMessageResponse(), nil
	case request.Method == http.MethodGet && parts[0] == "guilds" && len(parts) == 3:
		return jsonResponse(http.StatusOK, d.events), nil
	case parts[0] == "guilds" && len(parts) == 4:
		event := d.event(parts[3])
		if event == nil {
			return jsonResponse(http.StatusNotFound, map[string]any{"code": unknownScheduledEventErrorCode, "message": "Unknown Guild Scheduled Event"}), nil
		}
		if request.Method == http.MethodPatch {
			var edit discordgo.GuildScheduledEventParams
			if err := json.NewDecoder(request.Body).Decode(&edit); err != nil {
				return nil, err
			}
			event.Name = edit.Name
			if edit.ScheduledStartTime != nil {
				event.ScheduledStartTime = *edit.ScheduledStartTime
			}
			d.correctedAt[event.ID] = time.Since(d.endedAt)
		}
		return jsonResponse(http.StatusOK, event), nil
	}
	return nil, fmt.Errorf("unexpected request %s %s", request.Method, path)
}

// queuedSession takes over the queueing discordgo does with a mutex per endpoint, because synctest
// does not see a goroutine waiting for a mutex as waiting and would never let the time pass.
type queuedSession struct {
	pollSession
	channelMessages, guildEvents chan struct{}
}

func newQueuedSession(session pollSession) queuedSession {
	return queuedSession{pollSession: session, channelMessages: make(chan struct{}, 1), guildEvents: make(chan struct{}, 1)}
}

func (s queuedSession) ChannelMessage(channelID, messageID string, options ...discordgo.RequestOption) (*discordgo.Message, error) {
	s.channelMessages <- struct{}{}
	defer func() { <-s.channelMessages }()
	return s.pollSession.ChannelMessage(channelID, messageID, options...)
}

func (s queuedSession) GuildScheduledEvents(guildID string, userCount bool, options ...discordgo.RequestOption) ([]*discordgo.GuildScheduledEvent, error) {
	s.guildEvents <- struct{}{}
	defer func() { <-s.guildEvents }()
	return s.pollSession.GuildScheduledEvents(guildID, userCount, options...)
}

func endingInteraction(interaction *discordgo.Interaction) *discordgo.Interaction {
	interaction = inGuild(interaction)
	interaction.ID = "999999999999999999"
	interaction.AppID = "777777777777777777"
	interaction.Token = endingTestToken
	return interaction
}

func (d *endingDiscord) end(t *testing.T, session pollSession) {
	t.Helper()
	d.endWith(t, session, withSlashCommandData(endingInteraction(newCreatorInteraction()), testPollMessageID))
}

func (d *endingDiscord) endWith(t *testing.T, session pollSession, interaction *discordgo.Interaction) {
	t.Helper()
	if err := HandleCommand(session, interaction, testBotUser); err != nil {
		t.Fatalf("HandleCommand returned unexpected error: %v", err)
	}
}

// postResult delivers the message Discord posts for an ended poll, whose handling corrects its events.
func (d *endingDiscord) postResult(session pollSession, guildID, pollID string) {
	message := newPollResultMessage()
	message.GuildID = guildID
	message.MessageReference.MessageID = pollID
	go CorrectEventsFromResultMessage(session, message, testBotUserID)
}

func (d *endingDiscord) assertCompletionKept(t *testing.T, locale discordgo.Locale) {
	t.Helper()
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.replies) == 0 {
		t.Fatal("the completion was not shown")
	}
	if d.replies[0].Components != nil {
		t.Errorf("the completion was first shown with components %+v, want none", d.replies[0].Components)
	}
	want := GetI18n(locale).PollEndSuccess
	for _, reply := range d.replies {
		if reply.Content != nil && *reply.Content != want {
			t.Errorf("content = %q, want it to stay %q", *reply.Content, want)
		}
	}
	if d.replies[0].Content == nil {
		t.Error("the completion was first shown without its content")
	}
	if len(d.followUps) != 0 {
		t.Errorf("posted %v, want no new message", d.followUps)
	}
}

func (d *endingDiscord) assertNoButton(t *testing.T) {
	t.Helper()
	synctest.Wait()
	d.assertCompletionKept(t, discordgo.EnglishUS)
	if replies := d.shownReplies(); len(replies) != 1 {
		t.Errorf("shown %+v, want only the completion without a button", replies)
	}
}

func (d *endingDiscord) assertButtonAddedAt(t *testing.T, want time.Duration) {
	t.Helper()
	d.assertButtonAdded(t, discordgo.EnglishUS, "Edit event", want, want)
}

func (d *endingDiscord) assertButtonAdded(t *testing.T, locale discordgo.Locale, label string, earliest, latest time.Duration) {
	t.Helper()
	synctest.Wait()
	d.assertCompletionKept(t, locale)
	replies := d.shownReplies()
	if len(replies) != 2 {
		t.Fatalf("shown %+v, want the completion and then its button", replies)
	}
	added := replies[1]
	if added.after < earliest || added.after > latest {
		t.Errorf("button added %v after the poll ended, want it between %v and %v", added.after, earliest, latest)
	}
	if len(added.Components) != 1 || len(added.Components[0].Components) != 1 {
		t.Fatalf("components = %+v, want one button", added.Components)
	}
	if button := added.Components[0].Components[0]; button.CustomID != openEditButtonID || button.Label != label || button.Disabled {
		t.Errorf("button = %+v, want an enabled %q button for the poll", button, label)
	}
	if added.AllowedMentions == nil {
		t.Error("the update does not turn off mentions")
	} else if mentions := string(*added.AllowedMentions); mentions != `{"parse":null,"replied_user":false}` && mentions != `{"parse":[],"replied_user":false}` {
		t.Errorf("allowed mentions = %s, want none", mentions)
	}
}
