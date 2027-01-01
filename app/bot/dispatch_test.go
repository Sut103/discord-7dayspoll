package bot

import (
	"7dayspoll/poll"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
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
	// No event is linked to this poll, so canceling it is possible but editing its event is not.
	testEventlessPollID = "555555555555555550"

	testInteractionID    = "999999999999999999"
	testInteractionToken = "test-interaction-token"
	testPollTitle        = "Team meetup"
	testOpenEventID      = "888888888888888881"
	testEndedEventID     = "888888888888888882"

	channelPlaceholder = "{channel}"
)

var testI18n = poll.GetI18n(discordgo.EnglishUS)

type apiCall struct {
	method string
	url    string
	body   string
}

// fakeDiscord answers every request in memory, so the production handlers and poll functions run
// unmodified without reaching Discord.
type fakeDiscord struct {
	channelID string
	resources map[string]any
	// latencies delays the responses to GET requests by endpoint.
	latencies map[string]time.Duration
	// failures answers the GET requests to an endpoint with an error status.
	failures map[string]int
	calls    []apiCall
}

var lastChannelNumber atomic.Int64

// The poll package caches a channel's polls for the whole process, so each run needs a channel of its own.
func newFakeDiscord() *fakeDiscord {
	channelID := fmt.Sprintf("9%017d", lastChannelNumber.Add(1))
	openPoll := pollMessage(channelID, testOpenPollID, false)
	endedPoll := pollMessage(channelID, testEndedPollID, true)
	eventlessPoll := pollMessage(channelID, testEventlessPollID, false)
	openPollEvent := votingEvent(channelID, testOpenPollID, testOpenEventID)
	endedPollEvent := votingEvent(channelID, testEndedPollID, testEndedEventID)

	return &fakeDiscord{
		channelID: channelID,
		resources: map[string]any{
			discordgo.EndpointChannelMessages(channelID):                          []any{openPoll, endedPoll, eventlessPoll},
			discordgo.EndpointChannelMessage(channelID, openPoll.ID):              openPoll,
			discordgo.EndpointChannelMessage(channelID, endedPoll.ID):             endedPoll,
			discordgo.EndpointGuildScheduledEvents(testGuildID):                   []any{openPollEvent, endedPollEvent},
			discordgo.EndpointGuildScheduledEvent(testGuildID, openPollEvent.ID):  openPollEvent,
			discordgo.EndpointGuildScheduledEvent(testGuildID, endedPollEvent.ID): endedPollEvent,
			discordgo.EndpointPollAnswerVoters(channelID, openPoll.ID, 1):         map[string]any{"users": []any{}},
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
			Question: discordgo.PollMedia{Text: testPollTitle},
			Answers:  []discordgo.PollAnswer{{AnswerID: 1, Media: &discordgo.PollMedia{Text: "08/29 (Fri)"}}},
			Results:  &discordgo.PollResults{Finalized: finalized},
		},
	}
}

func votingEvent(channelID, pollMessageID, eventID string) *discordgo.GuildScheduledEvent {
	return &discordgo.GuildScheduledEvent{
		ID:                 eventID,
		GuildID:            testGuildID,
		CreatorID:          testBotUserID,
		Name:               testI18n.VotingPeriod + testPollTitle,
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
		method: request.Method,
		url:    d.withoutChannelID(request.URL.String()),
		body:   d.withoutChannelID(string(body)),
	})

	var resource any = struct{}{}
	status := http.StatusOK
	if request.Method == http.MethodGet {
		endpoint, _, _ := strings.Cut(request.URL.String(), "?")
		time.Sleep(d.latencies[endpoint])
		if found, ok := d.resources[endpoint]; ok {
			resource = found
		}
		if failure, ok := d.failures[endpoint]; ok {
			resource, status = struct{}{}, failure
		}
	}
	response, err := json.Marshal(resource)
	if err != nil {
		return nil, err
	}
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{},
		Body:       io.NopCloser(bytes.NewReader(response)),
		Request:    request,
	}, nil
}

