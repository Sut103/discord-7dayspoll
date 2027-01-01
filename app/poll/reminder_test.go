package poll

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/bwmarrin/discordgo"
)

const oneDayBefore = 24 * time.Hour

func reminderTest(t *testing.T, run func(t *testing.T, discord *reminderDiscord)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		time.Sleep(time.Until(time.Date(2026, time.March, 1, 12, 0, 0, 0, time.UTC)))
		run(t, newReminderDiscord())
	})
}

func startBot(t *testing.T, discord *reminderDiscord) (stop func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	session := discord.session(t)
	go func() {
		defer close(done)
		RunReminders(ctx, session, func() []string { return []string{testGuildID} }, testBotUserID)
	}()
	stop = func() {
		cancel()
		<-done
	}
	t.Cleanup(stop)
	return stop
}

func assertNoReminder(t *testing.T, discord *reminderDiscord) {
	t.Helper()
	if got := discord.reminders(); len(got) != 0 {
		t.Fatalf("posted %+v, want no reminder", got)
	}
}

func assertOneReminderFor(t *testing.T, discord *reminderDiscord, poll *discordgo.Message) sentReminder {
	t.Helper()
	got := discord.reminders()
	if len(got) != 1 {
		t.Fatalf("posted %d reminders (%+v), want exactly 1", len(got), got)
	}
	assertRepliesTo(t, got[0], poll)
	return got[0]
}

func assertRepliesTo(t *testing.T, reminder sentReminder, poll *discordgo.Message) {
	t.Helper()
	if reminder.channelID != poll.ChannelID {
		t.Errorf("reminder channel = %q, want the poll's channel %q", reminder.channelID, poll.ChannelID)
	}
	if reminder.Reference == nil || reminder.Reference.MessageID != poll.ID {
		t.Errorf("reminder reference = %+v, want a reply to %s", reminder.Reference, poll.ID)
	}
}

func assertPostedWithinAnHourOf(t *testing.T, reminder sentReminder, from time.Time) {
	t.Helper()
	if reminder.at.Before(from) || reminder.at.After(from.Add(time.Hour)) {
		t.Errorf("reminder posted at %v, want within an hour from %v", reminder.at, from)
	}
}

func TestReminder_PostedOnceOneDayBeforeThePollEnds(t *testing.T) {
	tests := []struct {
		name string
		open time.Duration
	}{
		{"shortest poll that gets one", 25 * time.Hour},
		{"25 hours despite a lag between posting and expiry", 25*time.Hour - 900*time.Millisecond},
		{"default duration", 72 * time.Hour},
		{"longest poll", maxDurationDays * 24 * time.Hour},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reminderTest(t, func(t *testing.T, discord *reminderDiscord) {
				startBot(t, discord)
				time.Sleep(3 * time.Minute)
				poll := discord.addPoll(reminderTestChannelID, tt.open)
				due := poll.Poll.Expiry.Add(-oneDayBefore)

				time.Sleep(time.Until(due) - time.Second)
				assertNoReminder(t, discord)

				time.Sleep(time.Hour + time.Second)
				assertPostedWithinAnHourOf(t, assertOneReminderFor(t, discord, poll), due)

				time.Sleep(48 * time.Hour)
				assertOneReminderFor(t, discord, poll)
			})
		})
	}
}

func TestReminder_NotPostedForPollsOpenForADayOrLess(t *testing.T) {
	for _, open := range []time.Duration{time.Hour, 23 * time.Hour, 24 * time.Hour, 24*time.Hour + 900*time.Millisecond} {
		t.Run(open.String(), func(t *testing.T) {
			reminderTest(t, func(t *testing.T, discord *reminderDiscord) {
				discord.addPoll(reminderTestChannelID, open)
				startBot(t, discord)

				time.Sleep(48 * time.Hour)
				assertNoReminder(t, discord)
			})
		})
	}
}

