package poll

import (
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"
)

var (
	testEventID               = snowflakeAfter(testPollMessageID, 2*time.Second)
	inWindowPollMessageID     = snowflakeAfter(testPollMessageID, -time.Second)
	beforeWindowPollMessageID = snowflakeAfter(testEventID, -maxPollToEventDelay-time.Minute)
	afterEventPollMessageID   = snowflakeAfter(testEventID, time.Hour)
	sameInstantPollMessageID  = shiftSnowflake(testPollMessageID, 1)
)

func pollMessageURLOf(messageID string) string {
	return buildMessageURL(testGuildID, testPollChannelID, messageID)
}

func otherPollMessageURL() string {
	return pollMessageURLOf(afterEventPollMessageID)
}

func snowflakeAfter(id string, delay time.Duration) string {
	return shiftSnowflake(id, delay.Milliseconds()<<22)
}

func shiftSnowflake(id string, offset int64) string {
	n, err := strconv.ParseInt(id, 10, 64)
	if err != nil {
		panic(fmt.Sprintf("invalid snowflake %q: %v", id, err))
	}
	return strconv.FormatInt(n+offset, 10)
}

func botCreatedEvent(t *testing.T, locale discordgo.Locale, id, pollMessageID string, start, end time.Time) *discordgo.GuildScheduledEvent {
	t.Helper()
	return botCreatedEventWith(t, GetI18n(locale), id, pollMessageID, start, end)
}

func botCreatedEventWith(t *testing.T, i18n I18n, id, pollMessageID string, start, end time.Time) *discordgo.GuildScheduledEvent {
	t.Helper()
	fake := &fakePollSession{guildScheduledEventCreateResult: &discordgo.GuildScheduledEvent{ID: id}}
	pollURL := buildMessageURL(testGuildID, testPollChannelID, pollMessageID)
	if _, err := createScheduledEvent(fake, testGuildID, i18n, "懇親会", pollURL, start, end); err != nil {
		t.Fatalf("createScheduledEvent returned unexpected error: %v", err)
	}
	params := fake.guildScheduledEventCreateParams
	return &discordgo.GuildScheduledEvent{
		ID:                 id,
		GuildID:            testGuildID,
		CreatorID:          testBotUserID,
		Name:               params.Name,
		Description:        params.Description,
		ScheduledStartTime: *params.ScheduledStartTime,
		ScheduledEndTime:   params.ScheduledEndTime,
		PrivacyLevel:       params.PrivacyLevel,
		Status:             discordgo.GuildScheduledEventStatusScheduled,
		EntityType:         params.EntityType,
		EntityMetadata:     *params.EntityMetadata,
	}
}

func japaneseBotCreatedEvent(t *testing.T, id, pollMessageID string) *discordgo.GuildScheduledEvent {
	t.Helper()
	return botCreatedEvent(t, discordgo.Japanese, id, pollMessageID,
		tokyoDate(t, time.September, 7, 0, 0, 0), tokyoDate(t, time.September, 7, 23, 59, 59))
}

func legacyEvent(t *testing.T, id string) *discordgo.GuildScheduledEvent {
	t.Helper()
	event := newVotingEvent(t, id, pollMessageURL())
	event.Description = fmt.Sprintf("%s: %s", GetI18n(discordgo.Japanese).PollMessage, pollMessageURL())
	return event
}

var locationChanges = []struct {
	name  string
	apply func(event *discordgo.GuildScheduledEvent)
}{
	{"text location", func(event *discordgo.GuildScheduledEvent) {
		event.EntityMetadata.Location = "Tokyo station"
	}},
	{"voice channel", func(event *discordgo.GuildScheduledEvent) {
		event.EntityType = discordgo.GuildScheduledEventEntityTypeVoice
		event.ChannelID = "888888888888888888"
		event.EntityMetadata = discordgo.GuildScheduledEventEntityMetadata{}
	}},
}

func eventIDs(events []*discordgo.GuildScheduledEvent) []string {
	var ids []string
	for _, event := range events {
		ids = append(ids, event.ID)
	}
	return ids
}

