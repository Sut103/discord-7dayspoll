package poll

import (
	"7dayspoll/schedule"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"
)

func guildPollInteraction(opts ...*discordgo.ApplicationCommandInteractionDataOption) *discordgo.Interaction {
	interaction := newInteraction(discordgo.Japanese, opts...)
	interaction.GuildID = "guild-1"
	interaction.ChannelID = "chan-1"
	return interaction
}

func newGuildPollSession() *fakePollSession {
	return &fakePollSession{
		requestWithBucketIDResult:       []byte(`{"id":"msg-1"}`),
		guildScheduledEventCreateResult: &discordgo.GuildScheduledEvent{ID: "event-1"},
	}
}

// Candidate days are 06/20 and 06/21, so the final candidate day is 06/21.
func finalDayOptions(opts ...*discordgo.ApplicationCommandInteractionDataOption) []*discordgo.ApplicationCommandInteractionDataOption {
	return append([]*discordgo.ApplicationCommandInteractionDataOption{
		stringOption("start-date", "06/20"), intOption("days", 2),
	}, opts...)
}

func pollNow(t *testing.T) time.Time {
	return time.Date(2025, time.June, 15, 10, 0, 0, 0, mustLoadLocation(t, "Asia/Tokyo"))
}

func TestNativePollCommand_TimeOptions(t *testing.T) {
	command := nativePollCommand()
	if len(command.Options) != 6 {
		t.Fatalf("len(Options) = %d, want 6", len(command.Options))
	}
	for i, name := range []string{"start-time", "end-time"} {
		option := command.Options[4+i]
		if option.Name != name {
			t.Errorf("option[%d] name = %q, want %q", 4+i, option.Name, name)
		}
		if option.Type != discordgo.ApplicationCommandOptionString {
			t.Errorf("option %q type = %v, want string", name, option.Type)
		}
		if option.Required {
			t.Errorf("option %q must be optional", name)
		}
		if option.MaxLength != timeFieldMaxLength {
			t.Errorf("option %q MaxLength = %d, want %d", name, option.MaxLength, timeFieldMaxLength)
		}
		if option.MinLength != nil {
			t.Errorf("option %q MinLength = %d, want unset so that 9:30 is accepted", name, *option.MinLength)
		}
	}
}

func TestPollEventTimeMessages(t *testing.T) {
	for _, locale := range []discordgo.Locale{discordgo.EnglishUS, discordgo.Japanese} {
		i18n := GetI18n(locale)
		if i18n.PollTimeInvalidFormat == "" || i18n.PollTimeInvalidRange == "" {
			t.Errorf("%s: poll event time messages must be set", locale)
		}
		if i18n.PollTimeInvalidFormat == i18n.PollTimeInvalidRange {
			t.Errorf("%s: format and range messages must differ", locale)
		}
		if i18n.PollTimeInvalidFormat == i18n.PollEditInvalidFormat || i18n.PollTimeInvalidRange == i18n.PollEditInvalidRange {
			t.Errorf("%s: must not reuse the /poll-edit messages", locale)
		}
	}
}

func TestResolvePollEventSchedule(t *testing.T) {
	location := mustLoadLocation(t, "Asia/Tokyo")
	at := func(hour, minute, second int) time.Time {
		return time.Date(2025, time.June, 21, hour, minute, second, 0, location)
	}
	tests := []struct {
		name      string
		start     string
		end       string
		wantStart time.Time
		wantEnd   time.Time
	}{
		{"neither", "", "", at(0, 0, 0), at(23, 59, 59)},
		{"both", "19:00", "21:00", at(19, 0, 0), at(21, 0, 0)},
		{"start only", "19:00", "", at(19, 0, 0), at(23, 59, 59)},
		{"end only", "", "21:00", at(0, 0, 0), at(21, 0, 0)},
		{"single digit hour", "9:00", "10:30", at(9, 0, 0), at(10, 30, 0)},
		{"surrounding spaces", " 19:00 ", " 21:00 ", at(19, 0, 0), at(21, 0, 0)},
		{"blank is omitted", "   ", "   ", at(0, 0, 0), at(23, 59, 59)},
		{"end of day", "23:58", "23:59", at(23, 58, 0), at(23, 59, 0)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			opts := timeOptions(tt.start, tt.end)
			parsed, err := parsePollOptions(guildPollInteraction(finalDayOptions(opts...)...), GetI18n(discordgo.Japanese), pollNow(t))
			if err != nil {
				t.Fatalf("parsePollOptions: %v", err)
			}
			gotStart, gotEnd, err := resolvePollEventSchedule(parsed)
			if err != nil {
				t.Fatalf("resolvePollEventSchedule returned unexpected error: %v", err)
			}
			if !gotStart.Equal(tt.wantStart) || !gotEnd.Equal(tt.wantEnd) {
				t.Errorf("schedule = %v - %v, want %v - %v", gotStart, gotEnd, tt.wantStart, tt.wantEnd)
			}
		})
	}
}

