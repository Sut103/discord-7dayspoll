package poll

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"
)

const (
	votersTestApplicationID = "777777777777777777"
	votersTestToken         = "voters-interaction-token"
	votersTestPollTitle     = "Team dinner"

	// Discord's default and maximum number of users in one response about an answer's voters.
	defaultVotersPage = 25
	maxVotersPage     = 100
)

type shownMessage struct {
	content         string
	ephemeral       bool
	allowedMentions *discordgo.MessageAllowedMentions
	shownAt         time.Time
}

// votersDiscord stands in for Discord at the HTTP level, so that paging, rate limits, and the
// requests discordgo itself sends take part in the tests.
type votersDiscord struct {
	mu       sync.Mutex
	messages map[string]*discordgo.Message
	users    map[string]*discordgo.User
	members  map[string]*discordgo.Member
	// votes holds the IDs of the users who chose each answer.
	votes map[int][]string

	// intercept runs before a request is handled; a non-nil result or error replaces the handling.
	intercept func(method, path string, query url.Values) (*http.Response, error)

	acknowledgedAt time.Time
	pending        *shownMessage
	// shown holds what the user sees: the edited original response, then the follow-ups.
	shown []shownMessage
}

func newVotersDiscord(answers ...string) *votersDiscord {
	poll := &discordgo.Message{
		ID:                  testPollMessageID,
		ChannelID:           testPollChannelID,
		Author:              &discordgo.User{ID: testBotUserID},
		InteractionMetadata: &discordgo.MessageInteractionMetadata{User: &discordgo.User{ID: testCreatorID}},
		Poll: &discordgo.Poll{
			Question: discordgo.PollMedia{Text: votersTestPollTitle},
			Results:  &discordgo.PollResults{},
		},
	}
	for i, answer := range answers {
		poll.Poll.Answers = append(poll.Poll.Answers, discordgo.PollAnswer{AnswerID: i + 1, Media: &discordgo.PollMedia{Text: answer}})
	}
	return &votersDiscord{
		messages: map[string]*discordgo.Message{testPollMessageID: poll},
		users:    map[string]*discordgo.User{},
		members:  map[string]*discordgo.Member{},
		votes:    map[int][]string{},
	}
}

func (d *votersDiscord) poll() *discordgo.Message {
	return d.messages[testPollMessageID]
}

// addVoter adds a member whose nickname is the given name and who chose the given answers.
func (d *votersDiscord) addVoter(nick string, answerIDs ...int) string {
	id := strconv.Itoa(800000000000000000 + len(d.users))
	user := &discordgo.User{ID: id, Username: "user" + id, GlobalName: "Account " + id}
	d.users[id] = user
	d.members[id] = &discordgo.Member{Nick: nick, User: user}
	for _, answerID := range answerIDs {
		d.votes[answerID] = append(d.votes[answerID], id)
	}
	return id
}

func (d *votersDiscord) session(t *testing.T) *discordgo.Session {
	t.Helper()
	session, err := discordgo.New("Bot test-token")
	if err != nil {
		t.Fatalf("discordgo.New() error = %v", err)
	}
	session.Client = &http.Client{Transport: d}
	return session
}

func (d *votersDiscord) RoundTrip(request *http.Request) (*http.Response, error) {
	if err := request.Context().Err(); err != nil {
		return nil, err
	}
	path := strings.TrimPrefix(request.URL.Path, "/api/v"+discordgo.APIVersion+"/")
	query := request.URL.Query()
	if d.intercept != nil {
		if response, err := d.intercept(request.Method, path, query); response != nil || err != nil {
			return response, err
		}
	}

	d.mu.Lock()
	defer d.mu.Unlock()
	parts := strings.Split(path, "/")
	switch {
	case request.Method == http.MethodPost && parts[0] == "interactions":
		var response struct {
			Type discordgo.InteractionResponseType
			Data shownMessageBody
		}
		if err := json.NewDecoder(request.Body).Decode(&response); err != nil {
			return nil, err
		}
		d.acknowledgedAt = time.Now()
		message := response.Data.shown()
		if response.Type == discordgo.InteractionResponseDeferredChannelMessageWithSource {
			d.pending = &message
		} else {
			d.shown = append(d.shown, message)
		}
		return jsonResponse(http.StatusOK, struct{}{}), nil
	case request.Method == http.MethodPatch && path == "webhooks/"+votersTestApplicationID+"/"+votersTestToken+"/messages/@original":
		return d.show(request, func(message shownMessage) {
			message.ephemeral = d.pending != nil && d.pending.ephemeral
			if len(d.shown) == 0 {
				d.shown = append(d.shown, message)
			} else {
				d.shown[0] = message
			}
		})
	case request.Method == http.MethodPost && path == "webhooks/"+votersTestApplicationID+"/"+votersTestToken:
		return d.show(request, func(message shownMessage) { d.shown = append(d.shown, message) })
	case request.Method == http.MethodPatch && strings.HasPrefix(path, "webhooks/"+votersTestApplicationID+"/"+votersTestToken+"/messages/"):
		index, err := strconv.Atoi(parts[4])
		if err != nil || index < 1 || index >= len(d.shown) {
			return unknownMessageResponse(), nil
		}
		return d.show(request, func(message shownMessage) {
			message.ephemeral = d.shown[index].ephemeral
			d.shown[index] = message
		})
	case request.Method == http.MethodGet && parts[0] == "channels" && len(parts) == 4 && parts[2] == "messages":
		if message := d.messages[parts[3]]; message != nil && message.ChannelID == parts[1] {
			return jsonResponse(http.StatusOK, message), nil
		}
		return unknownMessageResponse(), nil
	case request.Method == http.MethodGet && parts[0] == "channels" && len(parts) == 6 && parts[2] == "polls" && parts[4] == "answers":
		if message := d.messages[parts[3]]; message == nil || message.ChannelID != parts[1] {
			return unknownMessageResponse(), nil
		}
		answerID, err := strconv.Atoi(parts[5])
		if err != nil {
			return nil, err
		}
		return d.votersPage(answerID, query)
	case request.Method == http.MethodGet && parts[0] == "guilds" && parts[1] == testGuildID && len(parts) == 4 && parts[2] == "members":
		if member := d.members[parts[3]]; member != nil {
			return jsonResponse(http.StatusOK, member), nil
		}
		return jsonResponse(http.StatusNotFound, map[string]any{"code": discordgo.ErrCodeUnknownMember, "message": "Unknown Member"}), nil
	}
	return nil, fmt.Errorf("unexpected request %s %s", request.Method, path)
}

