package poll

import (
	"errors"
	"net/http"
	"slices"
	"testing"
	"testing/synctest"
	"time"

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

		looksUpNoEvent bool
	}{
		{"ended by a moderator", newModeratorInteraction, func(*fakePollSession) {}, i18n.PollEndSuccess, true},
		{"no event", newCreatorInteraction, func(f *fakePollSession) { f.guildScheduledEventsResult = nil }, i18n.PollEndSuccess, false},
		{"the event has started", newCreatorInteraction, eventWithStatus(discordgo.GuildScheduledEventStatusActive), i18n.PollEndSuccess, false},
		{"the event has ended", newCreatorInteraction, eventWithStatus(discordgo.GuildScheduledEventStatusCompleted), i18n.PollEndSuccess, false},
		{"the event was canceled", newCreatorInteraction, eventWithStatus(discordgo.GuildScheduledEventStatusCanceled), i18n.PollEndSuccess, false},
		{"the poll could not be ended", newCreatorInteraction, expireError(errors.New("discord unavailable")), i18n.PollEndFailed, true},
		{"the poll had already ended", newCreatorInteraction, expireError(restError(http.StatusBadRequest, pollExpiredErrorCode, "Poll expired")), i18n.PollAlreadyEnded, true},
	}
	for commandName, withCommand := range endCommands {
		for _, tt := range tests {
			t.Run(commandName+"/"+tt.name, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					fake := newEditSession()
					tt.setup(fake)

					if err := HandleCommand(fake, withCommand(inGuild(tt.invoker())), testBotUser); err != nil {
						t.Fatalf("HandleCommand returned unexpected error: %v", err)
					}
					time.Sleep(afterEveryWait)
					synctest.Wait()

					if len(fake.interactionResponseEdits) != 1 {
						t.Fatalf("response edits = %+v, want exactly one", fake.interactionResponseEdits)
					}
					edit := fake.interactionResponseEdits[0]
					if edit.Content == nil || *edit.Content != tt.want {
						t.Errorf("content = %v, want %q", edit.Content, tt.want)
					}
					if edit.Components != nil {
						t.Errorf("components = %+v, want none", *edit.Components)
					}
					if tt.looksUpNoEvent && slices.Contains(fake.calls, "GuildScheduledEvents") {
						t.Errorf("calls = %v, want no lookup of the event", fake.calls)
					}
				})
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
