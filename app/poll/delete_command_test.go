package poll

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"
)

const (
	testGuildID           = "333333333333333333"
	testPollInteractionID = "444444444444444444"
	testEventID           = "555555555555555555"
	testLinkMessageID     = "666666666666666666"
)

func newDeletablePollMessage() *discordgo.Message {
	message := newPollMessage()
	message.Author = &discordgo.User{ID: testBotUserID}
	message.InteractionMetadata.ID = testPollInteractionID
	return message
}

func userOnlyInteraction(id string) *discordgo.Interaction {
	interaction := newCreatorInteraction()
	interaction.Member = nil
	interaction.User = &discordgo.User{ID: id}
	return interaction
}

func inGuild(interaction *discordgo.Interaction) *discordgo.Interaction {
	interaction.GuildID = testGuildID
	return interaction
}

func withDeleteMessageCommandData(interaction *discordgo.Interaction, message *discordgo.Message) *discordgo.Interaction {
	interaction = withMessageCommandData(interaction, message)
	data := interaction.Data.(discordgo.ApplicationCommandInteractionData)
	data.Name = "Cancel Event"
	interaction.Data = data
	return interaction
}

func withDeleteSlashCommandData(interaction *discordgo.Interaction, messageOption string) *discordgo.Interaction {
	interaction = withSlashCommandData(interaction, messageOption)
	data := interaction.Data.(discordgo.ApplicationCommandInteractionData)
	data.Name = "poll-cancel"
	interaction.Data = data
	return interaction
}

func withButtonData(interaction *discordgo.Interaction, customID string) *discordgo.Interaction {
	interaction.Type = discordgo.InteractionMessageComponent
	interaction.Data = discordgo.MessageComponentInteractionData{
		CustomID:      customID,
		ComponentType: discordgo.ButtonComponent,
	}
	return interaction
}

func buttonsOf(t *testing.T, components []discordgo.MessageComponent) []discordgo.Button {
	t.Helper()
	var buttons []discordgo.Button
	for _, component := range components {
		row, ok := component.(discordgo.ActionsRow)
		if !ok {
			t.Fatalf("component %T is not an ActionsRow", component)
		}
		for _, inner := range row.Components {
			button, ok := inner.(discordgo.Button)
			if !ok {
				t.Fatalf("component %T is not a Button", inner)
			}
			buttons = append(buttons, button)
		}
	}
	return buttons
}

func assertDeleteButtons(t *testing.T, components []discordgo.MessageComponent, wantDisabled bool) {
	t.Helper()
	assertDeleteButtonsWithIDs(t, components, []string{
		"poll-delete:confirm:" + testPollMessageID,
		"poll-delete:cancel:" + testPollMessageID,
	}, wantDisabled)
}

func assertEventDeleteButtons(t *testing.T, components []discordgo.MessageComponent, wantDisabled bool) {
	t.Helper()
	assertDeleteButtonsWithIDs(t, components, []string{
		"poll-delete:event:confirm:" + testPollMessageID,
		"poll-delete:event:cancel:" + testPollMessageID,
	}, wantDisabled)
}

func assertDeleteButtonsWithIDs(t *testing.T, components []discordgo.MessageComponent, wantIDs []string, wantDisabled bool) {
	t.Helper()
	buttons := buttonsOf(t, components)
	if len(buttons) != len(wantIDs) {
		t.Fatalf("got %d buttons, want %d", len(buttons), len(wantIDs))
	}
	for i, button := range buttons {
		if button.CustomID != wantIDs[i] {
			t.Errorf("button[%d].CustomID = %q, want %q", i, button.CustomID, wantIDs[i])
		}
		if button.Label == "" {
			t.Errorf("button[%d] has no label", i)
		}
		if button.Disabled != wantDisabled {
			t.Errorf("button[%d].Disabled = %v, want %v", i, button.Disabled, wantDisabled)
		}
	}
	if buttons[0].Style != discordgo.DangerButton {
		t.Errorf("confirm button style = %v, want %v", buttons[0].Style, discordgo.DangerButton)
	}
}

func assertConfirmationShown(t *testing.T, fake *fakePollSession) {
	t.Helper()
	response := fake.interactionRespondArg
	if response == nil || response.Data == nil {
		t.Fatalf("no interaction response was sent")
	}
	if response.Type != discordgo.InteractionResponseChannelMessageWithSource {
		t.Errorf("response type = %v, want %v", response.Type, discordgo.InteractionResponseChannelMessageWithSource)
	}
	if response.Data.Flags&discordgo.MessageFlagsEphemeral == 0 {
		t.Error("confirmation is not ephemeral")
	}
	if !strings.Contains(response.Data.Content, "予定調整") {
		t.Errorf("content = %q, want it to name the poll %q", response.Data.Content, "予定調整")
	}
	assertDeleteButtons(t, response.Data.Components, false)
}

func assertEphemeralRejection(t *testing.T, fake *fakePollSession, want string) {
	t.Helper()
	if got := respondedContent(t, fake); got != want {
		t.Errorf("content = %q, want %q", got, want)
	}
	if fake.interactionRespondArg.Type != discordgo.InteractionResponseChannelMessageWithSource {
		t.Errorf("response type = %v, want %v", fake.interactionRespondArg.Type, discordgo.InteractionResponseChannelMessageWithSource)
	}
	if fake.interactionRespondArg.Data.Flags&discordgo.MessageFlagsEphemeral == 0 {
		t.Error("rejection is not ephemeral")
	}
	if len(fake.interactionRespondArg.Data.Components) != 0 {
		t.Error("rejection must not offer delete buttons")
	}
}

func assertEventConfirmationShown(t *testing.T, fake *fakePollSession, i18n I18n) {
	t.Helper()
	assertDeferredEphemeral(t, fake)
	want := fmt.Sprintf(i18n.PollEventDeleteConfirm, "予定調整")
	if i18n.PollEventDeleteConfirm == "" {
		t.Fatalf("PollEventDeleteConfirm is empty")
	}
	if got := editedContent(t, fake); got != want {
		t.Errorf("edited content = %q, want %q", got, want)
	}
	if fake.interactionResponseEditData.Components == nil {
		t.Fatalf("edited confirmation has no buttons")
	}
	assertEventDeleteButtons(t, *fake.interactionResponseEditData.Components, false)
}

func assertDeferredDeleteRejection(t *testing.T, fake *fakePollSession, want string) {
	t.Helper()
	assertDeferredEphemeral(t, fake)
	if want == "" {
		t.Fatalf("expected rejection text is empty")
	}
	if got := editedContent(t, fake); got != want {
		t.Errorf("edited content = %q, want %q", got, want)
	}
	if fake.interactionResponseEditData.Components != nil && len(*fake.interactionResponseEditData.Components) != 0 {
		t.Error("rejection must not offer delete buttons")
	}
}

func TestDeleteMessageCommand(t *testing.T) {
	command := DeleteMessageCommand()

	if command.Type != discordgo.MessageApplicationCommand {
		t.Errorf("Type = %v, want %v", command.Type, discordgo.MessageApplicationCommand)
	}
	if command.Name != "Cancel Event" {
		t.Errorf("Name = %q, want %q", command.Name, "Cancel Event")
	}
	if len([]rune(command.Name)) > 32 {
		t.Errorf("Name %q exceeds Discord's 32-character limit", command.Name)
	}
	if command.NameLocalizations == nil {
		t.Fatalf("NameLocalizations is nil, want a Japanese name")
	}
	ja := (*command.NameLocalizations)[discordgo.Japanese]
	if ja != "イベントを中止" {
		t.Errorf("Japanese name = %q, want %q", ja, "イベントを中止")
	}
	if len([]rune(ja)) > 32 {
		t.Errorf("Japanese name %q exceeds Discord's 32-character limit", ja)
	}
}

func TestDeleteSlashCommand(t *testing.T) {
	command := DeleteSlashCommand()

	if command.Type != discordgo.ChatApplicationCommand {
		t.Errorf("Type = %v, want %v", command.Type, discordgo.ChatApplicationCommand)
	}
	if command.Name != "poll-cancel" {
		t.Errorf("Name = %q, want %q", command.Name, "poll-cancel")
	}
	if command.Description == "" {
		t.Error("Description is empty")
	}
	if len(command.Options) != 1 {
		t.Fatalf("len(Options) = %d, want 1", len(command.Options))
	}
	option := command.Options[0]
	if option.Name != "message" {
		t.Errorf("option name = %q, want %q", option.Name, "message")
	}
	if option.Description == "" {
		t.Error("option Description is empty")
	}
	if option.Type != discordgo.ApplicationCommandOptionString {
		t.Errorf("option type = %v, want %v", option.Type, discordgo.ApplicationCommandOptionString)
	}
	if !option.Required {
		t.Error("option Required = false, want true")
	}
	if !option.Autocomplete {
		t.Error("option Autocomplete = false, want true")
	}
}

