package bot

import (
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"
)

const openEditButtonID = "poll-edit-open:" + testOpenPollID

// Each press gets a session of its own, as after a restart.
func press(t *testing.T, discord *fakeDiscord, interaction interactionBuilder) []apiCall {
	t.Helper()
	discord.calls = nil
	botHandler(newSession(t, discord), interaction(discord.channelID))
	return discord.calls
}

func onlyResponse(t *testing.T, calls []apiCall) string {
	t.Helper()
	responses := slices.DeleteFunc(slices.Clone(calls), func(call apiCall) bool { return call.method == http.MethodGet })
	if len(responses) != 1 {
		t.Fatalf("handler sent\n%s\nwant one response besides the lookups", describeCalls(calls))
	}
	return responses[0].body
}

func openPollEvent(discord *fakeDiscord) *discordgo.GuildScheduledEvent {
	return discord.resources[discordgo.EndpointGuildScheduledEvent(testGuildID, testOpenEventID)].(*discordgo.GuildScheduledEvent)
}

func openPollOf(discord *fakeDiscord) *discordgo.Message {
	return discord.resources[discordgo.EndpointChannelMessage(discord.channelID, testOpenPollID)].(*discordgo.Message)
}

func TestEditButton_OpensTheSameFormAsTheMenuEveryTime(t *testing.T) {
	discord := newFakeDiscord()
	for _, start := range []time.Time{
		time.Date(2099, time.January, 1, 0, 0, 0, 0, time.UTC),
		time.Date(2099, time.March, 4, 18, 30, 0, 0, time.UTC),
	} {
		openPollEvent(discord).ScheduledStartTime = start

		form := onlyResponse(t, press(t, discord, button(openEditButtonID)))

		for _, value := range []string{start.Format("01/02"), start.Format("15:04")} {
			if !strings.Contains(form, `"value":"`+value+`"`) {
				t.Errorf("form %s does not show the current %q", form, value)
			}
		}
		if menu := onlyResponse(t, press(t, discord, messageCommand("Edit Event"))); form != menu {
			t.Errorf("form = %s, want the menu's %s", form, menu)
		}
	}
}

func TestEditButton_ShowsTheConfirmedDayBeforeTheCorrection(t *testing.T) {
	discord := newFakeDiscord()
	now := time.Now().UTC()
	expiry, confirmed := now.Add(-time.Minute), now.AddDate(0, 0, 2)
	message := openPollOf(discord)
	message.Timestamp = now.Add(-time.Hour)
	message.Poll.Expiry = &expiry
	message.Poll.Answers[0].Media.Text = confirmed.Format("01/02 (Mon)")
	message.Poll.Results.AnswerCounts = []*discordgo.PollAnswerCount{{ID: 1, Count: 1}}

	form := onlyResponse(t, press(t, discord, button(openEditButtonID)))

	if want := `"value":"` + confirmed.Format("01/02") + `"`; !strings.Contains(form, want) {
		t.Errorf("form %s does not contain %s", form, want)
	}
}

func TestEditButton_Rejections(t *testing.T) {
	guildEvents := discordgo.EndpointGuildScheduledEvents(testGuildID)
	byOtherUser := func(build interactionBuilder) interactionBuilder {
		return func(channelID string) *discordgo.InteractionCreate {
			interaction := build(channelID)
			interaction.Member.User.ID = testOtherUserID
			interaction.Member.Permissions = discordgo.PermissionManageMessages
			return interaction
		}
	}
	same := func(build interactionBuilder) interactionBuilder { return build }
	withEventStatus := func(status discordgo.GuildScheduledEventStatus) func(*fakeDiscord) {
		return func(d *fakeDiscord) { openPollEvent(d).Status = status }
	}
	failing := func(endpoint func(*fakeDiscord) string, status int) func(*fakeDiscord) {
		return func(d *fakeDiscord) { d.failures = map[string]int{endpoint(d): status} }
	}
	pollEndpoint := func(d *fakeDiscord) string { return discordgo.EndpointChannelMessage(d.channelID, testOpenPollID) }

	tests := []struct {
		name  string
		setup func(*fakeDiscord)
		as    func(interactionBuilder) interactionBuilder
		want  string
		// The menu command carries its poll message, so it never fails to get it.
		menuDiffers bool
	}{
		{"the poll was deleted", failing(pollEndpoint, http.StatusNotFound), same, testI18n.PollTargetNotFound, true},
		{"the poll cannot be fetched", failing(pollEndpoint, http.StatusInternalServerError), same, testI18n.PollTargetNotFound, true},
		{"the event was deleted", func(d *fakeDiscord) { d.resources[guildEvents] = []any{} }, same, testI18n.PollEditEventNotFound, false},
		{"the event started", withEventStatus(discordgo.GuildScheduledEventStatusActive), same, testI18n.PollEditEventNotScheduled, false},
		{"the event ended", withEventStatus(discordgo.GuildScheduledEventStatusCompleted), same, testI18n.PollEditEventNotScheduled, false},
		{"the event was canceled", withEventStatus(discordgo.GuildScheduledEventStatusCanceled), same, testI18n.PollEditEventNotScheduled, false},
		{"the event cannot be fetched", failing(func(*fakeDiscord) string { return guildEvents }, http.StatusInternalServerError), same, testI18n.PollEditFailed, false},
		{"another member", func(*fakeDiscord) {}, byOtherUser, testI18n.PollEditNoPermission, false},
		{"another member without an event", func(d *fakeDiscord) { d.resources[guildEvents] = []any{} }, byOtherUser, testI18n.PollEditNoPermission, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			discord := newFakeDiscord()
			tt.setup(discord)

			response := onlyResponse(t, press(t, discord, tt.as(button(openEditButtonID))))

			if !strings.HasPrefix(response, `{"type":4,`) || !strings.Contains(response, `"content":"`+jsonText(tt.want)+`"`) || !strings.Contains(response, `"flags":64`) {
				t.Errorf("response = %s, want an ephemeral %q", response, tt.want)
			}
			if tt.menuDiffers {
				return
			}
			if menu := onlyResponse(t, press(t, discord, tt.as(messageCommand("Edit Event")))); response != menu {
				t.Errorf("response = %s, want the menu's %s", response, menu)
			}
		})
	}

	t.Run("a malformed poll ID", func(t *testing.T) {
		discord := newFakeDiscord()
		calls := press(t, discord, button("poll-edit-open:../1"))
		if want := []expectedCall{respondMessage(testI18n.PollTargetNotFound)}; !matchCalls(calls, want) {
			t.Errorf("handler sent\n%s\nwant\n%s", describeCalls(calls), describeExpectedCalls(want))
		}
	})
}
