package poll

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/bwmarrin/discordgo"
)

// reminderSession keeps a failing or rate-limited request from holding up the other polls' reminders.
//
// By default discordgo resends a request after a server error or a rate limit, which could also post
// a reminder twice or after the poll has ended. Turning that off is not enough for rate limits:
// discordgo still makes the next request in the same bucket sleep until the limit resets, whatever
// its context, so such requests are refused here until then. A limit that only requests made outside
// this session have run into is not known here and can still cause that sleep.
type reminderSession struct {
	pollSession
	ctx          context.Context
	limitedUntil map[string]time.Time
}

func newReminderSession(ctx context.Context, session pollSession) *reminderSession {
	return &reminderSession{pollSession: session, ctx: ctx, limitedUntil: map[string]time.Time{}}
}

func (s *reminderSession) GuildScheduledEvents(guildID string, userCount bool, options ...discordgo.RequestOption) ([]*discordgo.GuildScheduledEvent, error) {
	return attemptOnce(s, discordgo.EndpointGuildScheduledEvents(guildID), options, func(options []discordgo.RequestOption) ([]*discordgo.GuildScheduledEvent, error) {
		return s.pollSession.GuildScheduledEvents(guildID, userCount, options...)
	})
}

func (s *reminderSession) Channel(channelID string, options ...discordgo.RequestOption) (*discordgo.Channel, error) {
	return attemptOnce(s, discordgo.EndpointChannel(channelID), options, func(options []discordgo.RequestOption) (*discordgo.Channel, error) {
		return s.pollSession.Channel(channelID, options...)
	})
}

func (s *reminderSession) ChannelMessage(channelID, messageID string, options ...discordgo.RequestOption) (*discordgo.Message, error) {
	return attemptOnce(s, discordgo.EndpointChannelMessage(channelID, ""), options, func(options []discordgo.RequestOption) (*discordgo.Message, error) {
		return s.pollSession.ChannelMessage(channelID, messageID, options...)
	})
}

func (s *reminderSession) ChannelMessages(channelID string, limit int, beforeID, afterID, aroundID string, options ...discordgo.RequestOption) ([]*discordgo.Message, error) {
	return attemptOnce(s, discordgo.EndpointChannelMessages(channelID), options, func(options []discordgo.RequestOption) ([]*discordgo.Message, error) {
		return s.pollSession.ChannelMessages(channelID, limit, beforeID, afterID, aroundID, options...)
	})
}

func (s *reminderSession) RequestWithBucketID(method, urlStr string, data interface{}, bucketID string, options ...discordgo.RequestOption) ([]byte, error) {
	return attemptOnce(s, bucketID, options, func(options []discordgo.RequestOption) ([]byte, error) {
		return s.pollSession.RequestWithBucketID(method, urlStr, data, bucketID, options...)
	})
}

// The bucket must be the one discordgo uses for the request.
func attemptOnce[T any](s *reminderSession, bucket string, options []discordgo.RequestOption, request func([]discordgo.RequestOption) (T, error)) (T, error) {
	if until, ok := s.limitedUntil[bucket]; ok {
		if time.Now().Before(until) {
			var none T
			return none, fmt.Errorf("rate limited until %s: %s", until.Format(time.RFC3339), bucket)
		}
		delete(s.limitedUntil, bucket)
	}

	response, err := request(append([]discordgo.RequestOption{
		discordgo.WithContext(s.ctx),
		discordgo.WithRestRetries(0),
		discordgo.WithRetryOnRatelimit(false),
	}, options...))
	var limited *discordgo.RateLimitError
	if errors.As(err, &limited) {
		s.limitedUntil[bucket] = time.Now().Add(limited.RetryAfter)
	}
	return response, err
}
