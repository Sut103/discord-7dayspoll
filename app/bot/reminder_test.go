package bot

import (
	"context"
	"testing"
	"testing/synctest"
	"time"

	"github.com/bwmarrin/discordgo"
)

func TestRunReminders_ChecksPollsOfTheGuildsTheBotIsInNow(t *testing.T) {
	const joinedGuildID = "111111111111111112"
	guildEvents := get(discordgo.EndpointGuildScheduledEvents(testGuildID))
	joinedGuildEvents := get(discordgo.EndpointGuildScheduledEvents(joinedGuildID))
	openPoll := get(discordgo.EndpointChannelMessage(channelPlaceholder, testOpenPollID))
	endedPoll := get(discordgo.EndpointChannelMessage(channelPlaceholder, testEndedPollID))

	synctest.Test(t, func(t *testing.T) {
		discord := newFakeDiscord()
		discord.resources[discordgo.EndpointGuildScheduledEvents(joinedGuildID)] = []any{}
		session := newSession(t, discord)
		session.State.Guilds = []*discordgo.Guild{{ID: testGuildID}}
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		go runReminders(ctx, session)
		synctest.Wait()
		if want := []expectedCall{guildEvents, openPoll, endedPoll}; !matchCalls(discord.calls, want) {
			t.Errorf("reminders sent\n%s\nwant\n%s", describeCalls(discord.calls), describeExpectedCalls(want))
		}

		discord.calls = nil
		if err := session.State.GuildAdd(&discordgo.Guild{ID: joinedGuildID}); err != nil {
			t.Fatalf("GuildAdd() error = %v", err)
		}
		time.Sleep(time.Hour)
		synctest.Wait()
		joinedGuildChecked := false
		for _, call := range discord.calls {
			joinedGuildChecked = joinedGuildChecked || joinedGuildEvents.matches(call)
		}
		if !joinedGuildChecked {
			t.Errorf("reminders sent\n%s\nwant the newly joined guild to be checked", describeCalls(discord.calls))
		}
	})
}

func TestRunReminders_ChecksEventsCreatedByTheBot(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		discord := newFakeDiscord()
		session := newSession(t, discord)
		session.State.User = &discordgo.User{ID: testOtherUserID}
		session.State.Guilds = []*discordgo.Guild{{ID: testGuildID}}
		ctx, cancel := context.WithCancel(context.Background())
		defer cancel()

		go runReminders(ctx, session)
		synctest.Wait()
		if want := []expectedCall{get(discordgo.EndpointGuildScheduledEvents(testGuildID))}; !matchCalls(discord.calls, want) {
			t.Errorf("reminders sent\n%s\nwant only the events to be listed", describeCalls(discord.calls))
		}
	})
}
