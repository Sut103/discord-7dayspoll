package poll

import (
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"
)

// requireHostZoneDiffersFromUTC fails the test when TestMain's host-zone override is missing, which
// would make the UTC default assertions pass on a UTC host even if the default were the host zone.
func requireHostZoneDiffersFromUTC(t *testing.T, now time.Time) {
	t.Helper()
	local := now.In(time.Local)
	if _, offset := local.Zone(); offset == 0 || local.Format(time.DateOnly) == now.UTC().Format(time.DateOnly) {
		t.Fatalf("host zone %v at %v must differ from UTC in offset and date; check TestMain", time.Local, now)
	}
}

func TestNativePoll_DefaultLocaleUsesUTCWhateverTheHostZone(t *testing.T) {
	now := time.Date(2025, time.June, 15, 23, 30, 0, 0, time.UTC)
	requireHostZoneDiffersFromUTC(t, now)
	for _, locale := range []discordgo.Locale{discordgo.EnglishUS, discordgo.Locale("xx-XX"), discordgo.Locale("")} {
		t.Run(string(locale), func(t *testing.T) {
			fake := newGuildPollSession()
			interaction := newGuildInteraction(locale, intOption("days", 2),
				stringOption("start-time", "19:00"), stringOption("end-time", "21:00"))

			if err := nativePoll(fake, interaction, now); err != nil {
				t.Fatalf("nativePoll returned unexpected error: %v", err)
			}

			poll := postedPoll(t, fake)
			if got, want := poll.Answers[0].Media.Text[:5], "06/15"; got != want {
				t.Errorf("first choice = %q, want it to start with %q", poll.Answers[0].Media.Text, want)
			}
			params := fake.guildScheduledEventCreateParams
			if params == nil || params.ScheduledStartTime == nil || params.ScheduledEndTime == nil {
				t.Fatalf("event params = %+v, want start and end", params)
			}
			wantStart := time.Date(2025, time.June, 16, 19, 0, 0, 0, time.UTC)
			wantEnd := time.Date(2025, time.June, 16, 21, 0, 0, 0, time.UTC)
			if !params.ScheduledStartTime.Equal(wantStart) || !params.ScheduledEndTime.Equal(wantEnd) {
				t.Errorf("event = %v - %v, want %v - %v", params.ScheduledStartTime, params.ScheduledEndTime, wantStart, wantEnd)
			}
		})
	}
}

func TestNativePoll_JapaneseStaysInTokyoWhateverTheHostZone(t *testing.T) {
	tokyo := mustLoadLocation(t, "Asia/Tokyo")
	now := time.Date(2025, time.June, 15, 23, 30, 0, 0, time.UTC)
	requireHostZoneDiffersFromUTC(t, now)
	fake := newGuildPollSession()
	interaction := newGuildInteraction(discordgo.Japanese, intOption("days", 2),
		stringOption("start-time", "19:00"), stringOption("end-time", "21:00"))

	if err := nativePoll(fake, interaction, now); err != nil {
		t.Fatalf("nativePoll returned unexpected error: %v", err)
	}

	poll := postedPoll(t, fake)
	if got, want := poll.Answers[0].Media.Text[:5], "06/16"; got != want {
		t.Errorf("first choice = %q, want it to start with %q", poll.Answers[0].Media.Text, want)
	}
	params := fake.guildScheduledEventCreateParams
	wantStart := time.Date(2025, time.June, 17, 19, 0, 0, 0, tokyo)
	wantEnd := time.Date(2025, time.June, 17, 21, 0, 0, 0, tokyo)
	if params == nil || !params.ScheduledStartTime.Equal(wantStart) || !params.ScheduledEndTime.Equal(wantEnd) {
		t.Errorf("event params = %+v, want %v - %v", params, wantStart, wantEnd)
	}
}