func TestReminder_Content(t *testing.T) {
	tests := []struct {
		name string
		i18n I18n
		want string
	}{
		{
			"japanese", GetI18n(discordgo.Japanese),
			"投票「" + reminderTestPollTitle + "」の締め切り: <t:%d:f>",
		},
		{
			"english", GetI18n(discordgo.EnglishUS),
			"Voting deadline for the poll \"" + reminderTestPollTitle + "\": <t:%d:f>",
		},
		{
			"another language", GetI18n(discordgo.French),
			"Voting deadline for the poll \"" + reminderTestPollTitle + "\": <t:%d:f>",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reminderTest(t, func(t *testing.T, discord *reminderDiscord) {
				poll := discord.addPollMessage(reminderTestChannelID, 72*time.Hour)
				discord.addEvent(poll, tt.i18n)
				startBot(t, discord)
				time.Sleep(49 * time.Hour)

				reminder := assertOneReminderFor(t, discord, poll)
				if want := fmt.Sprintf(tt.want, poll.Poll.Expiry.Unix()); reminder.Content != want {
					t.Errorf("reminder = %q, want %q", reminder.Content, want)
				}
				assertMentionsSuppressed(t, &discordgo.MessageSend{AllowedMentions: reminder.AllowedMentions})
			})
		})
	}
}

func TestReminder_PostedLateWhenTheBotStartsLate(t *testing.T) {
	reminderTest(t, func(t *testing.T, discord *reminderDiscord) {
		poll := discord.addPoll(reminderTestChannelID, 72*time.Hour)
		time.Sleep(65 * time.Hour)

		started := time.Now()
		startBot(t, discord)
		time.Sleep(time.Hour)

		assertPostedWithinAnHourOf(t, assertOneReminderFor(t, discord, poll), started)
	})
}

func eventsPath(*discordgo.Message) string { return "guilds/" + testGuildID + "/scheduled-events" }

func channelPath(poll *discordgo.Message) string { return "channels/" + poll.ChannelID }

func historyPath(poll *discordgo.Message) string { return channelPath(poll) + "/messages" }

func pollPath(poll *discordgo.Message) string { return historyPath(poll) + "/" + poll.ID }

func eventLinkPath(poll *discordgo.Message) string {
	return historyPath(poll) + "/" + poll.InteractionMetadata.OriginalResponseMessageID
}

func TestReminder_RetriedUntilPostedAfterFailures(t *testing.T) {
	serverError := func() (*http.Response, error) {
		return jsonResponse(http.StatusServiceUnavailable, struct{}{}), nil
	}
	forbidden := func() (*http.Response, error) { return missingPermissionsResponse(), nil }
	connectionLost := func() (*http.Response, error) { return nil, errConnectionLost }
	notFoundByProxy := func() (*http.Response, error) { return jsonResponse(http.StatusNotFound, struct{}{}), nil }

	tests := []struct {
		name       string
		method     string
		path       func(poll *discordgo.Message) string
		fail       func() (*http.Response, error)
		wantOthers bool
	}{
		{"events cannot be listed", http.MethodGet, eventsPath, serverError, false},
		{"poll cannot be read", http.MethodGet, pollPath, forbidden, true},
		{"poll request fails with a not found error that is not about the message", http.MethodGet, pollPath, notFoundByProxy, true},
		{"channel cannot be read", http.MethodGet, channelPath, forbidden, true},
		{"channel request fails temporarily", http.MethodGet, channelPath, serverError, true},
		{"event link cannot be read", http.MethodGet, eventLinkPath, forbidden, true},
		{"event link request fails temporarily", http.MethodGet, eventLinkPath, serverError, true},
		{"history cannot be read", http.MethodGet, historyPath, forbidden, true},
		{"history request loses the connection", http.MethodGet, historyPath, connectionLost, true},
		{"sending is not permitted", http.MethodPost, historyPath, forbidden, true},
		{"sending fails temporarily", http.MethodPost, historyPath, serverError, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reminderTest(t, func(t *testing.T, discord *reminderDiscord) {
				poll := discord.addPoll(reminderTestChannelID, 72*time.Hour)
				other := discord.addPoll(reminderTestOtherChannel, 72*time.Hour)
				discord.intercept = func(method, path string) (*http.Response, error) {
					if method == tt.method && path == tt.path(poll) {
						return tt.fail()
					}
					return nil, nil
				}
				startBot(t, discord)

				time.Sleep(55 * time.Hour)
				if tt.wantOthers {
					assertOneReminderFor(t, discord, other)
				} else {
					assertNoReminder(t, discord)
				}

				recovered := time.Now()
				discord.update(func() { discord.intercept = nil })
				time.Sleep(time.Hour)

				got := discord.reminders()
				if len(got) != 2 {
					t.Fatalf("posted %+v, want one reminder for each of the 2 polls", got)
				}
				for _, reminder := range got {
					if reminder.channelID == reminderTestChannelID {
						assertRepliesTo(t, reminder, poll)
						assertPostedWithinAnHourOf(t, reminder, recovered)
					}
				}
			})
		})
	}
}

