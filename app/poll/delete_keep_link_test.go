package poll

import (
	"errors"
	"net/http"
	"reflect"
	"testing"

	"github.com/bwmarrin/discordgo"
)

type cancelRunner struct {
	name string
	poll func() *discordgo.Message
	run  func(session pollSession, pollMessage *discordgo.Message) (eventFailed, linkFailed bool)
}

func cancelRunners() []cancelRunner {
	return []cancelRunner{
		{
			name: "before the poll ends",
			poll: newDeletablePollMessage,
			run: func(session pollSession, pollMessage *discordgo.Message) (bool, bool) {
				result := deletePollWithEvent(session, testGuildID, pollMessage, testBotUserID)
				return result.eventFailed, result.linkFailed
			},
		},
		{
			name: "after the poll ends",
			poll: endedDeletablePollMessage,
			run: func(session pollSession, pollMessage *discordgo.Message) (bool, bool) {
				result := deletePollEvent(session, testGuildID, pollMessage, testBotUserID)
				return result.eventFailed, result.linkFailed
			},
		},
	}
}

func withoutPollDeletion(deleted []string) []string {
	var rest []string
	for _, key := range deleted {
		if key != messageKey(testPollMessageID) {
			rest = append(rest, key)
		}
	}
	return rest
}

func TestCancel_KeepsTheLinkOfAnEventThatRemains(t *testing.T) {
	eventURL := buildEventURL(testGuildID, testEventID)

	tests := []struct {
		name        string
		deleteErr   error
		wantDeleted []string
	}{
		{"deleting the event fails", errors.New("boom"), nil},
		{"Discord rejects deleting the event", restError(http.StatusForbidden, discordgo.ErrCodeMissingPermissions, "Missing Permissions"), nil},
		{"Discord fails with a server error", restError(http.StatusInternalServerError, 0, ""), nil},
		{"the event is already gone (unknown scheduled event)", restError(http.StatusNotFound, unknownScheduledEventErrorCode, "Unknown Guild Scheduled Event"), []string{messageKey(testLinkMessageID)}},
		{"the event is already gone (HTTP 404)", restError(http.StatusNotFound, 0, ""), []string{messageKey(testLinkMessageID)}},
	}

	for _, runner := range cancelRunners() {
		for _, tt := range tests {
			for _, metadata := range []struct {
				name string
				meta func() *discordgo.MessageInteractionMetadata
			}{
				{"matched by interaction", sameInteraction},
				{"matched by event URL", func() *discordgo.MessageInteractionMetadata { return nil }},
			} {
				t.Run(runner.name+"/"+tt.name+"/"+metadata.name, func(t *testing.T) {
					fake := &fakePollSession{
						guildScheduledEventsResult:    []*discordgo.GuildScheduledEvent{botEvent(testEventID, pollMessageURL())},
						guildScheduledEventDeleteErrs: map[string]error{testEventID: tt.deleteErr},
						channelMessagesResult:         []*discordgo.Message{botMessage(testLinkMessageID, eventURL, metadata.meta())},
					}

					eventFailed, linkFailed := runner.run(fake, runner.poll())

					if !eventFailed {
						t.Error("eventFailed = false, want true (the event reply stays as it is)")
					}
					if linkFailed {
						t.Error("linkFailed = true, want false")
					}
					if got := withoutPollDeletion(fake.channelMessageDeleteDeleted); !reflect.DeepEqual(got, tt.wantDeleted) {
						t.Errorf("deleted messages = %v, want %v", got, tt.wantDeleted)
					}
				})
			}
		}
	}
}

