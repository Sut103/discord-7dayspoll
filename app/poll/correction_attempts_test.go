package poll

import (
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/bwmarrin/discordgo"
)

func isEnded(ended <-chan struct{}) bool {
	select {
	case <-ended:
		return true
	default:
		return false
	}
}

func TestCorrectionAttempts_EndWithTheLastRunningOne(t *testing.T) {
	attempts := newCorrectionAttempts()
	key := correctionKey{testGuildID, pollMessageRef{testPollChannelID, testPollMessageID}}

	endFirst := attempts.begin(key)
	ended, stop := attempts.watch(key)
	otherEnded, stopOther := attempts.watch(key)
	endSecond := attempts.begin(key)
	endFirst()
	if isEnded(ended) {
		t.Error("reported as ended while another attempt is running")
	}
	stopOther()
	endSecond()
	if !isEnded(ended) || !isEnded(otherEnded) {
		t.Error("not reported as ended although no attempt is running")
	}

	attempts.begin(key)()
	stop()
	if len(attempts.entries) != 0 {
		t.Errorf("entries = %v, want none left", attempts.entries)
	}
}

func TestCorrectionAttempts_LeaveNothingBehindAfterAPollEnds(t *testing.T) {
	tests := []struct {
		name        string
		interaction func() *discordgo.Interaction
		setup       func(*fakePollSession)
	}{
		{"waited in vain", newCreatorInteraction, func(*fakePollSession) {}},
		{"no event", newCreatorInteraction, func(f *fakePollSession) { f.guildScheduledEventsResult = nil }},
		{"ended by a moderator", newModeratorInteraction, func(*fakePollSession) {}},
		{"could not be ended", newCreatorInteraction, func(f *fakePollSession) { f.pollExpireErr = errors.New("discord unavailable") }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				event := scheduledLinkedEvent()
				event.Name = testVotingEventName
				fake := editSessionWith(event)
				tt.setup(fake)
				if err := HandleCommand(fake, endCommands["End Poll"](inGuild(tt.interaction())), testBotUser); err != nil {
					t.Fatalf("HandleCommand returned unexpected error: %v", err)
				}
				time.Sleep(afterEveryWait)
				synctest.Wait()

				if len(pollCorrections.entries) != 0 {
					t.Errorf("entries = %v, want none left", pollCorrections.entries)
				}
			})
		})
	}
}
