package manage

import (
	"errors"
	"slices"
	"sort"
	"testing"

	"github.com/bwmarrin/discordgo"
)

const testAppID = "test-app-id"

func TestRegister_OverwritesGlobalCommandsInSingleCall(t *testing.T) {
	fake := &fakeCommandSession{}

	err := Register(fake, testAppID)
	if err != nil {
		t.Fatalf("Register() returned unexpected error: %v", err)
	}

	if len(fake.bulkOverwriteCalls) != 1 {
		t.Fatalf("expected 1 ApplicationCommandBulkOverwrite call, got %d", len(fake.bulkOverwriteCalls))
	}
	call := fake.bulkOverwriteCalls[0]
	if call.appID != testAppID {
		t.Errorf("appID = %q, want %q", call.appID, testAppID)
	}
	if call.guildID != "" {
		t.Errorf("guildID = %q, want empty string", call.guildID)
	}
}

func TestRegister_RegistersExactlyPollCreateEndDeleteEditAndVotersCommands(t *testing.T) {
	fake := &fakeCommandSession{}

	if err := Register(fake, testAppID); err != nil {
		t.Fatalf("Register() returned unexpected error: %v", err)
	}

	if len(fake.bulkOverwriteCalls) != 1 {
		t.Fatalf("expected 1 ApplicationCommandBulkOverwrite call, got %d", len(fake.bulkOverwriteCalls))
	}
	var got []string
	for _, cmd := range fake.bulkOverwriteCalls[0].commands {
		got = append(got, cmd.Name)
	}
	sort.Strings(got)
	want := []string{"Cancel Event", "Create Poll", "Edit Event", "End Poll", "View Voters", "poll", "poll-cancel", "poll-edit", "poll-end", "poll-voters"}
	if !slices.Equal(got, want) {
		t.Errorf("registered command names = %v, want %v", got, want)
	}
}

func TestRegister_KeepsTheOrderOfCommands(t *testing.T) {
	fake := &fakeCommandSession{}

	if err := Register(fake, testAppID); err != nil {
		t.Fatalf("Register() returned unexpected error: %v", err)
	}

	var got []string
	for _, cmd := range fake.bulkOverwriteCalls[0].commands {
		got = append(got, cmd.Name)
	}
	want := []string{"poll", "Create Poll", "End Poll", "poll-end", "Cancel Event", "poll-cancel", "Edit Event", "poll-edit", "View Voters", "poll-voters"}
	if !slices.Equal(got, want) {
		t.Errorf("registered command names = %v, want %v", got, want)
	}
}

func TestRegister_RestrictsEveryCommandToGuildContext(t *testing.T) {
	fake := &fakeCommandSession{}

	if err := Register(fake, testAppID); err != nil {
		t.Fatalf("Register() returned unexpected error: %v", err)
	}

	commands := fake.bulkOverwriteCalls[0].commands
	if len(commands) == 0 {
		t.Fatal("no commands registered")
	}
	wantContexts := []discordgo.InteractionContextType{discordgo.InteractionContextGuild}
	for _, cmd := range commands {
		if cmd.Contexts == nil {
			t.Errorf("command %q: Contexts is nil, want %v", cmd.Name, wantContexts)
			continue
		}
		if !slices.Equal(*cmd.Contexts, wantContexts) {
			t.Errorf("command %q: Contexts = %v, want %v", cmd.Name, *cmd.Contexts, wantContexts)
		}
	}
}

func TestRegister_BulkOverwriteFails_ReturnsError(t *testing.T) {
	wantErr := errors.New("bulk overwrite failed")
	fake := &fakeCommandSession{
		bulkOverwriteErr: wantErr,
	}

	err := Register(fake, testAppID)

	if !errors.Is(err, wantErr) {
		t.Fatalf("Register() error = %v, want %v", err, wantErr)
	}
}

func TestDelete_DeletesEveryExistingCommand(t *testing.T) {
	existing := []*discordgo.ApplicationCommand{
		{ID: "cmd-1"},
		{ID: "cmd-2"},
		{ID: "cmd-3"},
	}
	fake := &fakeCommandSession{
		applicationCommandsResult: existing,
	}

	err := Delete(fake, testAppID)
	if err != nil {
		t.Fatalf("Delete() returned unexpected error: %v", err)
	}

	if len(fake.deleteCalls) != len(existing) {
		t.Fatalf("expected %d ApplicationCommandDelete calls, got %d", len(existing), len(fake.deleteCalls))
	}
	for i, want := range existing {
		got := fake.deleteCalls[i]
		if got.appID != testAppID {
			t.Errorf("delete call %d: appID = %q, want %q", i, got.appID, testAppID)
		}
		if got.guildID != "" {
			t.Errorf("delete call %d: guildID = %q, want empty string", i, got.guildID)
		}
		if got.cmdID != want.ID {
			t.Errorf("delete call %d: cmdID = %q, want %q", i, got.cmdID, want.ID)
		}
	}
}

func TestDelete_NoExistingCommands_ReturnsNilWithoutDeleting(t *testing.T) {
	fake := &fakeCommandSession{
		applicationCommandsResult: []*discordgo.ApplicationCommand{},
	}

	err := Delete(fake, testAppID)
	if err != nil {
		t.Fatalf("Delete() returned unexpected error: %v", err)
	}
	if len(fake.deleteCalls) != 0 {
		t.Fatalf("expected 0 ApplicationCommandDelete calls, got %d", len(fake.deleteCalls))
	}
}

func TestDelete_ApplicationCommandsErrors_ReturnsErrorWithoutDeleting(t *testing.T) {
	wantErr := errors.New("failed to fetch commands")
	fake := &fakeCommandSession{
		applicationCommandsErr: wantErr,
	}

	err := Delete(fake, testAppID)

	if !errors.Is(err, wantErr) {
		t.Fatalf("Delete() error = %v, want %v", err, wantErr)
	}
	if len(fake.deleteCalls) != 0 {
		t.Fatalf("expected 0 ApplicationCommandDelete calls, got %d", len(fake.deleteCalls))
	}
}

func TestDelete_MidLoopDeleteFails_ReturnsErrorAndStopsRemaining(t *testing.T) {
	existing := []*discordgo.ApplicationCommand{
		{ID: "cmd-1"},
		{ID: "cmd-2"},
		{ID: "cmd-3"},
	}
	wantErr := errors.New("failed to delete cmd-2")
	fake := &fakeCommandSession{
		applicationCommandsResult: existing,
		deleteErrs:                []error{nil, wantErr},
	}

	err := Delete(fake, testAppID)

	if !errors.Is(err, wantErr) {
		t.Fatalf("Delete() error = %v, want %v", err, wantErr)
	}
	if len(fake.deleteCalls) != 2 {
		t.Fatalf("expected 2 ApplicationCommandDelete calls (third should be skipped), got %d", len(fake.deleteCalls))
	}
}