func TestDeleteFromMessage_ShowsConfirmation(t *testing.T) {
	fake := &fakePollSession{}
	interaction := withDeleteMessageCommandData(inGuild(newCreatorInteraction()), newDeletablePollMessage())

	if err := DeleteFromMessage(fake, interaction, testBotUserID); err != nil {
		t.Fatalf("DeleteFromMessage returned unexpected error: %v", err)
	}

	wantCalls := []string{"InteractionRespond"}
	if !reflect.DeepEqual(fake.calls, wantCalls) {
		t.Fatalf("calls = %v, want %v (nothing may be deleted before confirmation)", fake.calls, wantCalls)
	}
	assertConfirmationShown(t, fake)
}

func TestDeleteFromMessage_UnresolvedTarget(t *testing.T) {
	i18n := GetI18n(discordgo.EnglishUS)

	for _, interaction := range []*discordgo.Interaction{
		withDeleteMessageCommandData(newCreatorInteraction(), nil),
		withDeleteMessageCommandData(newBystanderInteraction(), nil),
	} {
		fake := &fakePollSession{}
		if err := DeleteFromMessage(fake, interaction, testBotUserID); err != nil {
			t.Fatalf("DeleteFromMessage returned unexpected error: %v", err)
		}
		wantCalls := []string{"InteractionRespond"}
		if !reflect.DeepEqual(fake.calls, wantCalls) {
			t.Fatalf("calls = %v, want %v", fake.calls, wantCalls)
		}
		assertEphemeralRejection(t, fake, i18n.PollTargetNotFound)
	}
}

func TestDeleteFromSlash_ShowsConfirmation(t *testing.T) {
	fake := &fakePollSession{channelMessageResult: newDeletablePollMessage()}
	interaction := withDeleteSlashCommandData(inGuild(newCreatorInteraction()), testPollMessageID)

	if err := DeleteFromSlash(fake, interaction, testBotUserID); err != nil {
		t.Fatalf("DeleteFromSlash returned unexpected error: %v", err)
	}

	wantCalls := []string{"ChannelMessage", "InteractionRespond"}
	if !reflect.DeepEqual(fake.calls, wantCalls) {
		t.Fatalf("calls = %v, want %v", fake.calls, wantCalls)
	}
	if fake.channelMessageChannelID != testPollChannelID || fake.channelMessageMessageID != testPollMessageID {
		t.Errorf("ChannelMessage(%q, %q), want (%q, %q)", fake.channelMessageChannelID, fake.channelMessageMessageID, testPollChannelID, testPollMessageID)
	}
	assertConfirmationShown(t, fake)
}

func TestDeleteFromSlash_AcceptsMessageLink(t *testing.T) {
	fake := &fakePollSession{channelMessageResult: newDeletablePollMessage()}
	link := "https://discord.com/channels/" + testGuildID + "/" + testPollChannelID + "/" + testPollMessageID
	interaction := withDeleteSlashCommandData(inGuild(newCreatorInteraction()), link)

	if err := DeleteFromSlash(fake, interaction, testBotUserID); err != nil {
		t.Fatalf("DeleteFromSlash returned unexpected error: %v", err)
	}

	if fake.channelMessageMessageID != testPollMessageID {
		t.Errorf("ChannelMessage messageID = %q, want %q", fake.channelMessageMessageID, testPollMessageID)
	}
	assertConfirmationShown(t, fake)
}

func TestDeleteFromSlash_InvalidMessage(t *testing.T) {
	i18n := GetI18n(discordgo.EnglishUS)

	tests := []struct {
		name  string
		input string
	}{
		{"not a message reference at all", "yesterday's poll"},
		{"a link pointing at another channel", "https://discord.com/channels/999999999999999999/333333333333333333/" + testPollMessageID},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := &fakePollSession{}
			interaction := withDeleteSlashCommandData(newCreatorInteraction(), tt.input)

			if err := DeleteFromSlash(fake, interaction, testBotUserID); err != nil {
				t.Fatalf("DeleteFromSlash returned unexpected error: %v", err)
			}

			wantCalls := []string{"InteractionRespond"}
			if !reflect.DeepEqual(fake.calls, wantCalls) {
				t.Fatalf("calls = %v, want %v", fake.calls, wantCalls)
			}
			assertEphemeralRejection(t, fake, i18n.PollInvalidMessage)
		})
	}
}

func TestDeleteFromSlash_MissingOption(t *testing.T) {
	fake := &fakePollSession{}
	i18n := GetI18n(discordgo.EnglishUS)
	interaction := newCreatorInteraction()
	interaction.Data = discordgo.ApplicationCommandInteractionData{
		Name:        "poll-cancel",
		CommandType: discordgo.ChatApplicationCommand,
	}

	if err := DeleteFromSlash(fake, interaction, testBotUserID); err != nil {
		t.Fatalf("DeleteFromSlash returned unexpected error: %v", err)
	}

	wantCalls := []string{"InteractionRespond"}
	if !reflect.DeepEqual(fake.calls, wantCalls) {
		t.Fatalf("calls = %v, want %v", fake.calls, wantCalls)
	}
	assertEphemeralRejection(t, fake, i18n.PollInvalidMessage)
}

func TestDeleteFromSlash_TargetNotFound(t *testing.T) {
	i18n := GetI18n(discordgo.EnglishUS)

	for name, fake := range map[string]*fakePollSession{
		"fetch error":               {channelMessageErr: errors.New("not found")},
		"nil message without error": {},
	} {
		t.Run(name, func(t *testing.T) {
			interaction := withDeleteSlashCommandData(newCreatorInteraction(), testPollMessageID)
			if err := DeleteFromSlash(fake, interaction, testBotUserID); err != nil {
				t.Fatalf("DeleteFromSlash returned unexpected error: %v", err)
			}
			wantCalls := []string{"ChannelMessage", "InteractionRespond"}
			if !reflect.DeepEqual(fake.calls, wantCalls) {
				t.Fatalf("calls = %v, want %v", fake.calls, wantCalls)
			}
			assertEphemeralRejection(t, fake, i18n.PollTargetNotFound)
		})
	}
}

func TestDeleteFromMessage_Rejections(t *testing.T) {
	i18n := GetI18n(discordgo.EnglishUS)

	withoutPoll := func() *discordgo.Message {
		message := newDeletablePollMessage()
		message.Poll = nil
		return message
	}
	ended := func() *discordgo.Message {
		message := newDeletablePollMessage()
		message.Poll.Results = &discordgo.PollResults{Finalized: true}
		return message
	}
	byAnotherApp := func() *discordgo.Message {
		message := newDeletablePollMessage()
		message.Author = &discordgo.User{ID: "another-app"}
		return message
	}
	withoutMetadata := func() *discordgo.Message {
		message := newDeletablePollMessage()
		message.InteractionMetadata = nil
		return message
	}

	tests := []struct {
		name        string
		interaction *discordgo.Interaction
		message     *discordgo.Message
		want        string
	}{
		{"a bystander", newBystanderInteraction(), newDeletablePollMessage(), i18n.PollDeleteNoPermission},
		{"an invoker identified only by User", userOnlyInteraction(testCreatorID), newDeletablePollMessage(), i18n.PollDeleteNoPermission},
		{"Manage Messages does not stand in for the creator", newModeratorInteraction(), newDeletablePollMessage(), i18n.PollDeleteNoPermission},
		{"a bystander learns nothing about a message without a poll", newBystanderInteraction(), withoutPoll(), i18n.PollDeleteNoPermission},
		{"a bystander learns nothing about an ended poll", newBystanderInteraction(), ended(), i18n.PollDeleteNoPermission},
		{"Manage Messages does not stand in for the creator on an ended poll", newModeratorInteraction(), ended(), i18n.PollDeleteNoPermission},
		{"another application's message names its own invoker", newCreatorInteraction(), byAnotherApp(), i18n.PollDeleteNoPermission},
		{"a message not created through an interaction", newCreatorInteraction(), withoutMetadata(), i18n.PollDeleteNoPermission},
		{"the creator on a message without a poll", newCreatorInteraction(), withoutPoll(), i18n.PollNotFound},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := &fakePollSession{}
			interaction := withDeleteMessageCommandData(inGuild(tt.interaction), tt.message)

			if err := DeleteFromMessage(fake, interaction, testBotUserID); err != nil {
				t.Fatalf("DeleteFromMessage returned unexpected error: %v", err)
			}

			wantCalls := []string{"InteractionRespond"}
			if !reflect.DeepEqual(fake.calls, wantCalls) {
				t.Fatalf("calls = %v, want %v", fake.calls, wantCalls)
			}
			assertEphemeralRejection(t, fake, tt.want)
		})
	}
}

