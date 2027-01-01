package poll

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/bwmarrin/discordgo"
)

// The state between a poll's end and the correction of its event.
type endedPoll struct {
	t       *testing.T
	now     time.Time
	locale  discordgo.Locale
	event   *discordgo.GuildScheduledEvent
	message *discordgo.Message
}

func newEndedPoll(t *testing.T) *endedPoll {
	t.Helper()
	now := tokyoDate(t, time.September, 1, 12, 0, 0)
	message := newFinalizedPollMessage(testPollMessageID)
	message.Poll.Results.Finalized = false
	message.Poll.Expiry = timePtr(now.Add(-time.Minute))
	return &endedPoll{
		t:       t,
		now:     now,
		locale:  discordgo.Japanese,
		event:   newVotingEvent(t, testEventID, pollMessageURL()),
		message: message,
	}
}

func (p *endedPoll) withVotes(votes ...int) *endedPoll {
	p.message.Poll.Results = newResultPoll(votes...).Results
	p.message.Poll.Results.Finalized = false
	return p
}

func (p *endedPoll) withEventTimes(start, end time.Time) *endedPoll {
	p.event.ScheduledStartTime, p.event.ScheduledEndTime = start, &end
	return p
}

func (p *endedPoll) session() *fakePollSession {
	return &fakePollSession{
		channelMessageResult:       p.message,
		guildScheduledEventsResult: []*discordgo.GuildScheduledEvent{p.event},
	}
}

func (p *endedPoll) openForm(fake *fakePollSession, resolved *discordgo.Message) {
	p.t.Helper()
	interaction := withEditMessageCommandData(inGuild(newCreatorInteraction()), resolved)
	interaction.Locale = p.locale
	if err := handleCommand(fake, interaction, testBotUser, p.now); err != nil {
		p.t.Fatalf("handleCommand returned unexpected error: %v", err)
	}
}

// Each way of editing takes only the fields to change, and the event then holds what was sent.
func (p *endedPoll) editBy(way string, changes map[string]string) *fakePollSession {
	p.t.Helper()
	fake := p.session()
	switch way {
	case "form":
		p.openForm(fake, p.message)
		customID, values := shownModal(p.t, fake)
		for field, value := range changes {
			values[field] = value
		}
		interaction := withEditModalValues(p.t, inGuild(newCreatorInteraction()), customID, values)
		interaction.Locale = p.locale
		runModalEdit(p.t, fake, interaction, p.now)
	case "/poll-edit":
		var options []*discordgo.ApplicationCommandInteractionDataOption
		for _, field := range []string{"description", "location", "date", "start-time", "end-time"} {
			if value, ok := changes[field]; ok {
				options = append(options, stringOption(field, value))
			}
		}
		interaction := slashEdit(options...)
		interaction.Locale = p.locale
		if err := handleCommand(fake, interaction, testBotUser, p.now); err != nil {
			p.t.Fatalf("handleCommand returned unexpected error: %v", err)
		}
	}
	p.applyEdits(fake)
	return fake
}

func (p *endedPoll) applyEdits(fake *fakePollSession) {
	for _, edit := range fake.guildScheduledEventEdits {
		if edit.params.Name != "" {
			p.event.Name = edit.params.Name
		}
		if edit.params.Description != "" {
			p.event.Description = edit.params.Description
		}
		if edit.params.ScheduledStartTime != nil {
			p.event.ScheduledStartTime = *edit.params.ScheduledStartTime
		}
		if edit.params.ScheduledEndTime != nil {
			p.event.ScheduledEndTime = edit.params.ScheduledEndTime
		}
	}
}

func (p *endedPoll) correctBy(trigger string) *fakePollSession {
	p.t.Helper()
	p.message.Poll.Results.Finalized = true
	fake := p.session()
	var err error
	switch trigger {
	case "result message":
		err = correctEventsFromResultMessage(fake, newPollResultMessage(), testBotUserID, p.now)
	case "startup":
		err = correctEventsOnStartup(fake, []string{testGuildID}, testBotUserID, p.now)
	}
	if err != nil {
		p.t.Fatalf("correction returned unexpected error: %v", err)
	}
	p.applyEdits(fake)
	return fake
}

func (p *endedPoll) assertEvent(name string, start, end time.Time) {
	p.t.Helper()
	if p.event.Name != name || !p.event.ScheduledStartTime.Equal(start) || !p.event.ScheduledEndTime.Equal(end) {
		p.t.Errorf("event = %q %v–%v, want %q %v–%v", p.event.Name, p.event.ScheduledStartTime, p.event.ScheduledEndTime, name, start, end)
	}
}

