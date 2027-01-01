package poll

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/bwmarrin/discordgo"
)

// An interaction can be answered for 15 minutes, and the list still has to be sent after the lookups.
const votersLookupBudget = 10 * time.Minute

func votersMessageCommand() *discordgo.ApplicationCommand {
	return &discordgo.ApplicationCommand{
		Type: discordgo.MessageApplicationCommand,
		Name: "View Voters",
		NameLocalizations: &map[discordgo.Locale]string{
			discordgo.Japanese: "投票者を表示",
		},
	}
}

func votersSlashCommand() *discordgo.ApplicationCommand {
	return &discordgo.ApplicationCommand{
		Type:                     discordgo.ChatApplicationCommand,
		Name:                     "poll-voters",
		Description:              "Show who has voted in a poll (only you see the list)",
		DescriptionLocalizations: &map[discordgo.Locale]string{discordgo.Japanese: "投票者の人数と名前を表示する（自分にのみ表示）"},
		Options: []*discordgo.ApplicationCommandOption{
			messageOption(),
		},
	}
}

func runVotersCommand(session pollSession, request commandRequest) error {
	interaction, i18n, pollMessage := request.interaction, request.i18n, request.target
	if reason, rejected := votersTargetRejection(pollMessage, request.botUser.ID, i18n); rejected {
		return editResponse(session, interaction, reason)
	}

	ctx, cancel := context.WithDeadline(context.Background(), request.receivedAt.Add(votersLookupBudget))
	defer cancel()
	voters, err := fetchVoters(ctx, session, pollMessage)
	if isUnknownMessageError(err) {
		return editResponse(session, interaction, i18n.PollTargetNotFound)
	}
	if err != nil {
		log.Println("Failed to fetch the poll's voters:", err)
		return editResponse(session, interaction, i18n.PollVotersFailed)
	}
	names := voterNames(ctx, session, interaction.GuildID, voters)
	return showVoters(session, interaction, voterListMessages(pollMessage, interaction.GuildID, names, i18n), i18n)
}

func votersTargetRejection(message *discordgo.Message, botUserID string, i18n I18n) (string, bool) {
	if message.Poll == nil {
		return i18n.PollNotFound, true
	}
	if message.Author == nil || message.Author.ID != botUserID {
		return i18n.PollNotCreatedByBot, true
	}
	return "", false
}

// Every message starts with the poll's title and link, since polls may share a title and a long list
// takes several messages.
func voterListMessages(pollMessage *discordgo.Message, guildID string, names []string, i18n I18n) []string {
	title := escapeMarkdown(pollMessage.Poll.Question.Text)
	heading := fmt.Sprintf(i18n.PollVoters, title, len(names))
	if len(names) == 0 {
		heading = fmt.Sprintf(i18n.PollNoVoters, title)
	}
	heading += "\n" + buildMessageURL(guildID, pollMessage.ChannelID, pollMessage.ID)

	var messages []string
	current := heading
	for _, name := range names {
		line := "\n- " + escapeMarkdown(name)
		if utf16Length(current)+utf16Length(line) > discordContentMaxLength {
			messages = append(messages, current)
			current = heading
		}
		current += line
	}
	return append(messages, current)
}

func showVoters(session pollSession, interaction *discordgo.Interaction, messages []string, i18n I18n) error {
	if err := editInteractionResponse(session, interaction, &discordgo.WebhookEdit{
		Content:         &messages[0],
		AllowedMentions: &discordgo.MessageAllowedMentions{},
	}); err != nil {
		return err
	}
	var sentIDs []string
	for _, content := range messages[1:] {
		message, err := session.FollowupMessageCreate(interaction, true, &discordgo.WebhookParams{
			Content:         content,
			Flags:           discordgo.MessageFlagsEphemeral,
			AllowedMentions: &discordgo.MessageAllowedMentions{},
		})
		if err != nil {
			log.Println("Failed to show the rest of the poll's voters:", err)
			withdrawFollowups(session, interaction, sentIDs, i18n.PollVotersFailed)
			return editResponse(session, interaction, i18n.PollVotersFailed)
		}
		// discordgo returns (nil, nil) when the response body is null.
		if message != nil {
			sentIDs = append(sentIDs, message.ID)
		}
	}
	return nil
}

func withdrawFollowups(session pollSession, interaction *discordgo.Interaction, messageIDs []string, content string) {
	for _, messageID := range messageIDs {
		if _, err := session.FollowupMessageEdit(interaction, messageID, &discordgo.WebhookEdit{Content: &content}); err != nil {
			log.Println("Failed to withdraw a part of the poll's voter list:", err)
		}
	}
}