func (d *fakeDiscord) withoutChannelID(text string) string {
	return strings.ReplaceAll(text, d.channelID, channelPlaceholder)
}

func recordCalls(t *testing.T, run func(s *discordgo.Session, channelID string)) []apiCall {
	t.Helper()
	discord := newFakeDiscord()
	run(newSession(t, discord), discord.channelID)
	return discord.calls
}

func newSession(t *testing.T, discord *fakeDiscord) *discordgo.Session {
	t.Helper()
	session, err := discordgo.New("Bot test-token")
	if err != nil {
		t.Fatalf("discordgo.New() error = %v", err)
	}
	session.Client = &http.Client{Transport: discord}
	session.State.User = &discordgo.User{ID: testBotUserID}
	return session
}

// expectedCall identifies a request by the parts of its body that only the expected process sends.
type expectedCall struct {
	method        string
	url           string
	bodyFragments []string
}

func (e expectedCall) matches(call apiCall) bool {
	if call.method != e.method || call.url != e.url {
		return false
	}
	for _, fragment := range e.bodyFragments {
		if !strings.Contains(call.body, fragment) {
			return false
		}
	}
	return true
}

func matchCalls(calls []apiCall, want []expectedCall) bool {
	return slices.EqualFunc(want, calls, expectedCall.matches)
}

func get(url string) expectedCall {
	return expectedCall{method: http.MethodGet, url: url}
}

func respond(responseType discordgo.InteractionResponseType, bodyFragments ...string) expectedCall {
	return expectedCall{
		method:        http.MethodPost,
		url:           discordgo.EndpointInteractionResponse(testInteractionID, testInteractionToken),
		bodyFragments: append([]string{fmt.Sprintf(`{"type":%d,`, responseType)}, bodyFragments...),
	}
}

func respondMessage(content string) expectedCall {
	return respond(discordgo.InteractionResponseChannelMessageWithSource, jsonText(content))
}

func editResponse(content string) expectedCall {
	return expectedCall{
		method:        http.MethodPatch,
		url:           discordgo.EndpointWebhookMessage(testApplicationID, testInteractionToken, "@original"),
		bodyFragments: []string{jsonText(content)},
	}
}

func respondChoices(pollIDs ...string) expectedCall {
	choices := make([]string, 0, len(pollIDs))
	for _, pollID := range pollIDs {
		choices = append(choices, fmt.Sprintf(`{"name":%q,"value":%q}`, testPollTitle, pollID))
	}
	return respond(discordgo.InteractionApplicationCommandAutocompleteResult, `"choices":[`+strings.Join(choices, ",")+`]`)
}

func finalizeEndedPollEvent() expectedCall {
	return expectedCall{
		method:        http.MethodPatch,
		url:           discordgo.EndpointGuildScheduledEvent(testGuildID, testEndedEventID),
		bodyFragments: []string{fmt.Sprintf(`"name":%q`, testPollTitle)},
	}
}

func jsonText(text string) string {
	encoded, err := json.Marshal(text)
	if err != nil {
		panic(err)
	}
	return string(encoded[1 : len(encoded)-1])
}

func assertSends(t *testing.T, handle func(s *discordgo.Session, channelID string), want []expectedCall) {
	t.Helper()
	if got := recordCalls(t, handle); !matchCalls(got, want) {
		t.Errorf("handler sent\n%s\nwant\n%s", describeCalls(got), describeExpectedCalls(want))
	}
}

func assertDependsOnBotUserID(t *testing.T, handleAsOtherUser func(s *discordgo.Session, channelID string), want []expectedCall) {
	t.Helper()
	if matchCalls(recordCalls(t, handleAsOtherUser), want) {
		t.Error("another bot user ID leads to the same requests, so the ID the process receives cannot be observed")
	}
}