func TestCreateScheduledEvent_DescriptionWarnsNextToPollLink(t *testing.T) {
	tests := []struct {
		locale   discordgo.Locale
		keywords []string
	}{
		{discordgo.EnglishUS, []string{"removed", "changed", "edit", "delete"}},
		{discordgo.Japanese, []string{"削除", "変更", "編集", "自動修正"}},
	}
	notices := map[string]bool{}
	for _, tt := range tests {
		t.Run(string(tt.locale), func(t *testing.T) {
			i18n := GetI18n(tt.locale)
			event := botCreatedEvent(t, tt.locale, testEventID, testPollMessageID, editCurrentStart, editCurrentEnd)

			lines := strings.Split(event.Description, "\n")
			if want := fmt.Sprintf("%s: %s", i18n.PollMessage, pollMessageURL()); lines[0] != want {
				t.Errorf("first line = %q, want %q", lines[0], want)
			}
			if len(lines) != 2 {
				t.Fatalf("Description = %q, want the poll link followed by one notice line", event.Description)
			}
			for _, keyword := range tt.keywords {
				if !strings.Contains(lines[1], keyword) {
					t.Errorf("notice = %q, want it to mention %q", lines[1], keyword)
				}
			}
			notices[lines[1]] = true
			if event.EntityMetadata.Location != pollMessageURL() {
				t.Errorf("Location = %q, want %q", event.EntityMetadata.Location, pollMessageURL())
			}
		})
	}
	if len(notices) != len(tests) {
		t.Errorf("notices = %v, want one per locale", notices)
	}
}

func TestLinkedEvents_FollowLocationChangeInEveryStatus(t *testing.T) {
	statuses := []struct {
		name   string
		status discordgo.GuildScheduledEventStatus
	}{
		{"scheduled", discordgo.GuildScheduledEventStatusScheduled},
		{"active", discordgo.GuildScheduledEventStatusActive},
		{"completed", discordgo.GuildScheduledEventStatusCompleted},
		{"canceled", discordgo.GuildScheduledEventStatusCanceled},
	}
	for _, locale := range []discordgo.Locale{discordgo.EnglishUS, discordgo.Japanese} {
		for _, change := range locationChanges {
			for _, status := range statuses {
				t.Run(fmt.Sprintf("%s/%s/%s", locale, change.name, status.name), func(t *testing.T) {
					event := botCreatedEvent(t, locale, testEventID, testPollMessageID, editCurrentStart, editCurrentEnd)
					change.apply(event)
					event.Status = status.status
					fake := &fakePollSession{guildScheduledEventsResult: []*discordgo.GuildScheduledEvent{event}}

					events, err := linkedEvents(fake, testGuildID, newDeletablePollMessage(), testBotUserID)

					if err != nil {
						t.Fatalf("unexpected error: %v", err)
					}
					if want := []string{testEventID}; !reflect.DeepEqual(eventIDs(events), want) {
						t.Errorf("linked events = %v, want %v", eventIDs(events), want)
					}
				})
			}
		}
	}
}

func TestLinkedEvents_OnlyTheBotsOwnEvents(t *testing.T) {
	for _, change := range locationChanges {
		t.Run(change.name, func(t *testing.T) {
			event := botCreatedEvent(t, discordgo.EnglishUS, testEventID, testPollMessageID, editCurrentStart, editCurrentEnd)
			change.apply(event)
			event.CreatorID = "human-1"
			fake := &fakePollSession{guildScheduledEventsResult: []*discordgo.GuildScheduledEvent{event}}

			events, err := linkedEvents(fake, testGuildID, newDeletablePollMessage(), testBotUserID)

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(events) != 0 {
				t.Errorf("linked events = %v, want none", eventIDs(events))
			}
		})
	}
}

func TestEditFromSlash_EditsEventAfterLocationChange(t *testing.T) {
	for _, change := range locationChanges {
		t.Run(change.name, func(t *testing.T) {
			event := botCreatedEvent(t, discordgo.EnglishUS, testEventID, testPollMessageID, editCurrentStart, editCurrentEnd)
			change.apply(event)
			fake := &fakePollSession{
				channelMessageResult:       newDeletablePollMessage(),
				guildScheduledEventsResult: []*discordgo.GuildScheduledEvent{event},
			}
			interaction := withEditSlashCommandData(inGuild(newCreatorInteraction()), testPollMessageID,
				stringOption("date", "12/20"), stringOption("start-time", "19:00"), stringOption("end-time", "21:00"))

			if err := editFromSlash(fake, interaction, testBotUserID, editNow); err != nil {
				t.Fatalf("editFromSlash returned unexpected error: %v", err)
			}

			if !reflect.DeepEqual(fake.calls, editSucceededCalls) {
				t.Fatalf("calls = %v, want %v", fake.calls, editSucceededCalls)
			}
			assertEventEdited(t, fake,
				time.Date(2026, time.December, 20, 19, 0, 0, 0, time.Local),
				time.Date(2026, time.December, 20, 21, 0, 0, 0, time.Local))
		})
	}
}

