package bot

import (
	"fmt"
	"testing"
	"testing/synctest"
	"time"

	"github.com/bwmarrin/discordgo"
)

const testVoiceChannelID = "777777777777777770"

func handleSlowly(t *testing.T, interaction interactionBuilder, slowEndpoint func(channelID string) string, latency time.Duration, prepare func(d *fakeDiscord)) []apiCall {
	t.Helper()
	discord := newFakeDiscord()
	discord.latencies = map[string]time.Duration{slowEndpoint(discord.channelID): latency}
	prepare(discord)
	botHandler(newSession(t, discord), interaction(discord.channelID))
	return discord.calls
}

func openPollEndpoint(channelID string) string {
	return discordgo.EndpointChannelMessage(channelID, testOpenPollID)
}

func guildEventsEndpoint(string) string {
	return discordgo.EndpointGuildScheduledEvents(testGuildID)
}

func assertLastCall(t *testing.T, calls []apiCall, want expectedCall) {
	t.Helper()
	if len(calls) == 0 || !want.matches(calls[len(calls)-1]) {
		t.Errorf("handler sent\n%s\nwant the last request to be\n%s", describeCalls(calls), describeExpectedCalls([]expectedCall{want}))
	}
}

func TestSlashCommands_PollExpiringWhileItIsFetched(t *testing.T) {
	tests := []struct {
		name    string
		command string
		want    expectedCall
	}{
		{"ending judges the poll after fetching it", "poll-end", respondMessage(testI18n.PollAlreadyEnded)},
		{"canceling judges the poll as of the command", "poll-cancel", respondMessage(fmt.Sprintf(testI18n.PollDeleteConfirm, testPollTitle))},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				calls := handleSlowly(t, command(tt.command, stringOption("message", testOpenPollID)), openPollEndpoint, 2*time.Second,
					func(d *fakeDiscord) {
						expiry := time.Now().Add(time.Second)
						d.resources[openPollEndpoint(d.channelID)].(*discordgo.Message).Poll.Expiry = &expiry
					})
				assertLastCall(t, calls, tt.want)
			})
		})
	}
}

func TestPollEdit_StartTimePassingWhileThePollIsFetched(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now().UTC().Truncate(time.Hour).Add(2 * time.Hour)
		time.Sleep(time.Until(start.Add(-time.Second)))

		calls := handleSlowly(t,
			command("poll-edit",
				stringOption("message", testOpenPollID),
				stringOption("date", start.Format("01/02")),
				stringOption("start-time", start.Format("15:04")),
				stringOption("end-time", start.Add(time.Hour).Format("15:04"))),
			openPollEndpoint, 2*time.Second, func(*fakeDiscord) {})

		assertLastCall(t, calls, editResponse(testI18n.PollEditSuccess))
	})
}

func TestEditEvent_VoiceChannelLookupDeadlineStartsAtTheInteraction(t *testing.T) {
	tests := []struct {
		name         string
		interaction  interactionBuilder
		slowEndpoint func(channelID string) string
		latency      time.Duration
		wantLookup   bool
	}{
		{"fetching the event leaves time for the lookup", messageCommand("Edit Event"), guildEventsEndpoint, time.Second, true},
		{"fetching the event uses up the time for the lookup", messageCommand("Edit Event"), guildEventsEndpoint, 2 * time.Second, false},
		{"fetching the button's poll leaves time for the lookup", button(openEditButtonID), openPollEndpoint, time.Second, true},
		{"fetching the button's poll uses up the time for the lookup", button(openEditButtonID), openPollEndpoint, 2 * time.Second, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				calls := handleSlowly(t, tt.interaction, tt.slowEndpoint, tt.latency, func(d *fakeDiscord) {
					event := votingEvent(d.channelID, testOpenPollID, testOpenEventID)
					event.Description = testI18n.PollMessage + ": " + event.EntityMetadata.Location
					event.EntityType = discordgo.GuildScheduledEventEntityTypeVoice
					event.EntityMetadata = discordgo.GuildScheduledEventEntityMetadata{}
					event.ChannelID = testVoiceChannelID
					d.resources[guildEventsEndpoint(d.channelID)] = []any{event}
				})

				gotLookup := false
				for _, call := range calls {
					gotLookup = gotLookup || get(discordgo.EndpointChannel(testVoiceChannelID)).matches(call)
				}
				if gotLookup != tt.wantLookup {
					t.Errorf("handler sent\n%s\nwant voice channel lookup = %v", describeCalls(calls), tt.wantLookup)
				}
			})
		})
	}
}
