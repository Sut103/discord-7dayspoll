package poll

import (
	"errors"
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

type linkedEventState int

const (
	noEventLinked linkedEventState = iota
	onlyUnscheduledEventsLinked
	scheduledEventLinked
)

// linkedEventStates maps a candidate's message ID to its linked events; nil means the guild's events are unknown.
type linkedEventStates map[string]linkedEventState

type cacheEntry struct {
	candidates        []candidate
	fetchedAt         time.Time
	linkedEventStates linkedEventStates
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
	entry, err := c.lookup(session, channelID, "", botUserID, false)
	return entry.candidates, err
}

func (c *candidateCache) lookup(session pollSession, channelID, guildID, botUserID string, withLinkedEvents bool) (cacheEntry, error) {
	lock := c.mutexFor(channelID)
	lock.Lock()
	defer lock.Unlock()

	c.mu.Lock()
	entry, ok := c.entries[channelID]
	c.mu.Unlock()
	if !ok || time.Since(entry.fetchedAt) >= c.ttl {
		now := time.Now()
		candidates, err := fetchCandidates(session, channelID, botUserID, now)
		if err != nil {
			return cacheEntry{}, err
		}
		entry = cacheEntry{candidates: candidates, fetchedAt: now}
		c.store(channelID, entry)
	}

	if withLinkedEvents && entry.linkedEventStates == nil {
		links, err := fetchLinkedEventStates(session, guildID, channelID, botUserID, entry.candidates)
		if err != nil {
			log.Println("Failed to list guild scheduled events for poll autocomplete:", err)
			return entry, nil
		}
		entry.linkedEventStates = links
		c.storeLinkedEventStates(channelID, links)
	}
	return entry, nil
}

func fetchCandidates(session pollSession, channelID, botUserID string, now time.Time) ([]candidate, error) {
	messages, err := session.ChannelMessages(channelID, scanLimit, "", "", "")
	if err != nil {
		return nil, err
	}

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
	return candidates, nil
}

// A single guild-wide listing is matched against every candidate, so the number of requests stays
// constant however many polls the channel holds.
func fetchLinkedEventStates(session pollSession, guildID, channelID, botUserID string, candidates []candidate) (linkedEventStates, error) {
	if guildID == "" {
		return nil, errors.New("interaction has no guild")
	}
	events, err := session.GuildScheduledEvents(guildID, false)
	if err != nil {
		return nil, err
	}

	byPollURL := make(map[string]linkedEventState)
	for _, event := range events {
		pollURL, ok := linkedPollURL(event, botUserID)
		if !ok {
			continue
		}
		if event.Status == discordgo.GuildScheduledEventStatusScheduled {
			byPollURL[pollURL] = scheduledEventLinked
		} else if byPollURL[pollURL] == noEventLinked {
			byPollURL[pollURL] = onlyUnscheduledEventsLinked
		}
	}

	links := make(linkedEventStates, len(candidates))
	for _, candidate := range candidates {
		links[candidate.messageID] = byPollURL[buildMessageURL(guildID, channelID, candidate.messageID)]
	}
	return links, nil
}

func (c *candidateCache) store(channelID string, entry cacheEntry) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries[channelID] = entry
	// Idle channels must not pin memory for the bot's lifetime.
	for id, cached := range c.entries {
		if entry.fetchedAt.Sub(cached.fetchedAt) > 10*c.ttl {
			delete(c.entries, id)
			delete(c.locks, id)
		}
	}
}

func (c *candidateCache) storeLinkedEventStates(channelID string, links linkedEventStates) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if entry, ok := c.entries[channelID]; ok {
		entry.linkedEventStates = links
		c.entries[channelID] = entry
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
	return c.respondWithChoices(session, interaction, botUserID, false, func(candidate candidate, _ linkedEventStates) bool {
		return !candidate.finalized
	})
}

// An unfinished poll is cancelable without any event because canceling deletes the poll itself.
func (c *candidateCache) deleteAutocomplete(session pollSession, interaction *discordgo.Interaction, botUserID string) error {
	executorID := userID(interaction)
	return c.respondWithChoices(session, interaction, botUserID, true, func(candidate candidate, links linkedEventStates) bool {
		if !createdBy(executorID, candidate) {
			return false
		}
		return links == nil || !candidate.finalized || links[candidate.messageID] != noEventLinked
	})
}

func (c *candidateCache) editAutocomplete(session pollSession, interaction *discordgo.Interaction, botUserID string) error {
	executorID := userID(interaction)
	return c.respondWithChoices(session, interaction, botUserID, true, func(candidate candidate, links linkedEventStates) bool {
		if !createdBy(executorID, candidate) {
			return false
		}
		return links == nil || links[candidate.messageID] == scheduledEventLinked
	})
}

func createdBy(executorID string, candidate candidate) bool {
	return executorID != "" && candidate.creatorID == executorID
}

func (c *candidateCache) respondWithChoices(session pollSession, interaction *discordgo.Interaction, botUserID string, withLinkedEvents bool, keep func(candidate, linkedEventStates) bool) error {
	option := slashOption(interaction, messageOptionName)
	if option == nil {
		return respondAutocomplete(session, interaction, nil)
	}
	query := strings.ToLower(strings.TrimSpace(option.StringValue()))

	entry, err := c.lookup(session, interaction.ChannelID, interaction.GuildID, botUserID, withLinkedEvents)
	if err != nil {
		log.Println("Failed to list channel messages for poll autocomplete:", err)
		return respondAutocomplete(session, interaction, nil)
	}

	var choices []*discordgo.ApplicationCommandOptionChoice
	for _, candidate := range entry.candidates {
		if !keep(candidate, entry.linkedEventStates) {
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
