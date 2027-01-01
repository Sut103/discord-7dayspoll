package bot

import (
	"7dayspoll/manage"
	"7dayspoll/poll"
	"context"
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
	componentKindDeletePoll = "delete-poll"
	componentKindFormRetry  = "form-retry"
	componentKindEditEvent  = "edit-event"

	modalKindEditEvent  = "edit-event"
	modalKindCreatePoll = "create-poll"
)

func resolveComponentKind(customID string) (kind string, ok bool) {
	if poll.IsDeleteButton(customID) {
		return componentKindDeletePoll, true
	}
	if poll.IsFormRetryButton(customID) {
		return componentKindFormRetry, true
	}
	if poll.IsEditButton(customID) {
		return componentKindEditEvent, true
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
	case componentKindEditEvent:
		return poll.HandleEditButton(s, i.Interaction, s.State.User.ID)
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
		if err := poll.HandleAutocomplete(s, i.Interaction, s.State.User); err != nil {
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
	if err := poll.HandleCommand(s, i.Interaction, s.State.User); err != nil {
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

func joinedGuildIDs(state *discordgo.State) []string {
	state.RLock()
	defer state.RUnlock()
	return readyGuildIDs(&state.Ready)
}

func runReminders(ctx context.Context, s *discordgo.Session) {
	poll.RunReminders(ctx, s, func() []string { return joinedGuildIDs(s.State) }, s.State.User.ID)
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

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go runReminders(ctx, s)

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
