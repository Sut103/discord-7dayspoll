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

// The poll message link the bot keeps is always the last line, so only that line decides which poll
// the event belongs to, whatever links the creator writes above it.
func footerPollMessageURL(description string) (string, bool) {
	trimmed := strings.TrimRightFunc(description, unicode.IsSpace)
	lastLine := trimmed[strings.LastIndex(trimmed, "\n")+1:]
	for _, i18n := range i18nByLocale {
		url, found := strings.CutPrefix(lastLine, i18n.PollMessage+": ")
		if found && pollMessageURLOnlyPattern.MatchString(url) {
			return url, true
		}
	}
	return "", false
}

func splitEventDescription(description, pollURL string) (text, footer string) {
	text = description
	for {
		rest, cut, found := cutPollMessageFooter(strings.TrimRightFunc(text, unicode.IsSpace), pollURL)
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
	for _, i18n := range i18nByLocale {
		footer := pollMessageFooter(i18n, pollURL)
		if description == footer {
			return "", footer, true
		}
		if rest, found := strings.CutSuffix(description, "\n"+footer); found {
			return rest, footer, true
		}
	}
	return "", "", false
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