func TestIsDeleteButton(t *testing.T) {
	tests := []struct {
		customID string
		want     bool
	}{
		{"poll-delete:confirm:" + testPollMessageID, true},
		{"poll-delete:cancel:" + testPollMessageID, true},
		{"poll-delete:event:confirm:" + testPollMessageID, true},
		{"poll-delete:event:cancel:" + testPollMessageID, true},
		{"poll-end:confirm:" + testPollMessageID, false},
		{"", false},
	}
	for _, tt := range tests {
		if got := IsDeleteButton(tt.customID); got != tt.want {
			t.Errorf("IsDeleteButton(%q) = %v, want %v", tt.customID, got, tt.want)
		}
	}
}

func newConfirmSession() *fakePollSession {
	return &fakePollSession{
		channelMessageResult: newDeletablePollMessage(),
		guildScheduledEventsResult: []*discordgo.GuildScheduledEvent{
			{
				ID:             testEventID,
				CreatorID:      testBotUserID,
				EntityMetadata: discordgo.GuildScheduledEventEntityMetadata{Location: buildMessageURL(testGuildID, testPollChannelID, testPollMessageID)},
			},
		},
		channelMessagesResult: []*discordgo.Message{
			{
				ID:                  testLinkMessageID,
				ChannelID:           testPollChannelID,
				Author:              &discordgo.User{ID: testBotUserID},
				Content:             buildEventURL(testGuildID, testEventID),
				InteractionMetadata: &discordgo.MessageInteractionMetadata{ID: testPollInteractionID},
			},
		},
	}
}

func TestHandleDeleteButton_ConfirmDeletesEverything(t *testing.T) {
	fake := newConfirmSession()
	i18n := GetI18n(discordgo.EnglishUS)
	interaction := withButtonData(inGuild(newCreatorInteraction()), "poll-delete:confirm:"+testPollMessageID)

	if err := HandleDeleteButton(fake, interaction, testBotUserID); err != nil {
		t.Fatalf("HandleDeleteButton returned unexpected error: %v", err)
	}

	wantCalls := []string{
		"ChannelMessage", "InteractionRespond",
		"ChannelMessageDelete", "GuildScheduledEvents", "GuildScheduledEventDelete",
		"ChannelMessages", "ChannelMessageDelete",
		"InteractionResponseEdit",
	}
	if !reflect.DeepEqual(fake.calls, wantCalls) {
		t.Fatalf("calls = %v, want %v", fake.calls, wantCalls)
	}
	if fake.channelMessageChannelID != testPollChannelID || fake.channelMessageMessageID != testPollMessageID {
		t.Errorf("ChannelMessage(%q, %q), want (%q, %q)", fake.channelMessageChannelID, fake.channelMessageMessageID, testPollChannelID, testPollMessageID)
	}
	response := fake.interactionRespondArg
	if response.Type != discordgo.InteractionResponseUpdateMessage {
		t.Errorf("response type = %v, want %v", response.Type, discordgo.InteractionResponseUpdateMessage)
	}
	if response.Data == nil {
		t.Fatal("response has no data")
	}
	if want := fmt.Sprintf(i18n.PollDeleteConfirm, "予定調整"); response.Data.Content != want {
		t.Errorf("response content = %q, want the confirmation text %q", response.Data.Content, want)
	}
	assertDeleteButtons(t, response.Data.Components, true)
	wantDeleted := []string{testPollChannelID + "/" + testPollMessageID, testPollChannelID + "/" + testLinkMessageID}
	if !reflect.DeepEqual(fake.channelMessageDeleteDeleted, wantDeleted) {
		t.Errorf("deleted messages = %v, want %v", fake.channelMessageDeleteDeleted, wantDeleted)
	}
	if want := []string{testGuildID + "/" + testEventID}; !reflect.DeepEqual(fake.guildScheduledEventDeleted, want) {
		t.Errorf("deleted events = %v, want %v", fake.guildScheduledEventDeleted, want)
	}
	if got := editedContent(t, fake); got != i18n.PollDeleteSuccess {
		t.Errorf("content = %q, want %q", got, i18n.PollDeleteSuccess)
	}
	if fake.interactionResponseEditData.Components == nil {
		t.Fatal("confirmation buttons were left active")
	}
	assertDeleteButtons(t, *fake.interactionResponseEditData.Components, true)
}

func TestHandleDeleteButton_ConfirmByNonCreator(t *testing.T) {
	i18n := GetI18n(discordgo.EnglishUS)

	for _, customID := range []string{
		"poll-delete:confirm:" + testPollMessageID,
		"poll-delete:event:confirm:" + testPollMessageID,
	} {
		for name, who := range map[string]func() *discordgo.Interaction{
			"bystander": newBystanderInteraction,
			"moderator": newModeratorInteraction,
		} {
			t.Run(customID+"/"+name, func(t *testing.T) {
				fake := newConfirmSession()
				if strings.Contains(customID, ":event:") {
					fake.channelMessageResult = endedDeletablePollMessage()
				}
				interaction := withButtonData(inGuild(who()), customID)

				if err := HandleDeleteButton(fake, interaction, testBotUserID); err != nil {
					t.Fatalf("HandleDeleteButton returned unexpected error: %v", err)
				}

				wantCalls := []string{"ChannelMessage", "InteractionRespond"}
				if !reflect.DeepEqual(fake.calls, wantCalls) {
					t.Fatalf("calls = %v, want %v (the confirmation must stay untouched)", fake.calls, wantCalls)
				}
				assertEphemeralRejection(t, fake, i18n.PollDeleteNoPermission)
			})
		}
	}
}

func TestHandleDeleteButton_ConfirmRechecksPollState(t *testing.T) {
	i18n := GetI18n(discordgo.EnglishUS)

	ended := endedDeletablePollMessage()
	past := fixedNow.Add(-time.Second)
	expired := newDeletablePollMessage()
	expired.Poll.Expiry = &past
	withoutPoll := newDeletablePollMessage()
	withoutPoll.Poll = nil

	tests := []struct {
		name     string
		customID string
		message  *discordgo.Message
		want     string
	}{
		{"ended after pre-end confirmation was shown", "poll-delete:confirm:" + testPollMessageID, ended, i18n.PollAlreadyEnded},
		{"expired after pre-end confirmation was shown", "poll-delete:confirm:" + testPollMessageID, expired, i18n.PollAlreadyEnded},
		{"poll gone after pre-end confirmation", "poll-delete:confirm:" + testPollMessageID, withoutPoll, i18n.PollNotFound},
		{"poll still running on event confirmation", "poll-delete:event:confirm:" + testPollMessageID, newDeletablePollMessage(), i18n.PollTargetNotFound},
		{"poll gone after event confirmation", "poll-delete:event:confirm:" + testPollMessageID, withoutPoll, i18n.PollNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := newConfirmSession()
			fake.channelMessageResult = tt.message
			interaction := withButtonData(inGuild(newCreatorInteraction()), tt.customID)

			if err := handleDeleteButton(fake, interaction, testBotUserID, fixedNow); err != nil {
				t.Fatalf("handleDeleteButton returned unexpected error: %v", err)
			}

			wantCalls := []string{"ChannelMessage", "InteractionRespond"}
			if !reflect.DeepEqual(fake.calls, wantCalls) {
				t.Fatalf("calls = %v, want %v", fake.calls, wantCalls)
			}
			assertEphemeralRejection(t, fake, tt.want)
			if len(fake.channelMessageDeleteDeleted) != 0 || len(fake.guildScheduledEventDeleted) != 0 {
				t.Errorf("deleted messages=%v events=%v, want nothing deleted", fake.channelMessageDeleteDeleted, fake.guildScheduledEventDeleted)
			}
		})
	}
}

