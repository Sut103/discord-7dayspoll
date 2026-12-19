package poll

import (
	"errors"
	"net/http"
	"reflect"
	"testing"

	"github.com/bwmarrin/discordgo"
)

const testVoiceChannelID = "777777777777777770"

func withOriginalResponse(message *discordgo.Message, originalID string) *discordgo.Message {
	if message.InteractionMetadata == nil {
		message.InteractionMetadata = &discordgo.MessageInteractionMetadata{}
	}
	message.InteractionMetadata.OriginalResponseMessageID = originalID
	return message
}

func voiceBotEvent(id, voiceChannelID string) *discordgo.GuildScheduledEvent {
	return &discordgo.GuildScheduledEvent{
		ID:         id,
		GuildID:    testGuildID,
		ChannelID:  voiceChannelID,
		CreatorID:  testBotUserID,
		EntityType: discordgo.GuildScheduledEventEntityTypeVoice,
	}
}

func restError(statusCode, code int, msg string) *discordgo.RESTError {
	var resp *http.Response
	if statusCode != 0 {
		resp = &http.Response{StatusCode: statusCode}
	}
	var apiMsg *discordgo.APIErrorMessage
	if code != 0 || msg != "" {
		apiMsg = &discordgo.APIErrorMessage{Code: code, Message: msg}
	}
	return &discordgo.RESTError{Response: resp, Message: apiMsg}
}

func withSlashOptions(interaction *discordgo.Interaction, options ...*discordgo.ApplicationCommandInteractionDataOption) *discordgo.Interaction {
	interaction.Data = discordgo.ApplicationCommandInteractionData{
		Name:        "poll-edit",
		CommandType: discordgo.ChatApplicationCommand,
		Options:     options,
	}
	return interaction
}

func TestTargetFromSlash_FindsTheMessageOptionByName(t *testing.T) {
	fake := &fakePollSession{channelMessageResult: newDeletablePollMessage()}
	interaction := withSlashOptions(newCreatorInteraction(),
		stringOption("date", "12/20"), stringOption("message", testPollMessageID), stringOption("start-time", "19:00"))

	message, failure := targetFromSlash(fake, interaction, GetI18n(discordgo.EnglishUS))

	if message == nil {
		t.Fatalf("targetFromSlash failed with %q, want the poll message", failure)
	}
	if fake.channelMessageMessageID != testPollMessageID {
		t.Errorf("ChannelMessage messageID = %q, want %q", fake.channelMessageMessageID, testPollMessageID)
	}
}

func TestTargetFromSlash_WithoutMessageOption(t *testing.T) {
	i18n := GetI18n(discordgo.EnglishUS)
	fake := &fakePollSession{channelMessageResult: newDeletablePollMessage()}
	interaction := withSlashOptions(newCreatorInteraction(), stringOption("date", testPollMessageID))

	message, failure := targetFromSlash(fake, interaction, i18n)

	if message != nil {
		t.Fatalf("targetFromSlash resolved %q from an option other than message", message.ID)
	}
	if failure != i18n.PollInvalidMessage {
		t.Errorf("failure = %q, want %q", failure, i18n.PollInvalidMessage)
	}
	if len(fake.calls) != 0 {
		t.Errorf("calls = %v, want none", fake.calls)
	}
}

func TestLinkedEvents_ResolvesViaOriginalResponseMessageAfterLocationChange(t *testing.T) {
	eventURL := buildEventURL(testGuildID, testEventID)

	tests := []struct {
		name  string
		event *discordgo.GuildScheduledEvent
	}{
		{
			name:  "location changed to another text string",
			event: botEvent(testEventID, "渋谷駅ハチ公前"),
		},
		{
			name:  "location changed to another URL",
			event: botEvent(testEventID, "https://example.com/venue"),
		},
		{
			name:  "location changed to a voice channel",
			event: voiceBotEvent(testEventID, testVoiceChannelID),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pollMessage := withOriginalResponse(newDeletablePollMessage(), testLinkMessageID)
			fake := &fakePollSession{
				channelMessageResults: map[string]*discordgo.Message{
					testLinkMessageID: botMessage(testLinkMessageID, eventURL, sameInteraction()),
				},
				guildScheduledEventResults: map[string]*discordgo.GuildScheduledEvent{
					testEventID: tt.event,
				},
			}

			got, err := linkedEvents(fake, testGuildID, pollMessage, testBotUserID)

			if err != nil {
				t.Fatalf("linkedEvents returned unexpected error: %v", err)
			}
			if len(got) != 1 || got[0].ID != testEventID {
				t.Fatalf("linkedEvents = %+v, want [%s]", got, testEventID)
			}
			if want := []string{testPollChannelID + "/" + testLinkMessageID}; !reflect.DeepEqual(fake.channelMessageRequested, want) {
				t.Errorf("ChannelMessage requested = %v, want %v (single message fetch by ID)", fake.channelMessageRequested, want)
			}
			for _, call := range fake.calls {
				if call == "ChannelMessages" {
					t.Errorf("calls = %v, must not scan surrounding messages with ChannelMessages", fake.calls)
				}
			}
		})
	}
}

