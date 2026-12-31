package bot

import (
	"7dayspoll/poll"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"reflect"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"
)

const (
	testGuildID       = "111111111111111111"
	testBotUserID     = "222222222222222222"
	testOtherUserID   = "333333333333333333"
	testCreatorID     = "444444444444444444"
	testOpenPollID    = "555555555555555555"
	testEndedPollID   = "666666666666666666"
	testApplicationID = "777777777777777777"

	pollFunctionPrefix = "7dayspoll/poll."
)

type apiCall struct {
	process string
	method  string
	url     string
	body    string
}

// fakeDiscord answers every request in memory, so the production handlers and poll functions run
// unmodified without reaching Discord.
type fakeDiscord struct {
	channelID string
	resources map[string]any
	calls     []apiCall
}

var lastChannelNumber atomic.Int64

// The poll package caches a channel's polls for the whole process, so each run needs a channel of its own.
func newFakeDiscord() *fakeDiscord {
	channelID := fmt.Sprintf("9%017d", lastChannelNumber.Add(1))
	openPoll := pollMessage(channelID, testOpenPollID, false)
	endedPoll := pollMessage(channelID, testEndedPollID, true)
	openPollEvent := votingEvent(channelID, testOpenPollID, "888888888888888881")
	endedPollEvent := votingEvent(channelID, testEndedPollID, "888888888888888882")

	return &fakeDiscord{
		channelID: channelID,
		resources: map[string]any{
			discordgo.EndpointChannelMessages(channelID):                          []any{openPoll, endedPoll},
			discordgo.EndpointChannelMessage(channelID, openPoll.ID):              openPoll,
			discordgo.EndpointChannelMessage(channelID, endedPoll.ID):             endedPoll,
			discordgo.EndpointGuildScheduledEvents(testGuildID):                   []any{openPollEvent, endedPollEvent},
			discordgo.EndpointGuildScheduledEvent(testGuildID, openPollEvent.ID):  openPollEvent,
			discordgo.EndpointGuildScheduledEvent(testGuildID, endedPollEvent.ID): endedPollEvent,
		},
	}
}

func pollMessage(channelID, messageID string, finalized bool) *discordgo.Message {
	return &discordgo.Message{
		ID:        messageID,
		ChannelID: channelID,
		Author:    &discordgo.User{ID: testBotUserID},
		InteractionMetadata: &discordgo.MessageInteractionMetadata{
			User: &discordgo.User{ID: testCreatorID},
		},
		Poll: &discordgo.Poll{
			Question: discordgo.PollMedia{Text: "Team meetup"},
			Results:  &discordgo.PollResults{Finalized: finalized},
		},
	}
}

func votingEvent(channelID, pollMessageID, eventID string) *discordgo.GuildScheduledEvent {
	return &discordgo.GuildScheduledEvent{
		ID:                 eventID,
		GuildID:            testGuildID,
		CreatorID:          testBotUserID,
		Name:               poll.GetI18n(discordgo.EnglishUS).VotingPeriod + "Team meetup",
		ScheduledStartTime: time.Date(2099, time.January, 1, 0, 0, 0, 0, time.UTC),
		Status:             discordgo.GuildScheduledEventStatusScheduled,
		EntityType:         discordgo.GuildScheduledEventEntityTypeExternal,
		EntityMetadata: discordgo.GuildScheduledEventEntityMetadata{
			Location: fmt.Sprintf("https://discord.com/channels/%s/%s/%s", testGuildID, channelID, pollMessageID),
		},
	}
}

func (d *fakeDiscord) RoundTrip(request *http.Request) (*http.Response, error) {
	var body []byte
	if request.Body != nil {
		var err error
		if body, err = io.ReadAll(request.Body); err != nil {
			return nil, err
		}
	}
	d.calls = append(d.calls, apiCall{
		process: callingProcess(),
		method:  request.Method,
		url:     d.withoutChannelID(request.URL.String()),
		body:    d.withoutChannelID(string(body)),
	})

	var resource any = struct{}{}
	if request.Method == http.MethodGet {
		endpoint, _, _ := strings.Cut(request.URL.String(), "?")
		if found, ok := d.resources[endpoint]; ok {
			resource = found
		}
	}
	response, err := json.Marshal(resource)
	if err != nil {
		return nil, err
	}
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{},
		Body:       io.NopCloser(bytes.NewReader(response)),
		Request:    request,
	}, nil
}

func (d *fakeDiscord) withoutChannelID(text string) string {
	return strings.ReplaceAll(text, d.channelID, "{channel}")
}

// Different processes can send identical requests, so each request also records the poll function
// that was entered from outside the poll package.
func callingProcess() string {
	callers := make([]uintptr, 128)
	frames := runtime.CallersFrames(callers[:runtime.Callers(1, callers)])
	process := ""
	for {
		frame, more := frames.Next()
		if strings.HasPrefix(frame.Function, pollFunctionPrefix) {
			process = frame.Function
		}
		if !more {
			return process
		}
	}
}