func timeOptions(start, end string) []*discordgo.ApplicationCommandInteractionDataOption {
	var opts []*discordgo.ApplicationCommandInteractionDataOption
	if start != "" {
		opts = append(opts, stringOption("start-time", start))
	}
	if end != "" {
		opts = append(opts, stringOption("end-time", end))
	}
	return opts
}

func TestResolvePollEventSchedule_Rejections(t *testing.T) {
	tests := []struct {
		name    string
		start   string
		end     string
		wantErr error
	}{
		{"start 24:00", "24:00", "", schedule.ErrInvalidScheduleFormat},
		{"end 24:00", "", "24:00", schedule.ErrInvalidScheduleFormat},
		{"start minute 60", "21:60", "", schedule.ErrInvalidScheduleFormat},
		{"end minute 60", "", "21:60", schedule.ErrInvalidScheduleFormat},
		{"start am/pm", "7pm", "", schedule.ErrInvalidScheduleFormat},
		{"end am/pm", "", "7pm", schedule.ErrInvalidScheduleFormat},
		{"start kanji", "19時", "", schedule.ErrInvalidScheduleFormat},
		{"end kanji", "", "19時", schedule.ErrInvalidScheduleFormat},
		{"start full-width", "１９：００", "", schedule.ErrInvalidScheduleFormat},
		{"end full-width", "", "１９：００", schedule.ErrInvalidScheduleFormat},
		{"format error wins over range", "abc", "00:00", schedule.ErrInvalidScheduleFormat},
		{"same time", "19:00", "19:00", schedule.ErrScheduleEndsBeforeStart},
		{"end 00:00 only", "", "00:00", schedule.ErrScheduleEndsBeforeStart},
		{"overnight", "22:00", "02:00", schedule.ErrScheduleEndsBeforeStart},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			opts := timeOptions(tt.start, tt.end)
			parsed, err := parsePollOptions(guildPollInteraction(finalDayOptions(opts...)...), GetI18n(discordgo.Japanese), pollNow(t))
			if err != nil {
				t.Fatalf("parsePollOptions: %v", err)
			}
			_, _, err = resolvePollEventSchedule(parsed)
			if !errors.Is(err, tt.wantErr) {
				t.Errorf("err = %v, want %v", err, tt.wantErr)
			}
		})
	}
}

func TestNativePoll_AppliesEventTimes(t *testing.T) {
	location := mustLoadLocation(t, "Asia/Tokyo")
	at := func(hour, minute, second int) time.Time {
		return time.Date(2025, time.June, 21, hour, minute, second, 0, location)
	}
	tests := []struct {
		name      string
		start     string
		end       string
		wantStart time.Time
		wantEnd   time.Time
	}{
		{"neither keeps the default window", "", "", at(0, 0, 0), at(23, 59, 59)},
		{"both", "19:00", "21:00", at(19, 0, 0), at(21, 0, 0)},
		{"start only", "19:00", "", at(19, 0, 0), at(23, 59, 59)},
		{"end only", "", "21:00", at(0, 0, 0), at(21, 0, 0)},
		{"padded values", " 9:00 ", " 21:00 ", at(9, 0, 0), at(21, 0, 0)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := newGuildPollSession()
			interaction := guildPollInteraction(finalDayOptions(timeOptions(tt.start, tt.end)...)...)

			if err := nativePoll(fake, interaction, pollNow(t)); err != nil {
				t.Fatalf("nativePoll returned unexpected error: %v", err)
			}

			wantCalls := []string{"InteractionRespond", "RequestWithBucketID", "GuildScheduledEventCreate", "InteractionResponseEdit"}
			if !reflect.DeepEqual(fake.calls, wantCalls) {
				t.Fatalf("calls = %v, want %v", fake.calls, wantCalls)
			}
			params := fake.guildScheduledEventCreateParams
			if params == nil || params.ScheduledStartTime == nil || params.ScheduledEndTime == nil {
				t.Fatalf("event params = %+v, want start and end", params)
			}
			if !params.ScheduledStartTime.Equal(tt.wantStart) {
				t.Errorf("ScheduledStartTime = %v, want %v", params.ScheduledStartTime, tt.wantStart)
			}
			if !params.ScheduledEndTime.Equal(tt.wantEnd) {
				t.Errorf("ScheduledEndTime = %v, want %v", params.ScheduledEndTime, tt.wantEnd)
			}
		})
	}
}