func TestReminder_RateLimitDelaysOnlyTheLimitedPoll(t *testing.T) {
	const resetAfter = 3 * time.Hour
	tests := []struct {
		name   string
		method string
		path   func(poll *discordgo.Message) string
	}{
		{"reading the poll", http.MethodGet, pollPath},
		{"reading the channel", http.MethodGet, channelPath},
		{"reading the event link", http.MethodGet, eventLinkPath},
		{"reading the history", http.MethodGet, historyPath},
		{"sending", http.MethodPost, historyPath},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reminderTest(t, func(t *testing.T, discord *reminderDiscord) {
				limited := discord.addPoll(reminderTestChannelID, 72*time.Hour)
				dueTogether := discord.addPoll(reminderTestOtherChannel, 72*time.Hour)
				dueLater := discord.addPoll(reminderTestOtherChannel, 72*time.Hour+30*time.Minute)
				limitedDue := limited.Poll.Expiry.Add(-oneDayBefore)
				var resetAt time.Time
				discord.intercept = func(method, path string) (*http.Response, error) {
					if method != tt.method || path != tt.path(limited) || time.Now().Before(limitedDue) || !resetAt.IsZero() {
						return nil, nil
					}
					resetAt = time.Now().Add(resetAfter)
					return rateLimitedResponse(resetAfter), nil
				}
				startBot(t, discord)
				time.Sleep(54 * time.Hour)

				if resetAt.IsZero() {
					t.Fatal("no request was rate limited")
				}
				postedFor := map[string]sentReminder{}
				for _, reminder := range discord.reminders() {
					postedFor[reminder.Reference.MessageID] = reminder
				}
				if len(postedFor) != 3 || len(discord.reminders()) != 3 {
					t.Fatalf("posted %+v, want one reminder for each of the 3 polls", discord.reminders())
				}
				for _, other := range []*discordgo.Message{dueTogether, dueLater} {
					assertPostedWithinAnHourOf(t, postedFor[other.ID], other.Poll.Expiry.Add(-oneDayBefore))
				}
				assertPostedWithinAnHourOf(t, postedFor[limited.ID], resetAt)
			})
		})
	}
}

func TestReminder_RateLimitOnOneGuildDoesNotDelayOthers(t *testing.T) {
	reminderTest(t, func(t *testing.T, discord *reminderDiscord) {
		poll := discord.addPoll(reminderTestChannelID, 72*time.Hour)
		discord.intercept = func(_, path string) (*http.Response, error) {
			if strings.HasPrefix(path, "guilds/limited/") {
				return rateLimitedResponse(11 * time.Hour), nil
			}
			return nil, nil
		}
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		go RunReminders(ctx, discord.session(t), func() []string { return []string{"limited", testGuildID} }, testBotUserID)
		time.Sleep(72 * time.Hour)

		assertPostedWithinAnHourOf(t, assertOneReminderFor(t, discord, poll), poll.Poll.Expiry.Add(-oneDayBefore))
	})
}

func TestReminder_ContinuesInOtherGuildsWhenOneFails(t *testing.T) {
	reminderTest(t, func(t *testing.T, discord *reminderDiscord) {
		poll := discord.addPoll(reminderTestChannelID, 72*time.Hour)
		discord.intercept = func(_, path string) (*http.Response, error) {
			if strings.HasPrefix(path, "guilds/broken/") {
				return missingPermissionsResponse(), nil
			}
			return nil, nil
		}
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		go RunReminders(ctx, discord.session(t), func() []string { return []string{"broken", testGuildID} }, testBotUserID)
		time.Sleep(49 * time.Hour)

		assertOneReminderFor(t, discord, poll)
	})
}