func recordCalls(t *testing.T, run func(s *discordgo.Session, channelID string)) []apiCall {
	t.Helper()
	discord := newFakeDiscord()
	session, err := discordgo.New("Bot test-token")
	if err != nil {
		t.Fatalf("discordgo.New() error = %v", err)
	}
	session.Client = &http.Client{Transport: discord}
	session.State.User = &discordgo.User{ID: testBotUserID}
	run(session, discord.channelID)
	return discord.calls
}

// Expected requests come from calling the poll function directly, because fixed values would make
// this test fail whenever the wording or responses in app/poll change.
func assertDispatches(t *testing.T, handle func(s *discordgo.Session, channelID string), process any, argument func(channelID string) any) {
	t.Helper()
	function := reflect.ValueOf(process)
	receivesBotUserID := function.Type().NumIn() == 3
	callDirectly := func(botUserID string) []apiCall {
		return recordCalls(t, func(s *discordgo.Session, channelID string) {
			arguments := []reflect.Value{reflect.ValueOf(s), reflect.ValueOf(argument(channelID))}
			if receivesBotUserID {
				arguments = append(arguments, reflect.ValueOf(botUserID))
			}
			function.Call(arguments)
		})
	}

	want := callDirectly(testBotUserID)
	if len(want) == 0 {
		t.Fatal("the expected process sends no request, so its call cannot be observed")
	}
	for _, call := range want {
		if call.process == "" {
			t.Fatalf("the process that sent %s %s is unknown", call.method, call.url)
		}
	}
	if receivesBotUserID && reflect.DeepEqual(callDirectly(testOtherUserID), want) {
		t.Fatal("the expected process behaves the same for another user ID, so the ID it receives cannot be observed")
	}

	if got := recordCalls(t, handle); !reflect.DeepEqual(got, want) {
		t.Errorf("handler sent\n%s\nwant\n%s", describeCalls(got), describeCalls(want))
	}
}

func describeCalls(calls []apiCall) string {
	if len(calls) == 0 {
		return "  (no request)"
	}
	lines := make([]string, 0, len(calls))
	for _, call := range calls {
		lines = append(lines, fmt.Sprintf("  %s: %s %s %s", call.process, call.method, call.url, call.body))
	}
	return strings.Join(lines, "\n")
}

type interactionBuilder func(channelID string) *discordgo.InteractionCreate

func newInteraction(interactionType discordgo.InteractionType, channelID string, data discordgo.InteractionData) *discordgo.InteractionCreate {
	return &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{
		ID:        "999999999999999999",
		AppID:     testApplicationID,
		Type:      interactionType,
		Data:      data,
		GuildID:   testGuildID,
		ChannelID: channelID,
		Member:    &discordgo.Member{User: &discordgo.User{ID: testCreatorID}},
		Token:     "test-interaction-token",
		Locale:    discordgo.EnglishUS,
	}}
}

func namedInteraction(interactionType discordgo.InteractionType, name string, options ...*discordgo.ApplicationCommandInteractionDataOption) interactionBuilder {
	return func(channelID string) *discordgo.InteractionCreate {
		return newInteraction(interactionType, channelID, discordgo.ApplicationCommandInteractionData{
			Name:     name,
			TargetID: testOpenPollID,
			Resolved: &discordgo.ApplicationCommandInteractionDataResolved{
				Messages: map[string]*discordgo.Message{testOpenPollID: pollMessage(channelID, testOpenPollID, false)},
			},
			Options: options,
		})
	}
}

func command(name string, options ...*discordgo.ApplicationCommandInteractionDataOption) interactionBuilder {
	return namedInteraction(discordgo.InteractionApplicationCommand, name, options...)
}

func autocomplete(name string, options ...*discordgo.ApplicationCommandInteractionDataOption) interactionBuilder {
	return namedInteraction(discordgo.InteractionApplicationCommandAutocomplete, name, options...)
}

func stringOption(name, value string) *discordgo.ApplicationCommandInteractionDataOption {
	return &discordgo.ApplicationCommandInteractionDataOption{
		Name:  name,
		Type:  discordgo.ApplicationCommandOptionString,
		Value: value,
	}
}

func button(customID string) interactionBuilder {
	return func(channelID string) *discordgo.InteractionCreate {
		return newInteraction(discordgo.InteractionMessageComponent, channelID, discordgo.MessageComponentInteractionData{CustomID: customID})
	}
}

func modal(customID string, inputs ...discordgo.MessageComponent) interactionBuilder {
	return func(channelID string) *discordgo.InteractionCreate {
		return newInteraction(discordgo.InteractionModalSubmit, channelID, discordgo.ModalSubmitInteractionData{CustomID: customID, Components: inputs})
	}
}