func TestDeletePollWithEvent_DeletesEventAfterLocationChangeWithoutLinkMessage(t *testing.T) {
	for _, change := range locationChanges {
		t.Run(change.name, func(t *testing.T) {
			event := botCreatedEvent(t, discordgo.EnglishUS, testEventID, testPollMessageID, editCurrentStart, editCurrentEnd)
			change.apply(event)
			fake := &fakePollSession{guildScheduledEventsResult: []*discordgo.GuildScheduledEvent{event}}

			result := deletePollWithEvent(fake, testGuildID, newDeletablePollMessage(), testBotUserID)

			if want := (deletionResult{pollDeleted: true}); result != want {
				t.Errorf("result = %+v, want %+v", result, want)
			}
			if want := []string{testGuildID + "/" + testEventID}; !reflect.DeepEqual(fake.guildScheduledEventDeleted, want) {
				t.Errorf("deleted events = %v, want %v", fake.guildScheduledEventDeleted, want)
			}
		})
	}
}

func TestDeletePollEvent_DeletesEventAfterLocationChangeWithoutLinkMessage(t *testing.T) {
	for _, change := range locationChanges {
		t.Run(change.name, func(t *testing.T) {
			event := botCreatedEvent(t, discordgo.EnglishUS, testEventID, testPollMessageID, editCurrentStart, editCurrentEnd)
			change.apply(event)
			event.Status = discordgo.GuildScheduledEventStatusCompleted
			fake := &fakePollSession{guildScheduledEventsResult: []*discordgo.GuildScheduledEvent{event}}

			result := deletePollEvent(fake, testGuildID, endedDeletablePollMessage(), testBotUserID)

			if want := (eventDeletionResult{}); result != want {
				t.Errorf("result = %+v, want %+v", result, want)
			}
			if want := []string{testGuildID + "/" + testEventID}; !reflect.DeepEqual(fake.guildScheduledEventDeleted, want) {
				t.Errorf("deleted events = %v, want %v", fake.guildScheduledEventDeleted, want)
			}
		})
	}
}

func TestCorrectEventsFromResultMessage_CorrectsEventAfterLocationChange(t *testing.T) {
	for _, change := range locationChanges {
		t.Run(change.name, func(t *testing.T) {
			event := japaneseBotCreatedEvent(t, testEventID, testPollMessageID)
			change.apply(event)
			fake := &fakePollSession{
				channelMessageResult:       newFinalizedPollMessage(testPollMessageID),
				guildScheduledEventsResult: []*discordgo.GuildScheduledEvent{event},
			}

			err := correctEventsFromResultMessage(fake, newPollResultMessage(), testBotUserID, tokyoDate(t, time.September, 1, 12, 0, 0))

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(fake.guildScheduledEventEdits) != 1 {
				t.Fatalf("edits = %+v, want exactly one", fake.guildScheduledEventEdits)
			}
			assertEdit(t, fake.guildScheduledEventEdits[0], testGuildID, testEventID, "懇親会",
				tokyoDate(t, time.September, 3, 0, 0, 0), tokyoDate(t, time.September, 3, 23, 59, 59))
		})
	}
}