func describeCalls(calls []apiCall) string {
	if len(calls) == 0 {
		return "  (no request)"
	}
	lines := make([]string, 0, len(calls))
	for _, call := range calls {
		lines = append(lines, fmt.Sprintf("  %s %s %s", call.method, call.url, call.body))
	}
	return strings.Join(lines, "\n")
}

func describeExpectedCalls(calls []expectedCall) string {
	lines := make([]string, 0, len(calls))
	for _, call := range calls {
		lines = append(lines, fmt.Sprintf("  %s %s %q", call.method, call.url, call.bodyFragments))
	}
	return strings.Join(lines, "\n")
}

type interactionBuilder func(channelID string) *discordgo.InteractionCreate

func newInteraction(interactionType discordgo.InteractionType, channelID string, data discordgo.InteractionData) *discordgo.InteractionCreate {
	return &discordgo.InteractionCreate{Interaction: &discordgo.Interaction{
		ID:        testInteractionID,
		AppID:     testApplicationID,
		Type:      interactionType,
		Data:      data,
		GuildID:   testGuildID,
		ChannelID: channelID,
		Member:    &discordgo.Member{User: &discordgo.User{ID: testCreatorID}},
		Token:     testInteractionToken,
		Locale:    discordgo.EnglishUS,
	}}
}

func namedInteraction(interactionType discordgo.InteractionType, name string, options ...*discordgo.ApplicationCommandInteractionDataOption) interactionBuilder {
	return func(channelID string) *discordgo.InteractionCreate {
		return newInteraction(interactionType, channelID, discordgo.ApplicationCommandInteractionData{Name: name, Options: options})
	}
}

func command(name string, options ...*discordgo.ApplicationCommandInteractionDataOption) interactionBuilder {
	return namedInteraction(discordgo.InteractionApplicationCommand, name, options...)
}

