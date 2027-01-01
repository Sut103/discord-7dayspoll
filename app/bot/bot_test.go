package bot

import (
	"reflect"
	"testing"

	"github.com/bwmarrin/discordgo"
)

func TestBotHandler_RoutesCommandNames(t *testing.T) {
	names := []string{"poll", "Create Poll", "End Poll", "poll-end", "Cancel Event", "poll-cancel", "Edit Event", "poll-edit", "View Voters", "poll-voters"}
	for _, name := range names {
		if len(callsFor(t, command(name))) == 0 {
			t.Errorf("command %q is not routed", name)
		}
	}
}

func TestBotHandler_RoutesAutocompleteNames(t *testing.T) {
	for _, name := range []string{"poll-end", "poll-cancel", "poll-edit", "poll-voters"} {
		if len(callsFor(t, autocomplete(name))) == 0 {
			t.Errorf("autocomplete of %q is not routed", name)
		}
	}
}

func TestBotHandler_UnsupportedCommandNamesAreNotRouted(t *testing.T) {
	for _, name := range []string{"poll-classic", "unknown-command", "", "Delete Poll or Event", "poll-delete"} {
		if calls := callsFor(t, command(name)); len(calls) != 0 {
			t.Errorf("command %q sent\n%s\nwant no request", name, describeCalls(calls))
		}
	}
}

func TestBotHandler_UnsupportedAutocompleteNamesAreNotRouted(t *testing.T) {
	for _, name := range []string{"poll", "Create Poll", "unknown-command", "", "Delete Poll or Event", "poll-delete"} {
		if calls := callsFor(t, autocomplete(name)); len(calls) != 0 {
			t.Errorf("autocomplete of %q sent\n%s\nwant no request", name, describeCalls(calls))
		}
	}
}

func TestBotHandler_CommandsWithoutBotUserIDRunBeforeTheUserIsKnown(t *testing.T) {
	pollOption := stringOption("message", testOpenPollID)
	tests := []struct {
		name        string
		interaction interactionBuilder
	}{
		{"poll", command("poll", stringOption("start-time", "invalid"))},
		{"Create Poll", messageCommand("Create Poll")},
		{"End Poll", messageCommand("End Poll")},
		{"poll-end", command("poll-end", pollOption)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := recordCalls(t, func(s *discordgo.Session, channelID string) {
				s.State.User = nil
				botHandler(s, tt.interaction(channelID))
			})
			if want := callsFor(t, tt.interaction); len(want) == 0 || !reflect.DeepEqual(got, want) {
				t.Errorf("handler sent\n%s\nwant\n%s", describeCalls(got), describeCalls(want))
			}
		})
	}
}

func callsFor(t *testing.T, interaction interactionBuilder) []apiCall {
	t.Helper()
	return recordCalls(t, func(s *discordgo.Session, channelID string) { botHandler(s, interaction(channelID)) })
}

func TestResolveComponentKind(t *testing.T) {
	tests := []struct {
		name     string
		customID string
		wantKind string
		wantOk   bool
	}{
		{name: "delete confirm button", customID: "poll-delete:confirm:222222222222222222", wantKind: componentKindDeletePoll, wantOk: true},
		{name: "delete cancel button", customID: "poll-delete:cancel:222222222222222222", wantKind: componentKindDeletePoll, wantOk: true},
		{name: "delete event confirm button", customID: "poll-delete:event:confirm:222222222222222222", wantKind: componentKindDeletePoll, wantOk: true},
		{name: "delete event cancel button", customID: "poll-delete:event:cancel:222222222222222222", wantKind: componentKindDeletePoll, wantOk: true},
		{name: "edit event retry button", customID: "poll-retry:edit:v3:222222222222222222:0123456789abcdef0123456789abcdef01234567", wantKind: componentKindFormRetry, wantOk: true},
		{name: "retry button of another form", customID: "poll-retry:create:", wantKind: componentKindFormRetry, wantOk: true},
		{name: "create poll retry button", customID: "poll-retry:create:v1", wantKind: componentKindFormRetry, wantOk: true},
		{name: "edit event button", customID: "poll-edit-open:222222222222222222", wantKind: componentKindEditEvent, wantOk: true},
		{name: "unrelated component is not ok", customID: "other:confirm:1", wantOk: false},
		{name: "empty custom ID is not ok", customID: "", wantOk: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotKind, gotOk := resolveComponentKind(tt.customID)
			if gotOk != tt.wantOk {
				t.Fatalf("resolveComponentKind(%q) ok = %v, want %v", tt.customID, gotOk, tt.wantOk)
			}
			if tt.wantOk && gotKind != tt.wantKind {
				t.Fatalf("resolveComponentKind(%q) kind = %q, want %q", tt.customID, gotKind, tt.wantKind)
			}
		})
	}
}

func TestReadyGuildIDs(t *testing.T) {
	ready := &discordgo.Ready{Guilds: []*discordgo.Guild{{ID: "guild-1"}, nil, {ID: "guild-2"}, {ID: ""}}}

	got := readyGuildIDs(ready)

	if want := []string{"guild-1", "guild-2"}; !reflect.DeepEqual(got, want) {
		t.Errorf("readyGuildIDs() = %v, want %v", got, want)
	}
}

func TestReadyGuildIDs_NilReady(t *testing.T) {
	if got := readyGuildIDs(nil); len(got) != 0 {
		t.Errorf("readyGuildIDs(nil) = %v, want empty", got)
	}
}

func TestResolveModalKind(t *testing.T) {
	tests := []struct {
		name     string
		customID string
		wantKind string
		wantOk   bool
	}{
		{name: "edit event modal", customID: "poll-edit:222222222222222222", wantKind: modalKindEditEvent, wantOk: true},
		{name: "current edit event modal", customID: "poll-edit:v3:222222222222222222:0123456789abcdef0123456789abcdef01234567", wantKind: modalKindEditEvent, wantOk: true},
		{name: "reopened edit event modal", customID: "poll-edit:v3:222222222222222222:0123456789abcdef0123456789abcdef01234567:89abcdef", wantKind: modalKindEditEvent, wantOk: true},
		{name: "a retry button is not a modal", customID: "poll-retry:edit:v3:222222222222222222:0123456789abcdef0123456789abcdef01234567", wantOk: false},
		{name: "create poll modal", customID: "poll-create", wantKind: modalKindCreatePoll, wantOk: true},
		{name: "reopened create poll modal", customID: "poll-create:89abcdef", wantKind: modalKindCreatePoll, wantOk: true},
		{name: "a create poll retry button is not a modal", customID: "poll-retry:create:v1", wantOk: false},
		{name: "unrelated modal is not ok", customID: "other:modal:1", wantOk: false},
		{name: "empty custom ID is not ok", customID: "", wantOk: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotKind, gotOk := resolveModalKind(tt.customID)
			if gotOk != tt.wantOk {
				t.Fatalf("resolveModalKind(%q) ok = %v, want %v", tt.customID, gotOk, tt.wantOk)
			}
			if tt.wantOk && gotKind != tt.wantKind {
				t.Fatalf("resolveModalKind(%q) kind = %q, want %q", tt.customID, gotKind, tt.wantKind)
			}
		})
	}
}
