package poll

import (
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
)

// A failed notice is only logged: the events stay set, since the notice merely reports them.
func announceEventSettings(session pollSession, guildID string, pollMessage *discordgo.Message, settings []eventSetting) {
	if len(settings) == 0 {
		return
	}
	if err := postChannelNotice(session, pollMessage.ChannelID, scheduleNotice(guildID, pollMessage, settings)); err != nil {
		log.Println("Failed to post the event schedule notice:", err)
	}
}

// The voting prefix the settings were parsed from was chosen by the poll creator's locale.
func scheduleNotice(guildID string, pollMessage *discordgo.Message, settings []eventSetting) string {
	i18n := settings[0].i18n
	lines := []string{fmt.Sprintf(i18n.PollScheduleNoticeHeadline, pollMessage.Poll.Question.Text, pollPostedAt(pollMessage))}
	tied := false
	for _, setting := range settings {
		lines = append(lines, fmt.Sprintf(i18n.PollScheduleNoticeEventItem, setting.name, discordTimestamp(setting.start), discordTimestamp(setting.end)))
		tied = tied || setting.tied
	}
	if tied {
		lines = append(lines, i18n.PollScheduleNoticeTied)
	}
	lines = append(lines, pollMessageFooter(i18n, buildMessageURL(guildID, pollMessage.ChannelID, pollMessage.ID)))
	return strings.Join(lines, "\n")
}

// Discord renders the timestamp in each viewer's own time zone, as it does the event's times.
func discordTimestamp(t time.Time) string {
	return fmt.Sprintf("<t:%d:f>", t.Unix())
}