func TestNativePoll_DoesNotShowTimesInPoll(t *testing.T) {
	fake := newGuildPollSession()
	interaction := guildPollInteraction(finalDayOptions(stringOption("start-time", "19:00"), stringOption("end-time", "21:00"))...)

	if err := nativePoll(fake, interaction, pollNow(t)); err != nil {
		t.Fatalf("nativePoll returned unexpected error: %v", err)
	}

	poll := postedPoll(t, fake)
	texts := []string{poll.Question.Text}
	for _, answer := range poll.Answers {
		texts = append(texts, answer.Media.Text)
	}
	for _, text := range texts {
		if strings.Contains(text, "19:00") || strings.Contains(text, "21:00") {
			t.Errorf("poll text %q must not show the event times", text)
		}
	}
}

func TestNativePoll_ClampUsesSpecifiedStartTime(t *testing.T) {
	// The final candidate day is 06/18: 62 hours after now at 00:00, 81 hours at 19:00.
	options := []*discordgo.ApplicationCommandInteractionDataOption{
		stringOption("start-date", "06/17"), intOption("days", 2),
	}
	tests := []struct {
		name         string
		extra        []*discordgo.ApplicationCommandInteractionDataOption
		wantDuration int
	}{
		{"default start clamps to midnight", nil, 62},
		{"specified start extends the limit", []*discordgo.ApplicationCommandInteractionDataOption{stringOption("start-time", "19:00")}, defaultDurationDays * 24},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := newGuildPollSession()
			interaction := guildPollInteraction(append(append([]*discordgo.ApplicationCommandInteractionDataOption{}, options...), tt.extra...)...)

			if err := nativePoll(fake, interaction, pollNow(t)); err != nil {
				t.Fatalf("nativePoll returned unexpected error: %v", err)
			}
			if got := postedPoll(t, fake).Duration; got != tt.wantDuration {
				t.Errorf("Duration = %d, want %d", got, tt.wantDuration)
			}
		})
	}
}

func TestNativePoll_RejectsInvalidEventTimes(t *testing.T) {
	tests := []struct {
		name  string
		start string
		end   string
		want  func(I18n) string
	}{
		{"start 24:00", "24:00", "", func(i I18n) string { return i.PollTimeInvalidFormat }},
		{"end minute 60", "", "21:60", func(i I18n) string { return i.PollTimeInvalidFormat }},
		{"am/pm", "7pm", "", func(i I18n) string { return i.PollTimeInvalidFormat }},
		{"kanji", "", "19時", func(i I18n) string { return i.PollTimeInvalidFormat }},
		{"full-width", "１９：００", "", func(i I18n) string { return i.PollTimeInvalidFormat }},
		{"same time", "19:00", "19:00", func(i I18n) string { return i.PollTimeInvalidRange }},
		{"end 00:00 only", "", "00:00", func(i I18n) string { return i.PollTimeInvalidRange }},
		{"overnight", "22:00", "02:00", func(i I18n) string { return i.PollTimeInvalidRange }},
	}
	for _, locale := range []discordgo.Locale{discordgo.EnglishUS, discordgo.Japanese} {
		for _, tt := range tests {
			t.Run(string(locale)+"/"+tt.name, func(t *testing.T) {
				fake := newGuildPollSession()
				interaction := guildPollInteraction(finalDayOptions(timeOptions(tt.start, tt.end)...)...)
				interaction.Locale = locale

				if err := nativePoll(fake, interaction, pollNow(t)); err != nil {
					t.Fatalf("nativePoll returned unexpected error: %v", err)
				}

				if wantCalls := []string{"InteractionRespond"}; !reflect.DeepEqual(fake.calls, wantCalls) {
					t.Fatalf("calls = %v, want %v (no poll or event may be created)", fake.calls, wantCalls)
				}
				data := fake.interactionRespondArg.Data
				if data.Poll != nil {
					t.Error("a poll was posted")
				}
				if data.Flags != discordgo.MessageFlagsEphemeral {
					t.Errorf("Flags = %v, want ephemeral", data.Flags)
				}
				if want := tt.want(GetI18n(locale)); data.Content != want {
					t.Errorf("Content = %q, want %q", data.Content, want)
				}
			})
		}
	}
}