func eachEditAndCorrection(t *testing.T, run func(t *testing.T, way, trigger string)) {
	for _, way := range []string{"form", "/poll-edit"} {
		for _, trigger := range []string{"result message", "startup"} {
			t.Run(way+"/"+trigger, func(t *testing.T) { run(t, way, trigger) })
		}
	}
}

func TestEditForm_DateAfterThePollEnded(t *testing.T) {
	tests := []struct {
		name      string
		setup     func(t *testing.T, p *endedPoll)
		wantDate  string
		wantStart string
	}{
		{"the confirmed day", func(*testing.T, *endedPoll) {}, "09/03", "00:00"},
		{"the confirmed day of finalized results", func(_ *testing.T, p *endedPoll) {
			p.message.Poll.Results.Finalized = true
			p.message.Poll.Expiry = nil
		}, "09/03", "00:00"},
		{"the earliest of tied days", func(_ *testing.T, p *endedPoll) { p.withVotes(0, 2, 2) }, "09/03", "00:00"},
		{"today, even when the start time has passed", func(t *testing.T, p *endedPoll) {
			p.withVotes(3).withEventTimes(tokyoDate(t, time.September, 7, 10, 0, 0), tokyoDate(t, time.September, 7, 23, 0, 0))
		}, "09/01", "10:00"},
		{"the current date without votes", func(_ *testing.T, p *endedPoll) { p.withVotes() }, "09/07", "00:00"},
		{"the current date when the most voted day has passed", func(t *testing.T, p *endedPoll) {
			p.withVotes(3)
			p.now = tokyoDate(t, time.September, 2, 12, 0, 0)
		}, "09/07", "00:00"},
		{"the current date without results", func(_ *testing.T, p *endedPoll) { p.message.Poll.Results = nil }, "09/07", "00:00"},
		{"the current date while voting", func(_ *testing.T, p *endedPoll) { p.message.Poll.Expiry = timePtr(p.now.Add(time.Hour)) }, "09/07", "00:00"},
		{"the current date after the correction", func(t *testing.T, p *endedPoll) {
			p.event.Name = "懇親会"
			p.withEventTimes(tokyoDate(t, time.September, 9, 18, 0, 0), tokyoDate(t, time.September, 9, 20, 0, 0))
		}, "09/09", "18:00"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := newEndedPoll(t)
			tt.setup(t, p)
			fake := p.session()

			p.openForm(fake, p.message)

			if _, values := shownModal(t, fake); values["date"] != tt.wantDate || values["start-time"] != tt.wantStart {
				t.Errorf("date = %q, start = %q, want %q and %q", values["date"], values["start-time"], tt.wantDate, tt.wantStart)
			}
		})
	}
}

// Discord may leave the results out of the message a menu command carries.
func TestEditForm_FetchesResultsMissingFromTheMenuTarget(t *testing.T) {
	withoutResults := func(p *endedPoll) *discordgo.Message {
		resolved, unfetched := *p.message, *p.message.Poll
		unfetched.Results = nil
		resolved.Poll = &unfetched
		return &resolved
	}

	t.Run("fetched", func(t *testing.T) {
		p := newEndedPoll(t)
		fake := p.session()

		p.openForm(fake, withoutResults(p))

		if _, values := shownModal(t, fake); values["date"] != "09/03" {
			t.Errorf("date = %q, want the confirmed day", values["date"])
		}
	})

	t.Run("the fetch fails", func(t *testing.T) {
		p := newEndedPoll(t)
		fake := p.session()
		fake.channelMessageErr = errors.New("discord unavailable")

		p.openForm(fake, withoutResults(p))

		assertEphemeralRejection(t, fake, GetI18n(p.locale).PollTargetNotFound)
	})

	t.Run("not for another member", func(t *testing.T) {
		p := newEndedPoll(t)
		fake := p.session()
		interaction := withEditMessageCommandData(inGuild(newBystanderInteraction()), withoutResults(p))

		if err := handleCommand(fake, interaction, testBotUser, p.now); err != nil {
			t.Fatalf("handleCommand returned unexpected error: %v", err)
		}

		if len(fake.calls) != 1 {
			t.Errorf("calls = %v, want only the response", fake.calls)
		}
		assertEphemeralRejection(t, fake, GetI18n(discordgo.EnglishUS).PollEditNoPermission)
	})
}