func TestCancel_KeepsOnlyTheLinksOfRemainingEvents(t *testing.T) {
	deletedID, failedID, goneID := "700000000000000001", "700000000000000002", "700000000000000003"
	deletedLink, failedLink, goneLink := "800000000000000001", "800000000000000002", "800000000000000003"

	for _, runner := range cancelRunners() {
		t.Run(runner.name, func(t *testing.T) {
			fake := &fakePollSession{
				guildScheduledEventsResult: []*discordgo.GuildScheduledEvent{
					botEvent(deletedID, pollMessageURL()),
					botEvent(failedID, pollMessageURL()),
					botEvent(goneID, pollMessageURL()),
				},
				guildScheduledEventDeleteErrs: map[string]error{
					failedID: errors.New("boom"),
					goneID:   restError(http.StatusNotFound, unknownScheduledEventErrorCode, "Unknown Guild Scheduled Event"),
				},
				channelMessagesResult: []*discordgo.Message{
					botMessage(deletedLink, buildEventURL(testGuildID, deletedID), nil),
					botMessage(failedLink, buildEventURL(testGuildID, failedID), nil),
					botMessage(goneLink, buildEventURL(testGuildID, goneID), nil),
				},
			}

			eventFailed, linkFailed := runner.run(fake, runner.poll())

			if !eventFailed || linkFailed {
				t.Errorf("eventFailed=%v linkFailed=%v, want true/false", eventFailed, linkFailed)
			}
			want := []string{messageKey(deletedLink), messageKey(goneLink)}
			if got := withoutPollDeletion(fake.channelMessageDeleteDeleted); !reflect.DeepEqual(got, want) {
				t.Errorf("deleted messages = %v, want %v (the link of %s must stay)", got, want, failedID)
			}
		})
	}
}

func TestCancel_StillDeletesAPostThatIsNotAnEventLink(t *testing.T) {
	placeholder := "Preparing the event..."

	for _, runner := range cancelRunners() {
		t.Run(runner.name, func(t *testing.T) {
			fake := &fakePollSession{
				guildScheduledEventsResult:    []*discordgo.GuildScheduledEvent{botEvent(testEventID, pollMessageURL())},
				guildScheduledEventDeleteErrs: map[string]error{testEventID: errors.New("boom")},
				channelMessagesResult:         []*discordgo.Message{botMessage(testLinkMessageID, placeholder, sameInteraction())},
			}

			runner.run(fake, runner.poll())

			if got, want := withoutPollDeletion(fake.channelMessageDeleteDeleted), []string{messageKey(testLinkMessageID)}; !reflect.DeepEqual(got, want) {
				t.Errorf("deleted messages = %v, want %v", got, want)
			}
		})
	}
}

func TestCancel_LinkFailureReplyOnlyWhenALinkHadToBeDeleted(t *testing.T) {
	deletedID, failedID := "700000000000000001", "700000000000000002"
	deletedLink, failedLink := "800000000000000001", "800000000000000002"

	tests := []struct {
		name           string
		setup          func(*fakePollSession)
		wantLinkFailed bool
	}{
		{
			name:  "listing messages fails while every event remains",
			setup: func(f *fakePollSession) { f.guildScheduledEventDeleteErrs[deletedID] = errors.New("boom") },
		},
		{
			name:           "listing messages fails while a link had to be deleted",
			setup:          func(f *fakePollSession) {},
			wantLinkFailed: true,
		},
		{
			name: "deleting the link of the deleted event fails",
			setup: func(f *fakePollSession) {
				f.channelMessagesErr = nil
				f.channelMessageDeleteErrs = map[string]error{deletedLink: errors.New("boom")}
			},
			wantLinkFailed: true,
		},
	}

	for _, runner := range cancelRunners() {
		for _, tt := range tests {
			t.Run(runner.name+"/"+tt.name, func(t *testing.T) {
				fake := &fakePollSession{
					guildScheduledEventsResult: []*discordgo.GuildScheduledEvent{
						botEvent(deletedID, pollMessageURL()),
						botEvent(failedID, pollMessageURL()),
					},
					guildScheduledEventDeleteErrs: map[string]error{failedID: errors.New("boom")},
					channelMessagesResult: []*discordgo.Message{
						botMessage(deletedLink, buildEventURL(testGuildID, deletedID), nil),
						botMessage(failedLink, buildEventURL(testGuildID, failedID), nil),
					},
					channelMessagesErr: errors.New("boom"),
				}
				tt.setup(fake)

				_, linkFailed := runner.run(fake, runner.poll())

				if linkFailed != tt.wantLinkFailed {
					t.Errorf("linkFailed = %v, want %v", linkFailed, tt.wantLinkFailed)
				}
				for _, key := range fake.channelMessageDeleteDeleted {
					if key == messageKey(failedLink) {
						t.Errorf("deleted messages = %v, must keep the link of the remaining event", fake.channelMessageDeleteDeleted)
					}
				}
			})
		}
	}
}