func TestCorrectEventsOnStartup_CorrectsEventAfterLocationChange(t *testing.T) {
	for _, change := range locationChanges {
		t.Run(change.name, func(t *testing.T) {
			event := japaneseBotCreatedEvent(t, testEventID, testPollMessageID)
			change.apply(event)
			fake := &fakePollSession{
				channelMessageResult:       newFinalizedPollMessage(testPollMessageID),
				guildScheduledEventsResult: []*discordgo.GuildScheduledEvent{event},
			}

			err := correctEventsOnStartup(fake, []string{testGuildID}, testBotUserID, tokyoDate(t, time.September, 1, 12, 0, 0))

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if want := []string{testPollChannelID + "/" + testPollMessageID}; !reflect.DeepEqual(fake.channelMessageRequested, want) {
				t.Errorf("ChannelMessage requested %v, want %v", fake.channelMessageRequested, want)
			}
			if len(fake.guildScheduledEventEdits) != 1 {
				t.Fatalf("edits = %+v, want exactly one", fake.guildScheduledEventEdits)
			}
			assertEdit(t, fake.guildScheduledEventEdits[0], testGuildID, testEventID, "懇親会",
				tokyoDate(t, time.September, 3, 0, 0, 0), tokyoDate(t, time.September, 3, 23, 59, 59))
		})
	}
}

func TestLegacyEventsStayLinkedThroughTheirLocation(t *testing.T) {
	now := tokyoDate(t, time.September, 1, 12, 0, 0)

	t.Run("linked events", func(t *testing.T) {
		fake := &fakePollSession{guildScheduledEventsResult: []*discordgo.GuildScheduledEvent{legacyEvent(t, testEventID)}}
		events, err := linkedEvents(fake, testGuildID, newDeletablePollMessage(), testBotUserID)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if want := []string{testEventID}; !reflect.DeepEqual(eventIDs(events), want) {
			t.Errorf("linked events = %v, want %v", eventIDs(events), want)
		}
	})

	t.Run("result message", func(t *testing.T) {
		fake := &fakePollSession{
			channelMessageResult:       newFinalizedPollMessage(testPollMessageID),
			guildScheduledEventsResult: []*discordgo.GuildScheduledEvent{legacyEvent(t, testEventID)},
		}
		if err := correctEventsFromResultMessage(fake, newPollResultMessage(), testBotUserID, now); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(fake.guildScheduledEventEdits) != 1 {
			t.Fatalf("edits = %+v, want exactly one", fake.guildScheduledEventEdits)
		}
	})

	t.Run("startup", func(t *testing.T) {
		fake := &fakePollSession{
			channelMessageResult:       newFinalizedPollMessage(testPollMessageID),
			guildScheduledEventsResult: []*discordgo.GuildScheduledEvent{legacyEvent(t, testEventID)},
		}
		if err := correctEventsOnStartup(fake, []string{testGuildID}, testBotUserID, now); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(fake.guildScheduledEventEdits) != 1 {
			t.Fatalf("edits = %+v, want exactly one", fake.guildScheduledEventEdits)
		}
	})
}