func TestReminder_CoversGuildsJoinedLater(t *testing.T) {
	reminderTest(t, func(t *testing.T, discord *reminderDiscord) {
		poll := discord.addPoll(reminderTestChannelID, 72*time.Hour)
		joinedAt := time.Now().Add(10 * time.Hour)
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()
		go RunReminders(ctx, discord.session(t), func() []string {
			if time.Now().Before(joinedAt) {
				return nil
			}
			return []string{testGuildID}
		}, testBotUserID)
		time.Sleep(49 * time.Hour)

		assertOneReminderFor(t, discord, poll)
	})
}

func TestReminder_NotPostedForEndedPolls(t *testing.T) {
	endEarly := func(discord *reminderDiscord, poll *discordgo.Message) {
		discord.update(func() {
			now := time.Now()
			poll.Poll.Expiry = &now
		})
	}
	tests := []struct {
		name string
		run  func(t *testing.T, discord *reminderDiscord, poll *discordgo.Message)
	}{
		{"ended early before the reminder is due", func(t *testing.T, discord *reminderDiscord, poll *discordgo.Message) {
			startBot(t, discord)
			time.Sleep(30 * time.Hour)
			endEarly(discord, poll)
		}},
		{"ended early and finalized with its expiry unchanged", func(t *testing.T, discord *reminderDiscord, poll *discordgo.Message) {
			startBot(t, discord)
			time.Sleep(30 * time.Hour)
			discord.update(func() { poll.Poll.Results.Finalized = true })
		}},
		{"bot offline until the poll ended", func(t *testing.T, discord *reminderDiscord, poll *discordgo.Message) {
			time.Sleep(72 * time.Hour)
			startBot(t, discord)
		}},
		{"posting failed until the poll ended", func(t *testing.T, discord *reminderDiscord, poll *discordgo.Message) {
			discord.intercept = func(method, _ string) (*http.Response, error) {
				if method == http.MethodPost {
					return missingPermissionsResponse(), nil
				}
				return nil, nil
			}
			startBot(t, discord)
			time.Sleep(72 * time.Hour)
			discord.update(func() { discord.intercept = nil })
		}},
		{"ended early while posting kept failing", func(t *testing.T, discord *reminderDiscord, poll *discordgo.Message) {
			discord.intercept = func(method, _ string) (*http.Response, error) {
				if method == http.MethodPost {
					return missingPermissionsResponse(), nil
				}
				return nil, nil
			}
			startBot(t, discord)
			time.Sleep(50 * time.Hour)
			endEarly(discord, poll)
			discord.update(func() { discord.intercept = nil })
		}},
		{"ended while the history was read", func(t *testing.T, discord *reminderDiscord, poll *discordgo.Message) {
			discord.intercept = func(_, path string) (*http.Response, error) {
				if path == "channels/"+reminderTestChannelID+"/messages" {
					endEarly(discord, poll)
					time.Sleep(time.Second)
				}
				return nil, nil
			}
			startBot(t, discord)
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reminderTest(t, func(t *testing.T, discord *reminderDiscord) {
				poll := discord.addPoll(reminderTestChannelID, 72*time.Hour)
				tt.run(t, discord, poll)
				time.Sleep(80 * time.Hour)
				assertNoReminder(t, discord)
			})
		})
	}
}

func TestReminder_NotPostedForCanceledPolls(t *testing.T) {
	t.Run("canceled before the reminder is due", func(t *testing.T) {
		reminderTest(t, func(t *testing.T, discord *reminderDiscord) {
			poll := discord.addPoll(reminderTestChannelID, 72*time.Hour)
			startBot(t, discord)
			time.Sleep(30 * time.Hour)
			discord.removeMessage(poll.ChannelID, poll.ID)
			time.Sleep(60 * time.Hour)
			assertNoReminder(t, discord)
		})
	})

	for _, method := range []string{http.MethodGet, http.MethodPost} {
		t.Run("poll message deleted right before the "+method+" request to the channel", func(t *testing.T) {
			reminderTest(t, func(t *testing.T, discord *reminderDiscord) {
				poll := discord.addPoll(reminderTestChannelID, 72*time.Hour)
				discord.intercept = func(gotMethod, path string) (*http.Response, error) {
					if gotMethod == method && path == historyPath(poll) {
						discord.removeMessage(poll.ChannelID, poll.ID)
					}
					return nil, nil
				}
				startBot(t, discord)
				time.Sleep(80 * time.Hour)
				assertNoReminder(t, discord)
			})
		})
	}
}