func TestHandleDeleteButton_ConfirmTargetNotFound(t *testing.T) {
	i18n := GetI18n(discordgo.EnglishUS)
	fake := &fakePollSession{channelMessageErr: errors.New("unknown message")}
	interaction := withButtonData(inGuild(newCreatorInteraction()), "poll-delete:confirm:"+testPollMessageID)

	if err := HandleDeleteButton(fake, interaction, testBotUserID); err != nil {
		t.Fatalf("HandleDeleteButton returned unexpected error: %v", err)
	}

	wantCalls := []string{"ChannelMessage", "InteractionRespond"}
	if !reflect.DeepEqual(fake.calls, wantCalls) {
		t.Fatalf("calls = %v, want %v", fake.calls, wantCalls)
	}
	assertEphemeralRejection(t, fake, i18n.PollTargetNotFound)
}

func TestHandleDeleteButton_ConfirmPollDeleteFails(t *testing.T) {
	fake := newConfirmSession()
	fake.channelMessageDeleteErrs = map[string]error{testPollMessageID: errors.New("missing permissions")}
	i18n := GetI18n(discordgo.EnglishUS)
	interaction := withButtonData(inGuild(newCreatorInteraction()), "poll-delete:confirm:"+testPollMessageID)

	if err := HandleDeleteButton(fake, interaction, testBotUserID); err != nil {
		t.Fatalf("HandleDeleteButton returned unexpected error: %v", err)
	}

	wantCalls := []string{"ChannelMessage", "InteractionRespond", "ChannelMessageDelete", "InteractionResponseEdit"}
	if !reflect.DeepEqual(fake.calls, wantCalls) {
		t.Fatalf("calls = %v, want %v (the event and link must survive a failed poll deletion)", fake.calls, wantCalls)
	}
	if got := editedContent(t, fake); got != i18n.PollDeleteFailed {
		t.Errorf("content = %q, want %q", got, i18n.PollDeleteFailed)
	}
}

func TestHandleDeleteButton_ConfirmRespondError(t *testing.T) {
	wantErr := errors.New("respond failed")
	fake := newConfirmSession()
	fake.interactionRespondErr = wantErr
	interaction := withButtonData(inGuild(newCreatorInteraction()), "poll-delete:confirm:"+testPollMessageID)

	err := HandleDeleteButton(fake, interaction, testBotUserID)
	if !errors.Is(err, wantErr) {
		t.Fatalf("err = %v, want %v", err, wantErr)
	}

	wantCalls := []string{"ChannelMessage", "InteractionRespond"}
	if !reflect.DeepEqual(fake.calls, wantCalls) {
		t.Fatalf("calls = %v, want %v (a failed response must not delete anything)", fake.calls, wantCalls)
	}
}

func TestHandleDeleteButton_Cancel(t *testing.T) {
	i18n := GetI18n(discordgo.EnglishUS)

	for name, interaction := range map[string]*discordgo.Interaction{
		"creator":   newCreatorInteraction(),
		"bystander": newBystanderInteraction(),
	} {
		t.Run(name, func(t *testing.T) {
			fake := newConfirmSession()
			interaction := withButtonData(inGuild(interaction), "poll-delete:cancel:"+testPollMessageID)

			if err := HandleDeleteButton(fake, interaction, testBotUserID); err != nil {
				t.Fatalf("HandleDeleteButton returned unexpected error: %v", err)
			}

			wantCalls := []string{"InteractionRespond"}
			if !reflect.DeepEqual(fake.calls, wantCalls) {
				t.Fatalf("calls = %v, want %v (cancel must not touch the poll)", fake.calls, wantCalls)
			}
			response := fake.interactionRespondArg
			if response.Type != discordgo.InteractionResponseUpdateMessage {
				t.Errorf("response type = %v, want %v", response.Type, discordgo.InteractionResponseUpdateMessage)
			}
			if response.Data == nil {
				t.Fatal("cancel response has no data")
			}
			if response.Data.Content != i18n.PollDeleteCanceled {
				t.Errorf("content = %q, want %q", response.Data.Content, i18n.PollDeleteCanceled)
			}
			assertDeleteButtons(t, response.Data.Components, true)
		})
	}
}

func TestHandleDeleteButton_MalformedCustomID(t *testing.T) {
	i18n := GetI18n(discordgo.EnglishUS)

	for _, customID := range []string{
		"poll-delete:unknown:" + testPollMessageID,
		"poll-delete:confirm:not-a-snowflake",
		"poll-delete:confirm",
		"poll-delete:",
		"poll-delete:event:unknown:" + testPollMessageID,
		"poll-delete:event:confirm:not-a-snowflake",
		"poll-delete:event:confirm",
		"poll-delete:event:",
		"poll-delete:event:event:confirm:" + testPollMessageID,
	} {
		t.Run(customID, func(t *testing.T) {
			fake := newConfirmSession()
			interaction := withButtonData(inGuild(newCreatorInteraction()), customID)

			if err := HandleDeleteButton(fake, interaction, testBotUserID); err != nil {
				t.Fatalf("HandleDeleteButton returned unexpected error: %v", err)
			}

			wantCalls := []string{"InteractionRespond"}
			if !reflect.DeepEqual(fake.calls, wantCalls) {
				t.Fatalf("calls = %v, want %v", fake.calls, wantCalls)
			}
			assertEphemeralRejection(t, fake, i18n.PollTargetNotFound)
		})
	}
}

func TestDeleteFromMessage_ExpiryBoundary(t *testing.T) {
	i18n := GetI18n(discordgo.EnglishUS)
	past := fixedNow.Add(-time.Second)
	exact := fixedNow

	t.Run("passed Expiry shows event deletion confirmation", func(t *testing.T) {
		message := newDeletablePollMessage()
		message.Poll.Expiry = &past
		fake := newConfirmSession()
		interaction := withDeleteMessageCommandData(inGuild(newCreatorInteraction()), message)

		if err := deleteFromMessage(fake, interaction, testBotUserID, fixedNow); err != nil {
			t.Fatalf("deleteFromMessage returned unexpected error: %v", err)
		}

		wantCalls := []string{"InteractionRespond", "GuildScheduledEvents", "InteractionResponseEdit"}
		if !reflect.DeepEqual(fake.calls, wantCalls) {
			t.Fatalf("calls = %v, want %v", fake.calls, wantCalls)
		}
		assertEventConfirmationShown(t, fake, i18n)
	})

	t.Run("Expiry equal to now shows poll deletion confirmation", func(t *testing.T) {
		message := newDeletablePollMessage()
		message.Poll.Expiry = &exact
		fake := newConfirmSession()
		interaction := withDeleteMessageCommandData(inGuild(newCreatorInteraction()), message)

		if err := deleteFromMessage(fake, interaction, testBotUserID, fixedNow); err != nil {
			t.Fatalf("deleteFromMessage returned unexpected error: %v", err)
		}

		wantCalls := []string{"InteractionRespond"}
		if !reflect.DeepEqual(fake.calls, wantCalls) {
			t.Fatalf("calls = %v, want %v", fake.calls, wantCalls)
		}
		assertConfirmationShown(t, fake)
	})
}

func TestDeleteFromMessage_EndedPollShowsEventConfirmation(t *testing.T) {
	for _, locale := range []discordgo.Locale{discordgo.EnglishUS, discordgo.Japanese} {
		t.Run(string(locale), func(t *testing.T) {
			fake := newConfirmSession()
			i18n := GetI18n(locale)
			creator := inGuild(newCreatorInteraction())
			creator.Locale = locale
			interaction := withDeleteMessageCommandData(creator, endedDeletablePollMessage())

			if err := deleteFromMessage(fake, interaction, testBotUserID, fixedNow); err != nil {
				t.Fatalf("deleteFromMessage returned unexpected error: %v", err)
			}

			wantCalls := []string{"InteractionRespond", "GuildScheduledEvents", "InteractionResponseEdit"}
			if !reflect.DeepEqual(fake.calls, wantCalls) {
				t.Fatalf("calls = %v, want %v (nothing may be deleted before confirmation)", fake.calls, wantCalls)
			}
			assertEventConfirmationShown(t, fake, i18n)
		})
	}
}

