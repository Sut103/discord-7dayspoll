package poll

import (
	"crypto/rand"
	"encoding/hex"
	"log"
	"regexp"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"
)

// Every form's retry button starts with this prefix and then its form's kind, so the buttons of
// different forms, and the Cancel Event confirmation buttons, are never mistaken for one another.
const formRetryCustomIDPrefix = "poll-retry:"

const (
	discordContentMaxLength          = 2000
	discordEmbedTitleMaxLength       = 256
	discordEmbedDescriptionMaxLength = 4096
	discordEmbedFieldNameMaxLength   = 256
	discordEmbedFieldValueMaxLength  = 1024
	discordEmbedFieldsMaxCount       = 25
	discordEmbedsMaxCount            = 10
	discordEmbedsTotalMaxLength      = 6000
	discordButtonLabelMaxLength      = 80
	discordCustomIDMaxLength         = 100
)

var channelMentionPattern = regexp.MustCompile(`^<#(` + snowflakeDigits + `)>$`)

// A slot fixes where a form field's submitted value sits in the notice, so the value is found again
// whatever language the notice was shown in.
type noticeSlot struct {
	id string
	// A long value gets an embed of its own, whose description holds far more than a field.
	long    bool
	channel bool
}

type formNotice struct {
	intro       string
	reasons     []string
	slots       []noticeSlot
	labels      map[string]string
	values      map[string]string
	buttonID    string
	buttonLabel string
	i18n        I18n
}

type noticeMessage struct {
	content    string
	embeds     []*discordgo.MessageEmbed
	components []discordgo.MessageComponent
}

func (n formNotice) render() (noticeMessage, bool) {
	lines := []string{n.intro}
	for _, reason := range n.reasons {
		lines = append(lines, "- "+reason)
	}
	lines = append(lines, n.i18n.PollFormRetryHint)

	list := &discordgo.MessageEmbed{Title: n.i18n.PollFormValuesHeading}
	embeds := []*discordgo.MessageEmbed{list}
	for _, slot := range n.slots {
		value := encodeNoticeValue(slot, n.values[slot.id], n.i18n)
		if slot.long {
			embeds = append(embeds, &discordgo.MessageEmbed{Title: n.labels[slot.id], Description: value})
			continue
		}
		list.Fields = append(list.Fields, &discordgo.MessageEmbedField{Name: n.labels[slot.id], Value: value, Inline: true})
	}

	message := noticeMessage{
		content:    strings.Join(lines, "\n"),
		embeds:     embeds,
		components: retryButtonRow(n.buttonLabel, n.buttonID, false),
	}
	return message, message.withinDiscordLimits(n.buttonLabel, n.buttonID)
}

func (m noticeMessage) webhookEdit() *discordgo.WebhookEdit {
	return &discordgo.WebhookEdit{
		Content:         &m.content,
		Embeds:          &m.embeds,
		Components:      &m.components,
		AllowedMentions: &discordgo.MessageAllowedMentions{},
	}
}

func (m noticeMessage) ephemeralFollowup() *discordgo.WebhookParams {
	components := m.components
	if components == nil {
		components = []discordgo.MessageComponent{}
	}
	return &discordgo.WebhookParams{
		Content:         m.content,
		Embeds:          m.embeds,
		Components:      components,
		Flags:           discordgo.MessageFlagsEphemeral,
		AllowedMentions: &discordgo.MessageAllowedMentions{},
	}
}

func (m noticeMessage) ephemeralResponse() *discordgo.InteractionResponse {
	return &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Content:         m.content,
			Embeds:          m.embeds,
			Components:      m.components,
			Flags:           discordgo.MessageFlagsEphemeral,
			AllowedMentions: &discordgo.MessageAllowedMentions{},
		},
	}
}

// The submitted values stay listed in the retired notice; only its button stops working.
func retiredNotice(content, retryID string, i18n I18n) *discordgo.WebhookEdit {
	components := []discordgo.MessageComponent{}
	if retryID != "" {
		components = retryButtonRow(i18n.PollFormRetryButton, retryID, true)
	}
	return &discordgo.WebhookEdit{Content: &content, Components: &components}
}

// Only for an interaction whose response updates the notice the form was reopened from.
func retireNotice(session pollSession, interaction *discordgo.Interaction, content, retryID string, i18n I18n) {
	if _, err := session.InteractionResponseEdit(interaction, retiredNotice(content, retryID, i18n)); err != nil {
		log.Println("Failed to retire the form retry notice:", err)
	}
}

// Discord does not document whether an interaction answered with a message of its own may still edit
// the notice its form was reopened from, so a failure is only logged.
func retireNoticeMessage(session pollSession, interaction *discordgo.Interaction, content, retryID string, i18n I18n) {
	if _, err := session.FollowupMessageEdit(interaction, interaction.Message.ID, retiredNotice(content, retryID, i18n)); err != nil {
		log.Println("Failed to retire the form retry notice:", err)
	}
}

func retryButtonRow(label, customID string, disabled bool) []discordgo.MessageComponent {
	return []discordgo.MessageComponent{
		discordgo.ActionsRow{
			Components: []discordgo.MessageComponent{
				discordgo.Button{Label: label, Style: discordgo.PrimaryButton, CustomID: customID, Disabled: disabled},
			},
		},
	}
}

