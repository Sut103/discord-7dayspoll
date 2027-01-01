package poll

import (
	"net/url"
	"reflect"
	"testing"

	"github.com/bwmarrin/discordgo"
)

func editButtonPress(customID string) *discordgo.Interaction {
	interaction := inGuild(newCreatorInteraction())
	interaction.Type = discordgo.InteractionMessageComponent
	interaction.Data = discordgo.MessageComponentInteractionData{CustomID: customID, ComponentType: discordgo.ButtonComponent}
	return interaction
}

// Every further request shortens the 3 seconds the form has to open and is one more that can fail.
func TestEditButton_FetchesThePollOnlyOnce(t *testing.T) {
	p := newEndedPoll(t)
	p.message.Poll.Results = nil
	fake := p.session()

	if err := HandleEditButton(fake, editButtonPress(openEditButtonID), testBotUserID); err != nil {
		t.Fatalf("HandleEditButton returned unexpected error: %v", err)
	}

	if want := []string{"ChannelMessage", "GuildScheduledEvents", "InteractionRespond"}; !reflect.DeepEqual(fake.calls, want) {
		t.Errorf("calls = %v, want %v", fake.calls, want)
	}
	if _, values := shownModal(t, fake); values["date"] == "" {
		t.Error("the form shows no date")
	}
}

func TestEditButton_LogsNoInteractionToken(t *testing.T) {
	tests := []struct {
		name     string
		customID string
		setup    func(*fakePollSession)
	}{
		{"opening the form", openEditButtonID, func(*fakePollSession) {}},
		{"no editable event", openEditButtonID, func(f *fakePollSession) { f.guildScheduledEventsResult = nil }},
		{"no poll", openEditButtonID, func(f *fakePollSession) { f.channelMessageResult = nil }},
		{"a malformed poll ID", "poll-edit-open:1", func(*fakePollSession) {}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := newEditSession()
			tt.setup(fake)
			fake.interactionRespondErr = &url.Error{
				Op:  "Post",
				URL: discordgo.EndpointInteractionResponse("999999999999999999", votersTestToken),
				Err: errConnectionLost,
			}

			assertNoRequestURLLogged(t, func() error {
				return HandleEditButton(fake, editButtonPress(tt.customID), testBotUserID)
			})
		})
	}
}