func TestDeleteFromSlash_EndedPollShowsEventConfirmation(t *testing.T) {
	fake := newConfirmSession()
	fake.channelMessageResult = endedDeletablePollMessage()
	i18n := GetI18n(discordgo.EnglishUS)
	interaction := withDeleteSlashCommandData(inGuild(newCreatorInteraction()), testPollMessageID)

	if err := deleteFromSlash(fake, interaction, testBotUserID, fixedNow); err != nil {
		t.Fatalf("deleteFromSlash returned unexpected error: %v", err)
	}

	wantCalls := []string{"ChannelMessage", "InteractionRespond", "GuildScheduledEvents", "InteractionResponseEdit"}
	if !reflect.DeepEqual(fake.calls, wantCalls) {
		t.Fatalf("calls = %v, want %v", fake.calls, wantCalls)
	}
	assertEventConfirmationShown(t, fake, i18n)
}

func TestDeleteFromSlash_EndedPollRejectsNonCreator(t *testing.T) {
	i18n := GetI18n(discordgo.EnglishUS)

	for name, who := range map[string]func() *discordgo.Interaction{
		"bystander": newBystanderInteraction,
		"moderator": newModeratorInteraction,
	} {
		t.Run(name, func(t *testing.T) {
			fake := newConfirmSession()
			fake.channelMessageResult = endedDeletablePollMessage()
			interaction := withDeleteSlashCommandData(inGuild(who()), testPollMessageID)

			if err := deleteFromSlash(fake, interaction, testBotUserID, fixedNow); err != nil {
				t.Fatalf("deleteFromSlash returned unexpected error: %v", err)
			}

			wantCalls := []string{"ChannelMessage", "InteractionRespond"}
			if !reflect.DeepEqual(fake.calls, wantCalls) {
				t.Fatalf("calls = %v, want %v", fake.calls, wantCalls)
			}
			assertEphemeralRejection(t, fake, i18n.PollDeleteNoPermission)
		})
	}
}

func TestDeleteFromMessage_EndedPollWithoutLinkedEvent(t *testing.T) {
	i18n := GetI18n(discordgo.EnglishUS)
	fake := newConfirmSession()
	fake.guildScheduledEventsResult = nil
	interaction := withDeleteMessageCommandData(inGuild(newCreatorInteraction()), endedDeletablePollMessage())

	if err := deleteFromMessage(fake, interaction, testBotUserID, fixedNow); err != nil {
		t.Fatalf("deleteFromMessage returned unexpected error: %v", err)
	}

	wantCalls := []string{"InteractionRespond", "GuildScheduledEvents", "InteractionResponseEdit"}
	if !reflect.DeepEqual(fake.calls, wantCalls) {
		t.Fatalf("calls = %v, want %v", fake.calls, wantCalls)
	}
	assertDeferredDeleteRejection(t, fake, i18n.PollDeleteEventNotFound)
	if len(fake.channelMessageDeleteDeleted) != 0 || len(fake.guildScheduledEventDeleted) != 0 {
		t.Errorf("deleted messages=%v events=%v, want nothing deleted", fake.channelMessageDeleteDeleted, fake.guildScheduledEventDeleted)
	}
}

func TestDeleteFromSlash_EndedPollWithoutLinkedEvent(t *testing.T) {
	i18n := GetI18n(discordgo.EnglishUS)
	fake := newConfirmSession()
	fake.channelMessageResult = endedDeletablePollMessage()
	fake.guildScheduledEventsResult = nil
	interaction := withDeleteSlashCommandData(inGuild(newCreatorInteraction()), testPollMessageID)

	if err := deleteFromSlash(fake, interaction, testBotUserID, fixedNow); err != nil {
		t.Fatalf("deleteFromSlash returned unexpected error: %v", err)
	}

	wantCalls := []string{"ChannelMessage", "InteractionRespond", "GuildScheduledEvents", "InteractionResponseEdit"}
	if !reflect.DeepEqual(fake.calls, wantCalls) {
		t.Fatalf("calls = %v, want %v", fake.calls, wantCalls)
	}
	assertDeferredDeleteRejection(t, fake, i18n.PollDeleteEventNotFound)
	if len(fake.channelMessageDeleteDeleted) != 0 || len(fake.guildScheduledEventDeleted) != 0 {
		t.Errorf("deleted messages=%v events=%v, want nothing deleted", fake.channelMessageDeleteDeleted, fake.guildScheduledEventDeleted)
	}
}

func TestDeleteFromMessage_EndedPollEventFetchFails(t *testing.T) {
	for _, locale := range []discordgo.Locale{discordgo.EnglishUS, discordgo.Japanese} {
		t.Run(string(locale), func(t *testing.T) {
			i18n := GetI18n(locale)
			fake := newConfirmSession()
			fake.guildScheduledEventsErr = errors.New("events unavailable")
			creator := inGuild(newCreatorInteraction())
			creator.Locale = locale
			interaction := withDeleteMessageCommandData(creator, endedDeletablePollMessage())

			if err := deleteFromMessage(fake, interaction, testBotUserID, fixedNow); err != nil {
				t.Fatalf("deleteFromMessage returned unexpected error: %v", err)
			}

			wantCalls := []string{"InteractionRespond", "GuildScheduledEvents", "InteractionResponseEdit"}
			if !reflect.DeepEqual(fake.calls, wantCalls) {
				t.Fatalf("calls = %v, want %v", fake.calls, wantCalls)
			}
			assertDeferredDeleteRejection(t, fake, i18n.PollDeleteEventFetchFailed)
			if len(fake.channelMessageDeleteDeleted) != 0 || len(fake.guildScheduledEventDeleted) != 0 {
				t.Errorf("deleted messages=%v events=%v, want nothing deleted", fake.channelMessageDeleteDeleted, fake.guildScheduledEventDeleted)
			}
		})
	}
}

func TestDeleteFromSlash_EndedPollEventFetchFails(t *testing.T) {
	for _, locale := range []discordgo.Locale{discordgo.EnglishUS, discordgo.Japanese} {
		t.Run(string(locale), func(t *testing.T) {
			i18n := GetI18n(locale)
			fake := newConfirmSession()
			fake.channelMessageResult = endedDeletablePollMessage()
			fake.guildScheduledEventsErr = errors.New("events unavailable")
			creator := inGuild(newCreatorInteraction())
			creator.Locale = locale
			interaction := withDeleteSlashCommandData(creator, testPollMessageID)

			if err := deleteFromSlash(fake, interaction, testBotUserID, fixedNow); err != nil {
				t.Fatalf("deleteFromSlash returned unexpected error: %v", err)
			}

			wantCalls := []string{"ChannelMessage", "InteractionRespond", "GuildScheduledEvents", "InteractionResponseEdit"}
			if !reflect.DeepEqual(fake.calls, wantCalls) {
				t.Fatalf("calls = %v, want %v", fake.calls, wantCalls)
			}
			assertDeferredDeleteRejection(t, fake, i18n.PollDeleteEventFetchFailed)
			if len(fake.channelMessageDeleteDeleted) != 0 || len(fake.guildScheduledEventDeleted) != 0 {
				t.Errorf("deleted messages=%v events=%v, want nothing deleted", fake.channelMessageDeleteDeleted, fake.guildScheduledEventDeleted)
			}
		})
	}
}

func TestDeleteFromMessage_EndedPollDeferError(t *testing.T) {
	wantErr := errors.New("defer failed")
	fake := newConfirmSession()
	fake.interactionRespondErr = wantErr
	interaction := withDeleteMessageCommandData(inGuild(newCreatorInteraction()), endedDeletablePollMessage())

	err := deleteFromMessage(fake, interaction, testBotUserID, fixedNow)
	if !errors.Is(err, wantErr) {
		t.Fatalf("err = %v, want %v", err, wantErr)
	}

	wantCalls := []string{"InteractionRespond"}
	if !reflect.DeepEqual(fake.calls, wantCalls) {
		t.Fatalf("calls = %v, want %v", fake.calls, wantCalls)
	}
}