func TestLinkedEvents_IgnoresOtherPollURLsWrittenIntoEvent(t *testing.T) {
	otherPollMarker := func(t *testing.T) string {
		return japaneseBotCreatedEvent(t, "event-other", afterEventPollMessageID).Description
	}
	tests := []struct {
		name    string
		event   func(t *testing.T) *discordgo.GuildScheduledEvent
		ownPoll bool
	}{
		{"new event with another poll as its location", func(t *testing.T) *discordgo.GuildScheduledEvent {
			event := japaneseBotCreatedEvent(t, testEventID, testPollMessageID)
			event.EntityMetadata.Location = otherPollMessageURL()
			return event
		}, true},
		{"new event with another poll URL in its description", func(t *testing.T) *discordgo.GuildScheduledEvent {
			event := japaneseBotCreatedEvent(t, testEventID, testPollMessageID)
			event.Description += "\n" + otherPollMessageURL()
			return event
		}, true},
		{"new event with another poll link line in its description", func(t *testing.T) *discordgo.GuildScheduledEvent {
			event := japaneseBotCreatedEvent(t, testEventID, testPollMessageID)
			event.Description = fmt.Sprintf("%s: %s\n%s", GetI18n(discordgo.EnglishUS).PollMessage, otherPollMessageURL(), event.Description)
			return event
		}, true},
		{"new event moved to a voice channel with another poll URL in its description", func(t *testing.T) *discordgo.GuildScheduledEvent {
			event := japaneseBotCreatedEvent(t, testEventID, testPollMessageID)
			locationChanges[1].apply(event)
			event.Description = otherPollMessageURL() + "\n" + event.Description
			return event
		}, true},
		{"new event with another event's whole description pasted in", func(t *testing.T) *discordgo.GuildScheduledEvent {
			event := japaneseBotCreatedEvent(t, testEventID, testPollMessageID)
			event.Description += "\n" + otherPollMarker(t)
			return event
		}, true},
		{"new event whose description was replaced with another event's", func(t *testing.T) *discordgo.GuildScheduledEvent {
			event := japaneseBotCreatedEvent(t, testEventID, testPollMessageID)
			event.Description = otherPollMarker(t)
			return event
		}, true},
		{"legacy event with another poll URL in its description", func(t *testing.T) *discordgo.GuildScheduledEvent {
			event := legacyEvent(t, testEventID)
			event.Description += "\n" + otherPollMessageURL()
			return event
		}, true},
		{"legacy event whose description links another poll", func(t *testing.T) *discordgo.GuildScheduledEvent {
			event := legacyEvent(t, testEventID)
			event.Description = fmt.Sprintf("%s: %s", GetI18n(discordgo.Japanese).PollMessage, otherPollMessageURL())
			return event
		}, true},
		{"legacy event whose description was replaced with a new event's", func(t *testing.T) *discordgo.GuildScheduledEvent {
			event := legacyEvent(t, testEventID)
			event.Description = otherPollMarker(t)
			return event
		}, true},
		{"legacy event with a new event's whole description appended", func(t *testing.T) *discordgo.GuildScheduledEvent {
			event := legacyEvent(t, testEventID)
			event.Description += "\n" + otherPollMarker(t)
			return event
		}, true},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := &fakePollSession{guildScheduledEventsResult: []*discordgo.GuildScheduledEvent{tt.event(t)}}
			otherPoll := newDeletablePollMessage()
			otherPoll.ID = afterEventPollMessageID

			events, err := linkedEvents(fake, testGuildID, otherPoll, testBotUserID)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if len(events) != 0 {
				t.Errorf("events linked to the other poll = %v, want none", eventIDs(events))
			}

			events, err = linkedEvents(fake, testGuildID, newDeletablePollMessage(), testBotUserID)
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got := len(events) == 1; got != tt.ownPoll {
				t.Errorf("linked to its own poll = %v, want %v", got, tt.ownPoll)
			}
		})
	}
}

func TestCorrectEventsOnStartup_IgnoresOtherPollURLsWrittenIntoEvent(t *testing.T) {
	tests := []struct {
		name  string
		event func(t *testing.T) *discordgo.GuildScheduledEvent
	}{
		{"new event with another poll as its location", func(t *testing.T) *discordgo.GuildScheduledEvent {
			event := japaneseBotCreatedEvent(t, testEventID, testPollMessageID)
			event.EntityMetadata.Location = otherPollMessageURL()
			return event
		}},
		{"new event with another poll URL in its description", func(t *testing.T) *discordgo.GuildScheduledEvent {
			event := japaneseBotCreatedEvent(t, testEventID, testPollMessageID)
			event.Description = otherPollMessageURL() + "\n" + event.Description
			return event
		}},
		{"legacy event with another poll URL in its description", func(t *testing.T) *discordgo.GuildScheduledEvent {
			event := legacyEvent(t, testEventID)
			event.Description = otherPollMessageURL() + "\n" + event.Description
			return event
		}},
		{"legacy event whose description was replaced with a new event's", func(t *testing.T) *discordgo.GuildScheduledEvent {
			event := legacyEvent(t, testEventID)
			event.Description = japaneseBotCreatedEvent(t, "event-other", afterEventPollMessageID).Description
			return event
		}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			runningPoll := newFinalizedPollMessage(testPollMessageID)
			runningPoll.Poll.Results.Finalized = false
			fake := &fakePollSession{
				guildScheduledEventsResult: []*discordgo.GuildScheduledEvent{tt.event(t)},
				channelMessageResults: map[string]*discordgo.Message{
					testPollMessageID:       runningPoll,
					afterEventPollMessageID: newFinalizedPollMessage(afterEventPollMessageID),
				},
			}

			if err := correctEventsOnStartup(fake, []string{testGuildID}, testBotUserID, tokyoDate(t, time.September, 1, 12, 0, 0)); err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if want := []string{testPollChannelID + "/" + testPollMessageID}; !reflect.DeepEqual(fake.channelMessageRequested, want) {
				t.Errorf("ChannelMessage requested %v, want %v", fake.channelMessageRequested, want)
			}
			if len(fake.guildScheduledEventEdits) != 0 {
				t.Errorf("edits = %+v, want none", fake.guildScheduledEventEdits)
			}
		})
	}
}