func messageCommand(name string) interactionBuilder {
	return func(channelID string) *discordgo.InteractionCreate {
		return newInteraction(discordgo.InteractionApplicationCommand, channelID, discordgo.ApplicationCommandInteractionData{
			Name:     name,
			TargetID: testOpenPollID,
			Resolved: &discordgo.ApplicationCommandInteractionDataResolved{
				Messages: map[string]*discordgo.Message{testOpenPollID: pollMessage(channelID, testOpenPollID, false)},
			},
		})
	}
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

	channelMessages := discordgo.EndpointChannelMessages(channelPlaceholder)
	openPoll := discordgo.EndpointChannelMessage(channelPlaceholder, testOpenPollID)
	guildEvents := discordgo.EndpointGuildScheduledEvents(testGuildID)
	recentMessages := get(channelMessages + "?limit=100")

	deferReply := respond(discordgo.InteractionResponseDeferredChannelMessageWithSource)
	expirePoll := expectedCall{method: http.MethodPost, url: discordgo.EndpointPollExpire(channelPlaceholder, testOpenPollID)}
	openPollVoters := discordgo.EndpointPollAnswerVoters(channelPlaceholder, testOpenPollID, 1) + "?limit=100"
	showNoVoters := editResponse(fmt.Sprintf(testI18n.PollNoVoters, testPollTitle))
	offerEditing := editResponse(testI18n.PollEndSuccess)
	offerEditing.bodyFragments = append(offerEditing.bodyFragments, fmt.Sprintf(`"custom_id":"poll-edit-open:%s"`, testOpenPollID))
	openEditForm := respond(discordgo.InteractionResponseModal, `"custom_id":"poll-edit:`, testOpenPollID)
	confirmCancellation := respondMessage(fmt.Sprintf(testI18n.PollDeleteConfirm, testPollTitle))

	tests := []struct {
		name          string
		interaction   interactionBuilder
		want          []expectedCall
		usesBotUserID bool
	}{
		{
			name:        "poll command",
			interaction: command("poll", invalidTimeOption),
			want:        []expectedCall{respondMessage(testI18n.PollTimeInvalidFormat)},
		},
		{
			// Without a resolvable target, a target that is looked up despite being unused is noticed.
			name:        "Create Poll command",
			interaction: command("Create Poll"),
			want:        []expectedCall{respond(discordgo.InteractionResponseModal, `"custom_id":"poll-create"`)},
		},
		{
			name:          "End Poll command",
			interaction:   messageCommand("End Poll"),
			want:          []expectedCall{deferReply, expirePoll, get(guildEvents), offerEditing},
			usesBotUserID: true,
		},
		{
			name:          "poll-end command",
			interaction:   command("poll-end", pollOption),
			want:          []expectedCall{get(openPoll), deferReply, expirePoll, get(guildEvents), offerEditing},
			usesBotUserID: true,
		},
		{
			name:          "Cancel Event command",
			interaction:   messageCommand("Cancel Event"),
			want:          []expectedCall{confirmCancellation},
			usesBotUserID: true,
		},
		{
			name:          "poll-cancel command",
			interaction:   command("poll-cancel", pollOption),
			want:          []expectedCall{get(openPoll), confirmCancellation},
			usesBotUserID: true,
		},
		{
			name:          "Edit Event command",
			interaction:   messageCommand("Edit Event"),
			want:          []expectedCall{get(guildEvents), openEditForm},
			usesBotUserID: true,
		},
		{
			name:          "poll-edit command",
			interaction:   command("poll-edit", pollOption),
			want:          []expectedCall{get(openPoll), deferReply, editResponse(testI18n.PollEditNothingToChange)},
			usesBotUserID: true,
		},
		{
			name:          "View Voters command",
			interaction:   messageCommand("View Voters"),
			want:          []expectedCall{deferReply, get(openPollVoters), showNoVoters},
			usesBotUserID: true,
		},
		{
			name:          "poll-voters command",
			interaction:   command("poll-voters", pollOption),
			want:          []expectedCall{deferReply, get(openPoll), get(openPollVoters), showNoVoters},
			usesBotUserID: true,
		},
		{
			name:          "poll-voters autocomplete",
			interaction:   autocomplete("poll-voters", emptyQueryOption),
			want:          []expectedCall{recentMessages, respondChoices(testOpenPollID, testEndedPollID, testEventlessPollID)},
			usesBotUserID: true,
		},
		{
			name:          "poll-end autocomplete",
			interaction:   autocomplete("poll-end", emptyQueryOption),
			want:          []expectedCall{recentMessages, respondChoices(testOpenPollID, testEventlessPollID)},
			usesBotUserID: true,
		},
		{
			name:        "poll-cancel autocomplete",
			interaction: autocomplete("poll-cancel", emptyQueryOption),
			want: []expectedCall{
				recentMessages, get(guildEvents),
				respondChoices(testOpenPollID, testEndedPollID, testEventlessPollID),
			},
			usesBotUserID: true,
		},
		{
			name:          "poll-edit autocomplete",
			interaction:   autocomplete("poll-edit", emptyQueryOption),
			want:          []expectedCall{recentMessages, get(guildEvents), respondChoices(testOpenPollID, testEndedPollID)},
			usesBotUserID: true,
		},
		{
			name:        "delete button",
			interaction: button("poll-delete:confirm:" + testOpenPollID),
			want: []expectedCall{
				get(openPoll),
				respond(discordgo.InteractionResponseUpdateMessage),
				{method: http.MethodDelete, url: openPoll},
				get(guildEvents),
				{method: http.MethodDelete, url: discordgo.EndpointGuildScheduledEvent(testGuildID, testOpenEventID)},
				get(channelMessages + "?around=" + testOpenPollID + "&limit=100"),
				{method: http.MethodPost, url: channelMessages, bodyFragments: []string{jsonText(testI18n.PollCancelNoticeAlsoWithdrawn)}},
				editResponse(testI18n.PollDeleteSuccess),
			},
			usesBotUserID: true,
		},
		{
			name:        "form retry button",
			interaction: button("poll-retry:create:v1"),
			want:        []expectedCall{respondMessage(testI18n.PollFormRestoreFailed)},
		},
		{
			name:          "edit event button",
			interaction:   button("poll-edit-open:" + testOpenPollID),
			want:          []expectedCall{get(openPoll), get(guildEvents), openEditForm},
			usesBotUserID: true,
		},
		{
			name:          "edit event form",
			interaction:   modal("poll-edit:" + testOpenPollID),
			want:          []expectedCall{get(openPoll), deferReply, editResponse(testI18n.PollEditFormOutdated)},
			usesBotUserID: true,
		},
		{
			name:        "create poll form",
			interaction: modal("poll-create", invalidDateInput),
			want:        []expectedCall{respondMessage(testI18n.PollCreateDateInvalid)},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			handle := func(s *discordgo.Session, channelID string) { botHandler(s, tt.interaction(channelID)) }
			assertSends(t, handle, tt.want)
			if tt.usesBotUserID {
				assertDependsOnBotUserID(t, func(s *discordgo.Session, channelID string) {
					s.State.User = &discordgo.User{ID: testOtherUserID}
					handle(s, channelID)
				}, tt.want)
			}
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
		{"autocomplete of a slash command without it", autocomplete("poll")},
		{"autocomplete of a message command", autocomplete("Create Poll")},
		{"button with an unregistered custom ID", button("other:confirm:1")},
		{"button with a form's custom ID", button("poll-create")},
		{"button with the edit form's custom ID", button("poll-edit:" + testOpenPollID)},
		{"form with an unregistered custom ID", modal("other:modal:1")},
		{"form with the edit button's custom ID", modal("poll-edit-open:" + testOpenPollID)},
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
	handleAs := func(readyUserID, stateUserID string) func(*discordgo.Session, string) {
		return func(s *discordgo.Session, _ string) {
			s.State.User = &discordgo.User{ID: stateUserID}
			readyHandler(s, readyEvent(&discordgo.User{ID: readyUserID}))
		}
	}
	want := []expectedCall{
		get(discordgo.EndpointGuildScheduledEvents(testGuildID)),
		get(discordgo.EndpointChannelMessage(channelPlaceholder, testOpenPollID)),
		get(discordgo.EndpointChannelMessage(channelPlaceholder, testEndedPollID)),
		get(discordgo.EndpointGuildScheduledEvent(testGuildID, testEndedEventID)),
		finalizeEndedPollEvent(),
	}

	assertSends(t, handleAs(testBotUserID, testOtherUserID), want)
	assertDependsOnBotUserID(t, handleAs(testOtherUserID, testBotUserID), want)
}

func TestReadyHandler_CallsNoProcessWithoutUser(t *testing.T) {
	assertCallsNoProcess(t, func(s *discordgo.Session, _ string) { readyHandler(s, readyEvent(nil)) })
}

func TestMessageCreateHandler_CorrectsEventsFromResultMessage(t *testing.T) {
	handleAs := func(userID string) func(*discordgo.Session, string) {
		return func(s *discordgo.Session, channelID string) {
			s.State.User = &discordgo.User{ID: userID}
			messageCreateHandler(s, &discordgo.MessageCreate{Message: pollResultMessage(channelID)})
		}
	}
	want := []expectedCall{
		get(discordgo.EndpointChannelMessage(channelPlaceholder, testEndedPollID)),
		get(discordgo.EndpointGuildScheduledEvents(testGuildID)),
		get(discordgo.EndpointGuildScheduledEvent(testGuildID, testEndedEventID)),
		finalizeEndedPollEvent(),
	}

	assertSends(t, handleAs(testBotUserID), want)
	assertDependsOnBotUserID(t, handleAs(testOtherUserID), want)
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
