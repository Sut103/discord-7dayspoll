package poll

import (
	"net/http"

	"github.com/bwmarrin/discordgo"
)

type sentChannelMessage struct {
	channelID string
	data      *discordgo.MessageSend
}

type followupMessageEdit struct {
	messageID string
	data      *discordgo.WebhookEdit
}

type scheduledEventEdit struct {
	guildID string
	eventID string
	params  *discordgo.GuildScheduledEventParams
}

// fakePollSession is a hand-written test double for pollSession.
type fakePollSession struct {
	calls []string

	interactionRespondErr error
	interactionRespondArg *discordgo.InteractionResponse

	guildScheduledEventCreateResult  *discordgo.GuildScheduledEvent
	guildScheduledEventCreateErr     error
	guildScheduledEventCreateGuildID string
	guildScheduledEventCreateParams  *discordgo.GuildScheduledEventParams

	interactionResponseEditResult *discordgo.Message
	interactionResponseEditErr    error
	interactionResponseEditData   *discordgo.WebhookEdit
	interactionResponseEdits      []*discordgo.WebhookEdit

	followupMessageErr  error
	followupMessageArgs []*discordgo.WebhookParams

	followupMessageEditErr error
	followupMessageEdits   []followupMessageEdit

	requestWithBucketIDResult   []byte
	requestWithBucketIDErr      error
	requestWithBucketIDMethod   string
	requestWithBucketIDURL      string
	requestWithBucketIDData     interface{}
	requestWithBucketIDBucketID string

	channelMessageResult    *discordgo.Message
	channelMessageErr       error
	channelMessageChannelID string
	channelMessageMessageID string
	channelMessageResults   map[string]*discordgo.Message
	channelMessageErrs      map[string]error
	channelMessageRequested []string

	channelMessagesResult    []*discordgo.Message
	channelMessagesErr       error
	channelMessagesChannelID string
	channelMessagesLimit     int
	channelMessagesBeforeID  string
	channelMessagesAfterID   string
	channelMessagesAroundID  string

	channelMessageDeleteErrs    map[string]error
	channelMessageDeleteDeleted []string

	channelMessageSendComplexErr  error
	channelMessageSendComplexArgs []sentChannelMessage

	guildScheduledEventResults    map[string]*discordgo.GuildScheduledEvent
	guildScheduledEventErrs       map[string]error
	guildScheduledEventsResult    []*discordgo.GuildScheduledEvent
	guildScheduledEventsErr       error
	guildScheduledEventsGuildID   string
	guildScheduledEventsResults   map[string][]*discordgo.GuildScheduledEvent
	guildScheduledEventsErrs      map[string]error
	guildScheduledEventsRequested []string
	guildScheduledEventDeleteErrs map[string]error
	guildScheduledEventDeleted    []string

	guildScheduledEventEditErrs    map[string]error
	guildScheduledEventEdits       []scheduledEventEdit
	guildScheduledEventEditResult  *discordgo.GuildScheduledEvent
	guildScheduledEventEditErr     error
	guildScheduledEventEditGuildID string
	guildScheduledEventEditEventID string
	guildScheduledEventEditParams  *discordgo.GuildScheduledEventParams

	channelResults   map[string]*discordgo.Channel
	channelErrs      map[string]error
	channelFn        func(channelID string) (*discordgo.Channel, error)
	guildResult      *discordgo.Guild
	guildErr         error
	guildMembers     map[string]*discordgo.Member
	guildMemberErr   error
	scheduledEventFn func(guildID, eventID string) (*discordgo.GuildScheduledEvent, error)

	pollExpireResult    *discordgo.Message
	pollExpireErr       error
	pollExpireChannelID string
	pollExpireMessageID string
}

func (f *fakePollSession) InteractionRespond(interaction *discordgo.Interaction, resp *discordgo.InteractionResponse, options ...discordgo.RequestOption) error {
	f.calls = append(f.calls, "InteractionRespond")
	f.interactionRespondArg = resp
	return f.interactionRespondErr
}

func (f *fakePollSession) GuildScheduledEventCreate(guildID string, event *discordgo.GuildScheduledEventParams, options ...discordgo.RequestOption) (*discordgo.GuildScheduledEvent, error) {
	f.calls = append(f.calls, "GuildScheduledEventCreate")
	f.guildScheduledEventCreateGuildID = guildID
	f.guildScheduledEventCreateParams = event
	if f.guildScheduledEventCreateErr != nil {
		return nil, f.guildScheduledEventCreateErr
	}
	return f.guildScheduledEventCreateResult, nil
}