func TestLinkedEvents_TrustsOnlyPollsPostedJustBeforeTheEvent(t *testing.T) {
	tests := []struct {
		name          string
		delay         time.Duration
		moveLocation  bool
		wantOwnLinked bool
	}{
		{"created right after its poll, location kept", 2 * time.Second, false, true},
		{"created right after its poll, location changed", 2 * time.Second, true, true},
		{"created minutes after its poll, location changed", 4 * time.Minute, true, true},
		{"created long after its poll, location kept", 10 * time.Minute, false, false},
		{"created long after its poll, location changed", 10 * time.Minute, true, false},
		{"created before its poll, location kept", -time.Second, false, false},
		{"created before its poll, location changed", -time.Second, true, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			event := botCreatedEvent(t, discordgo.EnglishUS, snowflakeAfter(testPollMessageID, tt.delay), testPollMessageID, editCurrentStart, editCurrentEnd)
			if tt.moveLocation {
				locationChanges[0].apply(event)
			}
			fake := &fakePollSession{guildScheduledEventsResult: []*discordgo.GuildScheduledEvent{event}}

			events, err := linkedEvents(fake, testGuildID, newDeletablePollMessage(), testBotUserID)

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got := len(events) == 1; got != tt.wantOwnLinked {
				t.Errorf("linked to its own poll = %v, want %v", got, tt.wantOwnLinked)
			}
		})
	}
}