func TestReminder_NotPostedWithoutAVotingEvent(t *testing.T) {
	tests := []struct {
		name   string
		change func(event *discordgo.GuildScheduledEvent)
	}{
		{"voting prefix removed", func(e *discordgo.GuildScheduledEvent) { e.Name = "Team dinner" }},
		{"poll link removed", func(e *discordgo.GuildScheduledEvent) { e.Description, e.EntityMetadata.Location = "", "Shibuya" }},
		{"event started", func(e *discordgo.GuildScheduledEvent) { e.Status = discordgo.GuildScheduledEventStatusActive }},
		{"event created by someone else", func(e *discordgo.GuildScheduledEvent) { e.CreatorID = testCreatorID }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reminderTest(t, func(t *testing.T, discord *reminderDiscord) {
				poll := discord.addPollMessage(reminderTestChannelID, 72*time.Hour)
				tt.change(discord.addEvent(poll, i18nByLocale[discordgo.Japanese]))
				startBot(t, discord)
				time.Sleep(60 * time.Hour)
				assertNoReminder(t, discord)
			})
		})
	}
}

func TestReminder_PostedForAnEventMovedToAVoiceChannel(t *testing.T) {
	reminderTest(t, func(t *testing.T, discord *reminderDiscord) {
		poll := discord.addPollMessage(reminderTestChannelID, 72*time.Hour)
		event := discord.addEvent(poll, i18nByLocale[discordgo.Japanese])
		event.EntityType = discordgo.GuildScheduledEventEntityTypeVoice
		event.EntityMetadata = discordgo.GuildScheduledEventEntityMetadata{}
		startBot(t, discord)
		time.Sleep(49 * time.Hour)
		assertOneReminderFor(t, discord, poll)
	})
}

func TestReminder_PostedOnceForSeveralLinkedEvents(t *testing.T) {
	t.Run("posted", func(t *testing.T) {
		reminderTest(t, func(t *testing.T, discord *reminderDiscord) {
			poll := discord.addPoll(reminderTestChannelID, 72*time.Hour)
			discord.addEvent(poll, i18nByLocale[discordgo.EnglishUS])
			discord.removeMessage(poll.ChannelID, poll.InteractionMetadata.OriginalResponseMessageID)
			startBot(t, discord)
			time.Sleep(71 * time.Hour)
			assertOneReminderFor(t, discord, poll)
		})
	})

	t.Run("a failed attempt is not repeated for the second event right away", func(t *testing.T) {
		reminderTest(t, func(t *testing.T, discord *reminderDiscord) {
			poll := discord.addPoll(reminderTestChannelID, 72*time.Hour)
			discord.addEvent(poll, i18nByLocale[discordgo.EnglishUS])
			time.Sleep(50 * time.Hour)
			discord.intercept = func(method, _ string) (*http.Response, error) {
				if method == http.MethodPost {
					return nil, errConnectionLost
				}
				return nil, nil
			}
			startBot(t, discord)
			synctest.Wait()
			if got := discord.countRequests(http.MethodPost, historyPath(poll)); got != 1 {
				t.Errorf("sent %d messages at once, want 1", got)
			}
		})
	})
}

func TestReminder_NotRepeatedAfterRestart(t *testing.T) {
	tests := []struct {
		name          string
		messagesFirst int
		messagesAfter int
	}{
		{"quiet channel", 0, 0},
		{"reminder is buried under newer messages", 0, 250},
		{"many messages precede the reminder", 250, 250},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reminderTest(t, func(t *testing.T, discord *reminderDiscord) {
				poll := discord.addPoll(reminderTestChannelID, 72*time.Hour)
				chat := func(count int) {
					for range count {
						discord.addMessage(reminderTestChannelID, &discordgo.Message{Content: "hi", Author: &discordgo.User{ID: testCreatorID}})
					}
				}
				time.Sleep(50 * time.Hour)
				chat(tt.messagesFirst)
				stop := startBot(t, discord)
				time.Sleep(time.Hour)
				stop()
				assertOneReminderFor(t, discord, poll)
				chat(tt.messagesAfter)

				for range 3 {
					time.Sleep(4 * time.Hour)
					stop := startBot(t, discord)
					time.Sleep(time.Hour)
					stop()
				}
				assertOneReminderFor(t, discord, poll)
			})
		})
	}
}

