package poll

import (
	"7dayspoll/schedule"
	"errors"
	"fmt"
	"log"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/bwmarrin/discordgo"
)

const (
	createModalCustomID  = "poll-create"
	createTitleField     = "title"
	createStartDateField = "start-date"
	createDaysField      = "days"
	createDurationField  = "duration"
	createTimeField      = "time"
	createTimeSeparator  = "-"
	// Surrounding spaces are trimmed before validation, so the form leaves room for them.
	createFieldPadding = 10
	// Discord does not document whether it counts code points or UTF-16 units, and a question
	// of pollQuestionMaxLength code points can take twice as many UTF-16 units.
	createTitleMaxLength     = 2*pollQuestionMaxLength + createFieldPadding
	createDateMaxLength      = dateFieldMaxLength + createFieldPadding
	createNumberMaxLength    = len("32") + createFieldPadding
	createTimeRangeMaxLength = len("HH:MM-HH:MM") + createFieldPadding
)

var (
	createDatePattern   = regexp.MustCompile(`^[0-9]{2}/[0-9]{2}$`)
	createNumberPattern = regexp.MustCompile(`^[0-9]+$`)
)

func createMessageCommand() *discordgo.ApplicationCommand {
	return &discordgo.ApplicationCommand{
		Type: discordgo.MessageApplicationCommand,
		Name: "Create Poll",
		NameLocalizations: &map[discordgo.Locale]string{
			discordgo.Japanese: "投票を作成",
		},
	}
}

// The target message is deliberately ignored: the form opens the same way from any message,
// without fetching anything, so that it always fits in Discord's 3-second response window.
func runCreateCommand(session pollSession, request commandRequest) error {
	if rejected, err := rejectOutsideGuild(session, request.interaction, request.i18n); rejected {
		return err
	}
	return session.InteractionRespond(request.interaction, createModalResponse(request.i18n, createModalCustomID, nil))
}

func createModalResponse(i18n I18n, customID string, values map[string]string) *discordgo.InteractionResponse {
	return &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseModal,
		Data: &discordgo.InteractionResponseData{
			CustomID:   customID,
			Title:      i18n.PollCreateModalTitle,
			Components: createModalInputs(i18n, values),
		},
	}
}

var createFieldMaxLengths = map[string]int{
	createTitleField:     createTitleMaxLength,
	createStartDateField: createDateMaxLength,
	createDaysField:      createNumberMaxLength,
	createDurationField:  createNumberMaxLength,
	createTimeField:      createTimeRangeMaxLength,
}

func createModalInputs(i18n I18n, values map[string]string) []discordgo.MessageComponent {
	text := func(field, label, description, placeholder string) discordgo.MessageComponent {
		return discordgo.Label{
			Label:       label,
			Description: description,
			Component: discordgo.TextInput{
				CustomID:    field,
				Style:       discordgo.TextInputShort,
				Placeholder: placeholder,
				Value:       values[field],
				Required:    new(bool),
				MaxLength:   createFieldMaxLengths[field],
			},
		}
	}
	return []discordgo.MessageComponent{
		text(createTitleField, i18n.PollCreateTitleLabel, i18n.PollCreateTitleDescription, i18n.PollCreateTitlePlaceholder),
		text(createStartDateField, i18n.PollCreateDateLabel, i18n.PollCreateDateDescription, i18n.PollCreateDatePlaceholder),
		text(createDaysField, i18n.PollCreateDaysLabel, i18n.PollCreateDaysDescription, i18n.PollCreateDaysPlaceholder),
		text(createDurationField, i18n.PollCreateDurationLabel, i18n.PollCreateDurationDescription, i18n.PollCreateDurationPlaceholder),
		text(createTimeField, i18n.PollCreateTimeLabel, i18n.PollCreateTimeDescription, i18n.PollCreateTimePlaceholder),
	}
}

// A form reopened from a retry notice carries a nonce so Discord never refills it from an earlier one.
func IsCreateModal(customID string) bool {
	return customID == createModalCustomID || strings.HasPrefix(customID, createModalCustomID+":")
}

func HandleCreateModal(session pollSession, interaction *discordgo.Interaction) error {
	return handleCreateModal(session, interaction, time.Now())
}

