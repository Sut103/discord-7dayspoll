package poll

import (
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"
)

func localeDefinitionProblems(definitions map[discordgo.Locale]I18n) []string {
	var problems []string
	codes := make([]string, 0, len(definitions))
	for locale := range definitions {
		codes = append(codes, string(locale))
	}
	slices.Sort(codes)
	for i, code := range codes {
		i18n := definitions[discordgo.Locale(code)]
		v := reflect.ValueOf(i18n)
		for f := 0; f < v.NumField(); f++ {
			for _, problem := range unfilledProblems(v.Type().Field(f).Name, v.Field(f)) {
				problems = append(problems, fmt.Sprintf("%s: %s", code, problem))
			}
		}
		if n := len(i18n.Weekdays); n != 0 && n != 7 {
			problems = append(problems, fmt.Sprintf("%s: Weekdays has %d elements, want 7 (indexed by time.Weekday)", code, n))
		}
		if _, err := time.LoadLocation(i18n.TimeZone); err != nil {
			problems = append(problems, fmt.Sprintf("%s: TimeZone %q cannot be loaded", code, i18n.TimeZone))
		}
		for _, otherCode := range codes[i+1:] {
			other := definitions[discordgo.Locale(otherCode)]
			if votingPrefixesOverlap(i18n.VotingPeriod, other.VotingPeriod) {
				problems = append(problems, fmt.Sprintf("%s: VotingPeriod %q overlaps %q of %s, so an event name does not identify its locale",
					code, i18n.VotingPeriod, other.VotingPeriod, otherCode))
			}
		}
	}
	return problems
}

func unfilledProblems(path string, v reflect.Value) []string {
	switch v.Kind() {
	case reflect.String:
		if v.String() == "" {
			return []string{path + " is empty"}
		}
		return nil
	case reflect.Slice:
		if v.Len() == 0 {
			return []string{path + " is empty"}
		}
		var problems []string
		for i := 0; i < v.Len(); i++ {
			problems = append(problems, unfilledProblems(fmt.Sprintf("%s[%d]", path, i), v.Index(i))...)
		}
		return problems
	default:
		return []string{fmt.Sprintf("%s has kind %s, which unfilledProblems does not support; extend it", path, v.Kind())}
	}
}

func votingPrefixesOverlap(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	return strings.HasPrefix(a, b) || strings.HasPrefix(b, a)
}

func TestLocaleDefinitions_AreConsistent(t *testing.T) {
	if _, ok := i18nByLocale[discordgo.EnglishUS]; !ok {
		t.Errorf("i18nByLocale has no %q entry, which is the fallback locale", discordgo.EnglishUS)
	}
	for _, problem := range localeDefinitionProblems(i18nByLocale) {
		t.Error(problem)
	}
}

func completeI18n(votingPeriod, timeZone string) I18n {
	i18n := GetI18n(discordgo.EnglishUS)
	i18n.VotingPeriod = votingPeriod
	i18n.TimeZone = timeZone
	return i18n
}