func TestReminder_NotRepeatedForAPollThatGotTheEarlierWording(t *testing.T) {
	reminderTest(t, func(t *testing.T, discord *reminderDiscord) {
		poll := discord.addPoll(reminderTestChannelID, 72*time.Hour)
		time.Sleep(49 * time.Hour)
		discord.addMessage(reminderTestChannelID, &discordgo.Message{
			Type:             discordgo.MessageTypeReply,
			MessageReference: &discordgo.MessageReference{ChannelID: reminderTestChannelID, MessageID: poll.ID},
			Content: fmt.Sprintf("This poll is closing soon. Voting ends on <t:%d:f>.\n"+
				"If you haven't voted yet, please cast your vote before then.", poll.Poll.Expiry.Unix()),
		})
		startBot(t, discord)
		time.Sleep(time.Hour)
		assertNoReminder(t, discord)
	})
}

func TestReminder_NotRepeatedWhenTheOutcomeOfPostingIsUnknown(t *testing.T) {
	tests := []struct {
		name    string
		respond func() (*http.Response, error)
	}{
		{"bad gateway", func() (*http.Response, error) { return jsonResponse(http.StatusBadGateway, struct{}{}), nil }},
		{"connection lost", func() (*http.Response, error) { return nil, errConnectionLost }},
		{"unreadable response", func() (*http.Response, error) {
			response := jsonResponse(http.StatusOK, struct{}{})
			response.Body = failingBody{}
			return response, nil
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reminderTest(t, func(t *testing.T, discord *reminderDiscord) {
				poll := discord.addPoll(reminderTestChannelID, 72*time.Hour)
				discord.afterPost = tt.respond
				startBot(t, discord)
				time.Sleep(71 * time.Hour)
				assertOneReminderFor(t, discord, poll)
				if got := discord.countRequests(http.MethodPost, historyPath(poll)); got != 1 {
					t.Errorf("sent the message %d times, want 1", got)
				}
			})
		})
	}
}

type failingBody struct{}

func (failingBody) Read([]byte) (int, error) { return 0, errors.New("body lost") }
func (failingBody) Close() error             { return nil }

func TestReminder_NotRepeatedWhenRestartedWhileTheMessageIsBeingCreated(t *testing.T) {
	reminderTest(t, func(t *testing.T, discord *reminderDiscord) {
		poll := discord.addPoll(reminderTestChannelID, 72*time.Hour)
		time.Sleep(50 * time.Hour)
		historyWithoutReminder := func(method, path string) (*http.Response, error) {
			if method == http.MethodGet && path == "channels/"+reminderTestChannelID+"/messages" {
				return jsonResponse(http.StatusOK, []*discordgo.Message{}), nil
			}
			return nil, nil
		}
		discord.intercept = historyWithoutReminder
		stop := startBot(t, discord)
		synctest.Wait()
		stop()
		startBot(t, discord)
		synctest.Wait()
		assertOneReminderFor(t, discord, poll)
	})
}

func TestReminder_NotRepeatedAfterManualDeletionWhileTheBotKeepsRunning(t *testing.T) {
	reminderTest(t, func(t *testing.T, discord *reminderDiscord) {
		poll := discord.addPoll(reminderTestChannelID, 72*time.Hour)
		startBot(t, discord)
		time.Sleep(49 * time.Hour)
		assertOneReminderFor(t, discord, poll)
		discord.update(func() { discord.messages[reminderTestChannelID] = []*discordgo.Message{poll} })
		time.Sleep(22 * time.Hour)
		assertOneReminderFor(t, discord, poll)
	})
}