func TestLinkedEvents_ResolvesEveryEventStatusEvenWhenOmittedFromEventList(t *testing.T) {
	eventURL := buildEventURL(testGuildID, testEventID)
	statuses := []struct {
		name   string
		status discordgo.GuildScheduledEventStatus
	}{
		{"scheduled", discordgo.GuildScheduledEventStatusScheduled},
		{"active", discordgo.GuildScheduledEventStatusActive},
		{"completed", discordgo.GuildScheduledEventStatusCompleted},
		{"canceled", discordgo.GuildScheduledEventStatusCanceled},
	}

	for _, tt := range statuses {
		t.Run(tt.name, func(t *testing.T) {
			event := voiceBotEvent(testEventID, testVoiceChannelID)
			event.Status = tt.status
			pollMessage := withOriginalResponse(newDeletablePollMessage(), testLinkMessageID)
			fake := &fakePollSession{
				channelMessageResults: map[string]*discordgo.Message{
					testLinkMessageID: botMessage(testLinkMessageID, eventURL, sameInteraction()),
				},
				guildScheduledEventResults: map[string]*discordgo.GuildScheduledEvent{
					testEventID: event,
				},
				guildScheduledEventsResult: nil,
			}

			got, err := linkedEvents(fake, testGuildID, pollMessage, testBotUserID)

			if err != nil {
				t.Fatalf("linkedEvents returned unexpected error: %v", err)
			}
			if len(got) != 1 || got[0].ID != testEventID || got[0].Status != tt.status {
				t.Fatalf("linkedEvents = %+v, want event %s with status %v", got, testEventID, tt.status)
			}
		})
	}
}

func TestLinkedEvents_ValidEventURLTakesExclusivePrecedenceOverLocation(t *testing.T) {
	const decoyEventID = "555555555555555556"
	eventURL := buildEventURL(testGuildID, testEventID)
	decoyWithMatchingLocation := botEvent(decoyEventID, pollMessageURL())

	t.Run("returns only the URL-referenced event even when another bot event has matching location", func(t *testing.T) {
		target := botEvent(testEventID, "Room B")
		pollMessage := withOriginalResponse(newDeletablePollMessage(), testLinkMessageID)
		fake := &fakePollSession{
			channelMessageResults: map[string]*discordgo.Message{
				testLinkMessageID: botMessage(testLinkMessageID, eventURL, sameInteraction()),
			},
			guildScheduledEventsResult: []*discordgo.GuildScheduledEvent{decoyWithMatchingLocation, target},
		}

		got, err := linkedEvents(fake, testGuildID, pollMessage, testBotUserID)

		if err != nil {
			t.Fatalf("linkedEvents returned unexpected error: %v", err)
		}
		if len(got) != 1 || got[0].ID != testEventID {
			t.Fatalf("linkedEvents = %+v, want only %s", got, testEventID)
		}
	})

	t.Run("does not fall back to location when the URL-referenced event no longer exists", func(t *testing.T) {
		for name, errOrNil := range map[string]error{
			"discord 10070 unknown event": restError(http.StatusNotFound, 10070, "Unknown Guild Scheduled Event"),
			"bare HTTP 404":               restError(http.StatusNotFound, 0, ""),
			"nil event without error":     nil,
		} {
			t.Run(name, func(t *testing.T) {
				pollMessage := withOriginalResponse(newDeletablePollMessage(), testLinkMessageID)
				fake := &fakePollSession{
					channelMessageResults: map[string]*discordgo.Message{
						testLinkMessageID: botMessage(testLinkMessageID, eventURL, sameInteraction()),
					},
					guildScheduledEventsResult: []*discordgo.GuildScheduledEvent{decoyWithMatchingLocation},
				}
				if errOrNil != nil {
					fake.guildScheduledEventErrs = map[string]error{testEventID: errOrNil}
				} else {
					fake.guildScheduledEventResults = map[string]*discordgo.GuildScheduledEvent{testEventID: nil}
				}

				got, err := linkedEvents(fake, testGuildID, pollMessage, testBotUserID)

				if err != nil {
					t.Fatalf("linkedEvents returned unexpected error: %v", err)
				}
				if len(got) != 0 {
					t.Fatalf("linkedEvents = %+v, want empty (must not match decoy by location)", got)
				}
			})
		}
	})

	t.Run("ignores non-bot event and does not fall back to location", func(t *testing.T) {
		humanEvent := botEvent(testEventID, "Room B")
		humanEvent.CreatorID = "human-1"
		pollMessage := withOriginalResponse(newDeletablePollMessage(), testLinkMessageID)
		fake := &fakePollSession{
			channelMessageResults: map[string]*discordgo.Message{
				testLinkMessageID: botMessage(testLinkMessageID, eventURL, sameInteraction()),
			},
			guildScheduledEventsResult: []*discordgo.GuildScheduledEvent{decoyWithMatchingLocation, humanEvent},
		}

		got, err := linkedEvents(fake, testGuildID, pollMessage, testBotUserID)

		if err != nil {
			t.Fatalf("linkedEvents returned unexpected error: %v", err)
		}
		if len(got) != 0 {
			t.Fatalf("linkedEvents = %+v, want empty for non-bot event", got)
		}
	})
}

