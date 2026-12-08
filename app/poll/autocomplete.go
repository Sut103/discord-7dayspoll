package poll

import (
	"log"
	"strings"
	"sync"
	"time"

	"github.com/bwmarrin/discordgo"
)

const (
	// Discord's per-request maximum for ChannelMessages.
	scanLimit = 100
	// Discord's per-response maximums for autocomplete.
	choiceLimit     = 25
	nameLengthLimit = 100
	// Discord fires an autocomplete interaction on every keystroke with no debounce.
	cacheTTL = 10 * time.Second
)

type candidate struct {
	messageID string
	title     string
	creatorID string
	finalized bool
}

type cacheEntry struct {
	candidates []candidate
	fetchedAt  time.Time
}

type candidateCache struct {
	ttl time.Duration

	mu      sync.Mutex
	entries map[string]cacheEntry
	// Per channel, so one burst issues a single fetch.
	locks map[string]*sync.Mutex
}

func newCandidateCache(ttl time.Duration) *candidateCache {
	return &candidateCache{
		ttl:     ttl,
		entries: make(map[string]cacheEntry),
		locks:   make(map[string]*sync.Mutex),
	}
}

var cache = newCandidateCache(cacheTTL)

func (c *candidateCache) mutexFor(channelID string) *sync.Mutex {
	c.mu.Lock()
	defer c.mu.Unlock()
	lock, ok := c.locks[channelID]
	if !ok {
		lock = &sync.Mutex{}
		c.locks[channelID] = lock
	}
	return lock
}

func (c *candidateCache) candidates(session pollSession, channelID, botUserID string) ([]candidate, error) {
	lock := c.mutexFor(channelID)
	lock.Lock()
	defer lock.Unlock()

	c.mu.Lock()
	entry, ok := c.entries[channelID]
	c.mu.Unlock()
	if ok && time.Since(entry.fetchedAt) < c.ttl {
		return entry.candidates, nil
	}

	messages, err := session.ChannelMessages(channelID, scanLimit, "", "", "")
	if err != nil {
		return nil, err
	}

	now := time.Now()
	var candidates []candidate
	for _, message := range messages {
		// Another application's poll can be neither ended, deleted nor edited by this bot, so it is never a candidate.
		if message == nil || message.Poll == nil || message.Author == nil || message.Author.ID != botUserID {
			continue
		}
		candidates = append(candidates, candidate{
			messageID: message.ID,
			title:     message.Poll.Question.Text,
			creatorID: pollCreatorID(message),
			finalized: isFinalized(message.Poll, now),
		})
	}

	c.store(channelID, candidates, now)
	return candidates, nil
}

func (c *candidateCache) store(channelID string, candidates []candidate, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries[channelID] = cacheEntry{candidates: candidates, fetchedAt: now}
	// Idle channels must not pin memory for the bot's lifetime.
	for id, entry := range c.entries {
		if now.Sub(entry.fetchedAt) > 10*c.ttl {
			delete(c.entries, id)
			delete(c.locks, id)
		}
	}
}

func (c *candidateCache) size() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.entries)
}

func Autocomplete(session pollSession, interaction *discordgo.Interaction, botUserID string) error {
	return cache.autocomplete(session, interaction, botUserID)
}

func DeleteAutocomplete(session pollSession, interaction *discordgo.Interaction, botUserID string) error {
	return cache.deleteAutocomplete(session, interaction, botUserID)
}

func EditAutocomplete(session pollSession, interaction *discordgo.Interaction, botUserID string) error {
	return cache.editAutocomplete(session, interaction, botUserID)
}

func (c *candidateCache) autocomplete(session pollSession, interaction *discordgo.Interaction, botUserID string) error {
	return c.respondWithChoices(session, interaction, botUserID, func(candidate candidate) bool {
		return !candidate.finalized
	})
}

func (c *candidateCache) deleteAutocomplete(session pollSession, interaction *discordgo.Interaction, botUserID string) error {
	createdByExecutor := createdBy(userID(interaction))
	return c.respondWithChoices(session, interaction, botUserID, func(candidate candidate) bool {
		return !candidate.finalized && createdByExecutor(candidate)
	})
}

// Ended polls stay candidates because their event date is typically fixed after voting closes.
func (c *candidateCache) editAutocomplete(session pollSession, interaction *discordgo.Interaction, botUserID string) error {
	return c.respondWithChoices(session, interaction, botUserID, createdBy(userID(interaction)))
}

func createdBy(executorID string) func(candidate) bool {
	return func(candidate candidate) bool {
		return executorID != "" && candidate.creatorID == executorID
	}
}

func (c *candidateCache) respondWithChoices(session pollSession, interaction *discordgo.Interaction, botUserID string, keep func(candidate) bool) error {
	option := slashOption(interaction, messageOptionName)
	if option == nil {
		return respondAutocomplete(session, interaction, nil)
	}
	query := strings.ToLower(strings.TrimSpace(option.StringValue()))

	candidates, err := c.candidates(session, interaction.ChannelID, botUserID)
	if err != nil {
		log.Println("Failed to list channel messages for poll autocomplete:", err)
		return respondAutocomplete(session, interaction, nil)
	}

	var choices []*discordgo.ApplicationCommandOptionChoice
	for _, candidate := range candidates {
		if !keep(candidate) {
			continue
		}
		if query != "" && !strings.Contains(strings.ToLower(candidate.title), query) {
			continue
		}
		choices = append(choices, &discordgo.ApplicationCommandOptionChoice{
			Name:  truncateRunes(candidate.title, nameLengthLimit),
			Value: candidate.messageID,
		})
		if len(choices) == choiceLimit {
			break
		}
	}
	return respondAutocomplete(session, interaction, choices)
}

func respondAutocomplete(session pollSession, interaction *discordgo.Interaction, choices []*discordgo.ApplicationCommandOptionChoice) error {
	return session.InteractionRespond(interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionApplicationCommandAutocompleteResult,
		Data: &discordgo.InteractionResponseData{Choices: choices},
	})
}
