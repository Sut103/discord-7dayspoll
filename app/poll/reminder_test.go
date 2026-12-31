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
			"この投票の締め切りが近づいています。締め切り: <t:%d:f>\nまだ投票していない方は、締め切りまでに投票をお願いします。",
		},
		{
			"english", GetI18n(discordgo.EnglishUS),
			"This poll is closing soon. Voting ends on <t:%d:f>.\nIf you haven't voted yet, please cast your vote before then.",
		},
		{
			"another language", GetI18n(discordgo.French),
			"This poll is closing soon. Voting ends on <t:%d:f>.\nIf you haven't voted yet, please cast your vote before then.",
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

func TestReminder_RetriedUntilPostedAfterFailures(t *testing.T) {
	const channelPath = "channels/" + reminderTestChannelID + "/messages"
	serverError := func() (*http.Response, error) {
		return jsonResponse(http.StatusServiceUnavailable, struct{}{}), nil
	}
	forbidden := func() (*http.Response, error) { return missingPermissionsResponse(), nil }
	connectionLost := func() (*http.Response, error) { return nil, errConnectionLost }
	rateLimited := func() (*http.Response, error) {
		return jsonResponse(http.StatusTooManyRequests, map[string]any{"message": "rate limited", "retry_after": 7200}), nil
	}

	tests := []struct {
		name       string
		method     string
		pathPrefix string
		exact      bool
		fail       func() (*http.Response, error)
		wantOthers bool
	}{
		{"events cannot be listed", http.MethodGet, "guilds/", false, serverError, false},
		{"poll cannot be read", http.MethodGet, channelPath + "/", false, forbidden, true},
		{"history cannot be read", http.MethodGet, channelPath, true, forbidden, true},
		{"history request loses the connection", http.MethodGet, channelPath, true, connectionLost, true},
		{"history request is rate limited", http.MethodGet, channelPath, true, rateLimited, true},
		{"sending is not permitted", http.MethodPost, channelPath, true, forbidden, true},
		{"sending fails temporarily", http.MethodPost, channelPath, true, serverError, true},
		{"sending is rate limited", http.MethodPost, channelPath, true, rateLimited, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			reminderTest(t, func(t *testing.T, discord *reminderDiscord) {
				poll := discord.addPoll(reminderTestChannelID, 72*time.Hour)
				other := discord.addPoll(reminderTestOtherChannel, 72*time.Hour)
				discord.intercept = func(method, path string) (*http.Response, error) {
					if method == tt.method && strings.HasPrefix(path, tt.pathPrefix) && (!tt.exact || path == tt.pathPrefix) {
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
	const historyPath = "channels/" + reminderTestChannelID + "/messages"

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
					if gotMethod == method && path == historyPath {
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
			startBot(t, discord)
			time.Sleep(71 * time.Hour)
			assertOneReminderFor(t, discord, poll)
		})
	})

	t.Run("a failed attempt is not repeated for the second event right away", func(t *testing.T) {
		reminderTest(t, func(t *testing.T, discord *reminderDiscord) {
			discord.addEvent(discord.addPoll(reminderTestChannelID, 72*time.Hour), i18nByLocale[discordgo.EnglishUS])
			time.Sleep(50 * time.Hour)
			discord.intercept = func(method, _ string) (*http.Response, error) {
				if method == http.MethodPost {
					return nil, errConnectionLost
				}
				return nil, nil
			}
			startBot(t, discord)
			synctest.Wait()
			if got := discord.countRequests(http.MethodPost); got != 1 {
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
				if got := discord.countRequests(http.MethodPost); got != 1 {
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
		if got := discord.countRequests("GET channels/" + poll.ChannelID + "/messages"); got != 1 {
			t.Errorf("read the channel %d times before the reminder is due, want 1", got)
		}
	})
}