func TestBotHandler_CallsProcessOfEachInteraction(t *testing.T) {
	pollOption := stringOption("message", testOpenPollID)
	emptyQueryOption := stringOption("message", "")
	// Rejected input keeps the requests independent of the current time.
	invalidTimeOption := stringOption("start-time", "invalid")
	invalidDateInput := &discordgo.TextInput{CustomID: "start-date", Value: "invalid"}

	tests := []struct {
		name        string
		interaction interactionBuilder
		process     any
	}{
		{"poll command", command("poll", invalidTimeOption), poll.NativePoll},
		{"Create Poll command", command("Create Poll"), poll.CreateFromMessage},
		{"End Poll command", command("End Poll"), poll.EndFromMessage},
		{"poll-end command", command("poll-end", pollOption), poll.EndFromSlash},
		{"Cancel Event command", command("Cancel Event"), poll.DeleteFromMessage},
		{"poll-cancel command", command("poll-cancel", pollOption), poll.DeleteFromSlash},
		{"Edit Event command", command("Edit Event"), poll.EditFromMessage},
		{"poll-edit command", command("poll-edit", pollOption), poll.EditFromSlash},
		{"poll-end autocomplete", autocomplete("poll-end", emptyQueryOption), poll.Autocomplete},
		{"poll-cancel autocomplete", autocomplete("poll-cancel", emptyQueryOption), poll.DeleteAutocomplete},
		{"poll-edit autocomplete", autocomplete("poll-edit", emptyQueryOption), poll.EditAutocomplete},
		{"delete button", button("poll-delete:confirm:" + testOpenPollID), poll.HandleDeleteButton},
		{"form retry button", button("poll-retry:create:v1"), poll.HandleFormRetryButton},
		{"edit event form", modal("poll-edit:" + testOpenPollID), poll.HandleEditModal},
		{"create poll form", modal("poll-create", invalidDateInput), poll.HandleCreateModal},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assertDispatches(t,
				func(s *discordgo.Session, channelID string) { botHandler(s, tt.interaction(channelID)) },
				tt.process,
				func(channelID string) any { return tt.interaction(channelID).Interaction },
			)
		})
	}
}

func TestBotHandler_CallsNoProcessForUnregisteredInteraction(t *testing.T) {
	tests := []struct {
		name        string
		interaction interactionBuilder
	}{
		{"unregistered command", command("unknown-command")},
		{"autocomplete of an unregistered command", autocomplete("unknown-command")},
		{"autocomplete of a command without it", autocomplete("poll")},
		{"button with an unregistered custom ID", button("other:confirm:1")},
		{"button with a form's custom ID", button("poll-create")},
		{"form with an unregistered custom ID", modal("other:modal:1")},
		{"form with a button's custom ID", modal("poll-retry:create:v1")},
		{"ping", namedInteraction(discordgo.InteractionPing, "poll")},
		{"unknown interaction type", namedInteraction(discordgo.InteractionType(99), "poll")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assertCallsNoProcess(t, func(s *discordgo.Session, channelID string) { botHandler(s, tt.interaction(channelID)) })
		})
	}
}

func TestReadyHandler_CorrectsEventsOnStartup(t *testing.T) {
	assertDispatches(t,
		func(s *discordgo.Session, _ string) {
			s.State.User = &discordgo.User{ID: testOtherUserID}
			readyHandler(s, readyEvent(&discordgo.User{ID: testBotUserID}))
		},
		poll.CorrectEventsOnStartup,
		func(string) any { return []string{testGuildID} },
	)
}

func TestReadyHandler_CallsNoProcessWithoutUser(t *testing.T) {
	assertCallsNoProcess(t, func(s *discordgo.Session, _ string) { readyHandler(s, readyEvent(nil)) })
}

func TestMessageCreateHandler_CorrectsEventsFromResultMessage(t *testing.T) {
	assertDispatches(t,
		func(s *discordgo.Session, channelID string) {
			messageCreateHandler(s, &discordgo.MessageCreate{Message: pollResultMessage(channelID)})
		},
		poll.CorrectEventsFromResultMessage,
		func(channelID string) any { return pollResultMessage(channelID) },
	)
}

func TestMessageCreateHandler_CallsNoProcessWithoutUser(t *testing.T) {
	assertCallsNoProcess(t, func(s *discordgo.Session, channelID string) {
		s.State.User = nil
		messageCreateHandler(s, &discordgo.MessageCreate{Message: pollResultMessage(channelID)})
	})
}

func readyEvent(user *discordgo.User) *discordgo.Ready {
	return &discordgo.Ready{User: user, Guilds: []*discordgo.Guild{{ID: testGuildID}}}
}

func pollResultMessage(channelID string) *discordgo.Message {
	const messageTypePollResult = discordgo.MessageType(46)
	return &discordgo.Message{
		Type:             messageTypePollResult,
		ChannelID:        channelID,
		GuildID:          testGuildID,
		Author:           &discordgo.User{ID: testOtherUserID},
		MessageReference: &discordgo.MessageReference{ChannelID: channelID, MessageID: testEndedPollID},
	}
}

func assertCallsNoProcess(t *testing.T, handle func(s *discordgo.Session, channelID string)) {
	t.Helper()
	if calls := recordCalls(t, handle); len(calls) != 0 {
		t.Errorf("handler sent\n%s\nwant no request", describeCalls(calls))
	}
}