func TestReminder_OtherMessagesAreNotMistakenForTheReminder(t *testing.T) {
	replyTo := func(messageID string) *discordgo.MessageReference {
		return &discordgo.MessageReference{ChannelID: reminderTestChannelID, MessageID: messageID}
	}
	tests := []struct {
		name    string
		message func(poll *discordgo.Message) *discordgo.Message
	}{
		{"a member's reply to the poll", func(poll *discordgo.Message) *discordgo.Message {
			return &discordgo.Message{Type: discordgo.MessageTypeReply, MessageReference: replyTo(poll.ID), Author: &discordgo.User{ID: testCreatorID}}
		}},
		{"the bot's reply to another message", func(*discordgo.Message) *discordgo.Message {
			return &discordgo.Message{Type: discordgo.MessageTypeReply, MessageReference: replyTo("222222222222222223")}
		}},
		{"the bot's notice", func(*discordgo.Message) *discordgo.Message { return &discordgo.Message{Content: "notice"} }},
		{"the bot's response to a command run on the poll", func(poll *discordgo.Message) *discordgo.Message {
			return &discordgo.Message{
				Type: discordgo.MessageTypeReply, MessageReference: replyTo(poll.ID),
				InteractionMetadata: &discordgo.MessageInteractionMetadata{ID: "1"},
			}
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reminderTest(t, func(t *testing.T, discord *reminderDiscord) {
				poll := discord.addPoll(reminderTestChannelID, 72*time.Hour)
				time.Sleep(49 * time.Hour)
				discord.addMessage(reminderTestChannelID, tt.message(poll))
				startBot(t, discord)
				time.Sleep(time.Hour)
				assertOneReminderFor(t, discord, poll)
			})
		})
	}
}

func TestReminder_PollsNotDueYetAreReadOnlyOnce(t *testing.T) {
	reminderTest(t, func(t *testing.T, discord *reminderDiscord) {
		poll := discord.addPoll(reminderTestChannelID, 72*time.Hour)
		startBot(t, discord)
		time.Sleep(47 * time.Hour)
		if got := discord.countRequests(http.MethodGet, pollPath(poll)); got != 1 {
			t.Errorf("read the poll %d times before the reminder is due, want 1", got)
		}
	})
}

func TestReminder_PollsThatNeverGetAReminderAreReadOnlyOnce(t *testing.T) {
	tests := []struct {
		name   string
		open   time.Duration
		change func(discord *reminderDiscord, poll *discordgo.Message)
	}{
		{"open for a day", 24 * time.Hour, func(*reminderDiscord, *discordgo.Message) {}},
		{"ended by its duration", 72 * time.Hour, func(*reminderDiscord, *discordgo.Message) { time.Sleep(73 * time.Hour) }},
		{"ended early", 72 * time.Hour, func(_ *reminderDiscord, poll *discordgo.Message) { poll.Poll.Results.Finalized = true }},
		{"deleted", 72 * time.Hour, func(discord *reminderDiscord, poll *discordgo.Message) {
			discord.removeMessage(poll.ChannelID, poll.ID)
		}},
		{"posted by someone else", 72 * time.Hour, func(_ *reminderDiscord, poll *discordgo.Message) {
			poll.Author = &discordgo.User{ID: testCreatorID}
		}},
		{"not a poll", 72 * time.Hour, func(_ *reminderDiscord, poll *discordgo.Message) { poll.Poll = nil }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reminderTest(t, func(t *testing.T, discord *reminderDiscord) {
				poll := discord.addPoll(reminderTestChannelID, tt.open)
				tt.change(discord, poll)
				startBot(t, discord)
				time.Sleep(20 * time.Hour)
				if got := discord.countRequests(http.MethodGet, pollPath(poll)); got != 1 {
					t.Errorf("read the message %d times, want 1", got)
				}
			})
		})
	}
}

func TestReminder_ChannelIsReadOnceAndOnlyWhenDue(t *testing.T) {
	reminderTest(t, func(t *testing.T, discord *reminderDiscord) {
		poll := discord.addPoll(reminderTestChannelID, 72*time.Hour)
		discord.intercept = func(method, _ string) (*http.Response, error) {
			if method == http.MethodPost {
				return missingPermissionsResponse(), nil
			}
			return nil, nil
		}
		startBot(t, discord)
		time.Sleep(48*time.Hour - time.Second)
		if got := discord.countRequests(http.MethodGet, channelPath(poll)); got != 0 {
			t.Errorf("read the channel %d times before the reminder is due, want 0", got)
		}
		time.Sleep(10 * time.Hour)
		if got := discord.countRequests(http.MethodGet, channelPath(poll)); got != 1 {
			t.Errorf("read the channel %d times while posting kept failing, want 1", got)
		}
	})
}