func TestLinkedEvents_FallsBackToThePollLinkWhenEventURLUnavailable(t *testing.T) {
	en := GetI18n(discordgo.EnglishUS)
	ja := GetI18n(discordgo.Japanese)
	humanAuthorLink := botMessage(testLinkMessageID, buildEventURL(testGuildID, "999999999999999999"), sameInteraction())
	humanAuthorLink.Author = &discordgo.User{ID: "human-1"}

	tests := []struct {
		name           string
		pollMessage    func() *discordgo.Message
		linkMessage    *discordgo.Message
		linkErr        error
		wantMsgFetched bool
	}{
		{
			name: "legacy poll without OriginalResponseMessageID",
			pollMessage: func() *discordgo.Message {
				return newDeletablePollMessage()
			},
			wantMsgFetched: false,
		},
		{
			name: "legacy poll without InteractionMetadata",
			pollMessage: func() *discordgo.Message {
				m := newDeletablePollMessage()
				m.InteractionMetadata = nil
				return m
			},
			wantMsgFetched: false,
		},
		{
			name: "response edit not completed yet (English preparing placeholder)",
			pollMessage: func() *discordgo.Message {
				return withOriginalResponse(newDeletablePollMessage(), testLinkMessageID)
			},
			linkMessage:    botMessage(testLinkMessageID, en.PollEventPreparing, sameInteraction()),
			wantMsgFetched: true,
		},
		{
			name: "response edit failed (Japanese preparing placeholder)",
			pollMessage: func() *discordgo.Message {
				return withOriginalResponse(newDeletablePollMessage(), testLinkMessageID)
			},
			linkMessage:    botMessage(testLinkMessageID, ja.PollEventPreparing, sameInteraction()),
			wantMsgFetched: true,
		},
		{
			name: "link message records event creation failure notice",
			pollMessage: func() *discordgo.Message {
				return withOriginalResponse(newDeletablePollMessage(), testLinkMessageID)
			},
			linkMessage:    botMessage(testLinkMessageID, en.PollEventCreateFailed, sameInteraction()),
			wantMsgFetched: true,
		},
		{
			name: "link message deleted (Discord 10008 Unknown Message)",
			pollMessage: func() *discordgo.Message {
				return withOriginalResponse(newDeletablePollMessage(), testLinkMessageID)
			},
			linkErr:        restError(http.StatusNotFound, discordgo.ErrCodeUnknownMessage, "Unknown Message"),
			wantMsgFetched: true,
		},
		{
			name: "link message deleted (bare HTTP 404)",
			pollMessage: func() *discordgo.Message {
				return withOriginalResponse(newDeletablePollMessage(), testLinkMessageID)
			},
			linkErr:        restError(http.StatusNotFound, 0, ""),
			wantMsgFetched: true,
		},
		{
			name: "link message nil without error",
			pollMessage: func() *discordgo.Message {
				return withOriginalResponse(newDeletablePollMessage(), testLinkMessageID)
			},
			linkMessage:    nil,
			wantMsgFetched: true,
		},
		{
			name: "link message contains event URL of another guild",
			pollMessage: func() *discordgo.Message {
				return withOriginalResponse(newDeletablePollMessage(), testLinkMessageID)
			},
			linkMessage:    botMessage(testLinkMessageID, buildEventURL("999999999999999999", testEventID), sameInteraction()),
			wantMsgFetched: true,
		},
		{
			name: "link message authored by non-bot user",
			pollMessage: func() *discordgo.Message {
				return withOriginalResponse(newDeletablePollMessage(), testLinkMessageID)
			},
			linkMessage:    humanAuthorLink,
			wantMsgFetched: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			exactMatch := botEvent(testEventID, pollMessageURL())
			partialLocation := botEvent("555555555555555557", "Venue: "+pollMessageURL())
			relocated := botEvent("555555555555555558", "Room A")
			relocated.Description = "Room A has a projector\n\nPoll message: " + pollMessageURL()
			humanExact := botEvent("555555555555555559", pollMessageURL())
			humanExact.CreatorID = "human-1"
			otherPollLink := botEvent("555555555555555560", pollMessageURL())
			otherPollLink.Description = "Poll message: " + buildMessageURL(testGuildID, testPollChannelID, "777777777777777777")
			linkInMiddle := botEvent("555555555555555561", "Room B")
			linkInMiddle.Description = "Poll message: " + pollMessageURL() + "\nSee you there"

			fake := &fakePollSession{
				channelMessageResults: map[string]*discordgo.Message{
					testLinkMessageID: tt.linkMessage,
				},
				guildScheduledEventsResult: []*discordgo.GuildScheduledEvent{
					partialLocation,
					relocated,
					humanExact,
					otherPollLink,
					linkInMiddle,
					exactMatch,
				},
			}
			if tt.linkErr != nil {
				fake.channelMessageErrs = map[string]error{testLinkMessageID: tt.linkErr}
			}

			got, err := linkedEvents(fake, testGuildID, tt.pollMessage(), testBotUserID)

			if err != nil {
				t.Fatalf("linkedEvents returned unexpected error: %v", err)
			}
			var gotIDs []string
			for _, event := range got {
				gotIDs = append(gotIDs, event.ID)
			}
			if want := []string{relocated.ID, testEventID}; !reflect.DeepEqual(gotIDs, want) {
				t.Fatalf("linkedEvents = %v, want the bot events whose poll link is this poll %v", gotIDs, want)
			}
			if tt.wantMsgFetched {
				if want := []string{testPollChannelID + "/" + testLinkMessageID}; !reflect.DeepEqual(fake.channelMessageRequested, want) {
					t.Errorf("ChannelMessage requested = %v, want %v", fake.channelMessageRequested, want)
				}
			} else if len(fake.channelMessageRequested) != 0 {
				t.Errorf("ChannelMessage requested = %v, want none", fake.channelMessageRequested)
			}
		})
	}
}

