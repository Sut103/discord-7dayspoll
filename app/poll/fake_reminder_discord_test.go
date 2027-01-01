package poll

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"
)

const (
	reminderNonceTTL         = 3 * time.Minute
	reminderTestChannelID    = "111111111111111111"
	reminderTestOtherChannel = "111111111111111112"
	reminderTestPollTitle    = "Team dinner @everyone @here <@&999999999999999999> <@888888888888888888>"
)

type sentReminder struct {
	at              time.Time
	channelID       string
	Content         string                            `json:"content"`
	AllowedMentions *discordgo.MessageAllowedMentions `json:"allowed_mentions"`
	Reference       *discordgo.MessageReference       `json:"message_reference"`
	Nonce           string                            `json:"nonce"`
	EnforceNonce    bool                              `json:"enforce_nonce"`
}

// reminderDiscord stands in for Discord at the HTTP level, so that the real discordgo session's
// automatic retries take part in the tests.
type reminderDiscord struct {
	mu       sync.Mutex
	lastID   int64
	events   map[string][]*discordgo.GuildScheduledEvent
	messages map[string][]*discordgo.Message
	posted   []sentReminder
	nonces   map[string]time.Time
	requests []string

	// intercept runs before a request is handled; a non-nil result or error replaces the handling.
	intercept func(method, path string) (*http.Response, error)
	// afterPost runs once a message has been created and replaces the response to it.
	afterPost func() (*http.Response, error)
}

func newReminderDiscord() *reminderDiscord {
	return &reminderDiscord{
		events:   map[string][]*discordgo.GuildScheduledEvent{},
		messages: map[string][]*discordgo.Message{},
		nonces:   map[string]time.Time{},
	}
}

func (d *reminderDiscord) session(t *testing.T) *discordgo.Session {
	t.Helper()
	session, err := discordgo.New("Bot test-token")
	if err != nil {
		t.Fatalf("discordgo.New() error = %v", err)
	}
	session.Client = &http.Client{Transport: d}
	return session
}

func (d *reminderDiscord) nextID() string {
	id, err := strconv.ParseInt(snowflakeAt(time.Now()), 10, 64)
	if err != nil {
		panic(err)
	}
	d.lastID = max(id, d.lastID+1)
	return strconv.FormatInt(d.lastID, 10)
}

func (d *reminderDiscord) addMessage(channelID string, message *discordgo.Message) *discordgo.Message {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.appendMessage(channelID, message)
}

func (d *reminderDiscord) appendMessage(channelID string, message *discordgo.Message) *discordgo.Message {
	message.ID = d.nextID()
	message.ChannelID = channelID
	message.Timestamp = time.Now()
	if message.Author == nil {
		message.Author = &discordgo.User{ID: testBotUserID}
	}
	d.messages[channelID] = append(d.messages[channelID], message)
	return message
}

func (d *reminderDiscord) removeMessage(channelID, messageID string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.messages[channelID] = slices.DeleteFunc(d.messages[channelID], func(m *discordgo.Message) bool { return m.ID == messageID })
}

func (d *reminderDiscord) update(change func()) {
	d.mu.Lock()
	defer d.mu.Unlock()
	change()
}

// addPoll posts a poll that stays open for the given time the way a command does: after the
// command's original response, which becomes the link to the poll's event.
func (d *reminderDiscord) addPoll(channelID string, open time.Duration) *discordgo.Message {
	poll := d.addPollMessage(channelID, open)
	d.addEvent(poll, i18nByLocale[discordgo.EnglishUS])
	return poll
}

func (d *reminderDiscord) addPollMessage(channelID string, open time.Duration) *discordgo.Message {
	link := d.addMessage(channelID, &discordgo.Message{Content: i18nByLocale[discordgo.EnglishUS].PollEventPreparing})
	expiry := time.Now().Add(open)
	return d.addMessage(channelID, &discordgo.Message{
		Type:             discordgo.MessageTypeReply,
		MessageReference: &discordgo.MessageReference{ChannelID: channelID, MessageID: link.ID},
		InteractionMetadata: &discordgo.MessageInteractionMetadata{
			ID:                        link.ID,
			User:                      &discordgo.User{ID: testCreatorID},
			OriginalResponseMessageID: link.ID,
		},
		Poll: &discordgo.Poll{
			Question: discordgo.PollMedia{Text: reminderTestPollTitle},
			Expiry:   &expiry,
			Results:  &discordgo.PollResults{},
		},
	})
}

func (d *reminderDiscord) addEvent(poll *discordgo.Message, i18n I18n) *discordgo.GuildScheduledEvent {
	d.mu.Lock()
	defer d.mu.Unlock()
	url := buildMessageURL(testGuildID, poll.ChannelID, poll.ID)
	event := &discordgo.GuildScheduledEvent{
		ID:                 d.nextID(),
		GuildID:            testGuildID,
		CreatorID:          testBotUserID,
		Name:               i18n.VotingPeriod + "Team dinner",
		Description:        pollMessageFooter(i18n, url),
		ScheduledStartTime: time.Now().Add(60 * 24 * time.Hour),
		Status:             discordgo.GuildScheduledEventStatusScheduled,
		EntityType:         discordgo.GuildScheduledEventEntityTypeExternal,
		EntityMetadata:     discordgo.GuildScheduledEventEntityMetadata{Location: url},
	}
	d.events[testGuildID] = append(d.events[testGuildID], event)
	if link := d.find(poll.ChannelID, poll.InteractionMetadata.OriginalResponseMessageID); link != nil {
		link.Content = buildEventURL(testGuildID, event.ID)
	}
	return event
}