func TestEditAfterEnd_ChangedDateIsFinal(t *testing.T) {
	tests := []struct {
		name      string
		setup     func(p *endedPoll)
		date      string
		wantDay   int
		wantTitle string
	}{
		{"another day", func(*endedPoll) {}, "09/05", 5, "懇親会"},
		{"the event's current day", func(*endedPoll) {}, "09/07", 7, "懇親会"},
		{"no votes", func(p *endedPoll) { p.withVotes() }, "09/05", 5, "懇親会"},
		{"an event without a title", func(p *endedPoll) { p.event.Name = "(🗳️投票期間中)" }, "09/05", 5, "投票"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			eachEditAndCorrection(t, func(t *testing.T, way, trigger string) {
				p := newEndedPoll(t)
				tt.setup(p)

				fake := p.editBy(way, map[string]string{"date": tt.date, "start-time": "19:00", "end-time": "21:00"})

				start, end := tokyoDate(t, time.September, tt.wantDay, 19, 0, 0), tokyoDate(t, time.September, tt.wantDay, 21, 0, 0)
				if got, want := editedContent(t, fake), scheduleSuccess(GetI18n(p.locale), tt.date+" 19:00–21:00"); got != want {
					t.Errorf("content = %q, want %q", got, want)
				}
				p.assertEvent(tt.wantTitle, start, end)

				correction := p.correctBy(trigger)

				if len(correction.guildScheduledEventEdits) != 0 || len(correction.channelMessageSendComplexArgs) != 0 {
					t.Errorf("correction edited %+v and announced %+v, want neither", correction.guildScheduledEventEdits, correction.channelMessageSendComplexArgs)
				}
				p.assertEvent(tt.wantTitle, start, end)
			})
		})
	}
}

func TestEditAfterEnd_OtherChangesKeepTheCorrection(t *testing.T) {
	ja := GetI18n(discordgo.Japanese)
	assertCorrected := func(t *testing.T, p *endedPoll, correction *fakePollSession, start, end time.Time) {
		t.Helper()
		p.assertEvent("懇親会", start, end)
		if len(correction.channelMessageSendComplexArgs) != 1 {
			t.Fatalf("announcements = %+v, want exactly one", correction.channelMessageSendComplexArgs)
		}
		if got, want := correction.channelMessageSendComplexArgs[0].data.Content, fmt.Sprintf(ja.PollScheduleNotice, "懇親会", discordTimestamp(start, "f")); got != want {
			t.Errorf("announcement = %q, want %q", got, want)
		}
	}

	t.Run("times", func(t *testing.T) {
		eachEditAndCorrection(t, func(t *testing.T, way, trigger string) {
			p := newEndedPoll(t)

			fake := p.editBy(way, map[string]string{"start-time": "19:00", "end-time": "21:00"})

			if got, want := editedContent(t, fake), scheduleSuccess(ja, "09/03 19:00–21:00"); got != want {
				t.Errorf("content = %q, want %q", got, want)
			}
			if p.event.Name != testVotingEventName {
				t.Errorf("name = %q, want the voting prefix left for the correction", p.event.Name)
			}
			assertCorrected(t, p, p.correctBy(trigger), tokyoDate(t, time.September, 3, 19, 0, 0), tokyoDate(t, time.September, 3, 21, 0, 0))
		})
	})

	t.Run("the description", func(t *testing.T) {
		eachEditAndCorrection(t, func(t *testing.T, way, trigger string) {
			p := newEndedPoll(t)

			fake := p.editBy(way, map[string]string{"description": "お菓子持参"})

			if got, want := editedContent(t, fake), successWith(ja, ja.PollEditChangedDescription); got != want {
				t.Errorf("content = %q, want %q", got, want)
			}
			assertCorrected(t, p, p.correctBy(trigger), tokyoDate(t, time.September, 3, 0, 0, 0), tokyoDate(t, time.September, 3, 23, 59, 59))
			if !strings.HasPrefix(p.event.Description, "お菓子持参") {
				t.Errorf("description = %q, want the edited one", p.event.Description)
			}
		})
	})

	t.Run("a start that has passed on the event's current day but not on the confirmed one", func(t *testing.T) {
		eachEditAndCorrection(t, func(t *testing.T, way, trigger string) {
			p := newEndedPoll(t).withEventTimes(tokyoDate(t, time.September, 1, 20, 0, 0), tokyoDate(t, time.September, 1, 22, 0, 0))

			fake := p.editBy(way, map[string]string{"start-time": "10:00"})

			if got, want := editedContent(t, fake), scheduleSuccess(ja, "09/03 10:00–22:00"); got != want {
				t.Errorf("content = %q, want %q", got, want)
			}
			if !p.event.ScheduledStartTime.After(p.now) {
				t.Errorf("start = %v, want one Discord accepts at %v", p.event.ScheduledStartTime, p.now)
			}
			assertCorrected(t, p, p.correctBy(trigger), tokyoDate(t, time.September, 3, 10, 0, 0), tokyoDate(t, time.September, 3, 22, 0, 0))
		})
	})

	t.Run("the end time when the confirmed day is today and the start has passed", func(t *testing.T) {
		eachEditAndCorrection(t, func(t *testing.T, way, trigger string) {
			p := newEndedPoll(t).withVotes(3)

			fake := p.editBy(way, map[string]string{"end-time": "22:00"})

			if got, want := editedContent(t, fake), scheduleSuccess(ja, "09/01 12:01–22:00"); got != want {
				t.Errorf("content = %q, want %q", got, want)
			}
			assertCorrected(t, p, p.correctBy(trigger), tokyoDate(t, time.September, 1, 12, 1, 0), tokyoDate(t, time.September, 1, 22, 0, 0))
		})
	})

	t.Run("times entered in another time zone than the poll's", func(t *testing.T) {
		eachEditAndCorrection(t, func(t *testing.T, way, trigger string) {
			p := newEndedPoll(t)
			p.locale = discordgo.EnglishUS

			fake := p.editBy(way, map[string]string{"start-time": "12:00", "end-time": "13:00"})

			if got, want := editedContent(t, fake), scheduleSuccess(GetI18n(discordgo.EnglishUS), "09/03 12:00–13:00"); got != want {
				t.Errorf("content = %q, want %q", got, want)
			}
			assertCorrected(t, p, p.correctBy(trigger), tokyoDate(t, time.September, 3, 21, 0, 0), tokyoDate(t, time.September, 3, 22, 0, 0))
		})
	})

	t.Run("times without a confirmed day", func(t *testing.T) {
		eachEditAndCorrection(t, func(t *testing.T, way, trigger string) {
			p := newEndedPoll(t).withVotes()

			fake := p.editBy(way, map[string]string{"start-time": "19:00", "end-time": "21:00"})

			if got, want := editedContent(t, fake), scheduleSuccess(ja, "09/07 19:00–21:00"); got != want {
				t.Errorf("content = %q, want %q", got, want)
			}
			p.correctBy(trigger)
			p.assertEvent("懇親会", tokyoDate(t, time.September, 7, 19, 0, 0), tokyoDate(t, time.September, 7, 21, 0, 0))
		})
	})
}

