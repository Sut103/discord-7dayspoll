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
	data.Name = "Delete Poll"
	interaction.Data = data
	return interaction
}

func withDeleteSlashCommandData(interaction *discordgo.Interaction, messageOption string) *discordgo.Interaction {
	interaction = withSlashCommandData(interaction, messageOption)
	data := interaction.Data.(discordgo.ApplicationCommandInteractionData)
	data.Name = "poll-delete"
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
	buttons := buttonsOf(t, components)
	wantIDs := []string{
		"poll-delete:confirm:" + testPollMessageID,
		"poll-delete:cancel:" + testPollMessageID,
	}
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

func TestDeleteMessageCommand(t *testing.T) {
	command := DeleteMessageCommand()

	if command.Type != discordgo.MessageApplicationCommand {
		t.Errorf("Type = %v, want %v", command.Type, discordgo.MessageApplicationCommand)
	}
	if command.Name != "Delete Poll" {
		t.Errorf("Name = %q, want %q", command.Name, "Delete Poll")
	}
	if command.NameLocalizations == nil {
		t.Fatalf("NameLocalizations is nil, want a Japanese name")
	}
	if got := (*command.NameLocalizations)[discordgo.Japanese]; got != "投票を削除" {
		t.Errorf("Japanese name = %q, want %q", got, "投票を削除")
	}
}

func TestDeleteSlashCommand(t *testing.T) {
	command := DeleteSlashCommand()

	if command.Type != discordgo.ChatApplicationCommand {
		t.Errorf("Type = %v, want %v", command.Type, discordgo.ChatApplicationCommand)
	}
	if command.Name != "poll-delete" {
		t.Errorf("Name = %q, want %q", command.Name, "poll-delete")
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
		Name:        "poll-delete",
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
		{"another application's message names its own invoker", newCreatorInteraction(), byAnotherApp(), i18n.PollDeleteNoPermission},
		{"a message not created through an interaction", newCreatorInteraction(), withoutMetadata(), i18n.PollDeleteNoPermission},
		{"the creator on a message without a poll", newCreatorInteraction(), withoutPoll(), i18n.PollNotFound},
		{"the creator on an ended poll", newCreatorInteraction(), ended(), i18n.PollAlreadyEnded},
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

	for name, interaction := range map[string]*discordgo.Interaction{
		"bystander": newBystanderInteraction(),
		"moderator": newModeratorInteraction(),
	} {
		t.Run(name, func(t *testing.T) {
			fake := newConfirmSession()
			interaction := withButtonData(inGuild(interaction), "poll-delete:confirm:"+testPollMessageID)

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

func TestHandleDeleteButton_ConfirmRechecksPollState(t *testing.T) {
	i18n := GetI18n(discordgo.EnglishUS)

	ended := newDeletablePollMessage()
	ended.Poll.Results = &discordgo.PollResults{Finalized: true}
	withoutPoll := newDeletablePollMessage()
	withoutPoll.Poll = nil

	tests := []struct {
		name    string
		message *discordgo.Message
		want    string
	}{
		{"ended after the confirmation was shown", ended, i18n.PollAlreadyEnded},
		{"poll gone", withoutPoll, i18n.PollNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := newConfirmSession()
			fake.channelMessageResult = tt.message
			interaction := withButtonData(inGuild(newCreatorInteraction()), "poll-delete:confirm:"+testPollMessageID)

			if err := HandleDeleteButton(fake, interaction, testBotUserID); err != nil {
				t.Fatalf("HandleDeleteButton returned unexpected error: %v", err)
			}

			wantCalls := []string{"ChannelMessage", "InteractionRespond"}
			if !reflect.DeepEqual(fake.calls, wantCalls) {
				t.Fatalf("calls = %v, want %v", fake.calls, wantCalls)
			}
			assertEphemeralRejection(t, fake, tt.want)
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

func TestDeletionRejection_ExpiryBoundary(t *testing.T) {
	i18n := GetI18n(discordgo.EnglishUS)
	past := fixedNow.Add(-time.Second)
	exact := fixedNow

	t.Run("passed Expiry is rejected as already ended", func(t *testing.T) {
		message := newDeletablePollMessage()
		message.Poll.Expiry = &past

		reason, rejected := deletionRejection(inGuild(newCreatorInteraction()), message, testBotUserID, i18n, fixedNow)
		if !rejected || reason != i18n.PollAlreadyEnded {
			t.Errorf("deletionRejection() = (%q, %v), want (%q, true)", reason, rejected, i18n.PollAlreadyEnded)
		}
	})

	t.Run("Expiry equal to now is not rejected", func(t *testing.T) {
		message := newDeletablePollMessage()
		message.Poll.Expiry = &exact

		reason, rejected := deletionRejection(inGuild(newCreatorInteraction()), message, testBotUserID, i18n, fixedNow)
		if rejected || reason != "" {
			t.Errorf("deletionRejection() = (%q, %v), want (%q, false)", reason, rejected, "")
		}
	})
}
