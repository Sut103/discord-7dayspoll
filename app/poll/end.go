package poll

import "github.com/bwmarrin/discordgo"

func hasManageMessages(interaction *discordgo.Interaction) bool {
	return interaction.Member != nil && interaction.Member.Permissions&discordgo.PermissionManageMessages != 0
}

// Discord only blocks ending another application's poll, so who may end ours is up to us.
func canEndPoll(interaction *discordgo.Interaction, message *discordgo.Message) bool {
	userID := userID(interaction)
	if userID == "" {
		return false
	}
	if id := pollCreatorID(message); id != "" && id == userID {
		return true
	}
	return hasManageMessages(interaction)
}