func TestDeletePollWithEvent_KeepsTheEventLinkWhenLinkedEventsCannotBeFetched(t *testing.T) {
	eventURL := buildEventURL(testGuildID, testEventID)

	tests := []struct {
		name           string
		messages       []*discordgo.Message
		messagesErr    error
		wantDeleted    []string
		wantLinkFailed bool
	}{
		{
			name:     "the event link is kept",
			messages: []*discordgo.Message{botMessage(testLinkMessageID, eventURL, sameInteraction())},
		},
		{
			name:        "a post that is not an event link is still deleted",
			messages:    []*discordgo.Message{botMessage(testLinkMessageID, "Preparing the event...", sameInteraction())},
			wantDeleted: []string{messageKey(testLinkMessageID)},
		},
		{
			name:        "listing messages fails",
			messagesErr: errors.New("boom"),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := &fakePollSession{
				guildScheduledEventsErr: errors.New("events unavailable"),
				channelMessagesResult:   tt.messages,
				channelMessagesErr:      tt.messagesErr,
			}

			result := deletePollWithEvent(fake, testGuildID, newDeletablePollMessage(), testBotUserID)

			if !result.pollDeleted || !result.eventFailed {
				t.Errorf("result = %+v, want pollDeleted and eventFailed", result)
			}
			if result.linkFailed != tt.wantLinkFailed {
				t.Errorf("linkFailed = %v, want %v", result.linkFailed, tt.wantLinkFailed)
			}
			if got := withoutPollDeletion(fake.channelMessageDeleteDeleted); !reflect.DeepEqual(got, tt.wantDeleted) {
				t.Errorf("deleted messages = %v, want %v", got, tt.wantDeleted)
			}
		})
	}
}

func TestDeletePollEvent_CancelingAgainDeletesTheKeptLink(t *testing.T) {
	fake := &fakePollSession{
		guildScheduledEventsResult:    []*discordgo.GuildScheduledEvent{botEvent(testEventID, pollMessageURL())},
		guildScheduledEventDeleteErrs: map[string]error{testEventID: errors.New("boom")},
		channelMessagesResult:         []*discordgo.Message{botMessage(testLinkMessageID, buildEventURL(testGuildID, testEventID), sameInteraction())},
	}
	pollMessage := endedDeletablePollMessage()

	first := deletePollEvent(fake, testGuildID, pollMessage, testBotUserID)
	if !first.eventFailed || len(fake.channelMessageDeleteDeleted) != 0 {
		t.Fatalf("first cancel: result=%+v deleted=%v, want the event left and the link kept", first, fake.channelMessageDeleteDeleted)
	}

	fake.guildScheduledEventDeleteErrs = nil
	second := deletePollEvent(fake, testGuildID, pollMessage, testBotUserID)

	if second.eventFailed || second.linkFailed {
		t.Errorf("second cancel: result = %+v, want everything deleted", second)
	}
	if want := []string{messageKey(testLinkMessageID)}; !reflect.DeepEqual(fake.channelMessageDeleteDeleted, want) {
		t.Errorf("deleted messages = %v, want %v", fake.channelMessageDeleteDeleted, want)
	}
}

func TestCancelReply_DoesNotAskToDeleteAKeptLink(t *testing.T) {
	tests := []struct {
		name       string
		mode       deleteMode
		poll       func() *discordgo.Message
		wantNotice func(I18n) string
	}{
		{"before the poll ends", deleteModePoll, newDeletablePollMessage, func(i18n I18n) string {
			return i18n.PollDeleteSuccess + "\n" + i18n.PollDeleteEventFailed
		}},
		{"after the poll ends", deleteModeEvent, endedDeletablePollMessage, func(i18n I18n) string {
			return i18n.PollDeleteEventFailed
		}},
	}

	for _, tt := range tests {
		for _, locale := range []discordgo.Locale{discordgo.EnglishUS, discordgo.Japanese} {
			t.Run(tt.name+"/"+string(locale), func(t *testing.T) {
				i18n := GetI18n(locale)
				fake := newConfirmSession()
				fake.channelMessageResult = tt.poll()
				fake.guildScheduledEventDeleteErrs = map[string]error{testEventID: errors.New("boom")}

				pressCancelConfirm(t, fake, locale, tt.mode, testPollMessageID)

				if got, want := editedContent(t, fake), tt.wantNotice(i18n); got != want {
					t.Errorf("reply = %q, want %q", got, want)
				}
				if got := withoutPollDeletion(fake.channelMessageDeleteDeleted); len(got) != 0 {
					t.Errorf("deleted messages = %v, want the event link kept", got)
				}
			})
		}
	}
}
