package bot

import (
	"7dayspoll/manage"
	"7dayspoll/poll"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/bwmarrin/discordgo"
)

type Bot struct {
	token string
}

func NewBot(token string) *Bot {
	return &Bot{
		token,
	}
}

const (
	commandKindNative            = "native"
	commandKindCreatePollMessage = "create-poll-message"

	commandKindEndPollMessage = "end-poll-message"
	commandKindEndPollSlash   = "end-poll-slash"

	commandKindDeletePollMessage = "delete-poll-message"
	commandKindDeletePollSlash   = "delete-poll-slash"

	commandKindEditEventMessage = "edit-event-message"
	commandKindEditEventSlash   = "edit-event-slash"

	autocompleteKindEnd    = "end"
	autocompleteKindDelete = "delete"
	autocompleteKindEdit   = "edit"

	componentKindDeletePoll = "delete-poll"
	componentKindFormRetry  = "form-retry"

	modalKindEditEvent  = "edit-event"
	modalKindCreatePoll = "create-poll"
)

// resolveCommandKind is pure: no discordgo dependency.
func resolveCommandKind(name string) (kind string, ok bool) {
	switch name {
	case "poll":
		return commandKindNative, true
	case "Create Poll":
		return commandKindCreatePollMessage, true
	case "End Poll":
		return commandKindEndPollMessage, true
	case "poll-end":
		return commandKindEndPollSlash, true
	case "Cancel Event":
		return commandKindDeletePollMessage, true
	case "poll-cancel":
		return commandKindDeletePollSlash, true
	case "Edit Event":
		return commandKindEditEventMessage, true
	case "poll-edit":
		return commandKindEditEventSlash, true
	default:
		return "", false
	}
}

func resolveAutocompleteKind(name string) (kind string, ok bool) {
	switch name {
	case "poll-end":
		return autocompleteKindEnd, true
	case "poll-cancel":
		return autocompleteKindDelete, true
	case "poll-edit":
		return autocompleteKindEdit, true
	default:
		return "", false
	}
}

func resolveComponentKind(customID string) (kind string, ok bool) {
	if poll.IsDeleteButton(customID) {
		return componentKindDeletePoll, true
	}
	if poll.IsFormRetryButton(customID) {
		return componentKindFormRetry, true
	}
	return "", false
}

func resolveModalKind(customID string) (kind string, ok bool) {
	if poll.IsEditModal(customID) {
		return modalKindEditEvent, true
	}
	if poll.IsCreateModal(customID) {
		return modalKindCreatePoll, true
	}
	return "", false
}

func handleAutocomplete(s *discordgo.Session, i *discordgo.InteractionCreate) error {
	kind, ok := resolveAutocompleteKind(i.ApplicationCommandData().Name)
	if !ok {
		return nil
	}
	switch kind {
	case autocompleteKindEnd:
		return poll.Autocomplete(s, i.Interaction, s.State.User.ID)
	case autocompleteKindDelete:
		return poll.DeleteAutocomplete(s, i.Interaction, s.State.User.ID)
	case autocompleteKindEdit:
		return poll.EditAutocomplete(s, i.Interaction, s.State.User.ID)
	}
	return nil
}

func handleComponent(s *discordgo.Session, i *discordgo.InteractionCreate) error {
	kind, ok := resolveComponentKind(i.MessageComponentData().CustomID)
	if !ok {
		return nil
	}
	switch kind {
	case componentKindDeletePoll:
		return poll.HandleDeleteButton(s, i.Interaction, s.State.User.ID)
	case componentKindFormRetry:
		return poll.HandleFormRetryButton(s, i.Interaction)
	}
	return nil
}

func handleModal(s *discordgo.Session, i *discordgo.InteractionCreate) error {
	kind, ok := resolveModalKind(i.ModalSubmitData().CustomID)
	if !ok {
		return nil
	}
	switch kind {
	case modalKindEditEvent:
		return poll.HandleEditModal(s, i.Interaction, s.State.User.ID)
	case modalKindCreatePoll:
		return poll.HandleCreateModal(s, i.Interaction)
	}
	return nil
}

func botHandler(s *discordgo.Session, i *discordgo.InteractionCreate) {
	if i.Type == discordgo.InteractionApplicationCommandAutocomplete {
		if err := handleAutocomplete(s, i); err != nil {
			log.Println(err)
		}
		return
	}
	if i.Type == discordgo.InteractionMessageComponent {
		if err := handleComponent(s, i); err != nil {
			log.Println(err)
		}
		return
	}
	if i.Type == discordgo.InteractionModalSubmit {
		if err := handleModal(s, i); err != nil {
			log.Println(err)
		}
		return
	}
	if i.Type != discordgo.InteractionApplicationCommand {
		return
	}
	kind, ok := resolveCommandKind(i.ApplicationCommandData().Name)
	if !ok {
		return
	}
	var err error
	switch kind {
	case commandKindNative:
		err = poll.NativePoll(s, i.Interaction)
	case commandKindCreatePollMessage:
		err = poll.CreateFromMessage(s, i.Interaction)
	case commandKindEndPollMessage:
		err = poll.EndFromMessage(s, i.Interaction)
	case commandKindEndPollSlash:
		err = poll.EndFromSlash(s, i.Interaction)
	case commandKindDeletePollMessage:
		err = poll.DeleteFromMessage(s, i.Interaction, s.State.User.ID)
	case commandKindDeletePollSlash:
		err = poll.DeleteFromSlash(s, i.Interaction, s.State.User.ID)
	case commandKindEditEventMessage:
		err = poll.EditFromMessage(s, i.Interaction, s.State.User.ID)
	case commandKindEditEventSlash:
		err = poll.EditFromSlash(s, i.Interaction, s.State.User.ID)
	}
	if err != nil {
		log.Println(err)
	}
}

func readyGuildIDs(r *discordgo.Ready) []string {
	if r == nil {
		return nil
	}
	var ids []string
	for _, guild := range r.Guilds {
		if guild != nil && guild.ID != "" {
			ids = append(ids, guild.ID)
		}
	}
	return ids
}

func readyHandler(s *discordgo.Session, r *discordgo.Ready) {
	if r.User == nil {
		return
	}
	if err := poll.CorrectEventsOnStartup(s, readyGuildIDs(r), r.User.ID); err != nil {
		log.Println("Failed to correct events of ended polls:", err)
	}
}

func messageCreateHandler(s *discordgo.Session, m *discordgo.MessageCreate) {
	if s.State.User == nil {
		return
	}
	if err := poll.CorrectEventsFromResultMessage(s, m.Message, s.State.User.ID); err != nil {
		log.Println("Failed to correct the ended poll's event:", err)
	}
}

func (b *Bot) Run() error {
	s, err := discordgo.New(fmt.Sprintf("%s %s", "Bot", b.token))
	if err != nil {
		return err
	}

	s.AddHandler(botHandler)
	s.AddHandler(readyHandler)
	s.AddHandler(messageCreateHandler)
	err = s.Open()
	if err != nil {
		return err
	}
	defer s.Close()

	manage.Register(s, s.State.User.ID)

	log.Println("=====start=====")
	signalChan := make(chan os.Signal, 1)
	signal.Notify(
		signalChan,
		os.Interrupt,
		syscall.SIGHUP,
		syscall.SIGQUIT,
		syscall.SIGTERM,
	)

	<-signalChan
	return nil
}