func TestHandleDeleteButton_EventConfirmDeletesEventAndLinkInEveryStatus(t *testing.T) {
	statuses := []struct {
		name   string
		status discordgo.GuildScheduledEventStatus
		locale discordgo.Locale
	}{
		{"scheduled en-US", discordgo.GuildScheduledEventStatusScheduled, discordgo.EnglishUS},
		{"active en-US", discordgo.GuildScheduledEventStatusActive, discordgo.EnglishUS},
		{"completed en-US", discordgo.GuildScheduledEventStatusCompleted, discordgo.EnglishUS},
		{"canceled ja", discordgo.GuildScheduledEventStatusCanceled, discordgo.Japanese},
	}

	for _, tt := range statuses {
		t.Run(tt.name, func(t *testing.T) {
			fake := newConfirmSession()
			fake.channelMessageResult = endedDeletablePollMessage()
			fake.guildScheduledEventsResult[0].Status = tt.status
			resultMessage := newPollResultMessage()
			resultMessage.Author = &discordgo.User{ID: testBotUserID}
			resultMessage.InteractionMetadata = sameInteraction()
			fake.channelMessagesResult = append(fake.channelMessagesResult, fake.channelMessageResult, resultMessage)

			i18n := GetI18n(tt.locale)
			creator := inGuild(newCreatorInteraction())
			creator.Locale = tt.locale
			interaction := withButtonData(creator, "poll-delete:event:confirm:"+testPollMessageID)

			if err := handleDeleteButton(fake, interaction, testBotUserID, fixedNow); err != nil {
				t.Fatalf("handleDeleteButton returned unexpected error: %v", err)
			}

			wantCalls := []string{
				"ChannelMessage", "InteractionRespond",
				"GuildScheduledEvents", "GuildScheduledEventDelete",
				"ChannelMessages", "ChannelMessageDelete",
				"InteractionResponseEdit",
			}
			if !reflect.DeepEqual(fake.calls, wantCalls) {
				t.Fatalf("calls = %v, want %v", fake.calls, wantCalls)
			}
			response := fake.interactionRespondArg
			if response.Type != discordgo.InteractionResponseUpdateMessage {
				t.Errorf("response type = %v, want %v", response.Type, discordgo.InteractionResponseUpdateMessage)
			}
			if want := fmt.Sprintf(i18n.PollEventDeleteConfirm, "予定調整"); response.Data == nil || response.Data.Content != want {
				t.Errorf("response content = %q, want %q", respondedContent(t, fake), want)
			}
			assertEventDeleteButtons(t, response.Data.Components, true)

			wantDeletedMsgs := []string{testPollChannelID + "/" + testLinkMessageID}
			if !reflect.DeepEqual(fake.channelMessageDeleteDeleted, wantDeletedMsgs) {
				t.Errorf("deleted messages = %v, want only event link %v", fake.channelMessageDeleteDeleted, wantDeletedMsgs)
			}
			if want := []string{testGuildID + "/" + testEventID}; !reflect.DeepEqual(fake.guildScheduledEventDeleted, want) {
				t.Errorf("deleted events = %v, want %v", fake.guildScheduledEventDeleted, want)
			}
			if got := editedContent(t, fake); got != i18n.PollEventDeleteSuccess {
				t.Errorf("edited content = %q, want %q", got, i18n.PollEventDeleteSuccess)
			}
			if fake.interactionResponseEditData.Components == nil {
				t.Fatal("confirmation buttons were left active")
			}
			assertEventDeleteButtons(t, *fake.interactionResponseEditData.Components, true)
		})
	}
}

func TestHandleDeleteButton_EventConfirmWhenEventDisappearedAfterConfirmation(t *testing.T) {
	fake := newConfirmSession()
	fake.channelMessageResult = endedDeletablePollMessage()
	fake.guildScheduledEventsResult = nil
	i18n := GetI18n(discordgo.EnglishUS)
	interaction := withButtonData(inGuild(newCreatorInteraction()), "poll-delete:event:confirm:"+testPollMessageID)

	if err := handleDeleteButton(fake, interaction, testBotUserID, fixedNow); err != nil {
		t.Fatalf("handleDeleteButton returned unexpected error: %v", err)
	}

	wantCalls := []string{"ChannelMessage", "InteractionRespond", "GuildScheduledEvents", "InteractionResponseEdit"}
	if !reflect.DeepEqual(fake.calls, wantCalls) {
		t.Fatalf("calls = %v, want %v (nothing including link message may be deleted)", fake.calls, wantCalls)
	}
	if len(fake.channelMessageDeleteDeleted) != 0 || len(fake.guildScheduledEventDeleted) != 0 {
		t.Errorf("deleted messages=%v events=%v, want nothing deleted", fake.channelMessageDeleteDeleted, fake.guildScheduledEventDeleted)
	}
	if got := editedContent(t, fake); got != i18n.PollDeleteEventNotFound {
		t.Errorf("edited content = %q, want %q", got, i18n.PollDeleteEventNotFound)
	}
	if fake.interactionResponseEditData.Components == nil {
		t.Fatal("confirmation buttons were left active")
	}
	assertEventDeleteButtons(t, *fake.interactionResponseEditData.Components, true)
}

func TestHandleDeleteButton_EventConfirmPartialFailures(t *testing.T) {
	i18n := GetI18n(discordgo.EnglishUS)

	tests := []struct {
		name            string
		setup           func(*fakePollSession)
		wantDeletedMsgs []string
		wantNotice      string
	}{
		{
			name: "Discord API rejects deleting the event",
			setup: func(f *fakePollSession) {
				f.guildScheduledEventDeleteErrs = map[string]error{testEventID: errors.New("cannot delete event")}
			},
			wantDeletedMsgs: []string{testPollChannelID + "/" + testLinkMessageID},
			wantNotice:      i18n.PollDeleteEventFailed,
		},
		{
			name: "deleting the link message fails",
			setup: func(f *fakePollSession) {
				f.channelMessageDeleteErrs = map[string]error{testLinkMessageID: errors.New("missing permissions")}
			},
			wantNotice: i18n.PollEventDeleteSuccess + "\n" + i18n.PollDeleteLinkFailed,
		},
		{
			name: "deleting both event and link message fails",
			setup: func(f *fakePollSession) {
				f.guildScheduledEventDeleteErrs = map[string]error{testEventID: errors.New("cannot delete event")}
				f.channelMessageDeleteErrs = map[string]error{testLinkMessageID: errors.New("missing permissions")}
			},
			wantNotice: i18n.PollDeleteEventFailed + "\n" + i18n.PollDeleteLinkFailed,
		},
		{
			name: "listing events fails",
			setup: func(f *fakePollSession) {
				f.guildScheduledEventsErr = errors.New("events unavailable")
			},
			wantNotice: i18n.PollDeleteEventFailed,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := newConfirmSession()
			fake.channelMessageResult = endedDeletablePollMessage()
			tt.setup(fake)
			interaction := withButtonData(inGuild(newCreatorInteraction()), "poll-delete:event:confirm:"+testPollMessageID)

			if err := handleDeleteButton(fake, interaction, testBotUserID, fixedNow); err != nil {
				t.Fatalf("handleDeleteButton returned unexpected error: %v", err)
			}

			if !reflect.DeepEqual(fake.channelMessageDeleteDeleted, tt.wantDeletedMsgs) {
				t.Errorf("deleted messages = %v, want %v", fake.channelMessageDeleteDeleted, tt.wantDeletedMsgs)
			}
			if got := editedContent(t, fake); got != tt.wantNotice {
				t.Errorf("edited content = %q, want %q", got, tt.wantNotice)
			}
		})
	}
}

func TestHandleDeleteButton_EventConfirmTargetNotFound(t *testing.T) {
	i18n := GetI18n(discordgo.EnglishUS)
	fake := &fakePollSession{channelMessageErr: errors.New("unknown message")}
	interaction := withButtonData(inGuild(newCreatorInteraction()), "poll-delete:event:confirm:"+testPollMessageID)

	if err := handleDeleteButton(fake, interaction, testBotUserID, fixedNow); err != nil {
		t.Fatalf("handleDeleteButton returned unexpected error: %v", err)
	}

	wantCalls := []string{"ChannelMessage", "InteractionRespond"}
	if !reflect.DeepEqual(fake.calls, wantCalls) {
		t.Fatalf("calls = %v, want %v", fake.calls, wantCalls)
	}
	assertEphemeralRejection(t, fake, i18n.PollTargetNotFound)
}

func TestHandleDeleteButton_EventConfirmRespondError(t *testing.T) {
	wantErr := errors.New("respond failed")
	fake := newConfirmSession()
	fake.channelMessageResult = endedDeletablePollMessage()
	fake.interactionRespondErr = wantErr
	interaction := withButtonData(inGuild(newCreatorInteraction()), "poll-delete:event:confirm:"+testPollMessageID)

	err := handleDeleteButton(fake, interaction, testBotUserID, fixedNow)
	if !errors.Is(err, wantErr) {
		t.Fatalf("err = %v, want %v", err, wantErr)
	}

	wantCalls := []string{"ChannelMessage", "InteractionRespond"}
	if !reflect.DeepEqual(fake.calls, wantCalls) {
		t.Fatalf("calls = %v, want %v (a failed response must not delete anything)", fake.calls, wantCalls)
	}
}