func (f *fakePollSession) InteractionResponseEdit(interaction *discordgo.Interaction, newresp *discordgo.WebhookEdit, options ...discordgo.RequestOption) (*discordgo.Message, error) {
	f.calls = append(f.calls, "InteractionResponseEdit")
	f.interactionResponseEditData = newresp
	f.interactionResponseEdits = append(f.interactionResponseEdits, newresp)
	if f.interactionResponseEditErr != nil {
		return nil, f.interactionResponseEditErr
	}
	return f.interactionResponseEditResult, nil
}

func (f *fakePollSession) FollowupMessageCreate(interaction *discordgo.Interaction, wait bool, data *discordgo.WebhookParams, options ...discordgo.RequestOption) (*discordgo.Message, error) {
	f.calls = append(f.calls, "FollowupMessageCreate")
	f.followupMessageArgs = append(f.followupMessageArgs, data)
	if f.followupMessageErr != nil {
		return nil, f.followupMessageErr
	}
	return &discordgo.Message{ID: "999999999999999990", Content: data.Content}, nil
}

func (f *fakePollSession) FollowupMessageEdit(interaction *discordgo.Interaction, messageID string, data *discordgo.WebhookEdit, options ...discordgo.RequestOption) (*discordgo.Message, error) {
	f.calls = append(f.calls, "FollowupMessageEdit")
	f.followupMessageEdits = append(f.followupMessageEdits, followupMessageEdit{messageID: messageID, data: data})
	if f.followupMessageEditErr != nil {
		return nil, f.followupMessageEditErr
	}
	return &discordgo.Message{ID: messageID}, nil
}

func (f *fakePollSession) RequestWithBucketID(method, urlStr string, data interface{}, bucketID string, options ...discordgo.RequestOption) ([]byte, error) {
	f.calls = append(f.calls, "RequestWithBucketID")
	f.requestWithBucketIDMethod = method
	f.requestWithBucketIDURL = urlStr
	f.requestWithBucketIDData = data
	f.requestWithBucketIDBucketID = bucketID
	if f.requestWithBucketIDErr != nil {
		return nil, f.requestWithBucketIDErr
	}
	return f.requestWithBucketIDResult, nil
}

func (f *fakePollSession) ChannelMessage(channelID, messageID string, options ...discordgo.RequestOption) (*discordgo.Message, error) {
	f.calls = append(f.calls, "ChannelMessage")
	f.channelMessageChannelID = channelID
	f.channelMessageMessageID = messageID
	f.channelMessageRequested = append(f.channelMessageRequested, channelID+"/"+messageID)
	if err := f.channelMessageErrs[messageID]; err != nil {
		return nil, err
	}
	if message, ok := f.channelMessageResults[messageID]; ok {
		return message, nil
	}
	if f.channelMessageErr != nil {
		return nil, f.channelMessageErr
	}
	return f.channelMessageResult, nil
}

func (f *fakePollSession) ChannelMessages(channelID string, limit int, beforeID, afterID, aroundID string, options ...discordgo.RequestOption) ([]*discordgo.Message, error) {
	f.calls = append(f.calls, "ChannelMessages")
	f.channelMessagesChannelID = channelID
	f.channelMessagesLimit = limit
	f.channelMessagesBeforeID = beforeID
	f.channelMessagesAfterID = afterID
	f.channelMessagesAroundID = aroundID
	if f.channelMessagesErr != nil {
		return nil, f.channelMessagesErr
	}
	if afterID == "" {
		return f.channelMessagesResult, nil
	}
	var newer []*discordgo.Message
	for _, message := range f.channelMessagesResult {
		if message != nil && message.ID > afterID {
			newer = append(newer, message)
		}
	}
	return newer, nil
}

func (f *fakePollSession) PollExpire(channelID, messageID string) (*discordgo.Message, error) {
	f.calls = append(f.calls, "PollExpire")
	f.pollExpireChannelID = channelID
	f.pollExpireMessageID = messageID
	if f.pollExpireErr != nil {
		return nil, f.pollExpireErr
	}
	return f.pollExpireResult, nil
}

func (f *fakePollSession) ChannelMessageDelete(channelID, messageID string, options ...discordgo.RequestOption) error {
	f.calls = append(f.calls, "ChannelMessageDelete")
	if err := f.channelMessageDeleteErrs[messageID]; err != nil {
		return err
	}
	f.channelMessageDeleteDeleted = append(f.channelMessageDeleteDeleted, channelID+"/"+messageID)
	return nil
}

func (f *fakePollSession) ChannelMessageSendComplex(channelID string, data *discordgo.MessageSend, options ...discordgo.RequestOption) (*discordgo.Message, error) {
	f.calls = append(f.calls, "ChannelMessageSendComplex")
	f.channelMessageSendComplexArgs = append(f.channelMessageSendComplexArgs, sentChannelMessage{channelID: channelID, data: data})
	if f.channelMessageSendComplexErr != nil {
		return nil, f.channelMessageSendComplexErr
	}
	return &discordgo.Message{ChannelID: channelID, Content: data.Content}, nil
}

