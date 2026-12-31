package poll

import (
	"time"

	"github.com/bwmarrin/discordgo"
)

func pollCreatorID(message *discordgo.Message) string {
	// message.Author is the bot, not the human who ran /poll.
	if message.InteractionMetadata != nil && message.InteractionMetadata.User != nil {
		return message.InteractionMetadata.User.ID
	}
	return ""
}

func isFinalized(poll *discordgo.Poll, now time.Time) bool {
	if poll == nil {
		return false
	}
	if poll.Results != nil && poll.Results.Finalized {
		return true
	}
	// Results may be null even when fetching.
	return poll.Expiry != nil && now.After(*poll.Expiry)
}