type shownMessageBody struct {
	Content         string                            `json:"content"`
	Flags           discordgo.MessageFlags            `json:"flags"`
	AllowedMentions *discordgo.MessageAllowedMentions `json:"allowed_mentions"`
}

func (b shownMessageBody) shown() shownMessage {
	return shownMessage{
		content:         b.Content,
		ephemeral:       b.Flags&discordgo.MessageFlagsEphemeral != 0,
		allowedMentions: b.AllowedMentions,
		shownAt:         time.Now(),
	}
}

func (d *votersDiscord) show(request *http.Request, add func(shownMessage)) (*http.Response, error) {
	var body shownMessageBody
	if err := json.NewDecoder(request.Body).Decode(&body); err != nil {
		return nil, err
	}
	if length := utf16Length(body.Content); length == 0 || length > discordContentMaxLength {
		return jsonResponse(http.StatusBadRequest, map[string]any{"code": 50035, "message": "Invalid Form Body"}), nil
	}
	add(body.shown())
	// A follow-up is identified by its position, so that it can be edited later.
	return jsonResponse(http.StatusOK, map[string]any{"id": strconv.Itoa(len(d.shown) - 1)}), nil
}

func (d *votersDiscord) votersPage(answerID int, query url.Values) (*http.Response, error) {
	limit := defaultVotersPage
	if value := query.Get("limit"); value != "" {
		parsed, err := strconv.Atoi(value)
		if err != nil || parsed < 1 || parsed > maxVotersPage {
			return jsonResponse(http.StatusBadRequest, map[string]any{"code": 50035, "message": "Invalid Form Body"}), nil
		}
		limit = parsed
	}
	page := []*discordgo.User{}
	for _, id := range slices.Sorted(slices.Values(d.votes[answerID])) {
		if id > query.Get("after") && len(page) < limit {
			page = append(page, d.users[id])
		}
	}
	return jsonResponse(http.StatusOK, map[string]any{"users": page}), nil
}

func (d *votersDiscord) contents() []string {
	d.mu.Lock()
	defer d.mu.Unlock()
	contents := make([]string, 0, len(d.shown))
	for _, message := range d.shown {
		contents = append(contents, message.content)
	}
	return contents
}

func viewVotersInteraction(data discordgo.ApplicationCommandInteractionData) *discordgo.Interaction {
	interaction := newBystanderInteraction()
	interaction.ID = "999999999999999999"
	interaction.AppID = votersTestApplicationID
	interaction.Token = votersTestToken
	interaction.GuildID = testGuildID
	interaction.Data = data
	return interaction
}

func viewVotersFromMenu(message *discordgo.Message) *discordgo.Interaction {
	return viewVotersInteraction(discordgo.ApplicationCommandInteractionData{
		Name:        "View Voters",
		CommandType: discordgo.MessageApplicationCommand,
		TargetID:    message.ID,
		Resolved:    &discordgo.ApplicationCommandInteractionDataResolved{Messages: map[string]*discordgo.Message{message.ID: message}},
	})
}

func viewVotersFromSlash(reference string) *discordgo.Interaction {
	return viewVotersInteraction(discordgo.ApplicationCommandInteractionData{
		Name:        "poll-voters",
		CommandType: discordgo.ChatApplicationCommand,
		Options:     []*discordgo.ApplicationCommandInteractionDataOption{stringOption("message", reference)},
	})
}

func viewVoters(t *testing.T, d *votersDiscord, interaction *discordgo.Interaction) []shownMessage {
	t.Helper()
	if err := HandleCommand(d.session(t), interaction, testBotUser); err != nil {
		t.Fatalf("HandleCommand returned unexpected error: %v", err)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.shown) == 0 {
		t.Fatal("nothing was shown to the user")
	}
	for i, message := range d.shown {
		if !message.ephemeral {
			t.Errorf("message %d is visible to others: %q", i, message.content)
		}
	}
	return slices.Clone(d.shown)
}

// listedNames returns the names as Discord renders them.
func listedNames(t *testing.T, messages []shownMessage) []string {
	t.Helper()
	var names []string
	for _, message := range messages {
		for line := range strings.Lines(message.content) {
			item, ok := strings.CutPrefix(strings.TrimSuffix(line, "\n"), "- ")
			if !ok {
				continue
			}
			name, ok := unescapeMarkdown(item)
			if !ok {
				t.Errorf("name %q contains formatting", item)
			}
			names = append(names, name)
		}
	}
	return names
}

func sortedCopy(names []string) []string {
	return slices.Sorted(slices.Values(names))
}

func (d *votersDiscord) nicknames() []string {
	var names []string
	for member := range maps.Values(d.members) {
		names = append(names, member.Nick)
	}
	return sortedCopy(names)
}
