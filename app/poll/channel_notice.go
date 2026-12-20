package poll

import (
	"fmt"

	"github.com/bwmarrin/discordgo"
)

// The posting time tells apart polls that share a title and organizer, even after the poll
// message itself has been deleted.
func pollPostedAt(pollMessage *discordgo.Message) string {
	posted, err := discordgo.SnowflakeTimestamp(pollMessage.ID)
	if err != nil {
		posted = pollMessage.Timestamp
	}
	return fmt.Sprintf("<t:%d:d> <t:%d:T>", posted.Unix(), posted.Unix())
}

// The title and event names are user input, so no mention in the notice may notify anyone.
func postChannelNotice(session pollSession, channelID, content string) error {
	_, err := session.ChannelMessageSendComplex(channelID, &discordgo.MessageSend{
		Content:         content,
		AllowedMentions: &discordgo.MessageAllowedMentions{Parse: []discordgo.AllowedMentionType{}},
	})
	return err
}
