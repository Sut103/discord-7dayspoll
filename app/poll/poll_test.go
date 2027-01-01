package poll

import (
	"slices"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"
)

func TestGetEmojis(t *testing.T) {
	want := []string{
		"1⃣", // 1️⃣ (digit + combining enclosing keycap)
		"2⃣",
		"3⃣",
		"4⃣",
		"5⃣",
		"6⃣",
		"7⃣",
	}

	got := getEmojis()

	if !slices.Equal(got, want) {
		t.Errorf("getEmojis() = %v, want %v", got, want)
	}
}

func TestGetChoices(t *testing.T) {
	i18n := I18n{
		Weekdays: []string{"Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"},
	}
	start := time.Date(2024, time.March, 4, 0, 0, 0, 0, time.UTC)
	numDays := 3

	got := getChoices(i18n, start, numDays)

	want := []Choice{
		{Emoji: "1⃣", Name: "03/04 (Mon)"},
		{Emoji: "2⃣", Name: "03/05 (Tue)"},
		{Emoji: "3⃣", Name: "03/06 (Wed)"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("getChoices() = %+v, want %+v", got, want)
	}
}

func stringOption(name, value string) *discordgo.ApplicationCommandInteractionDataOption {
	return &discordgo.ApplicationCommandInteractionDataOption{
		Name:  name,
		Type:  discordgo.ApplicationCommandOptionString,
		Value: value,
	}
}

func intOption(name string, value int64) *discordgo.ApplicationCommandInteractionDataOption {
	return &discordgo.ApplicationCommandInteractionDataOption{
		Name: name,
		Type: discordgo.ApplicationCommandOptionInteger,
		// IntValue() asserts on discordgo's float64 JSON decoding of integer options.
		Value: float64(value),
	}
}

func newInteraction(locale discordgo.Locale, opts ...*discordgo.ApplicationCommandInteractionDataOption) *discordgo.Interaction {
	return &discordgo.Interaction{
		Type:   discordgo.InteractionApplicationCommand,
		Locale: locale,
		Data: discordgo.ApplicationCommandInteractionData{
			Name:    "poll",
			Options: opts,
		},
	}
}

var fixedNow = time.Date(2025, time.June, 15, 10, 30, 0, 0, time.UTC)

func TestParsePollOptions_TitleDefaultsAndOverride(t *testing.T) {
	i18n := I18n{DefaultTitle: "Default Poll Title"}

	tests := []struct {
		name      string
		opts      []*discordgo.ApplicationCommandInteractionDataOption
		wantTitle string
	}{
		{"no title option uses default", nil, "Default Poll Title"},
		{"empty title option uses default", []*discordgo.ApplicationCommandInteractionDataOption{stringOption("title", "")}, "Default Poll Title"},
		{"provided title is used verbatim", []*discordgo.ApplicationCommandInteractionDataOption{stringOption("title", "Team Lunch")}, "Team Lunch"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			interaction := newInteraction(discordgo.EnglishUS, tt.opts...)
			got, err := parsePollOptions(interaction, i18n, fixedNow)
			if err != nil {
				t.Fatalf("parsePollOptions returned unexpected error: %v", err)
			}
			if got.Title != tt.wantTitle {
				t.Errorf("Title = %q, want %q", got.Title, tt.wantTitle)
			}
		})
	}
}

