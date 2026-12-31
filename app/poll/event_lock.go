package poll

import (
	"sync"

	"github.com/bwmarrin/discordgo"
)

// Edits and post-poll corrections read an event and then patch it. Serializing them per event, with a
// fresh read after locking, keeps one from overwriting the other's newer values with stale ones.
type eventLocks struct {
	mu      sync.Mutex
	entries map[string]*eventLockEntry
}

type eventLockEntry struct {
	mu      sync.Mutex
	holders int
}

var scheduledEventLocks = newEventLocks()

func newEventLocks() *eventLocks {
	return &eventLocks{entries: map[string]*eventLockEntry{}}
}

func (l *eventLocks) lock(eventID string) (unlock func()) {
	l.mu.Lock()
	entry, ok := l.entries[eventID]
	if !ok {
		entry = &eventLockEntry{}
		l.entries[eventID] = entry
	}
	entry.holders++
	l.mu.Unlock()

	entry.mu.Lock()
	return func() {
		entry.mu.Unlock()
		l.mu.Lock()
		entry.holders--
		if entry.holders == 0 {
			delete(l.entries, eventID)
		}
		l.mu.Unlock()
	}
}

// The fetch error is passed on because an edit and a correction treat a missing event differently.
func withLatestEvent(session pollSession, guildID, eventID string, update func(event *discordgo.GuildScheduledEvent, fetchErr error)) {
	unlock := scheduledEventLocks.lock(eventID)
	defer unlock()
	update(session.GuildScheduledEvent(guildID, eventID, false))
}