func TestReminder_LinkToAnotherGuildsPoll(t *testing.T) {
	const linkingGuildID = "333333333333333330"
	// An event's editors can point its link at any channel while keeping their own guild's ID in it.
	linkFromOtherGuild := func(discord *reminderDiscord, poll *discordgo.Message) {
		i18n := i18nByLocale[discordgo.Japanese]
		url := buildMessageURL(linkingGuildID, poll.ChannelID, poll.ID)
		discord.update(func() {
			discord.events[linkingGuildID] = []*discordgo.GuildScheduledEvent{{
				ID:             discord.nextID(),
				GuildID:        linkingGuildID,
				CreatorID:      testBotUserID,
				Name:           i18n.VotingPeriod + "懇親会",
				Description:    pollMessageFooter(i18n, url),
				Status:         discordgo.GuildScheduledEventStatusScheduled,
				EntityType:     discordgo.GuildScheduledEventEntityTypeExternal,
				EntityMetadata: discordgo.GuildScheduledEventEntityMetadata{Location: url},
			}}
		})
	}
	startInBothGuilds := func(t *testing.T, discord *reminderDiscord) {
		ctx, cancel := context.WithCancel(context.Background())
		t.Cleanup(cancel)
		go RunReminders(ctx, discord.session(t), func() []string { return []string{linkingGuildID, testGuildID} }, testBotUserID)
	}

	t.Run("is not followed", func(t *testing.T) {
		reminderTest(t, func(t *testing.T, discord *reminderDiscord) {
			poll := discord.addPollMessage(reminderTestChannelID, 72*time.Hour)
			linkFromOtherGuild(discord, poll)
			startInBothGuilds(t, discord)
			time.Sleep(71 * time.Hour)
			assertNoReminder(t, discord)
			if got := discord.countRequests(http.MethodGet, channelPath(poll)); got != 1 {
				t.Errorf("read the channel %d times, want 1", got)
			}
		})
	})

	t.Run("does not affect the reminder in the poll's own guild", func(t *testing.T) {
		reminderTest(t, func(t *testing.T, discord *reminderDiscord) {
			poll := discord.addPoll(reminderTestChannelID, 72*time.Hour)
			linkFromOtherGuild(discord, poll)
			startInBothGuilds(t, discord)
			time.Sleep(71 * time.Hour)

			reminder := assertOneReminderFor(t, discord, poll)
			assertPostedWithinAnHourOf(t, reminder, poll.Poll.Expiry.Add(-oneDayBefore))
			if want := fmt.Sprintf(i18nByLocale[discordgo.EnglishUS].PollReminder, reminderTestPollTitle, discordTimestamp(*poll.Poll.Expiry, "f")); reminder.Content != want {
				t.Errorf("reminder = %q, want the poll's own language %q", reminder.Content, want)
			}
		})
	})
}

func TestReminder_PostedOnceTheReasonForNotPostingIsGone(t *testing.T) {
	tests := []struct {
		name  string
		block func(event *discordgo.GuildScheduledEvent, poll *discordgo.Message)
	}{
		{"voting prefix missing", func(event *discordgo.GuildScheduledEvent, _ *discordgo.Message) { event.Name = "Team dinner" }},
		{"poll link missing", func(event *discordgo.GuildScheduledEvent, _ *discordgo.Message) {
			event.Description, event.EntityMetadata.Location = "", "Shibuya"
		}},
		{"expiry missing from the response", func(_ *discordgo.GuildScheduledEvent, poll *discordgo.Message) { poll.Poll.Expiry = nil }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reminderTest(t, func(t *testing.T, discord *reminderDiscord) {
				poll := discord.addPollMessage(reminderTestChannelID, 72*time.Hour)
				event := discord.addEvent(poll, i18nByLocale[discordgo.EnglishUS])
				originalEvent, originalPoll := *event, *poll.Poll
				tt.block(event, poll)
				startBot(t, discord)
				time.Sleep(50 * time.Hour)
				assertNoReminder(t, discord)

				restored := time.Now()
				discord.update(func() { *event, *poll.Poll = originalEvent, originalPoll })
				time.Sleep(time.Hour)
				assertPostedWithinAnHourOf(t, assertOneReminderFor(t, discord, poll), restored)
			})
		})
	}
}
