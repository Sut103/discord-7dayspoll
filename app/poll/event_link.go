package poll

import (
	"fmt"
	"regexp"
	"time"

	"github.com/bwmarrin/discordgo"
)

var (
	pollMessageURLPattern         = regexp.MustCompile(`^https://discord\.com/channels/(\d+)/(\d+)/(\d+)$`)
	embeddedPollMessageURLPattern = regexp.MustCompile(`https://discord\.com/channels/(\d+)/(\d+)/(\d+)`)
)

// The bot posts the poll and creates its event back to back within one command;
// the margin only absorbs rate-limit retries between the two requests.
const maxPollToEventDelay = 5 * time.Minute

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

// Members can change an event's location freely, so it is trusted only when the
// description links no poll that could have created the event.
func linkedPoll(event *discordgo.GuildScheduledEvent, guildID string) (pollRef, bool) {
	if poll, described, ok := describedPoll(event, guildID); described {
		return poll, ok
	}
	channelID, messageID, ok := parsePollMessageURL(event.EntityMetadata.Location, guildID)
	return pollRef{channelID: channelID, messageID: messageID}, ok
}

// Members can paste any poll link into a description, so only a poll posted just
// before the event was created can be its own, and two such polls leave it ambiguous.
func describedPoll(event *discordgo.GuildScheduledEvent, guildID string) (poll pollRef, described, ok bool) {
	for _, match := range embeddedPollMessageURLPattern.FindAllStringSubmatch(event.Description, -1) {
		if match[1] != guildID || !postedJustBefore(match[3], event.ID) {
			continue
		}
		candidate := pollRef{channelID: match[2], messageID: match[3]}
		if described && candidate != poll {
			return pollRef{}, true, false
		}
		poll, described = candidate, true
	}
	return poll, described, described
}

func postedJustBefore(messageID, eventID string) bool {
	posted, err := discordgo.SnowflakeTimestamp(messageID)
	if err != nil {
		return false
	}
	created, err := discordgo.SnowflakeTimestamp(eventID)
	if err != nil {
		return false
	}
	delay := created.Sub(posted)
	return delay >= 0 && delay <= maxPollToEventDelay
}

func parsePollMessageURL(location, guildID string) (channelID, messageID string, ok bool) {
	match := pollMessageURLPattern.FindStringSubmatch(location)
	if match == nil || match[1] != guildID {
		return "", "", false
	}
	return match[2], match[3], true
}