func TestLocaleDefinitionProblems(t *testing.T) {
	shortWeek := completeI18n("(KO)", "Asia/Seoul")
	shortWeek.Weekdays = shortWeek.Weekdays[:6]
	blankWeekday := completeI18n("(KO)", "Asia/Seoul")
	blankWeekday.Weekdays = []string{"일", "월", "", "수", "목", "금", "토"}

	var allTextMissing []string
	for _, field := range reflect.VisibleFields(reflect.TypeFor[I18n]()) {
		if field.Name != "TimeZone" {
			allTextMissing = append(allTextMissing, "ko: "+field.Name+" is empty")
		}
	}

	tests := []struct {
		name  string
		added map[discordgo.Locale]I18n
		want  []string
	}{
		{"complete definition", map[discordgo.Locale]I18n{discordgo.Korean: completeI18n("(KO)", "Asia/Seoul")}, nil},
		{"time zone without any text", map[discordgo.Locale]I18n{discordgo.Korean: {TimeZone: "Asia/Seoul"}}, allTextMissing},
		{"missing weekday", map[discordgo.Locale]I18n{discordgo.Korean: shortWeek},
			[]string{"ko: Weekdays has 6 elements, want 7 (indexed by time.Weekday)"}},
		{"blank weekday", map[discordgo.Locale]I18n{discordgo.Korean: blankWeekday}, []string{"ko: Weekdays[2] is empty"}},
		{"text without a time zone", map[discordgo.Locale]I18n{discordgo.Korean: completeI18n("(KO)", "")},
			[]string{"ko: TimeZone is empty"}},
		{"unloadable time zone", map[discordgo.Locale]I18n{discordgo.Korean: completeI18n("(KO)", "Asia/Nowhere")},
			[]string{`ko: TimeZone "Asia/Nowhere" cannot be loaded`}},
		{"same prefix", map[discordgo.Locale]I18n{
			discordgo.SpanishES:    completeI18n("(ES)", "UTC"),
			discordgo.SpanishLATAM: completeI18n("(ES)", "UTC"),
		}, []string{`es-419: VotingPeriod "(ES)" overlaps "(ES)" of es-ES, so an event name does not identify its locale`}},
		{"prefix starting with the prefix of a later locale", map[discordgo.Locale]I18n{
			discordgo.SpanishES:    completeI18n("(ES)", "UTC"),
			discordgo.SpanishLATAM: completeI18n("(ES)LATAM", "UTC"),
		}, []string{`es-419: VotingPeriod "(ES)LATAM" overlaps "(ES)" of es-ES, so an event name does not identify its locale`}},
		{"prefix starting with the prefix of an earlier locale", map[discordgo.Locale]I18n{
			discordgo.SpanishES:    completeI18n("(ES)ES", "UTC"),
			discordgo.SpanishLATAM: completeI18n("(ES)", "UTC"),
		}, []string{`es-419: VotingPeriod "(ES)" overlaps "(ES)ES" of es-ES, so an event name does not identify its locale`}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			definitions := map[discordgo.Locale]I18n{discordgo.EnglishUS: completeI18n("(EN)", "UTC")}
			maps.Copy(definitions, tt.added)
			if got := localeDefinitionProblems(definitions); !slices.Equal(got, tt.want) {
				t.Errorf("problems = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestLocaleDefinitionProblems_ReportsEachMissingField(t *testing.T) {
	for _, field := range reflect.VisibleFields(reflect.TypeFor[I18n]()) {
		t.Run(field.Name, func(t *testing.T) {
			i18n := completeI18n("(KO)", "Asia/Seoul")
			reflect.ValueOf(&i18n).Elem().FieldByIndex(field.Index).SetZero()

			got := localeDefinitionProblems(map[discordgo.Locale]I18n{discordgo.Korean: i18n})
			if want := []string{"ko: " + field.Name + " is empty"}; !slices.Equal(got, want) {
				t.Errorf("problems = %q, want %q", got, want)
			}
		})
	}
}

func TestVotingPrefix_IdentifiesTheLocaleAndTimeZoneUsedAtCreation(t *testing.T) {
	locales := maps.Clone(discordgo.Locales)
	for locale := range i18nByLocale {
		locales[locale] = string(locale)
	}
	for _, locale := range slices.Sorted(maps.Keys(locales)) {
		t.Run(string(locale), func(t *testing.T) {
			wantLocale := locale
			if _, supported := i18nByLocale[locale]; !supported {
				wantLocale = discordgo.EnglishUS
			}
			wantI18n := GetI18n(locale)
			wantLocation, err := GetTimeZone(locale)
			if err != nil {
				t.Fatalf("GetTimeZone(%q) returned unexpected error: %v", locale, err)
			}
			eventName := wantI18n.VotingPeriod + "Team dinner"

			if got, _, ok := matchVotingPrefix(eventName); !ok || got != wantLocale {
				t.Errorf("matchVotingPrefix(%q) = %q, %v, want %q", eventName, got, ok, wantLocale)
			}
			parsed, ok, err := parseVotingEventTitle(eventName)
			if err != nil || !ok {
				t.Fatalf("parseVotingEventTitle(%q) = ok %v, error %v", eventName, ok, err)
			}
			if !reflect.DeepEqual(parsed.I18n, wantI18n) {
				t.Errorf("I18n = %+v, want %+v", parsed.I18n, wantI18n)
			}
			if parsed.Location.String() != wantLocation.String() {
				t.Errorf("Location = %v, want %v", parsed.Location, wantLocation)
			}
		})
	}
}
