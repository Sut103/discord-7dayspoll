package poll

import (
	"time"

	"github.com/bwmarrin/discordgo"
)

type command struct {
	definition    *discordgo.ApplicationCommand
	resolveTarget func(session pollSession, interaction *discordgo.Interaction, i18n I18n) (target *discordgo.Message, failure string)
	process       func(session pollSession, request commandRequest) error
	autocomplete  func(session pollSession, interaction *discordgo.Interaction, botUserID string) error
	// For a command whose lookups, including the one for its target, can outlast Discord's 3-second
	// response window; its process must edit the deferred reply instead of responding.
	defersReply bool
}

type commandRequest struct {
	interaction *discordgo.Interaction
	i18n        I18n
	target      *discordgo.Message
	// Left unread by the commands that do not need it, which therefore work even before it is known.
	botUser *discordgo.User
	// Taken before the target is resolved, which can outlast a poll's expiry or an event's start.
	receivedAt time.Time
}

// Commands are registered in this order.
var commands = []command{
	{
		definition:    nativePollCommand(),
		resolveTarget: noTarget,
		process:       runPollCommand,
	},
	{
		definition:    createMessageCommand(),
		resolveTarget: noTarget,
		process:       runCreateCommand,
	},
	{
		definition:    endMessageCommand(),
		resolveTarget: targetFromMessageCommand,
		process:       runEndCommand,
	},
	{
		definition:    endSlashCommand(),
		resolveTarget: targetFromSlash,
		process:       runEndCommand,
		autocomplete:  cache.autocomplete,
	},
	{
		definition:    deleteMessageCommand(),
		resolveTarget: targetFromMessageCommand,
		process:       runDeleteCommand,
	},
	{
		definition:    deleteSlashCommand(),
		resolveTarget: targetFromSlash,
		process:       runDeleteCommand,
		autocomplete:  cache.deleteAutocomplete,
	},
	{
		definition:    editMessageCommand(),
		resolveTarget: targetFromMessageCommand,
		process:       runEditMessageCommand,
	},
	{
		definition:    editSlashCommand(),
		resolveTarget: targetFromSlash,
		process:       runEditSlashCommand,
		autocomplete:  cache.editAutocomplete,
	},
	{
		definition:    votersMessageCommand(),
		resolveTarget: targetFromMessageCommand,
		process:       runVotersCommand,
		defersReply:   true,
	},
	{
		definition:    votersSlashCommand(),
		resolveTarget: targetFromSlash,
		process:       runVotersCommand,
		autocomplete:  cache.votersAutocomplete,
		defersReply:   true,
	},
}

// The definitions are copied so that a caller completing them for registration leaves the list intact.
func CommandDefinitions() []*discordgo.ApplicationCommand {
	definitions := make([]*discordgo.ApplicationCommand, 0, len(commands))
	for _, command := range commands {
		definition := *command.definition
		definitions = append(definitions, &definition)
	}
	return definitions
}

func findCommand(name string) (command, bool) {
	for _, command := range commands {
		if command.definition.Name == name {
			return command, true
		}
	}
	return command{}, false
}

func HandleCommand(session pollSession, interaction *discordgo.Interaction, botUser *discordgo.User) error {
	return handleCommand(session, interaction, botUser, time.Now())
}

func handleCommand(session pollSession, interaction *discordgo.Interaction, botUser *discordgo.User, receivedAt time.Time) error {
	command, ok := findCommand(interaction.ApplicationCommandData().Name)
	if !ok {
		return nil
	}
	reply := respondEphemeral
	if command.defersReply {
		session = urlRedactingSession{session}
		if err := deferResponse(session, interaction, deferredEphemeralMessage(), "Failed to defer the command's interaction:"); err != nil {
			return err
		}
		reply = editResponse
	}
	i18n := GetI18n(interaction.Locale)
	target, failure := command.resolveTarget(session, interaction, i18n)
	if failure != "" {
		return reply(session, interaction, failure)
	}
	return command.process(session, commandRequest{
		interaction: interaction,
		i18n:        i18n,
		target:      target,
		botUser:     botUser,
		receivedAt:  receivedAt,
	})
}

func HandleAutocomplete(session pollSession, interaction *discordgo.Interaction, botUser *discordgo.User) error {
	command, ok := findCommand(interaction.ApplicationCommandData().Name)
	if !ok || command.autocomplete == nil {
		return nil
	}
	return command.autocomplete(session, interaction, botUser.ID)
}
