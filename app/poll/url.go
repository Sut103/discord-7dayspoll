package poll

import "regexp"

var (
	embeddedEventURLPattern       = regexp.MustCompile(`https://discord\.com/events/(\d+)/(\d+)`)
	embeddedPollMessageURLPattern = regexp.MustCompile(`https://discord\.com/channels/(\d+)/(\d+)/(\d+)`)
)

type pollMessageRef struct {
	channelID string
	messageID string
}

func parseEventURL(content, guildID string) (string, bool) {
	var eventID string
	for _, idx := range embeddedEventURLPattern.FindAllStringSubmatchIndex(content, -1) {
		if hasURLBoundaryViolation(content, idx[0], idx[1]) {
			continue
		}
		if content[idx[2]:idx[3]] != guildID {
			continue
		}
		candidate := content[idx[4]:idx[5]]
		if eventID != "" && eventID != candidate {
			return "", false
		}
		eventID = candidate
	}
	return eventID, eventID != ""
}

func extractPollMessageRefs(text, guildID string) []pollMessageRef {
	var refs []pollMessageRef
	for _, idx := range embeddedPollMessageURLPattern.FindAllStringSubmatchIndex(text, -1) {
		if hasURLBoundaryViolation(text, idx[0], idx[1]) {
			continue
		}
		if text[idx[2]:idx[3]] != guildID {
			continue
		}
		refs = append(refs, pollMessageRef{
			channelID: text[idx[4]:idx[5]],
			messageID: text[idx[6]:idx[7]],
		})
	}
	return refs
}

func hasURLBoundaryViolation(text string, start, end int) bool {
	if start > 0 && isURLTokenCharBefore(text[start-1]) {
		return true
	}
	if end < len(text) {
		next := text[end]
		if isURLTokenCharAfter(next) {
			return true
		}
		if next == '.' && end+1 < len(text) && isASCIIAlnum(text[end+1]) {
			return true
		}
	}
	return false
}

func isURLTokenCharBefore(b byte) bool {
	if isASCIIAlnum(b) {
		return true
	}
	switch b {
	case '/', '.', '-', '_', '?', '&', '=', '%', '#', '@':
		return true
	default:
		return false
	}
}

func isURLTokenCharAfter(b byte) bool {
	if isASCIIAlnum(b) {
		return true
	}
	switch b {
	case '/', '-', '_', '?', '&', '=', '%', '#':
		return true
	default:
		return false
	}
}

func isASCIIAlnum(b byte) bool {
	return ('0' <= b && b <= '9') || ('A' <= b && b <= 'Z') || ('a' <= b && b <= 'z')
}