func TestParsePollOptions_NumDaysDefaultAndClamping(t *testing.T) {
	i18n := I18n{DefaultTitle: "Poll"}

	tests := []struct {
		name        string
		opts        []*discordgo.ApplicationCommandInteractionDataOption
		wantNumDays int
	}{
		{"no days option defaults to 7", nil, 7},
		{"below minimum (1) clamps up to 2", []*discordgo.ApplicationCommandInteractionDataOption{intOption("days", 1)}, 2},
		{"zero clamps up to 2", []*discordgo.ApplicationCommandInteractionDataOption{intOption("days", 0)}, 2},
		{"at minimum (2) is unchanged", []*discordgo.ApplicationCommandInteractionDataOption{intOption("days", 2)}, 2},
		{"mid-range (5) is unchanged", []*discordgo.ApplicationCommandInteractionDataOption{intOption("days", 5)}, 5},
		{"at maximum (7) is unchanged", []*discordgo.ApplicationCommandInteractionDataOption{intOption("days", 7)}, 7},
		{"above maximum (8) clamps down to 7", []*discordgo.ApplicationCommandInteractionDataOption{intOption("days", 8)}, 7},
		{"well above maximum clamps down to 7", []*discordgo.ApplicationCommandInteractionDataOption{intOption("days", 100)}, 7},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			interaction := newInteraction(discordgo.EnglishUS, tt.opts...)
			got, err := parsePollOptions(interaction, i18n, fixedNow)
			if err != nil {
				t.Fatalf("parsePollOptions returned unexpected error: %v", err)
			}
			if got.NumDays != tt.wantNumDays {
				t.Errorf("NumDays = %d, want %d", got.NumDays, tt.wantNumDays)
			}
		})
	}
}

func utcDate(year int, month time.Month, day int) time.Time {
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}

func TestParsePollOptions_StartDateDefault(t *testing.T) {
	i18n := I18n{DefaultTitle: "Poll"}
	interaction := newInteraction(discordgo.EnglishUS)

	got, err := parsePollOptions(interaction, i18n, fixedNow)
	if err != nil {
		t.Fatalf("parsePollOptions returned unexpected error: %v", err)
	}

	if want := utcDate(2025, time.June, 15); !got.Start.Equal(want) {
		t.Errorf("Start = %v, want %v (today at UTC midnight)", got.Start, want)
	}
}

func TestParsePollOptions_StartDate(t *testing.T) {
	i18n := I18n{DefaultTitle: "Poll"}

	tests := []struct {
		name      string
		now       time.Time
		startDate string
		want      time.Time
	}{
		{"later date this year is not rolled over", fixedNow, "06/16", utcDate(2025, time.June, 16)},
		{"same day as now does not roll", fixedNow, "06/15", utcDate(2025, time.June, 15)},
		{"earlier date rolls to next year", fixedNow, "06/14", utcDate(2026, time.June, 14)},
		{"January 1st on December 31st rolls to next year", time.Date(2025, time.December, 31, 23, 59, 0, 0, time.UTC), "01/01", utcDate(2026, time.January, 1)},
		{"December 31st on January 1st stays in the same year", time.Date(2025, time.January, 1, 0, 0, 0, 0, time.UTC), "12/31", utcDate(2025, time.December, 31)},
		{"blank date is treated as omitted", fixedNow, "     ", utcDate(2025, time.June, 15)},
		{"leap day before it passes", time.Date(2028, time.February, 1, 10, 0, 0, 0, time.UTC), "02/29", utcDate(2028, time.February, 29)},
		{"leap day on the day itself", time.Date(2028, time.February, 29, 10, 0, 0, 0, time.UTC), "02/29", utcDate(2028, time.February, 29)},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			interaction := newInteraction(discordgo.EnglishUS, stringOption("start-date", tt.startDate))
			got, err := parsePollOptions(interaction, i18n, tt.now)
			if err != nil {
				t.Fatalf("parsePollOptions returned unexpected error: %v", err)
			}
			if !got.Start.Equal(tt.want) {
				t.Errorf("Start = %v, want %v", got.Start, tt.want)
			}
		})
	}
}

func TestBuildMessageURL(t *testing.T) {
	got := buildMessageURL("111", "222", "333")
	want := "https://discord.com/channels/111/222/333"
	if got != want {
		t.Errorf("buildMessageURL = %q, want %q", got, want)
	}
}

func TestBuildEventURL(t *testing.T) {
	got := buildEventURL("111", "444")
	want := "https://discord.com/events/111/444"
	if got != want {
		t.Errorf("buildEventURL = %q, want %q", got, want)
	}
}
