package poll

import (
	"fmt"
	"log"
	"strings"
	"time"
)

// A failed notice is only logged: the events stay set, since the notice merely reports them.
func announceEventSettings(session pollSession, channelID string, settings []eventSetting) {
	if len(settings) == 0 {
		return
	}
	if err := postChannelNotice(session, channelID, scheduleNotice(settings)); err != nil {
		log.Println("Failed to post the event schedule notice:", err)
	}
}

// The voting prefix the settings were parsed from was chosen by the poll creator's locale.
func scheduleNotice(settings []eventSetting) string {
	i18n := settings[0].i18n
	sentences := make([]string, 0, len(settings))
	for _, setting := range settings {
		sentences = append(sentences, fmt.Sprintf(i18n.PollScheduleNotice, setting.name, discordTimestamp(setting.start, "f")))
	}
	return strings.Join(sentences, "\n")
}

// Discord renders the timestamp in each viewer's own time zone, as it does the event's times.
func discordTimestamp(t time.Time, style string) string {
	return fmt.Sprintf("<t:%d:%s>", t.Unix(), style)
}