func TestLinkedEvents_PropagatesAPIFailuresWithoutMisidentifyingAsNotFound(t *testing.T) {
	eventURL := buildEventURL(testGuildID, testEventID)
	decoy := botEvent("555555555555555556", pollMessageURL())

	t.Run("link message fetch fails", func(t *testing.T) {
		for name, apiErr := range map[string]error{
			"network error":          errors.New("connection reset"),
			"HTTP 500":               restError(http.StatusInternalServerError, 0, "Internal Server Error"),
			"HTTP 403 missing perms": restError(http.StatusForbidden, 50001, "Missing Access"),
			"unknown channel 10003":  restError(http.StatusNotFound, 10003, "Unknown Channel"),
		} {
			t.Run(name, func(t *testing.T) {
				pollMessage := withOriginalResponse(newDeletablePollMessage(), testLinkMessageID)
				fake := &fakePollSession{
					channelMessageErrs:         map[string]error{testLinkMessageID: apiErr},
					guildScheduledEventsResult: []*discordgo.GuildScheduledEvent{decoy},
				}

				got, err := linkedEvents(fake, testGuildID, pollMessage, testBotUserID)

				if !errors.Is(err, apiErr) {
					t.Fatalf("err = %v, want %v", err, apiErr)
				}
				if len(got) != 0 {
					t.Errorf("got = %+v, want nil on API error", got)
				}
			})
		}
	})

	t.Run("scheduled event fetch fails", func(t *testing.T) {
		for name, apiErr := range map[string]error{
			"network error":          errors.New("connection reset"),
			"HTTP 500":               restError(http.StatusInternalServerError, 0, "Internal Server Error"),
			"HTTP 403 missing perms": restError(http.StatusForbidden, 50001, "Missing Access"),
			"unknown guild 10004":    restError(http.StatusNotFound, 10004, "Unknown Guild"),
		} {
			t.Run(name, func(t *testing.T) {
				pollMessage := withOriginalResponse(newDeletablePollMessage(), testLinkMessageID)
				fake := &fakePollSession{
					channelMessageResults: map[string]*discordgo.Message{
						testLinkMessageID: botMessage(testLinkMessageID, eventURL, sameInteraction()),
					},
					guildScheduledEventErrs:    map[string]error{testEventID: apiErr},
					guildScheduledEventsResult: []*discordgo.GuildScheduledEvent{decoy},
				}

				got, err := linkedEvents(fake, testGuildID, pollMessage, testBotUserID)

				if !errors.Is(err, apiErr) {
					t.Fatalf("err = %v, want %v", err, apiErr)
				}
				if len(got) != 0 {
					t.Errorf("got = %+v, want nil on API error", got)
				}
			})
		}
	})
}