// Discord does not document whether every limit counts code points or UTF-16 units, so the larger
// UTF-16 count is kept within each of them.
func (m noticeMessage) withinDiscordLimits(buttonLabel, buttonID string) bool {
	if utf16Length(m.content) > discordContentMaxLength || len(m.embeds) > discordEmbedsMaxCount {
		return false
	}
	if utf16Length(buttonLabel) > discordButtonLabelMaxLength || len(buttonID) > discordCustomIDMaxLength {
		return false
	}
	total := 0
	for _, embed := range m.embeds {
		if utf16Length(embed.Title) > discordEmbedTitleMaxLength || utf16Length(embed.Description) > discordEmbedDescriptionMaxLength {
			return false
		}
		if len(embed.Fields) > discordEmbedFieldsMaxCount {
			return false
		}
		total += utf16Length(embed.Title) + utf16Length(embed.Description)
		for _, field := range embed.Fields {
			if field.Name == "" || utf16Length(field.Name) > discordEmbedFieldNameMaxLength || utf16Length(field.Value) > discordEmbedFieldValueMaxLength {
				return false
			}
			total += utf16Length(field.Name) + utf16Length(field.Value)
		}
	}
	return total <= discordEmbedsTotalMaxLength
}

// Discord trims embed text and rejects an empty field, so a value is trimmed first and an empty one
// is shown as a placeholder that escaped input can never equal.
func encodeNoticeValue(slot noticeSlot, value string, i18n I18n) string {
	value = strings.TrimSpace(value)
	if slot.channel {
		if !channelIDPattern.MatchString(value) {
			return emptyNoticeValue(i18n)
		}
		return "<#" + value + ">"
	}
	if value == "" {
		return emptyNoticeValue(i18n)
	}
	return escapeMarkdown(value)
}

func emptyNoticeValue(i18n I18n) string {
	return "*" + i18n.PollFormEmptyValue + "*"
}

// Escaping every ASCII punctuation mark shows the input as typed, never as formatting or a mention,
// and leaves an unescaped mark only in the placeholder, so decoding can tell the two apart.
func escapeMarkdown(value string) string {
	var escaped strings.Builder
	for _, r := range value {
		if isASCIIPunctuation(r) {
			escaped.WriteByte('\\')
		}
		escaped.WriteRune(r)
	}
	return escaped.String()
}

func unescapeMarkdown(value string) (string, bool) {
	var raw strings.Builder
	escaping := false
	for _, r := range value {
		switch {
		case escaping:
			if !isASCIIPunctuation(r) {
				return "", false
			}
			raw.WriteRune(r)
			escaping = false
		case r == '\\':
			escaping = true
		case isASCIIPunctuation(r):
			return "", false
		default:
			raw.WriteRune(r)
		}
	}
	return raw.String(), !escaping
}

func isASCIIPunctuation(r rune) bool {
	return r < 0x80 && strings.ContainsRune("!\"#$%&'()*+,-./:;<=>?@[\\]^_`{|}~", r)
}

// The placeholder of every language is accepted, since the language may change between showing the
// notice and pressing its button.
func decodeNoticeValue(slot noticeSlot, value string) (string, bool) {
	value = strings.TrimSpace(value)
	for _, i18n := range i18nByLocale {
		if value == emptyNoticeValue(i18n) {
			return "", true
		}
	}
	if slot.channel {
		match := channelMentionPattern.FindStringSubmatch(value)
		if match == nil {
			return "", false
		}
		return match[1], true
	}
	return unescapeMarkdown(value)
}

func restoreNoticeValues(message *discordgo.Message, slots []noticeSlot) (map[string]string, bool) {
	if message == nil || len(message.Embeds) == 0 || message.Embeds[0] == nil {
		return nil, false
	}
	var short, long []noticeSlot
	for _, slot := range slots {
		if slot.long {
			long = append(long, slot)
		} else {
			short = append(short, slot)
		}
	}
	fields := message.Embeds[0].Fields
	if len(fields) != len(short) || len(message.Embeds) != 1+len(long) {
		return nil, false
	}

	values := map[string]string{}
	restore := func(slot noticeSlot, encoded string) bool {
		value, ok := decodeNoticeValue(slot, encoded)
		values[slot.id] = value
		return ok
	}
	for i, slot := range short {
		if fields[i] == nil || !restore(slot, fields[i].Value) {
			return nil, false
		}
	}
	for i, slot := range long {
		embed := message.Embeds[1+i]
		if embed == nil || !restore(slot, embed.Description) {
			return nil, false
		}
	}
	return values, true
}

// Discord may fill a form from an earlier one with the same ID, which would hide the restored values.
func reopenedFormNonce() string {
	nonce := make([]byte, 4)
	_, _ = rand.Read(nonce)
	return hex.EncodeToString(nonce)
}

func IsFormRetryButton(customID string) bool {
	return strings.HasPrefix(customID, formRetryCustomIDPrefix)
}

func HandleFormRetryButton(session pollSession, interaction *discordgo.Interaction) error {
	return handleFormRetryButton(session, interaction, time.Now().Add(shownVoiceChannelTimeBudget))
}

func handleFormRetryButton(session pollSession, interaction *discordgo.Interaction, voiceCheckDeadline time.Time) error {
	rest, _ := strings.CutPrefix(interaction.MessageComponentData().CustomID, formRetryCustomIDPrefix)
	if key, ok := strings.CutPrefix(rest, editRetryKind); ok {
		return reopenEditForm(session, interaction, key, voiceCheckDeadline)
	}
	if version, ok := strings.CutPrefix(rest, createRetryKind); ok {
		return reopenCreateForm(session, interaction, version)
	}
	return respondEphemeral(session, interaction, GetI18n(interaction.Locale).PollFormRestoreFailed)
}