func handleCreateModal(session pollSession, interaction *discordgo.Interaction, now time.Time) error {
	i18n := GetI18n(interaction.Locale)
	if rejected, err := rejectOutsideGuild(session, interaction, i18n); rejected {
		return err
	}
	timezone, err := GetTimeZone(interaction.Locale)
	if err != nil {
		log.Println("Failed to load the time zone for the Create Poll form:", err)
		return err
	}
	submitted := map[string]string{}
	collectModalInputs(submitted, interaction.ModalSubmitData().Components)
	spec, rejections := parseCreateForm(submitted, i18n, now.In(timezone))
	if len(rejections) > 0 {
		return rejectCreateForm(session, interaction, rejections, submitted, i18n)
	}
	posted, err := createPoll(session, interaction, i18n, spec, now)
	if err != nil {
		return err
	}
	if !posted {
		offerCreateFormAgain(session, interaction, submitted, i18n)
		return nil
	}
	if interaction.Message != nil {
		retireNoticeMessage(session, interaction, i18n.PollFormNoticeSubmitted, createRetryButtonID, i18n)
	}
	return nil
}

// The form takes any text, so an invalid field is rejected rather than corrected to keep a
// mistyped poll from being posted.
func parseCreateForm(submitted map[string]string, i18n I18n, now time.Time) (pollSpec, []string) {
	spec := pollSpec{title: i18n.DefaultTitle, numDays: defaultNumDays, durationDays: defaultDurationDays}
	var rejections []string
	reject := func(message string) { rejections = append(rejections, message) }

	if title := strings.TrimSpace(submitted[createTitleField]); utf8.RuneCountInString(title) > pollQuestionMaxLength {
		reject(fmt.Sprintf(i18n.PollCreateTitleInvalid, pollQuestionMaxLength))
	} else if title != "" {
		spec.title = title
	}

	var validStart bool
	if spec.start, validStart = parseCreateStartDate(submitted[createStartDateField], now); !validStart {
		reject(i18n.PollCreateDateInvalid)
	}

	if days, ok := parseCreateNumber(submitted[createDaysField], minNumDays, maxNumDays, defaultNumDays); ok {
		spec.numDays = days
	} else {
		reject(i18n.PollCreateDaysInvalid)
	}
	if duration, ok := parseCreateNumber(submitted[createDurationField], minDurationDays, maxDurationDays, defaultDurationDays); ok {
		spec.durationDays = duration
	} else {
		reject(i18n.PollCreateDurationInvalid)
	}

	startTime, endTime, ok := splitCreateTimeRange(submitted[createTimeField])
	if !ok {
		reject(i18n.PollCreateTimeInvalidFormat)
		return spec, rejections
	}
	start, end, err := schedule.ResolveEventWindow(schedule.FinalCandidateDay(spec.start, spec.numDays), startTime, endTime)
	switch {
	case errors.Is(err, schedule.ErrScheduleEndsBeforeStart):
		reject(i18n.PollCreateTimeInvalidRange)
	case err != nil:
		reject(i18n.PollCreateTimeInvalidFormat)
	default:
		spec.scheduledStart, spec.eventEnd = start, end
	}
	return spec, rejections
}

// An invalid value still yields today so that the form can validate its other fields against a
// real date. A leap day that would roll over into March is rejected instead of moving silently to
// another date.
func parseCreateStartDate(value string, now time.Time) (time.Time, bool) {
	today := schedule.Midnight(now)
	value = strings.TrimSpace(value)
	if value == "" {
		return today, true
	}
	if !createDatePattern.MatchString(value) {
		return today, false
	}
	date, err := schedule.ParseUpcomingDate(value, now)
	if err != nil || date.Format("01/02") != value {
		return today, false
	}
	return date, true
}

func parseCreateNumber(value string, minimum, maximum, fallback int) (int, bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return fallback, true
	}
	if !createNumberPattern.MatchString(value) {
		return 0, false
	}
	number, err := strconv.Atoi(value)
	if err != nil || number < minimum || number > maximum {
		return 0, false
	}
	return number, true
}

func splitCreateTimeRange(value string) (startTime, endTime string, ok bool) {
	value = strings.TrimSpace(value)
	if value == "" {
		return "", "", true
	}
	if strings.Count(value, createTimeSeparator) != 1 {
		return "", "", false
	}
	startTime, endTime, _ = strings.Cut(value, createTimeSeparator)
	startTime, endTime = strings.TrimSpace(startTime), strings.TrimSpace(endTime)
	if startTime == "" && endTime == "" {
		return "", "", false
	}
	return startTime, endTime, true
}
