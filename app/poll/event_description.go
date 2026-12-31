package poll

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	eventDescriptionMaxLength = 1000
	eventLocationMaxLength    = 100
	descriptionFooterGap      = "\n\n"
)

var pollMessageURLOnlyPattern = regexp.MustCompile(`^https://discord\.com/channels/\d+/\d+/\d+$`)

func pollMessageFooter(i18n I18n, pollURL string) string {
	return fmt.Sprintf("%s: %s", i18n.PollMessage, pollURL)
}

type pollMessageFooterLine struct {
	above string
	line  string
	url   string
}

// The poll message link the bot keeps is always the last line, so only that line decides which poll
// the event belongs to, whatever links the creator writes above it.
func parsePollMessageFooter(description string) (pollMessageFooterLine, bool) {
	above, line := "", strings.TrimRightFunc(description, unicode.IsSpace)
	if i := strings.LastIndex(line, "\n"); i >= 0 {
		above, line = line[:i], line[i+1:]
	}
	for _, i18n := range i18nByLocale {
		if url, found := strings.CutPrefix(line, pollMessageFooter(i18n, "")); found {
			return pollMessageFooterLine{above: above, line: line, url: url}, true
		}
	}
	return pollMessageFooterLine{}, false
}

func footerPollMessageURL(description string) (string, bool) {
	footer, found := parsePollMessageFooter(description)
	if !found || !pollMessageURLOnlyPattern.MatchString(footer.url) {
		return "", false
	}
	return footer.url, true
}

func splitEventDescription(description, pollURL string) (text, footer string) {
	text = description
	for {
		rest, cut, found := cutPollMessageFooter(text, pollURL)
		if !found {
			return strings.TrimSpace(text), footer
		}
		if footer == "" {
			footer = cut
		}
		text = rest
	}
}

func cutPollMessageFooter(description, pollURL string) (rest, footer string, found bool) {
	parsed, found := parsePollMessageFooter(description)
	if !found || parsed.url != pollURL {
		return "", "", false
	}
	return parsed.above, parsed.line, true
}

func composeEventDescription(text, footer string) string {
	if text == "" {
		return footer
	}
	return text + descriptionFooterGap + footer
}

func descriptionTextMaxLength(footer string) int {
	return eventDescriptionMaxLength - utf8.RuneCountInString(footer) - utf8.RuneCountInString(descriptionFooterGap)
}
