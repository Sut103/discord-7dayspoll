package poll

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"slices"
	"strconv"

	"github.com/bwmarrin/discordgo"
)

// Discord's per-request maximum for the voters of an answer.
const votersPageLimit = 100

var errIncompleteVoters = errors.New("voters response is incomplete")

func fetchVoters(ctx context.Context, session pollSession, pollMessage *discordgo.Message) ([]*discordgo.User, error) {
	if len(pollMessage.Poll.Answers) == 0 {
		return nil, errors.New("poll has no answers")
	}
	var voters []*discordgo.User
	seen := map[string]bool{}
	for _, answer := range pollMessage.Poll.Answers {
		answerVoters, err := fetchAnswerVoters(ctx, session, pollMessage, answer.AnswerID)
		if err != nil {
			return nil, fmt.Errorf("answer %d: %w", answer.AnswerID, err)
		}
		for _, voter := range answerVoters {
			if !seen[voter.ID] {
				seen[voter.ID] = true
				voters = append(voters, voter)
			}
		}
	}
	return voters, nil
}

// Discord does not document that only the last page can be short, so only an empty one ends the list.
func fetchAnswerVoters(ctx context.Context, session pollSession, pollMessage *discordgo.Message, answerID int) ([]*discordgo.User, error) {
	var voters []*discordgo.User
	afterID := ""
	for {
		page, err := fetchVotersPage(ctx, session, pollMessage, answerID, afterID)
		if err != nil {
			return nil, err
		}
		if len(page) == 0 {
			return voters, nil
		}
		lastID := page[len(page)-1].ID
		if lastID == afterID {
			return nil, errIncompleteVoters
		}
		voters = append(voters, page...)
		afterID = lastID
	}
}

// fetchVotersPage sends the request itself because discordgo's PollAnswerVoters cannot ask for more
// than the first 25 voters.
func fetchVotersPage(ctx context.Context, session pollSession, pollMessage *discordgo.Message, answerID int, afterID string) ([]*discordgo.User, error) {
	endpoint := discordgo.EndpointPollAnswerVoters(pollMessage.ChannelID, pollMessage.ID, answerID)
	query := url.Values{"limit": {strconv.Itoa(votersPageLimit)}}
	if afterID != "" {
		query.Set("after", afterID)
	}
	body, err := waitUntilDone(ctx, func() ([]byte, error) {
		return session.RequestWithBucketID(http.MethodGet, endpoint+"?"+query.Encode(), nil, endpoint, discordgo.WithContext(ctx))
	})
	if err != nil {
		return nil, withoutRequestURL(err)
	}

	var page struct {
		Users []*discordgo.User `json:"users"`
	}
	if err := json.Unmarshal(body, &page); err != nil {
		return nil, fmt.Errorf("decode voters response: %w", err)
	}
	unreadable := func(user *discordgo.User) bool { return user == nil || user.ID == "" }
	if page.Users == nil || slices.ContainsFunc(page.Users, unreadable) {
		return nil, errIncompleteVoters
	}
	return page.Users, nil
}

// The names are sorted because the order of the votes would hint at who chose which answer.
func voterNames(ctx context.Context, session pollSession, guildID string, voters []*discordgo.User) []string {
	names := make([]string, 0, len(voters))
	failures := 0
	for _, voter := range voters {
		member, err := fetchMember(ctx, session, guildID, voter.ID)
		if err != nil && !isDiscordNotFoundError(err, discordgo.ErrCodeUnknownMember) {
			failures++
		}
		if err == nil && member.Nick != "" {
			names = append(names, member.Nick)
		} else {
			names = append(names, voter.DisplayName())
		}
	}
	if failures > 0 {
		log.Printf("Failed to fetch %d of %d voters' guild members; their account names are shown instead\n", failures, len(voters))
	}
	slices.Sort(names)
	return names
}

// fetchMember sends the request itself because discordgo's GuildMember panics on a body it cannot
// decode into a member.
func fetchMember(ctx context.Context, session pollSession, guildID, userID string) (*discordgo.Member, error) {
	body, err := waitUntilDone(ctx, func() ([]byte, error) {
		return session.RequestWithBucketID(http.MethodGet, discordgo.EndpointGuildMember(guildID, userID), nil, discordgo.EndpointGuildMember(guildID, ""), discordgo.WithContext(ctx))
	})
	if err != nil {
		return nil, err
	}
	var member *discordgo.Member
	if err := json.Unmarshal(body, &member); err != nil {
		return nil, fmt.Errorf("decode member response: %w", err)
	}
	if member == nil {
		return nil, errors.New("member response is null")
	}
	return member, nil
}

// waitUntilDone gives up on a request once ctx is done, which the request alone would not do because
// discordgo sleeps through rate limits regardless of its context.
func waitUntilDone[T any](ctx context.Context, request func() (T, error)) (T, error) {
	type result struct {
		value T
		err   error
	}
	var none T
	if err := ctx.Err(); err != nil {
		return none, err
	}
	results := make(chan result, 1)
	go func() {
		value, err := request()
		results <- result{value, err}
	}()
	select {
	case r := <-results:
		return r.value, r.err
	case <-ctx.Done():
		return none, ctx.Err()
	}
}

// Request URLs carry voter IDs and interaction tokens, which must not reach the log.
func withoutRequestURL(err error) error {
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		return urlErr.Err
	}
	return err
}