func TestHandleDeleteButton_EventCancel(t *testing.T) {
	i18n := GetI18n(discordgo.EnglishUS)

	for name, who := range map[string]func() *discordgo.Interaction{
		"creator":   newCreatorInteraction,
		"bystander": newBystanderInteraction,
	} {
		t.Run(name, func(t *testing.T) {
			fake := newConfirmSession()
			fake.channelMessageResult = endedDeletablePollMessage()
			interaction := withButtonData(inGuild(who()), "poll-delete:event:cancel:"+testPollMessageID)

			if err := handleDeleteButton(fake, interaction, testBotUserID, fixedNow); err != nil {
				t.Fatalf("handleDeleteButton returned unexpected error: %v", err)
			}

			wantCalls := []string{"InteractionRespond"}
			if !reflect.DeepEqual(fake.calls, wantCalls) {
				t.Fatalf("calls = %v, want %v (cancel must not touch the poll or event)", fake.calls, wantCalls)
			}
			response := fake.interactionRespondArg
			if response.Type != discordgo.InteractionResponseUpdateMessage {
				t.Errorf("response type = %v, want %v", response.Type, discordgo.InteractionResponseUpdateMessage)
			}
			if response.Data == nil {
				t.Fatal("cancel response has no data")
			}
			if response.Data.Content != i18n.PollDeleteCanceled {
				t.Errorf("content = %q, want %q", response.Data.Content, i18n.PollDeleteCanceled)
			}
			assertEventDeleteButtons(t, response.Data.Components, true)
		})
	}
}

func relocatedDeletableEvents(status discordgo.GuildScheduledEventStatus) map[string]*discordgo.GuildScheduledEvent {
	textEvent := botEvent(testEventID, "渋谷駅ハチ公前")
	textEvent.Status = status

	voiceEvent := voiceBotEvent(testEventID, testVoiceChannelID)
	voiceEvent.Status = status

	return map[string]*discordgo.GuildScheduledEvent{
		"text location":  textEvent,
		"voice location": voiceEvent,
	}
}

func TestDeleteBeforePollEnds_DeletesRelocatedEventAndLink(t *testing.T) {
	i18n := GetI18n(discordgo.EnglishUS)
	eventURL := buildEventURL(testGuildID, testEventID)

	for kind, event := range relocatedDeletableEvents(discordgo.GuildScheduledEventStatusScheduled) {
		t.Run(kind, func(t *testing.T) {
			pollMessage := withOriginalResponse(newDeletablePollMessage(), testLinkMessageID)
			linkMessage := botMessage(testLinkMessageID, eventURL, nil)
			fake := &fakePollSession{
				channelMessageResults: map[string]*discordgo.Message{
					testPollMessageID: pollMessage,
					testLinkMessageID: linkMessage,
				},
				guildScheduledEventResults: map[string]*discordgo.GuildScheduledEvent{
					testEventID: event,
				},
				channelMessagesResult: []*discordgo.Message{linkMessage},
			}
			interaction := withButtonData(inGuild(newCreatorInteraction()), "poll-delete:confirm:"+testPollMessageID)

			if err := handleDeleteButton(fake, interaction, testBotUserID, fixedNow); err != nil {
				t.Fatalf("handleDeleteButton returned unexpected error: %v", err)
			}

			if want := []string{testGuildID + "/" + testEventID}; !reflect.DeepEqual(fake.guildScheduledEventDeleted, want) {
				t.Errorf("deleted events = %v, want %v", fake.guildScheduledEventDeleted, want)
			}
			wantMsgs := []string{testPollChannelID + "/" + testPollMessageID, testPollChannelID + "/" + testLinkMessageID}
			if !reflect.DeepEqual(fake.channelMessageDeleteDeleted, wantMsgs) {
				t.Errorf("deleted messages = %v, want %v", fake.channelMessageDeleteDeleted, wantMsgs)
			}
			if got := editedContent(t, fake); got != i18n.PollDeleteSuccess {
				t.Errorf("content = %q, want %q", got, i18n.PollDeleteSuccess)
			}
		})
	}
}

func TestDeleteAfterPollEnds_HandlesRelocatedEventInEveryStatusOmittedFromList(t *testing.T) {
	i18n := GetI18n(discordgo.EnglishUS)
	eventURL := buildEventURL(testGuildID, testEventID)
	statuses := []struct {
		name   string
		status discordgo.GuildScheduledEventStatus
	}{
		{"scheduled", discordgo.GuildScheduledEventStatusScheduled},
		{"active", discordgo.GuildScheduledEventStatusActive},
		{"completed", discordgo.GuildScheduledEventStatusCompleted},
		{"canceled", discordgo.GuildScheduledEventStatusCanceled},
	}

	for _, st := range statuses {
		for kind, event := range relocatedDeletableEvents(st.status) {
			t.Run(st.name+"/"+kind+"/confirmation", func(t *testing.T) {
				pollMessage := withOriginalResponse(endedDeletablePollMessage(), testLinkMessageID)
				fake := &fakePollSession{
					channelMessageResults: map[string]*discordgo.Message{
						testPollMessageID: pollMessage,
						testLinkMessageID: botMessage(testLinkMessageID, eventURL, sameInteraction()),
					},
					guildScheduledEventResults: map[string]*discordgo.GuildScheduledEvent{
						testEventID: event,
					},
				}
				interaction := withDeleteSlashCommandData(inGuild(newCreatorInteraction()), testPollMessageID)

				if err := deleteFromSlash(fake, interaction, testBotUserID, fixedNow); err != nil {
					t.Fatalf("deleteFromSlash returned unexpected error: %v", err)
				}

				assertEventConfirmationShown(t, fake, i18n)
			})

			t.Run(st.name+"/"+kind+"/execute", func(t *testing.T) {
				pollMessage := withOriginalResponse(endedDeletablePollMessage(), testLinkMessageID)
				linkMessage := botMessage(testLinkMessageID, eventURL, nil)
				fake := &fakePollSession{
					channelMessageResults: map[string]*discordgo.Message{
						testPollMessageID: pollMessage,
						testLinkMessageID: linkMessage,
					},
					guildScheduledEventResults: map[string]*discordgo.GuildScheduledEvent{
						testEventID: event,
					},
					channelMessagesResult: []*discordgo.Message{pollMessage, linkMessage},
				}
				interaction := withButtonData(inGuild(newCreatorInteraction()), "poll-delete:event:confirm:"+testPollMessageID)

				if err := handleDeleteButton(fake, interaction, testBotUserID, fixedNow); err != nil {
					t.Fatalf("handleDeleteButton returned unexpected error: %v", err)
				}

				if want := []string{testGuildID + "/" + testEventID}; !reflect.DeepEqual(fake.guildScheduledEventDeleted, want) {
					t.Errorf("deleted events = %v, want %v", fake.guildScheduledEventDeleted, want)
				}
				if want := []string{testPollChannelID + "/" + testLinkMessageID}; !reflect.DeepEqual(fake.channelMessageDeleteDeleted, want) {
					t.Errorf("deleted messages = %v, want %v", fake.channelMessageDeleteDeleted, want)
				}
				if got := editedContent(t, fake); got != i18n.PollEventDeleteSuccess {
					t.Errorf("content = %q, want %q", got, i18n.PollEventDeleteSuccess)
				}
			})
		}
	}
}

func TestDeleteAfterPollEnds_DoesNotDeleteDecoyByLocationWhenLinkedEventIsGone(t *testing.T) {
	i18n := GetI18n(discordgo.EnglishUS)
	eventURL := buildEventURL(testGuildID, testEventID)
	decoy := botEvent("555555555555555556", pollMessageURL())
	pollMessage := withOriginalResponse(endedDeletablePollMessage(), testLinkMessageID)

	fake := &fakePollSession{
		channelMessageResults: map[string]*discordgo.Message{
			testPollMessageID: pollMessage,
			testLinkMessageID: botMessage(testLinkMessageID, eventURL, sameInteraction()),
		},
		guildScheduledEventsResult: []*discordgo.GuildScheduledEvent{decoy},
	}
	interaction := withDeleteMessageCommandData(inGuild(newCreatorInteraction()), pollMessage)

	if err := deleteFromMessage(fake, interaction, testBotUserID, fixedNow); err != nil {
		t.Fatalf("deleteFromMessage returned unexpected error: %v", err)
	}

	assertDeferredDeleteRejection(t, fake, i18n.PollDeleteEventNotFound)
	if len(fake.guildScheduledEventDeleted) != 0 {
		t.Errorf("deleted events = %v, want none", fake.guildScheduledEventDeleted)
	}
}