func (f *fakePollSession) eventsForGuild(guildID string) []*discordgo.GuildScheduledEvent {
	if events, ok := f.guildScheduledEventsResults[guildID]; ok {
		return events
	}
	return f.guildScheduledEventsResult
}

func (f *fakePollSession) GuildScheduledEvent(guildID, eventID string, userCount bool, options ...discordgo.RequestOption) (*discordgo.GuildScheduledEvent, error) {
	f.calls = append(f.calls, "GuildScheduledEvent")
	if f.scheduledEventFn != nil {
		return f.scheduledEventFn(guildID, eventID)
	}
	if err := f.guildScheduledEventErrs[eventID]; err != nil {
		return nil, err
	}
	if event, ok := f.guildScheduledEventResults[eventID]; ok {
		return event, nil
	}
	for _, event := range f.eventsForGuild(guildID) {
		if event != nil && event.ID == eventID {
			return event, nil
		}
	}
	return nil, &discordgo.RESTError{
		Message: &discordgo.APIErrorMessage{Code: 10070, Message: "Unknown Guild Scheduled Event"},
	}
}

func (f *fakePollSession) GuildScheduledEvents(guildID string, userCount bool, options ...discordgo.RequestOption) ([]*discordgo.GuildScheduledEvent, error) {
	f.calls = append(f.calls, "GuildScheduledEvents")
	f.guildScheduledEventsGuildID = guildID
	f.guildScheduledEventsRequested = append(f.guildScheduledEventsRequested, guildID)
	if err := f.guildScheduledEventsErrs[guildID]; err != nil {
		return nil, err
	}
	if events, ok := f.guildScheduledEventsResults[guildID]; ok {
		return events, nil
	}
	if f.guildScheduledEventsErr != nil {
		return nil, f.guildScheduledEventsErr
	}
	return f.guildScheduledEventsResult, nil
}

func (f *fakePollSession) GuildScheduledEventDelete(guildID, eventID string, options ...discordgo.RequestOption) error {
	f.calls = append(f.calls, "GuildScheduledEventDelete")
	if err := f.guildScheduledEventDeleteErrs[eventID]; err != nil {
		return err
	}
	f.guildScheduledEventDeleted = append(f.guildScheduledEventDeleted, guildID+"/"+eventID)
	return nil
}

func (f *fakePollSession) GuildScheduledEventEdit(guildID, eventID string, event *discordgo.GuildScheduledEventParams, options ...discordgo.RequestOption) (*discordgo.GuildScheduledEvent, error) {
	f.calls = append(f.calls, "GuildScheduledEventEdit")
	f.guildScheduledEventEditGuildID = guildID
	f.guildScheduledEventEditEventID = eventID
	f.guildScheduledEventEditParams = event
	if f.guildScheduledEventEditErr != nil {
		return nil, f.guildScheduledEventEditErr
	}
	if err := f.guildScheduledEventEditErrs[eventID]; err != nil {
		return nil, err
	}
	f.guildScheduledEventEdits = append(f.guildScheduledEventEdits, scheduledEventEdit{guildID: guildID, eventID: eventID, params: event})
	if f.guildScheduledEventEditResult != nil {
		return f.guildScheduledEventEditResult, nil
	}
	return &discordgo.GuildScheduledEvent{ID: eventID, GuildID: guildID, Name: event.Name}, nil
}

func (f *fakePollSession) Channel(channelID string, options ...discordgo.RequestOption) (*discordgo.Channel, error) {
	// Answered before recording the call, so a lookup left blocked never touches the fake again.
	if f.channelFn != nil {
		return f.channelFn(channelID)
	}
	f.calls = append(f.calls, "Channel")
	if err := f.channelErrs[channelID]; err != nil {
		return nil, err
	}
	if channel, ok := f.channelResults[channelID]; ok {
		return channel, nil
	}
	return nil, &discordgo.RESTError{
		Response: &http.Response{StatusCode: http.StatusNotFound},
		Message:  &discordgo.APIErrorMessage{Code: discordgo.ErrCodeUnknownChannel, Message: "Unknown Channel"},
	}
}

func (f *fakePollSession) Guild(guildID string, options ...discordgo.RequestOption) (*discordgo.Guild, error) {
	f.calls = append(f.calls, "Guild")
	if f.guildErr != nil {
		return nil, f.guildErr
	}
	return f.guildResult, nil
}

func (f *fakePollSession) GuildMember(guildID, userID string, options ...discordgo.RequestOption) (*discordgo.Member, error) {
	f.calls = append(f.calls, "GuildMember")
	if f.guildMemberErr != nil {
		return nil, f.guildMemberErr
	}
	return f.guildMembers[userID], nil
}

// compile-time check: fakePollSession must satisfy pollSession.
var _ pollSession = (*fakePollSession)(nil)
