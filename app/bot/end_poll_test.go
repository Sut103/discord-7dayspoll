package bot

import (
	"fmt"
	"net/http"
	"testing"
	"testing/synctest"
	"time"

	"github.com/bwmarrin/discordgo"
)

func TestEndPoll_OffersEditingOnceTheResultMessageCorrectsTheEvent(t *testing.T) {
	openPoll := discordgo.EndpointChannelMessage(channelPlaceholder, testOpenPollID)
	openEvent := discordgo.EndpointGuildScheduledEvent(testGuildID, testOpenEventID)
	guildEvents := get(discordgo.EndpointGuildScheduledEvents(testGuildID))
	offerEditing := editResponse(testI18n.PollEndSuccess)
	offerEditing.bodyFragments = append(offerEditing.bodyFragments, fmt.Sprintf(`"custom_id":"poll-edit-open:%s"`, testOpenPollID))
	ending := []expectedCall{
		respond(discordgo.InteractionResponseDeferredChannelMessageWithSource),
		{method: http.MethodPost, url: discordgo.EndpointPollExpire(channelPlaceholder, testOpenPollID)},
		editResponse(testI18n.PollEndSuccess),
		guildEvents,
	}
	correction := []expectedCall{
		get(openPoll), guildEvents, get(openEvent),
		{method: http.MethodPatch, url: openEvent, bodyFragments: []string{fmt.Sprintf(`"name":%q`, testPollTitle)}},
	}

	tests := []struct {
		name        string
		interaction interactionBuilder
		lookup      []expectedCall
	}{
		{"End Poll command", messageCommand("End Poll"), nil},
		{"poll-end command", command("poll-end", stringOption("message", testOpenPollID)), []expectedCall{get(openPoll)}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				discord := newFakeDiscord()
				session := newSession(t, discord)
				assertCalls := func(when string, want []expectedCall) {
					t.Helper()
					synctest.Wait()
					if !matchCalls(discord.calls, want) {
						t.Fatalf("%s, handler sent\n%s\nwant\n%s", when, describeCalls(discord.calls), describeExpectedCalls(want))
					}
					discord.calls = nil
				}

				// The commands must work even before the bot's user is known.
				session.State.User = nil
				botHandler(session, tt.interaction(discord.channelID))
				time.Sleep(5 * time.Second)
				assertCalls("before the result message", append(tt.lookup, ending...))

				session.State.User = &discordgo.User{ID: testBotUserID}
				openPollOf(discord).Poll.Results.Finalized = true
				messageCreateHandler(session, &discordgo.MessageCreate{Message: pollResultMessage(discord.channelID, testOpenPollID)})
				time.Sleep(2 * time.Minute)
				assertCalls("after the result message", append(correction, guildEvents, offerEditing))
			})
		})
	}
}