func (d *reminderDiscord) reminders() []sentReminder {
	d.mu.Lock()
	defer d.mu.Unlock()
	return slices.Clone(d.posted)
}

func (d *reminderDiscord) countRequests(method, path string) int {
	d.mu.Lock()
	defer d.mu.Unlock()
	count := 0
	for _, request := range d.requests {
		if request == method+" "+path {
			count++
		}
	}
	return count
}

func (d *reminderDiscord) RoundTrip(request *http.Request) (*http.Response, error) {
	if err := request.Context().Err(); err != nil {
		return nil, err
	}
	path := strings.TrimPrefix(request.URL.Path, "/api/v"+discordgo.APIVersion+"/")
	d.mu.Lock()
	d.requests = append(d.requests, request.Method+" "+path)
	intercept := d.intercept
	d.mu.Unlock()
	if intercept != nil {
		if response, err := intercept(request.Method, path); response != nil || err != nil {
			return response, err
		}
	}

	d.mu.Lock()
	defer d.mu.Unlock()
	parts := strings.Split(path, "/")
	switch {
	case request.Method == http.MethodGet && parts[0] == "guilds" && parts[2] == "scheduled-events":
		return jsonResponse(http.StatusOK, d.events[parts[1]]), nil
	case request.Method == http.MethodGet && parts[0] == "channels" && len(parts) == 2:
		return jsonResponse(http.StatusOK, &discordgo.Channel{ID: parts[1], GuildID: testGuildID}), nil
	case request.Method == http.MethodGet && parts[0] == "channels" && len(parts) == 4:
		if message := d.find(parts[1], parts[3]); message != nil {
			return jsonResponse(http.StatusOK, message), nil
		}
		return unknownMessageResponse(), nil
	case request.Method == http.MethodGet && parts[0] == "channels" && len(parts) == 3:
		return jsonResponse(http.StatusOK, d.messagesAfter(parts[1], request.URL.Query().Get("after"), request.URL.Query().Get("limit"))), nil
	case request.Method == http.MethodPost && parts[0] == "channels" && len(parts) == 3:
		return d.createMessage(parts[1], request.Body)
	}
	return nil, fmt.Errorf("unexpected request %s %s", request.Method, path)
}

func (d *reminderDiscord) find(channelID, messageID string) *discordgo.Message {
	for _, message := range d.messages[channelID] {
		if message.ID == messageID {
			return message
		}
	}
	return nil
}

// Like Discord, "after" returns the oldest messages following the ID, listed newest first.
func (d *reminderDiscord) messagesAfter(channelID, after, limit string) []*discordgo.Message {
	afterID, _ := strconv.ParseInt(after, 10, 64)
	count, _ := strconv.Atoi(limit)
	found := []*discordgo.Message{}
	for _, message := range d.messages[channelID] {
		if id, _ := strconv.ParseInt(message.ID, 10, 64); id > afterID && len(found) < count {
			found = append(found, message)
		}
	}
	slices.Reverse(found)
	return found
}

func (d *reminderDiscord) createMessage(channelID string, body io.Reader) (*http.Response, error) {
	sent := sentReminder{at: time.Now(), channelID: channelID}
	if err := json.NewDecoder(body).Decode(&sent); err != nil {
		return nil, err
	}
	if postedAt, ok := d.nonces[sent.Nonce]; !ok || !sent.EnforceNonce || time.Since(postedAt) > reminderNonceTTL {
		message := &discordgo.Message{Content: sent.Content}
		if sent.Reference != nil {
			if d.find(channelID, sent.Reference.MessageID) != nil {
				message.Type = discordgo.MessageTypeReply
				message.MessageReference = sent.Reference
			} else if sent.Reference.FailIfNotExists == nil || *sent.Reference.FailIfNotExists {
				return jsonResponse(http.StatusBadRequest, map[string]any{"code": 50035, "message": "Unknown message"}), nil
			}
		}
		d.appendMessage(channelID, message)
		d.nonces[sent.Nonce] = time.Now()
		d.posted = append(d.posted, sent)
	}
	if d.afterPost != nil {
		return d.afterPost()
	}
	return jsonResponse(http.StatusOK, map[string]any{"id": "1"}), nil
}

func jsonResponse(status int, body any) *http.Response {
	encoded, err := json.Marshal(body)
	if err != nil {
		panic(err)
	}
	return &http.Response{
		Status:     fmt.Sprintf("%d %s", status, http.StatusText(status)),
		StatusCode: status,
		Header:     http.Header{},
		Body:       io.NopCloser(bytes.NewReader(encoded)),
	}
}

func unknownMessageResponse() *http.Response {
	return jsonResponse(http.StatusNotFound, map[string]any{"code": discordgo.ErrCodeUnknownMessage, "message": "Unknown Message"})
}

func missingPermissionsResponse() *http.Response {
	return jsonResponse(http.StatusForbidden, map[string]any{"code": discordgo.ErrCodeMissingPermissions, "message": "Missing Permissions"})
}

func rateLimitedResponse(resetAfter time.Duration) *http.Response {
	response := jsonResponse(http.StatusTooManyRequests, map[string]any{"message": "You are being rate limited.", "retry_after": resetAfter.Seconds(), "global": false})
	response.Header.Set("Retry-After", fmt.Sprintf("%.0f", resetAfter.Seconds()))
	response.Header.Set("X-RateLimit-Limit", "5")
	response.Header.Set("X-RateLimit-Remaining", "0")
	response.Header.Set("X-RateLimit-Reset-After", fmt.Sprintf("%.3f", resetAfter.Seconds()))
	return response
}

var errConnectionLost = errors.New("connection lost")
