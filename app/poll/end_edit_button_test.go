package poll

import (
	"errors"
	"net/http"
	"slices"
	"testing"

	"github.com/bwmarrin/discordgo"
)

const openEditButtonID = "poll-edit-open:" + testPollMessageID

var endCommands = map[string]func(*discordgo.Interaction) *discordgo.Interaction{
	"End Poll": func(interaction *discordgo.Interaction) *discordgo.Interaction {
		return withMessageCommandData(interaction, newDeletablePollMessage())
	},
	"/poll-end": func(interaction *discordgo.Interaction) *discordgo.Interaction {
		return withSlashCommandData(interaction, testPollMessageID)
	},
}

func runEnd(t *testing.T, fake *fakePollSession, interaction *discordgo.Interaction) *discordgo.WebhookEdit {
	t.Helper()
	if err := HandleCommand(fake, interaction, testBotUser); err != nil {
		t.Fatalf("HandleCommand returned unexpected error: %v", err)
	}
	if len(fake.interactionResponseEdits) != 1 {
		t.Fatalf("response edits = %+v, want exactly one", fake.interactionResponseEdits)
	}
	return fake.interactionResponseEdits[0]
}

func TestEndPoll_OffersTheEditButton(t *testing.T) {
	events := func(events ...*discordgo.GuildScheduledEvent) func(*fakePollSession) {
		return func(f *fakePollSession) { f.guildScheduledEventsResult = events }
	}
	completed := linkedEvent("999999999999999998", discordgo.GuildScheduledEventStatusCompleted, editCurrentStart, editCurrentEnd)
	tests := []struct {
		name   string
		locale discordgo.Locale
		setup  func(*fakePollSession)
		label  string
	}{
		{"an event that has not started", discordgo.EnglishUS, events(scheduledLinkedEvent()), "Edit event"},
		{"in Japanese", discordgo.Japanese, events(scheduledLinkedEvent()), "イベントを編集"},
		{"in another language", discordgo.French, events(scheduledLinkedEvent()), "Edit event"},
		{"beside a finished event", discordgo.EnglishUS, events(completed, scheduledLinkedEvent()), "Edit event"},
		{"the events cannot be fetched", discordgo.EnglishUS, func(f *fakePollSession) { f.guildScheduledEventsErr = errors.New("discord unavailable") }, "Edit event"},
	}
	for commandName, withCommand := range endCommands {
		for _, tt := range tests {
			t.Run(commandName+"/"+tt.name, func(t *testing.T) {
				fake := &fakePollSession{channelMessageResult: newDeletablePollMessage(), pollExpireResult: newDeletablePollMessage()}
				tt.setup(fake)
				interaction := withCommand(inGuild(newCreatorInteraction()))
				interaction.Locale = tt.locale

				edit := runEnd(t, fake, interaction)

				assertDeferredEphemeral(t, fake)
				if want := GetI18n(tt.locale).PollEndSuccess; edit.Content == nil || *edit.Content != want {
					t.Errorf("content = %v, want %q", edit.Content, want)
				}
				if edit.Components == nil {
					t.Fatal("the completion message has no button")
				}
				buttons := messageButtons(t, *edit.Components)
				if len(buttons) != 1 || buttons[0].CustomID != openEditButtonID || buttons[0].Label != tt.label || buttons[0].Disabled {
					t.Errorf("buttons = %+v, want one enabled %q button for the poll", buttons, tt.label)
				}
				if slices.Index(fake.calls, "GuildScheduledEvents") < slices.Index(fake.calls, "PollExpire") {
					t.Errorf("calls = %v, want the event looked up only after the poll has ended", fake.calls)
				}
			})
		}
	}
}