func TestEventsKeepTheirPollAgainstOtherPollsPostedJustBefore(t *testing.T) {
	inWindowURL := pollMessageURLOf(inWindowPollMessageID)
	beforeWindowURL := pollMessageURLOf(beforeWindowPollMessageID)
	replaceOwnLink := func(event *discordgo.GuildScheduledEvent, url string) {
		event.Description = strings.ReplaceAll(event.Description, pollMessageURL(), url)
	}
	newEvent := func(t *testing.T) *discordgo.GuildScheduledEvent {
		return japaneseBotCreatedEvent(t, testEventID, testPollMessageID)
	}
	tests := []struct {
		name    string
		event   func(t *testing.T) *discordgo.GuildScheduledEvent
		ownPoll bool
	}{
		{"new event whose description link was replaced with an in-window poll", func(t *testing.T) *discordgo.GuildScheduledEvent {
			event := newEvent(t)
			replaceOwnLink(event, inWindowURL)
			return event
		}, true},
		{"new event with an in-window poll appended to its description", func(t *testing.T) *discordgo.GuildScheduledEvent {
			event := newEvent(t)
			event.Description += "\n" + inWindowURL
			return event
		}, true},
		{"new event moved elsewhere with an in-window poll prepended to its description", func(t *testing.T) *discordgo.GuildScheduledEvent {
			event := newEvent(t)
			locationChanges[0].apply(event)
			event.Description = inWindowURL + "\n" + event.Description
			return event
		}, true},
		{"new event moved to a voice channel with an in-window poll appended to its description", func(t *testing.T) *discordgo.GuildScheduledEvent {
			event := newEvent(t)
			locationChanges[1].apply(event)
			event.Description += "\n" + inWindowURL
			return event
		}, true},
		{"new event with an in-window poll as its location", func(t *testing.T) *discordgo.GuildScheduledEvent {
			event := newEvent(t)
			event.EntityMetadata.Location = inWindowURL
			return event
		}, true},
		{"new event without its description link and with an out-of-window poll as its location", func(t *testing.T) *discordgo.GuildScheduledEvent {
			event := newEvent(t)
			event.Description = "Bring snacks"
			event.EntityMetadata.Location = beforeWindowURL
			return event
		}, false},
		{"new event moved elsewhere linking a poll posted at the same instant as its own", func(t *testing.T) *discordgo.GuildScheduledEvent {
			event := newEvent(t)
			locationChanges[0].apply(event)
			event.Description += "\n" + pollMessageURLOf(sameInstantPollMessageID)
			return event
		}, false},
		{"legacy event whose description link was replaced with an in-window poll", func(t *testing.T) *discordgo.GuildScheduledEvent {
			event := legacyEvent(t, testEventID)
			replaceOwnLink(event, inWindowURL)
			return event
		}, true},
		{"legacy event with an in-window poll appended to its description", func(t *testing.T) *discordgo.GuildScheduledEvent {
			event := legacyEvent(t, testEventID)
			event.Description += "\n" + inWindowURL
			return event
		}, true},
		{"legacy event with an in-window poll as its location", func(t *testing.T) *discordgo.GuildScheduledEvent {
			event := legacyEvent(t, testEventID)
			event.EntityMetadata.Location = inWindowURL
			return event
		}, true},
		{"legacy event without its description link and with an out-of-window poll as its location", func(t *testing.T) *discordgo.GuildScheduledEvent {
			event := legacyEvent(t, testEventID)
			event.Description = ""
			event.EntityMetadata.Location = beforeWindowURL
			return event
		}, false},
	}

	otherPollIDs := []string{inWindowPollMessageID, beforeWindowPollMessageID, sameInstantPollMessageID}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Run("linked events", func(t *testing.T) {
				fake := &fakePollSession{guildScheduledEventsResult: []*discordgo.GuildScheduledEvent{tt.event(t)}}
				for _, pollID := range otherPollIDs {
					otherPoll := newDeletablePollMessage()
					otherPoll.ID = pollID
					events, err := linkedEvents(fake, testGuildID, otherPoll, testBotUserID)
					if err != nil {
						t.Fatalf("unexpected error: %v", err)
					}
					if len(events) != 0 {
						t.Errorf("events linked to poll %s = %v, want none", pollID, eventIDs(events))
					}
				}

				events, err := linkedEvents(fake, testGuildID, newDeletablePollMessage(), testBotUserID)
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if got := len(events) == 1; got != tt.ownPoll {
					t.Errorf("linked to its own poll = %v, want %v", got, tt.ownPoll)
				}
			})

			t.Run("startup", func(t *testing.T) {
				runningPoll := newFinalizedPollMessage(testPollMessageID)
				runningPoll.Poll.Results.Finalized = false
				results := map[string]*discordgo.Message{testPollMessageID: runningPoll}
				for _, pollID := range otherPollIDs {
					results[pollID] = newFinalizedPollMessage(pollID)
				}
				fake := &fakePollSession{
					guildScheduledEventsResult: []*discordgo.GuildScheduledEvent{tt.event(t)},
					channelMessageResults:      results,
				}

				if err := correctEventsOnStartup(fake, []string{testGuildID}, testBotUserID, tokyoDate(t, time.September, 1, 12, 0, 0)); err != nil {
					t.Fatalf("unexpected error: %v", err)
				}

				var want []string
				if tt.ownPoll {
					want = []string{testPollChannelID + "/" + testPollMessageID}
				}
				if !reflect.DeepEqual(fake.channelMessageRequested, want) {
					t.Errorf("ChannelMessage requested %v, want %v", fake.channelMessageRequested, want)
				}
				if len(fake.guildScheduledEventEdits) != 0 {
					t.Errorf("edits = %+v, want none", fake.guildScheduledEventEdits)
				}
			})
		})
	}
}

func TestLinkedEvents_SurviveRewordedPollLinkText(t *testing.T) {
	for _, locale := range []discordgo.Locale{discordgo.EnglishUS, discordgo.Japanese} {
		for _, change := range locationChanges {
			t.Run(fmt.Sprintf("%s/%s", locale, change.name), func(t *testing.T) {
				earlierWording := GetI18n(locale)
				earlierWording.PollMessage = "Linked poll"
				earlierWording.PollLinkNotice = "Do not touch the link above."
				event := botCreatedEventWith(t, earlierWording, testEventID, testPollMessageID, editCurrentStart, editCurrentEnd)
				change.apply(event)
				fake := &fakePollSession{guildScheduledEventsResult: []*discordgo.GuildScheduledEvent{event}}

				events, err := linkedEvents(fake, testGuildID, newDeletablePollMessage(), testBotUserID)

				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				if want := []string{testEventID}; !reflect.DeepEqual(eventIDs(events), want) {
					t.Errorf("linked events = %v, want %v", eventIDs(events), want)
				}
			})
		}
	}
}
