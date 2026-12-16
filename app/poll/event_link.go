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

// Members can write any poll link into the location or the description, so only
// polls posted just before the event was created can be its own. The bot creates
// the event right after posting its poll, so the latest of them is taken, and a tie
// leaves the event unlinked.
func linkedPoll(event *discordgo.GuildScheduledEvent, guildID string) (pollRef, bool) {
	created, err := discordgo.SnowflakeTimestamp(event.ID)
	if err != nil {
		return pollRef{}, false
	}
	var latest pollRef
	var latestPosted time.Time
	found, tied := false, false
	for _, poll := range referencedPolls(event, guildID) {
		posted, err := discordgo.SnowflakeTimestamp(poll.messageID)
		if err != nil || !postedJustBefore(posted, created) || (found && poll == latest) {
			continue
		}
		switch {
		case !found || posted.After(latestPosted):
			latest, latestPosted, found, tied = poll, posted, true, false
		case posted.Equal(latestPosted):
			tied = true
		}
	}
	return latest, found && !tied
}

func referencedPolls(event *discordgo.GuildScheduledEvent, guildID string) []pollRef {
	var polls []pollRef
	if channelID, messageID, ok := parsePollMessageURL(event.EntityMetadata.Location, guildID); ok {
		polls = append(polls, pollRef{channelID: channelID, messageID: messageID})
	}
	for _, match := range embeddedPollMessageURLPattern.FindAllStringSubmatch(event.Description, -1) {
		if match[1] == guildID {
			polls = append(polls, pollRef{channelID: match[2], messageID: match[3]})
		}
	}
	return polls
}

func postedJustBefore(posted, created time.Time) bool {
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
