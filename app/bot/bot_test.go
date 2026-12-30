package bot

import (
	"reflect"
	"testing"

	"github.com/bwmarrin/discordgo"
)

func TestResolveCommandKind(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		wantKind string
		wantOk   bool
	}{
		{
			name:     "poll maps to native kind",
			input:    "poll",
			wantKind: commandKindNative,
			wantOk:   true,
		},
		{
			name:   "poll-classic is no longer supported",
			input:  "poll-classic",
			wantOk: false,
		},
		{
			name:   "unknown command is not ok",
			input:  "unknown-command",
			wantOk: false,
		},
		{
			name:   "empty string is not ok",
			input:  "",
			wantOk: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotKind, gotOk := resolveCommandKind(tt.input)
			if gotOk != tt.wantOk {
				t.Fatalf("resolveCommandKind(%q) ok = %v, want %v", tt.input, gotOk, tt.wantOk)
			}
			if tt.wantOk && gotKind != tt.wantKind {
				t.Fatalf("resolveCommandKind(%q) kind = %q, want %q", tt.input, gotKind, tt.wantKind)
			}
		})
	}
}

func TestResolveCommandKind_PollEnd(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		wantKind string
	}{
		{
			name:     "the message command maps to the message end-poll kind",
			input:    "End Poll",
			wantKind: commandKindEndPollMessage,
		},
		{
			name:     "poll-end maps to the slash end-poll kind",
			input:    "poll-end",
			wantKind: commandKindEndPollSlash,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotKind, gotOk := resolveCommandKind(tt.input)
			if !gotOk {
				t.Fatalf("resolveCommandKind(%q) ok = false, want true", tt.input)
			}
			if gotKind != tt.wantKind {
				t.Fatalf("resolveCommandKind(%q) kind = %q, want %q", tt.input, gotKind, tt.wantKind)
			}
		})
	}
}

func TestResolveCommandKind_PollDelete(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		wantKind string
	}{
		{
			name:     "the message command maps to the message delete-poll kind",
			input:    "Cancel Event",
			wantKind: commandKindDeletePollMessage,
		},
		{
			name:     "poll-cancel maps to the slash delete-poll kind",
			input:    "poll-cancel",
			wantKind: commandKindDeletePollSlash,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotKind, gotOk := resolveCommandKind(tt.input)
			if !gotOk {
				t.Fatalf("resolveCommandKind(%q) ok = false, want true", tt.input)
			}
			if gotKind != tt.wantKind {
				t.Fatalf("resolveCommandKind(%q) kind = %q, want %q", tt.input, gotKind, tt.wantKind)
			}
		})
	}
}

func TestResolveCommandKind_PollEdit(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		wantKind string
	}{
		{
			name:     "the message command maps to the message edit-event kind",
			input:    "Edit Event",
			wantKind: commandKindEditEventMessage,
		},
		{
			name:     "poll-edit maps to the slash edit-event kind",
			input:    "poll-edit",
			wantKind: commandKindEditEventSlash,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotKind, gotOk := resolveCommandKind(tt.input)
			if !gotOk {
				t.Fatalf("resolveCommandKind(%q) ok = false, want true", tt.input)
			}
			if gotKind != tt.wantKind {
				t.Fatalf("resolveCommandKind(%q) kind = %q, want %q", tt.input, gotKind, tt.wantKind)
			}
		})
	}
}

func TestResolveCommandKind_PollCreate(t *testing.T) {
	gotKind, gotOk := resolveCommandKind("Create Poll")
	if !gotOk {
		t.Fatalf("resolveCommandKind(%q) ok = false, want true", "Create Poll")
	}
	if gotKind != commandKindCreatePollMessage {
		t.Fatalf("resolveCommandKind(%q) kind = %q, want %q", "Create Poll", gotKind, commandKindCreatePollMessage)
	}
	if kind, ok := resolveAutocompleteKind("Create Poll"); ok {
		t.Errorf("resolveAutocompleteKind(%q) = %q, want no match", "Create Poll", kind)
	}
}

func TestResolveAutocompleteKind(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		wantKind string
		wantOk   bool
	}{
		{name: "poll-end has end autocomplete", input: "poll-end", wantKind: autocompleteKindEnd, wantOk: true},
		{name: "poll-cancel has delete autocomplete", input: "poll-cancel", wantKind: autocompleteKindDelete, wantOk: true},
		{name: "poll-edit has edit autocomplete", input: "poll-edit", wantKind: autocompleteKindEdit, wantOk: true},
		{name: "poll has no autocomplete", input: "poll", wantOk: false},
		{name: "unknown command has no autocomplete", input: "unknown-command", wantOk: false},
		{name: "empty string has no autocomplete", input: "", wantOk: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotKind, gotOk := resolveAutocompleteKind(tt.input)
			if gotOk != tt.wantOk {
				t.Fatalf("resolveAutocompleteKind(%q) ok = %v, want %v", tt.input, gotOk, tt.wantOk)
			}
			if tt.wantOk && gotKind != tt.wantKind {
				t.Fatalf("resolveAutocompleteKind(%q) kind = %q, want %q", tt.input, gotKind, tt.wantKind)
			}
		})
	}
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

func TestResolveCommandKind_LegacyDeleteNamesAreNotRouted(t *testing.T) {
	for _, name := range []string{"Delete Poll or Event", "poll-delete"} {
		if kind, ok := resolveCommandKind(name); ok {
			t.Errorf("resolveCommandKind(%q) = %q, want no match", name, kind)
		}
		if kind, ok := resolveAutocompleteKind(name); ok {
			t.Errorf("resolveAutocompleteKind(%q) = %q, want no match", name, kind)
		}
	}
}