func TestEditAfterEnd_TimesAreCheckedOnTheConfirmedDay(t *testing.T) {
	ja := GetI18n(discordgo.Japanese)
	tests := []struct {
		name    string
		changes map[string]string
		want    string
	}{
		{"a start that has passed today", map[string]string{"start-time": "11:00", "end-time": "23:00"}, ja.PollEditStartInPast},
		{"an end that has passed today", map[string]string{"end-time": "11:00"}, ja.PollEditStartInPast},
		{"an end before the start", map[string]string{"start-time": "21:00", "end-time": "19:00"}, ja.PollEditInvalidRange},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			form := newEndedPoll(t).withVotes(3).editBy("form", tt.changes)
			assertNotEdited(t, form)
			assertEditNotice(t, form, tt.want)

			slash := newEndedPoll(t).withVotes(3).editBy("/poll-edit", tt.changes)
			assertNotEdited(t, slash)
			assertDeferredRejection(t, slash, tt.want)
		})
	}

	t.Run("times across midnight in either time zone", func(t *testing.T) {
		for _, changes := range []map[string]string{
			{"start-time": "20:00", "end-time": "02:00"},
			{"start-time": "10:00", "end-time": "20:00"},
		} {
			p := newEndedPoll(t)
			p.locale = discordgo.EnglishUS
			slash := p.editBy("/poll-edit", changes)
			assertNotEdited(t, slash)
			assertDeferredRejection(t, slash, GetI18n(p.locale).PollEditInvalidRange)
		}
	})

	t.Run("malformed times", func(t *testing.T) {
		form := newEndedPoll(t).withVotes(3).editBy("form", map[string]string{"start-time": "11:00", "end-time": "25:00"})
		assertNotEdited(t, form)
		assertEditNotice(t, form, ja.PollEditEndTimeInvalid, ja.PollEditStartInPast)
	})
}

func TestEditWhileVoting_ChangedDateIsStillCorrected(t *testing.T) {
	eachEditAndCorrection(t, func(t *testing.T, way, trigger string) {
		p := newEndedPoll(t)
		p.message.Poll.Expiry = timePtr(p.now.Add(time.Hour))

		p.editBy(way, map[string]string{"date": "09/05"})

		p.assertEvent(testVotingEventName, tokyoDate(t, time.September, 5, 0, 0, 0), tokyoDate(t, time.September, 5, 23, 59, 59))
		correction := p.correctBy(trigger)
		p.assertEvent("懇親会", tokyoDate(t, time.September, 3, 0, 0, 0), tokyoDate(t, time.September, 3, 23, 59, 59))
		if len(correction.channelMessageSendComplexArgs) != 1 {
			t.Errorf("announcements = %+v, want exactly one", correction.channelMessageSendComplexArgs)
		}
	})
}
