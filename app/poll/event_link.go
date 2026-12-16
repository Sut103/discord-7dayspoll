package poll

import (
	"fmt"
	"strings"

	"github.com/bwmarrin/discordgo"
)

type pollRef struct {
	channelID string
	messageID string
}

func pollRefOf(pollMessage *discordgo.Message) pollRef {
	return pollRef{channelID: pollMessage.ChannelID, messageID: pollMessage.ID}
}

func pollLinkDescription(i18n I18n, pollURL string) string {
	return fmt.Sprintf("%s: %s\n%s", i18n.PollMessage, pollURL, i18n.PollLinkNotice)
}

func isLinkedEvent(event *discordgo.GuildScheduledEvent, guildID, botUserID string, poll pollRef) bool {
	if event == nil || event.CreatorID != botUserID {
		return false
	}
	linked, ok := linkedPoll(event, guildID)
	return ok && linked == poll
}

// Members can change an event's location freely, so it is trusted only for events created
// before the description carried the poll link with its notice.
func linkedPoll(event *discordgo.GuildScheduledEvent, guildID string) (pollRef, bool) {
	if poll, described, ok := describedPoll(event.Description, guildID); described {
		return poll, ok
	}
	channelID, messageID, ok := parsePollMessageURL(event.EntityMetadata.Location, guildID)
	return pollRef{channelID: channelID, messageID: messageID}, ok
}

// A description naming more than one poll may hold a link pasted from another event, so none is trusted.
func describedPoll(description, guildID string) (poll pollRef, described, ok bool) {
	lines := strings.Split(description, "\n")
	ok = true
	for i, line := range lines {
		i18n, isNotice := pollLinkNoticeLocale(line)
		if !isNotice {
			continue
		}
		linked, parsed := pollLinkAbove(lines, i, i18n, guildID)
		if !parsed || (described && linked != poll) {
			ok = false
		}
		poll, described = linked, true
	}
	if !described || !ok {
		return pollRef{}, described, false
	}
	return poll, true, true
}

func pollLinkAbove(lines []string, noticeIndex int, i18n I18n, guildID string) (pollRef, bool) {
	if noticeIndex == 0 {
		return pollRef{}, false
	}
	url, found := strings.CutPrefix(strings.TrimSpace(lines[noticeIndex-1]), i18n.PollMessage+": ")
	if !found {
		return pollRef{}, false
	}
	channelID, messageID, ok := parsePollMessageURL(url, guildID)
	return pollRef{channelID: channelID, messageID: messageID}, ok
}

func pollLinkNoticeLocale(line string) (I18n, bool) {
	line = strings.TrimSpace(line)
	for _, i18n := range i18nByLocale {
		if i18n.PollLinkNotice != "" && line == i18n.PollLinkNotice {
			return i18n, true
		}
	}
	return I18n{}, false
}
