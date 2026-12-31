package poll

import (
	"errors"
	"log"
	"net/http"
	"regexp"
	"slices"
	"time"

	"github.com/bwmarrin/discordgo"
)

const voiceChannelAccess = discordgo.PermissionViewChannel | discordgo.PermissionVoiceConnect

// Discord leaves a timed-out member only able to view channels and read their history.
const timedOutPermissions = discordgo.PermissionViewChannel | discordgo.PermissionReadMessageHistory

// A modal submission carries whatever the client sends, so only a snowflake is used in a request path.
var channelIDPattern = regexp.MustCompile(`^` + snowflakeDigits + `$`)

type voiceAccess int

const (
	voiceAccessGranted voiceAccess = iota
	voiceAccessChannelUnavailable
	voiceAccessInvokerDenied
	voiceAccessBotDenied
	voiceAccessFailed
)

func checkVoiceAccess(session pollSession, guildID, channelID string, invoker *discordgo.Member, botUserID string, now time.Time) voiceAccess {
	channel, guild, access := checkInvokerVoiceAccess(session, guildID, channelID, invoker, now)
	if access != voiceAccessGranted {
		return access
	}
	bot, err := session.GuildMember(guildID, botUserID)
	if err != nil || bot == nil {
		log.Println("Failed to fetch the bot's guild member:", err)
		return voiceAccessFailed
	}
	if !canJoinVoice(guild, channel, botUserID, bot, now) {
		return voiceAccessBotDenied
	}
	return voiceAccessGranted
}

// The invoker is checked before the channel type so that a channel they cannot view is reported the
// same way as one that does not exist.
func checkInvokerVoiceAccess(session pollSession, guildID, channelID string, invoker *discordgo.Member, now time.Time, options ...discordgo.RequestOption) (*discordgo.Channel, *discordgo.Guild, voiceAccess) {
	if !channelIDPattern.MatchString(channelID) {
		return nil, nil, voiceAccessChannelUnavailable
	}
	channel, err := session.Channel(channelID, options...)
	if err != nil {
		if isDiscordAccessError(err) {
			return nil, nil, voiceAccessChannelUnavailable
		}
		log.Println("Failed to fetch the voice channel:", err)
		return nil, nil, voiceAccessFailed
	}
	if channel == nil || channel.GuildID != guildID {
		return nil, nil, voiceAccessChannelUnavailable
	}
	guild, err := session.Guild(guildID, options...)
	if err != nil || guild == nil {
		log.Println("Failed to fetch the guild for voice channel permissions:", err)
		return nil, nil, voiceAccessFailed
	}
	if invoker == nil || invoker.User == nil || !canJoinVoice(guild, channel, invoker.User.ID, invoker, now) {
		return nil, nil, voiceAccessInvokerDenied
	}
	if channel.Type != discordgo.ChannelTypeGuildVoice {
		return nil, nil, voiceAccessChannelUnavailable
	}
	return channel, guild, voiceAccessGranted
}

func canJoinVoice(guild *discordgo.Guild, channel *discordgo.Channel, userID string, member *discordgo.Member, now time.Time) bool {
	return channelPermissions(guild, channel, userID, member, now)&voiceChannelAccess == voiceChannelAccess
}

// Interaction payloads decoded by discordgo drop the invoker's resolved channel permissions, so they
// are computed here from the guild's roles and the channel's overwrites.
func channelPermissions(guild *discordgo.Guild, channel *discordgo.Channel, userID string, member *discordgo.Member, now time.Time) int64 {
	if userID == guild.OwnerID {
		return discordgo.PermissionAll
	}

	var permissions int64
	for _, role := range guild.Roles {
		if role.ID == guild.ID || slices.Contains(member.Roles, role.ID) {
			permissions |= role.Permissions
		}
	}
	if permissions&discordgo.PermissionAdministrator != 0 {
		return discordgo.PermissionAll
	}

	var roleAllow, roleDeny int64
	var everyoneOverwrite, memberOverwrite *discordgo.PermissionOverwrite
	for _, overwrite := range channel.PermissionOverwrites {
		switch {
		case overwrite.ID == guild.ID:
			everyoneOverwrite = overwrite
		case overwrite.Type == discordgo.PermissionOverwriteTypeRole && slices.Contains(member.Roles, overwrite.ID):
			roleAllow |= overwrite.Allow
			roleDeny |= overwrite.Deny
		case overwrite.Type == discordgo.PermissionOverwriteTypeMember && overwrite.ID == userID:
			memberOverwrite = overwrite
		}
	}
	if everyoneOverwrite != nil {
		permissions = permissions&^everyoneOverwrite.Deny | everyoneOverwrite.Allow
	}
	permissions = permissions&^roleDeny | roleAllow
	if memberOverwrite != nil {
		permissions = permissions&^memberOverwrite.Deny | memberOverwrite.Allow
	}

	if member.CommunicationDisabledUntil != nil && member.CommunicationDisabledUntil.After(now) {
		permissions &= timedOutPermissions
	}
	return permissions
}

func isDiscordAccessError(err error) bool {
	var restErr *discordgo.RESTError
	if !errors.As(err, &restErr) || restErr.Response == nil {
		return false
	}
	return restErr.Response.StatusCode == http.StatusNotFound || restErr.Response.StatusCode == http.StatusForbidden
}

// The reasons a form's notice lists must not reveal a channel the invoker cannot view, so there a kept
// channel that is gone reads the same as one they cannot view.
func voiceAccessRejection(access voiceAccess, kept, fromForm bool, i18n I18n) string {
	switch access {
	case voiceAccessGranted:
		return ""
	case voiceAccessFailed:
		return i18n.PollEditFailed
	case voiceAccessBotDenied:
		return i18n.PollEditBotVoicePermission
	case voiceAccessInvokerDenied:
		if kept {
			return i18n.PollEditVoiceChannelNoAccess
		}
		return i18n.PollEditVoiceChannelUnavailable
	default:
		switch {
		case kept && fromForm:
			return i18n.PollEditVoiceChannelNoAccess
		case kept:
			return i18n.PollEditBotVoicePermission
		}
		return i18n.PollEditVoiceChannelUnavailable
	}
}
