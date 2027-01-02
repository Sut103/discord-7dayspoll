package poll

import "sync"

// An event may link to a poll in another guild, whose correction there says nothing about the poll's
// own guild.
type correctionKey struct {
	guildID string
	poll    pollMessageRef
}

type correctionAttempts struct {
	mu      sync.Mutex
	entries map[correctionKey]*correctionEntry
}

type correctionEntry struct {
	running  int
	watchers int
	ended    chan struct{}
}

var pollCorrections = newCorrectionAttempts()

func newCorrectionAttempts() *correctionAttempts {
	return &correctionAttempts{entries: map[correctionKey]*correctionEntry{}}
}

func (a *correctionAttempts) begin(key correctionKey) (end func()) {
	a.mu.Lock()
	defer a.mu.Unlock()
	entry := a.entry(key)
	entry.running++
	return func() {
		a.mu.Lock()
		defer a.mu.Unlock()
		entry.running--
		if entry.running == 0 {
			close(entry.ended)
			delete(a.entries, key)
		}
	}
}

func (a *correctionAttempts) watch(key correctionKey) (ended <-chan struct{}, stop func()) {
	a.mu.Lock()
	defer a.mu.Unlock()
	entry := a.entry(key)
	entry.watchers++
	return entry.ended, func() {
		a.mu.Lock()
		defer a.mu.Unlock()
		entry.watchers--
		if entry.watchers == 0 && entry.running == 0 && a.entries[key] == entry {
			delete(a.entries, key)
		}
	}
}

func (a *correctionAttempts) entry(key correctionKey) *correctionEntry {
	entry, ok := a.entries[key]
	if !ok {
		entry = &correctionEntry{ended: make(chan struct{})}
		a.entries[key] = entry
	}
	return entry
}
