package poll

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/bwmarrin/discordgo"
)

const (
	reminderLeadTime = 24 * time.Hour
	// Reminders and retries after a failure must go out within an hour, so a few checks fit in it.
	reminderCheckInterval = 10 * time.Minute
	// The host clock decides when a reminder is posted but Discord's clock stamps it, so the search
	// for it starts early enough to cover a difference between the two.
	reminderClockTolerance = time.Hour
	// No poll is open for longer, so events of older polls need no lookup at all.
	maxOpenPollAge = (maxDurationDays + 1) * 24 * time.Hour
)

// RunReminders blocks until ctx is done. It must run only once per process, because concurrent
// checks could each find the reminder missing and post it.
func RunReminders(ctx context.Context, session pollSession, guildIDs func() []string, botUserID string) {
	reminders := &pollReminders{session: newReminderSession(ctx, session), botUserID: botUserID, progress: map[reminderKey]*reminderProgress{}}
	for {
		if err := reminders.check(ctx, guildIDs()); err != nil {
			log.Println("Failed to post poll reminders:", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(reminderCheckInterval):
		}
	}
}

type pollReminders struct {
	session   pollSession
	botUserID string
	progress  map[reminderKey]*reminderProgress
}

// An event may link to a poll in another guild, which must not settle that poll for its own guild.
type reminderKey struct {
	guildID string
	ref     pollMessageRef
}

type reminderProgress struct {
	dueAt           time.Time
	channelVerified bool
	searchedThrough string
	// done is set once the reminder is posted or can never be needed.
	done bool
}

func (r *pollReminders) check(ctx context.Context, guildIDs []string) error {
	now := time.Now()
	for key := range r.progress {
		if !mayBeOpen(key.ref, now) {
			delete(r.progress, key)
		}
	}

	var errs []error
	for _, guildID := range guildIDs {
		if ctx.Err() != nil {
			break
		}
		if err := r.checkGuild(ctx, guildID); err != nil {
			errs = append(errs, fmt.Errorf("guild %s: %w", guildID, err))
		}
	}
	return errors.Join(errs...)
}

func (r *pollReminders) checkGuild(ctx context.Context, guildID string) error {
	events, err := r.session.GuildScheduledEvents(guildID, false)
	if err != nil {
		return err
	}

	visited := map[pollMessageRef]bool{}
	var errs []error
	for _, event := range events {
		if !isPendingVotingEvent(event, r.botUserID) {
			continue
		}
		for _, ref := range candidatePollMessageRefs(event, guildID) {
			if visited[ref] || !mayBeOpen(ref, time.Now()) {
				continue
			}
			visited[ref] = true
			if err := r.checkPoll(ctx, guildID, events, ref); err != nil {
				errs = append(errs, fmt.Errorf("poll %s: %w", ref.messageID, err))
			}
		}
	}
	return errors.Join(errs...)
}

func (r *pollReminders) checkPoll(ctx context.Context, guildID string, events []*discordgo.GuildScheduledEvent, ref pollMessageRef) error {
	key := reminderKey{guildID: guildID, ref: ref}
	progress, ok := r.progress[key]
	if !ok {
		progress = &reminderProgress{}
		r.progress[key] = progress
	}
	if progress.done || time.Now().Before(progress.dueAt) {
		return nil
	}

	pollMessage, err := r.fetchRemindablePoll(ref, progress)
	if err != nil || pollMessage == nil {
		return err
	}
	progress.dueAt = pollMessage.Poll.Expiry.Add(-reminderLeadTime)
	if time.Now().Before(progress.dueAt) {
		return nil
	}

	if err := r.verifyChannel(guildID, ref, progress); err != nil || progress.done {
		return err
	}

	linked, err := selectLinkedEvents(r.session, guildID, events, pollMessage, r.botUserID)
	if err != nil {
		return err
	}
	i18n, ok := votingEventI18n(linked, guildID, ref, r.botUserID)
	if !ok {
		return nil
	}

	posted, err := r.findPostedReminder(ref, progress)
	if err != nil {
		return err
	}
	if !posted {
		// The search may have taken long enough for the poll to end or be canceled.
		pollMessage, err = r.fetchRemindablePoll(ref, progress)
		if err != nil || pollMessage == nil {
			return err
		}
		if err := r.post(ctx, ref, i18n, pollMessage.Poll); err != nil {
			return err
		}
	}
	progress.done = true
	return nil
}

func (r *pollReminders) fetchRemindablePoll(ref pollMessageRef, progress *reminderProgress) (*discordgo.Message, error) {
	message, err := r.session.ChannelMessage(ref.channelID, ref.messageID)
	if isUnknownMessageError(err) {
		progress.done = true
		return nil, nil
	}
	if err != nil || message == nil || message.Author == nil {
		return nil, err
	}
	if neverNeedsReminder(message, r.botUserID, time.Now()) {
		progress.done = true
		return nil, nil
	}
	// Discord may leave the expiry out of a response.
	if message.Poll.Expiry == nil {
		return nil, nil
	}
	return message, nil
}

// Unlike isDiscordNotFoundError, a 404 without Discord's error code does not count, because it may
// be temporary while a deleted message is given up for good.
func isUnknownMessageError(err error) bool {
	var restErr *discordgo.RESTError
	return errors.As(err, &restErr) && restErr.Message != nil && restErr.Message.Code == discordgo.ErrCodeUnknownMessage
}

func neverNeedsReminder(message *discordgo.Message, botUserID string, now time.Time) bool {
	if message.Author.ID != botUserID || message.Poll == nil || isFinalized(message.Poll, now) {
		return true
	}
	createdAt, ok := pollMessageCreatedAt(message)
	if !ok || message.Poll.Expiry == nil {
		return false
	}
	// Polls last a whole number of hours, but the two timestamps may be slightly further apart.
	return message.Poll.Expiry.Sub(createdAt).Round(time.Hour) <= reminderLeadTime
}

// The guild ID in an event's link proves nothing, because the event's editors can write any link.
func (r *pollReminders) verifyChannel(guildID string, ref pollMessageRef, progress *reminderProgress) error {
	if progress.channelVerified {
		return nil
	}
	channel, err := r.session.Channel(ref.channelID)
	if err != nil {
		return err
	}
	if channel == nil {
		return errors.New("channel response is empty")
	}
	if channel.GuildID == guildID {
		progress.channelVerified = true
	} else {
		progress.done = true
	}
	return nil
}

func votingEventI18n(events []*discordgo.GuildScheduledEvent, guildID string, ref pollMessageRef, botUserID string) (I18n, bool) {
	for _, event := range events {
		if !isPendingVotingEvent(event, botUserID) || !slices.Contains(candidatePollMessageRefs(event, guildID), ref) {
			continue
		}
		if locale, _, ok := matchVotingPrefix(event.Name); ok {
			return GetI18n(locale), true
		}
	}
	return I18n{}, false
}

// The channel is the only record of a reminder that outlives the process, and the only way to tell
// whether a post whose response was lost went through.
func (r *pollReminders) findPostedReminder(ref pollMessageRef, progress *reminderProgress) (bool, error) {
	if progress.searchedThrough == "" {
		progress.searchedThrough = newerMessageID(ref.messageID, firstMessageIDAt(progress.dueAt.Add(-reminderClockTolerance)))
	}
	for {
		messages, err := r.session.ChannelMessages(ref.channelID, scanLimit, "", progress.searchedThrough, "")
		if err != nil {
			return false, err
		}
		newest := progress.searchedThrough
		for _, message := range messages {
			if message == nil {
				continue
			}
			if isReminderFor(message, ref, r.botUserID) {
				return true, nil
			}
			newest = newerMessageID(newest, message.ID)
		}
		if newest == progress.searchedThrough {
			return false, nil
		}
		progress.searchedThrough = newest
	}
}

func isReminderFor(message *discordgo.Message, ref pollMessageRef, botUserID string) bool {
	return message.Type == discordgo.MessageTypeReply &&
		message.Author != nil && message.Author.ID == botUserID &&
		// A response to a command run on the poll message also refers to it.
		message.InteractionMetadata == nil &&
		message.MessageReference != nil && message.MessageReference.MessageID == ref.messageID
}

type reminderMessage struct {
	*discordgo.MessageSend
	Nonce        string `json:"nonce"`
	EnforceNonce bool   `json:"enforce_nonce"`
}

// post sends the request itself because discordgo's MessageSend has no nonce. Discord returns the
// existing message for a nonce it has just seen, which covers a restart while a post is in flight.
func (r *pollReminders) post(ctx context.Context, ref pollMessageRef, i18n I18n, poll *discordgo.Poll) error {
	ctx, cancel := context.WithDeadline(ctx, *poll.Expiry)
	defer cancel()

	failIfNotExists := true
	message := reminderMessage{
		MessageSend: &discordgo.MessageSend{
			Content:         fmt.Sprintf(i18n.PollReminder, poll.Question.Text, discordTimestamp(*poll.Expiry, "f")),
			AllowedMentions: &discordgo.MessageAllowedMentions{Parse: []discordgo.AllowedMentionType{}},
			Reference: &discordgo.MessageReference{
				ChannelID:       ref.channelID,
				MessageID:       ref.messageID,
				FailIfNotExists: &failIfNotExists,
			},
		},
		Nonce:        ref.messageID,
		EnforceNonce: true,
	}
	endpoint := discordgo.EndpointChannelMessages(ref.channelID)
	_, err := r.session.RequestWithBucketID(http.MethodPost, endpoint, message, endpoint, discordgo.WithContext(ctx))
	return err
}

func mayBeOpen(ref pollMessageRef, now time.Time) bool {
	createdAt, err := discordgo.SnowflakeTimestamp(ref.messageID)
	return err == nil && now.Sub(createdAt) <= maxOpenPollAge
}

func firstMessageIDAt(t time.Time) string {
	const discordEpochMillis = 1420070400000
	return strconv.FormatInt((t.UnixMilli()-discordEpochMillis)<<22, 10)
}

func newerMessageID(a, b string) string {
	if len(a) != len(b) {
		if len(a) > len(b) {
			return a
		}
		return b
	}
	return max(a, b)
}