func TestEndPoll_LeavesOutTheEditButton(t *testing.T) {
	i18n := GetI18n(discordgo.EnglishUS)
	eventWithStatus := func(status discordgo.GuildScheduledEventStatus) func(*fakePollSession) {
		return func(f *fakePollSession) {
			f.guildScheduledEventsResult = []*discordgo.GuildScheduledEvent{linkedEvent(testEventID, status, editCurrentStart, editCurrentEnd)}
		}
	}
	expireError := func(err error) func(*fakePollSession) {
		return func(f *fakePollSession) { f.pollExpireErr = err }
	}
	tests := []struct {
		name    string
		invoker func() *discordgo.Interaction
		setup   func(*fakePollSession)
		want    string
	}{
		{"ended by a moderator", newModeratorInteraction, func(*fakePollSession) {}, i18n.PollEndSuccess},
		{"no event", newCreatorInteraction, func(f *fakePollSession) { f.guildScheduledEventsResult = nil }, i18n.PollEndSuccess},
		{"the event has started", newCreatorInteraction, eventWithStatus(discordgo.GuildScheduledEventStatusActive), i18n.PollEndSuccess},
		{"the event has ended", newCreatorInteraction, eventWithStatus(discordgo.GuildScheduledEventStatusCompleted), i18n.PollEndSuccess},
		{"the event was canceled", newCreatorInteraction, eventWithStatus(discordgo.GuildScheduledEventStatusCanceled), i18n.PollEndSuccess},
		{"the poll could not be ended", newCreatorInteraction, expireError(errors.New("discord unavailable")), i18n.PollEndFailed},
		{"the poll had already ended", newCreatorInteraction, expireError(restError(http.StatusBadRequest, pollExpiredErrorCode, "Poll expired")), i18n.PollAlreadyEnded},
	}
	for commandName, withCommand := range endCommands {
		for _, tt := range tests {
			t.Run(commandName+"/"+tt.name, func(t *testing.T) {
				fake := newEditSession()
				tt.setup(fake)

				edit := runEnd(t, fake, withCommand(inGuild(tt.invoker())))

				if edit.Content == nil || *edit.Content != tt.want {
					t.Errorf("content = %v, want %q", edit.Content, tt.want)
				}
				if edit.Components != nil {
					t.Errorf("components = %+v, want none", *edit.Components)
				}
			})
		}
	}
}

func completionMessage(t *testing.T, locale discordgo.Locale) *discordgo.Message {
	t.Helper()
	i18n := GetI18n(locale)
	return deliveredMessage(t, i18n.PollEndSuccess, nil, []discordgo.MessageComponent{
		discordgo.ActionsRow{Components: []discordgo.MessageComponent{
			discordgo.Button{Label: "Edit event", Style: discordgo.PrimaryButton, CustomID: openEditButtonID},
		}},
	})
}

func submitFromCompletionMessage(t *testing.T, fake *fakePollSession, customID string, values map[string]string) {
	t.Helper()
	interaction := withEditModalValues(t, inGuild(newCreatorInteraction()), customID, values)
	interaction.Message = completionMessage(t, interaction.Locale)
	runModalEdit(t, fake, interaction, editNow)
}

// Only a deferred update would let the response edit reach the completion message.
func TestHandleEditModal_KeepsTheCompletionMessageItWasOpenedFrom(t *testing.T) {
	i18n := GetI18n(discordgo.EnglishUS)

	t.Run("a successful edit", func(t *testing.T) {
		fake := editSessionWith(scheduledLinkedEvent())
		customID, values := openEditModal(t, fake, discordgo.EnglishUS)
		values["start-time"], values["end-time"] = "19:00", "21:00"

		submitFromCompletionMessage(t, fake, customID, values)

		assertDeferredEphemeral(t, fake)
		if got, want := editedContent(t, fake), scheduleSuccess(i18n, "12/10 19:00–21:00"); got != want {
			t.Errorf("content = %q, want %q", got, want)
		}
		if len(fake.followupMessageArgs) != 0 || len(fake.interactionResponseEdits) != 1 {
			t.Errorf("follow-ups = %+v, response edits = %+v, want only the result", fake.followupMessageArgs, fake.interactionResponseEdits)
		}
	})

	t.Run("a rejected edit", func(t *testing.T) {
		fake := editSessionWith(scheduledLinkedEvent())
		customID, values := openEditModal(t, fake, discordgo.EnglishUS)
		fake.guildScheduledEventsResult = nil
		values["date"] = "12/20"

		submitFromCompletionMessage(t, fake, customID, values)

		assertDeferredEphemeral(t, fake)
		assertPlainEditReply(t, fake, i18n.PollEditEventNotFound)
	})

	t.Run("an invalid input, then a submission from its notice", func(t *testing.T) {
		fake := editSessionWith(scheduledLinkedEvent())
		customID, values := openEditModal(t, fake, discordgo.EnglishUS)
		values["date"] = "12-20"

		submitFromCompletionMessage(t, fake, customID, values)

		assertDeferredEphemeral(t, fake)
		notice := assertEditNotice(t, fake, i18n.PollEditDateInvalid)
		pressRetryButton(t, fake, retryButtonInteraction(t, notice, discordgo.EnglishUS))
		reopenedID, reopened := shownModal(t, fake)
		resetRecords(fake)
		reopened["date"] = "12/20"
		if err := resubmit(t, fake, notice, reopenedID, reopened, discordgo.EnglishUS); err != nil {
			t.Fatalf("handleEditModal returned unexpected error: %v", err)
		}

		assertDeferredNoticeUpdate(t, fake)
		assertNoticeRetired(t, fake, i18n.PollFormNoticeSubmitted)
	})
}