func TestDeleteCommands_LinkResolutionAPIFailuresMatchExistingNotices(t *testing.T) {
	i18n := GetI18n(discordgo.EnglishUS)
	eventURL := buildEventURL(testGuildID, testEventID)

	setups := map[string]func(*fakePollSession){
		"link message fetch fails": func(f *fakePollSession) {
			f.channelMessageErrs = map[string]error{testLinkMessageID: errors.New("link fetch failed")}
		},
		"single event fetch fails": func(f *fakePollSession) {
			f.channelMessageResults[testLinkMessageID] = botMessage(testLinkMessageID, eventURL, sameInteraction())
			f.guildScheduledEventErrs = map[string]error{testEventID: errors.New("event fetch failed")}
		},
	}

	for name, setup := range setups {
		t.Run(name+"/ended poll confirmation", func(t *testing.T) {
			pollMessage := withOriginalResponse(endedDeletablePollMessage(), testLinkMessageID)
			fake := &fakePollSession{
				channelMessageResults: map[string]*discordgo.Message{testPollMessageID: pollMessage},
			}
			setup(fake)
			interaction := withDeleteMessageCommandData(inGuild(newCreatorInteraction()), pollMessage)

			if err := deleteFromMessage(fake, interaction, testBotUserID, fixedNow); err != nil {
				t.Fatalf("deleteFromMessage returned unexpected error: %v", err)
			}
			assertDeferredDeleteRejection(t, fake, i18n.PollDeleteEventFetchFailed)
		})

		t.Run(name+"/ended poll confirm button", func(t *testing.T) {
			pollMessage := withOriginalResponse(endedDeletablePollMessage(), testLinkMessageID)
			fake := &fakePollSession{
				channelMessageResults: map[string]*discordgo.Message{testPollMessageID: pollMessage},
				channelMessagesResult: []*discordgo.Message{botMessage(testLinkMessageID, eventURL, sameInteraction())},
			}
			setup(fake)
			interaction := withButtonData(inGuild(newCreatorInteraction()), "poll-delete:event:confirm:"+testPollMessageID)

			if err := handleDeleteButton(fake, interaction, testBotUserID, fixedNow); err != nil {
				t.Fatalf("handleDeleteButton returned unexpected error: %v", err)
			}
			if got := editedContent(t, fake); got != i18n.PollDeleteEventFailed {
				t.Errorf("content = %q, want %q", got, i18n.PollDeleteEventFailed)
			}
			if len(fake.channelMessageDeleteDeleted) != 0 {
				t.Errorf("deleted messages = %v, want none when event fetch fails", fake.channelMessageDeleteDeleted)
			}
		})

		t.Run(name+"/active poll confirm button", func(t *testing.T) {
			pollMessage := withOriginalResponse(newDeletablePollMessage(), testLinkMessageID)
			fake := &fakePollSession{
				channelMessageResults: map[string]*discordgo.Message{testPollMessageID: pollMessage},
				channelMessagesResult: []*discordgo.Message{botMessage(testLinkMessageID, eventURL, sameInteraction())},
			}
			setup(fake)
			interaction := withButtonData(inGuild(newCreatorInteraction()), "poll-delete:confirm:"+testPollMessageID)

			if err := handleDeleteButton(fake, interaction, testBotUserID, fixedNow); err != nil {
				t.Fatalf("handleDeleteButton returned unexpected error: %v", err)
			}
			want := i18n.PollDeleteSuccess + "\n" + i18n.PollDeleteEventFailed
			if got := editedContent(t, fake); got != want {
				t.Errorf("content = %q, want %q", got, want)
			}
		})
	}
}

func TestDeleteCommands_NonCreatorDoesNotFetchLinkOrEvent(t *testing.T) {
	i18n := GetI18n(discordgo.EnglishUS)
	pollMessage := withOriginalResponse(endedDeletablePollMessage(), testLinkMessageID)

	fake := &fakePollSession{
		channelMessageResults: map[string]*discordgo.Message{testPollMessageID: pollMessage},
	}
	interaction := withDeleteMessageCommandData(inGuild(newBystanderInteraction()), pollMessage)

	if err := deleteFromMessage(fake, interaction, testBotUserID, fixedNow); err != nil {
		t.Fatalf("deleteFromMessage returned unexpected error: %v", err)
	}
	if want := []string{"InteractionRespond"}; !reflect.DeepEqual(fake.calls, want) {
		t.Fatalf("calls = %v, want %v", fake.calls, want)
	}
	assertEphemeralRejection(t, fake, i18n.PollDeleteNoPermission)
}

func TestCancelEventWording(t *testing.T) {
	retired := []string{"poll-delete", "Delete Poll or Event", "投票またはイベントを削除"}
	tests := []struct {
		locale          discordgo.Locale
		commandWord     string
		confirmLabel    string
		beforeEndMust   []string
		afterEndMust    []string
		afterEndMustNot string
	}{
		{
			locale:          discordgo.EnglishUS,
			commandWord:     "Cancel",
			confirmLabel:    "Delete",
			beforeEndMust:   []string{"poll message", "linked event", "event link message"},
			afterEndMust:    []string{"linked event", "event link message", "poll message and results will remain"},
			afterEndMustNot: "will remain",
		},
		{
			locale:          discordgo.Japanese,
			commandWord:     "中止",
			confirmLabel:    "削除",
			beforeEndMust:   []string{"投票メッセージ", "紐付くイベント", "イベントリンクのメッセージ"},
			afterEndMust:    []string{"紐付くイベント", "イベントリンクのメッセージ", "投票メッセージと投票結果は残ります"},
			afterEndMustNot: "残ります",
		},
	}
	for _, tt := range tests {
		t.Run(string(tt.locale), func(t *testing.T) {
			i18n := GetI18n(tt.locale)
			messages := map[string]string{
				"NoPermission": i18n.PollDeleteNoPermission,
				"Confirm":      i18n.PollDeleteConfirm,
				"EventConfirm": i18n.PollEventDeleteConfirm,
				"ConfirmLabel": i18n.PollDeleteConfirmLabel,
				"CancelLabel":  i18n.PollDeleteCancelLabel,
				"Canceled":     i18n.PollDeleteCanceled,
				"Success":      i18n.PollDeleteSuccess,
				"EventSuccess": i18n.PollEventDeleteSuccess,
			}
			for name, text := range messages {
				for _, old := range retired {
					if strings.Contains(text, old) {
						t.Errorf("%s = %q, still contains retired name %q", name, text, old)
					}
				}
			}
			for _, phrase := range tt.beforeEndMust {
				if !strings.Contains(i18n.PollDeleteConfirm, phrase) {
					t.Errorf("PollDeleteConfirm = %q, want it to mention %q", i18n.PollDeleteConfirm, phrase)
				}
			}
			if strings.Contains(i18n.PollDeleteConfirm, tt.afterEndMustNot) {
				t.Errorf("PollDeleteConfirm = %q, must not say the poll remains", i18n.PollDeleteConfirm)
			}
			for _, phrase := range tt.afterEndMust {
				if !strings.Contains(i18n.PollEventDeleteConfirm, phrase) {
					t.Errorf("PollEventDeleteConfirm = %q, want it to mention %q", i18n.PollEventDeleteConfirm, phrase)
				}
			}
			if !strings.Contains(i18n.PollDeleteConfirmLabel, tt.confirmLabel) {
				t.Errorf("confirm label %q must say it deletes (%q)", i18n.PollDeleteConfirmLabel, tt.confirmLabel)
			}
			if strings.Contains(i18n.PollDeleteCancelLabel, tt.commandWord) {
				t.Errorf("abort label %q must not use the command word %q", i18n.PollDeleteCancelLabel, tt.commandWord)
			}
		})
	}
}

func TestDeleteSlashCommandDescriptionsDescribeCancellingTheEvent(t *testing.T) {
	command := DeleteSlashCommand()
	if got := command.Description; !strings.Contains(got, "Cancel") {
		t.Errorf("Description = %q, want it to describe cancelling the event", got)
	}
	if got := (*command.DescriptionLocalizations)[discordgo.Japanese]; !strings.Contains(got, "中止") {
		t.Errorf("Japanese description = %q, want it to describe cancelling the event", got)
	}
}
