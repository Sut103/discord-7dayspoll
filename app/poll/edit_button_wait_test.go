package poll

import (
	"bytes"
	"log"
	"net/http"
	"os"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/bwmarrin/discordgo"
)

const afterEveryWait = 2 * time.Minute

func hang(request *http.Request, duration time.Duration) (*http.Response, error) {
	select {
	case <-request.Context().Done():
		return nil, request.Context().Err()
	case <-time.After(duration):
		return nil, errConnectionLost
	}
}

func isEventLookup(request *http.Request, path string) bool {
	return request.Method == http.MethodGet && strings.Contains(path, "/scheduled-events")
}

func isEventEdit(request *http.Request, path, eventID string) bool {
	return request.Method == http.MethodPatch && strings.HasSuffix(path, "/scheduled-events/"+eventID)
}

func unavailable() (*http.Response, error) {
	return jsonResponse(http.StatusInternalServerError, map[string]any{}), nil
}

func TestEndPoll_AddsTheEditButtonOnceTheEventIsCorrected(t *testing.T) {
	tests := []struct {
		locale discordgo.Locale
		label  string
	}{
		{discordgo.EnglishUS, "Edit event"},
		{discordgo.Japanese, "イベントを編集"},
		{discordgo.French, "Edit event"},
	}
	for commandName, withCommand := range endCommands {
		for _, tt := range tests {
			t.Run(commandName+"/"+string(tt.locale), func(t *testing.T) {
				endingTest(t, func(t *testing.T, discord *endingDiscord, session *discordgo.Session) {
					interaction := withCommand(endingInteraction(newCreatorInteraction()))
					interaction.Locale = tt.locale
					discord.endWith(t, session, interaction)
					time.Sleep(5 * time.Second)
					synctest.Wait()
					if replies := discord.shownReplies(); len(replies) != 1 || replies[0].afterPollEnd != 0 {
						t.Fatalf("shown before the correction: %+v, want the completion alone and at once", replies)
					}

					discord.postResult(session, testGuildID, testPollMessageID)
					time.Sleep(afterEveryWait)

					discord.assertButtonAdded(t, tt.locale, tt.label, 5*time.Second, 5*time.Second)
				})
			})
		}
	}
}

func TestEndPoll_ShowsTheCompletionWithoutWaitingForTheEvent(t *testing.T) {
	endingTest(t, func(t *testing.T, discord *endingDiscord, session *discordgo.Session) {
		discord.intercept = func(request *http.Request, path string) (*http.Response, error) {
			if isEventLookup(request, path) {
				time.Sleep(2 * time.Second)
			}
			return nil, nil
		}
		discord.end(t, session)
		time.Sleep(time.Second)
		synctest.Wait()

		if replies := discord.shownReplies(); len(replies) != 1 || replies[0].afterPollEnd != 0 {
			t.Errorf("shown while the event is looked up: %+v, want the completion at once", replies)
		}
		time.Sleep(afterEveryWait)
	})
}

func TestEndPoll_WaitsForTheCorrectionOfEveryEvent(t *testing.T) {
	endingTest(t, func(t *testing.T, discord *endingDiscord, session *discordgo.Session) {
		discord.linkEventsByLocation()
		discord.addEvent(testPollMessageID, endingTestOtherEvent)
		discord.intercept = func(request *http.Request, path string) (*http.Response, error) {
			if isEventEdit(request, path, endingTestOtherEvent) {
				time.Sleep(20 * time.Second)
			}
			return nil, nil
		}
		discord.end(t, session)
		time.Sleep(5 * time.Second)
		discord.postResult(session, testGuildID, testPollMessageID)
		time.Sleep(afterEveryWait)

		discord.assertButtonAddedAt(t, 25*time.Second)
		if len(discord.correctedAt) != 2 {
			t.Errorf("corrected %v, want both events", discord.correctedAt)
		}
	})
}

func TestEndPoll_AddsTheEditButtonAfterAFailedCorrection(t *testing.T) {
	failing := func(matches func(request *http.Request, path string) bool) func(*http.Request, string) (*http.Response, error) {
		return func(request *http.Request, path string) (*http.Response, error) {
			if matches(request, path) {
				return missingPermissionsResponse(), nil
			}
			return nil, nil
		}
	}
	tests := []struct {
		name string
		fail func(request *http.Request, path string) bool
	}{
		{"the event cannot be edited", func(request *http.Request, path string) bool { return isEventEdit(request, path, testEventID) }},
		{"the poll cannot be fetched", func(request *http.Request, path string) bool {
			return request.Method == http.MethodGet && strings.HasSuffix(path, "/messages/"+testPollMessageID)
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			endingTest(t, func(t *testing.T, discord *endingDiscord, session *discordgo.Session) {
				discord.end(t, session)
				time.Sleep(5 * time.Second)
				synctest.Wait()
				discord.update(func() { discord.intercept = failing(tt.fail) })
				discord.postResult(session, testGuildID, testPollMessageID)
				time.Sleep(afterEveryWait)

				discord.assertButtonAddedAt(t, 5*time.Second)
			})
		})
	}

	t.Run("one of several events cannot be edited", func(t *testing.T) {
		endingTest(t, func(t *testing.T, discord *endingDiscord, session *discordgo.Session) {
			discord.linkEventsByLocation()
			discord.addEvent(testPollMessageID, endingTestOtherEvent)
			discord.intercept = func(request *http.Request, path string) (*http.Response, error) {
				if isEventEdit(request, path, testEventID) {
					return missingPermissionsResponse(), nil
				}
				if isEventEdit(request, path, endingTestOtherEvent) {
					time.Sleep(10 * time.Second)
				}
				return nil, nil
			}
			discord.end(t, session)
			time.Sleep(5 * time.Second)
			discord.postResult(session, testGuildID, testPollMessageID)
			time.Sleep(afterEveryWait)

			discord.assertButtonAddedAt(t, 15*time.Second)
		})
	})
}

func TestEndPoll_AddsTheEditButtonAfterAMinuteAtTheLatest(t *testing.T) {
	limitedUntil := time.Date(2026, time.March, 1, 12, 1, 30, 0, time.UTC)
	tests := []struct {
		name      string
		intercept func(request *http.Request, path string) (*http.Response, error)
		correct   bool
	}{
		{"no correction starts", nil, false},
		{"the correction never ends", func(request *http.Request, path string) (*http.Response, error) {
			if isEventEdit(request, path, testEventID) {
				return hang(request, 90*time.Second)
			}
			return nil, nil
		}, true},
		{"ending the poll is slow", func(request *http.Request, path string) (*http.Response, error) {
			if strings.HasSuffix(path, "/expire") {
				time.Sleep(10 * time.Second)
			}
			return nil, nil
		}, false},
		{"the events can never be fetched", func(request *http.Request, path string) (*http.Response, error) {
			if isEventLookup(request, path) {
				return unavailable()
			}
			return nil, nil
		}, true},
		{"fetching the events never ends", func(request *http.Request, path string) (*http.Response, error) {
			if isEventLookup(request, path) {
				return hang(request, 90*time.Second)
			}
			return nil, nil
		}, false},
		{"fetching the events is rate limited for longer", func(request *http.Request, path string) (*http.Response, error) {
			if remaining := time.Until(limitedUntil); isEventLookup(request, path) && remaining > 0 {
				return rateLimitedResponse(remaining + time.Second), nil
			}
			return nil, nil
		}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			endingTest(t, func(t *testing.T, discord *endingDiscord, session *discordgo.Session) {
				// A request that never ends would keep the lookup of the same event from being sent, on a
				// mutex that synctest does not see as waiting.
				discord.linkEventsByLocation()
				discord.intercept = tt.intercept
				discord.end(t, session)
				if tt.correct {
					time.Sleep(5 * time.Second)
					discord.postResult(session, testGuildID, testPollMessageID)
				}
				time.Sleep(afterEveryWait)

				discord.assertButtonAddedAt(t, time.Minute)
			})
		})
	}
}

func TestEndPoll_AddsTheEditButtonAtOnceWithoutACorrectionToWaitFor(t *testing.T) {
	t.Run("the event has no voting prefix", func(t *testing.T) {
		endingTest(t, func(t *testing.T, discord *endingDiscord, session *discordgo.Session) {
			discord.event(testEventID).Name = "Team dinner"
			discord.end(t, session)
			time.Sleep(afterEveryWait)

			discord.assertButtonAddedAt(t, 0)
		})
	})

	t.Run("the correction ended before the response to ending the poll", func(t *testing.T) {
		for name, fail := range map[string]bool{"and succeeded": false, "and failed": true} {
			t.Run(name, func(t *testing.T) {
				endingTest(t, func(t *testing.T, discord *endingDiscord, session *discordgo.Session) {
					discord.intercept = func(request *http.Request, path string) (*http.Response, error) {
						if fail && isEventEdit(request, path, testEventID) {
							return missingPermissionsResponse(), nil
						}
						if !strings.HasSuffix(path, "/expire") {
							return nil, nil
						}
						discord.update(func() {
							discord.messages[testPollMessageID].Poll.Results.Finalized = true
							discord.endedAt = time.Now()
						})
						discord.postResult(session, testGuildID, testPollMessageID)
						time.Sleep(time.Second)
						return jsonResponse(http.StatusOK, map[string]any{}), nil
					}
					discord.end(t, session)
					time.Sleep(afterEveryWait)

					discord.assertButtonAddedAt(t, time.Second)
				})
			})
		}
	})
}

func TestEndPoll_AddsTheEditButtonWhenAnEditMakesTheCorrectionNeedless(t *testing.T) {
	for _, editedAfter := range []time.Duration{time.Second, 30 * time.Second, 59 * time.Second} {
		t.Run(editedAfter.String(), func(t *testing.T) {
			endingTest(t, func(t *testing.T, discord *endingDiscord, session *discordgo.Session) {
				discord.end(t, session)
				time.Sleep(editedAfter)
				discord.update(func() { discord.event(testEventID).Name = "Team dinner" })
				time.Sleep(afterEveryWait)

				discord.assertButtonAdded(t, discordgo.EnglishUS, "Edit event", editedAfter, time.Minute)
			})
		})
	}
}

func TestEndPoll_KeepsWaitingWhileTheEventsCannotBeFetched(t *testing.T) {
	endingWithOutage := func(t *testing.T, outage time.Duration, prepare func(*endingDiscord), correctAfter, earliest, latest time.Duration) {
		endingTest(t, func(t *testing.T, discord *endingDiscord, session *discordgo.Session) {
			prepare(discord)
			discord.intercept = func(request *http.Request, path string) (*http.Response, error) {
				if isEventLookup(request, path) && time.Since(discord.endedAt) < outage {
					return unavailable()
				}
				return nil, nil
			}
			discord.end(t, session)
			if correctAfter > 0 {
				time.Sleep(correctAfter)
				discord.postResult(session, testGuildID, testPollMessageID)
			}
			time.Sleep(afterEveryWait)
			if latest == 0 {
				discord.assertNoButton(t)
				return
			}
			discord.assertButtonAdded(t, discordgo.EnglishUS, "Edit event", earliest, latest)
		})
	}
	unchanged := func(*endingDiscord) {}

	t.Run("the correction ends after they recover", func(t *testing.T) {
		endingWithOutage(t, 15*time.Second, unchanged, 25*time.Second, 25*time.Second, 25*time.Second)
	})
	t.Run("the correction fails during the outage", func(t *testing.T) {
		endingWithOutage(t, 15*time.Second, unchanged, 5*time.Second, 15*time.Second, 30*time.Second)
	})
	t.Run("the lookup fails once after the correction", func(t *testing.T) {
		endingWithOutage(t, 6*time.Second, unchanged, 5*time.Second, 6*time.Second, 10*time.Second)
	})
	t.Run("no correction is needed after they recover", func(t *testing.T) {
		needless := func(d *endingDiscord) { d.event(testEventID).Name = "Team dinner" }
		endingWithOutage(t, 15*time.Second, needless, 0, 15*time.Second, 30*time.Second)
	})
	t.Run("there is no event after they recover", func(t *testing.T) {
		endingWithOutage(t, 15*time.Second, func(d *endingDiscord) { d.events = nil }, 0, 0, 0)
	})
}

func TestEndPoll_AddsNoEditButtonForAnEventThatIsNoLongerAhead(t *testing.T) {
	withStatus := func(status discordgo.GuildScheduledEventStatus) func(*endingDiscord) {
		return func(d *endingDiscord) { d.event(testEventID).Status = status }
	}
	changes := map[string]func(*endingDiscord){
		"started":  withStatus(discordgo.GuildScheduledEventStatusActive),
		"finished": withStatus(discordgo.GuildScheduledEventStatusCompleted),
		"canceled": withStatus(discordgo.GuildScheduledEventStatusCanceled),
		"deleted":  func(d *endingDiscord) { d.events = nil },
	}
	for name, change := range changes {
		t.Run(name+" before the poll ended", func(t *testing.T) {
			endingTest(t, func(t *testing.T, discord *endingDiscord, session *discordgo.Session) {
				change(discord)
				discord.end(t, session)
				time.Sleep(5 * time.Second)
				discord.postResult(session, testGuildID, testPollMessageID)
				time.Sleep(afterEveryWait)

				discord.assertNoButton(t)
			})
		})
		t.Run(name+" before the correction", func(t *testing.T) {
			endingTest(t, func(t *testing.T, discord *endingDiscord, session *discordgo.Session) {
				discord.end(t, session)
				time.Sleep(5 * time.Second)
				discord.update(func() { change(discord) })
				discord.postResult(session, testGuildID, testPollMessageID)
				time.Sleep(afterEveryWait)

				discord.assertNoButton(t)
			})
		})
		t.Run(name+" without a correction", func(t *testing.T) {
			endingTest(t, func(t *testing.T, discord *endingDiscord, session *discordgo.Session) {
				discord.end(t, session)
				time.Sleep(50 * time.Second)
				discord.update(func() { change(discord) })
				time.Sleep(afterEveryWait)

				discord.assertNoButton(t)
			})
		})
	}
}

func TestEndPoll_WaitsForItsOwnPollsCorrection(t *testing.T) {
	tests := []struct {
		name            string
		guildID, pollID string
	}{
		{"another poll", testGuildID, endingTestOtherPollID},
		{"a link to the poll from another guild", "333333333333333334", testPollMessageID},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			endingTest(t, func(t *testing.T, discord *endingDiscord, session *discordgo.Session) {
				discord.addPoll(endingTestOtherPollID, endingTestOtherEvent)
				discord.messages[endingTestOtherPollID].Poll.Results.Finalized = true
				discord.end(t, session)
				time.Sleep(5 * time.Second)
				discord.postResult(session, tt.guildID, tt.pollID)
				time.Sleep(10 * time.Second)
				discord.postResult(session, testGuildID, testPollMessageID)
				time.Sleep(afterEveryWait)

				discord.assertButtonAddedAt(t, 15*time.Second)
			})
		})
	}
}

func TestEndPoll_TheCorrectionOnStartupAlsoAddsTheEditButton(t *testing.T) {
	endingTest(t, func(t *testing.T, discord *endingDiscord, session *discordgo.Session) {
		discord.end(t, session)
		time.Sleep(5 * time.Second)
		if err := CorrectEventsOnStartup(session, []string{testGuildID}, testBotUserID); err != nil {
			t.Fatalf("CorrectEventsOnStartup returned unexpected error: %v", err)
		}
		time.Sleep(afterEveryWait)

		discord.assertButtonAddedAt(t, 5*time.Second)
	})
}

func TestEndPoll_WaitsForEveryRunningCorrectionOfThePoll(t *testing.T) {
	endingTest(t, func(t *testing.T, discord *endingDiscord, session *discordgo.Session) {
		discord.end(t, session)
		time.Sleep(5 * time.Second)
		synctest.Wait()
		discord.update(func() {
			discord.intercept = func(request *http.Request, path string) (*http.Response, error) {
				if isEventEdit(request, path, testEventID) && time.Since(discord.endedAt) < 10*time.Second {
					time.Sleep(5 * time.Second)
					return missingPermissionsResponse(), nil
				}
				return nil, nil
			}
		})
		go CorrectEventsOnStartup(session, []string{testGuildID}, testBotUserID)
		time.Sleep(time.Second)
		synctest.Wait()
		discord.update(func() {
			discord.intercept = func(request *http.Request, path string) (*http.Response, error) {
				if strings.HasSuffix(path, "/messages/"+testPollMessageID) {
					time.Sleep(10 * time.Second)
				}
				return nil, nil
			}
		})
		discord.postResult(session, testGuildID, testPollMessageID)
		time.Sleep(afterEveryWait)

		discord.assertButtonAddedAt(t, 16*time.Second)
	})
}

// Discordgo makes requests to the same endpoint wait for one another, and Discord wants an answer
// within 3 seconds, most of which must be left to the operation that had to wait.
func TestEndPoll_AStalledLookupHardlyDelaysAnotherPoll(t *testing.T) {
	tests := []struct {
		name       string
		byLocation bool
		stalls     func(path string) bool
		maxDelay   time.Duration
	}{
		{"fetching the event", false, func(path string) bool { return strings.HasSuffix(path, "/scheduled-events/"+testEventID) }, 0},
		{"fetching a message of the same channel", false, func(path string) bool { return strings.HasSuffix(path, "/messages/9"+testPollMessageID[1:]) }, time.Second},
		{"fetching the events of the same server", true, func(path string) bool { return strings.HasSuffix(path, "/scheduled-events") }, time.Second},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			endingTest(t, func(t *testing.T, discord *endingDiscord, session *discordgo.Session) {
				discord.addPoll(endingTestOtherPollID, endingTestOtherEvent)
				discord.messages[endingTestOtherPollID].Poll.Results.Finalized = true
				if tt.byLocation {
					discord.linkEventsByLocation()
				}
				stalled := 0
				discord.intercept = func(request *http.Request, path string) (*http.Response, error) {
					if request.Method != http.MethodGet || !tt.stalls(path) {
						return nil, nil
					}
					first := false
					discord.update(func() { stalled++; first = stalled == 1 })
					if first {
						return hang(request, time.Hour)
					}
					return nil, nil
				}
				queued := newQueuedSession(session)
				discord.end(t, queued)
				synctest.Wait()
				if stalled != 1 {
					t.Fatalf("%d lookups have stalled, want 1", stalled)
				}
				discord.postResult(queued, testGuildID, endingTestOtherPollID)
				time.Sleep(afterEveryWait)

				discord.assertButtonAddedAt(t, time.Minute)
				if got, corrected := discord.correctedAt[endingTestOtherEvent]; !corrected || got > tt.maxDelay {
					t.Errorf("the other poll was corrected (%v) after %v, want at most %v", corrected, got, tt.maxDelay)
				}
			})
		})
	}
}

func TestEndPoll_LooksTheEventUpOnlyAFewTimesWhileWaiting(t *testing.T) {
	endingTest(t, func(t *testing.T, discord *endingDiscord, session *discordgo.Session) {
		discord.end(t, session)
		time.Sleep(afterEveryWait)

		if got := discord.requestsMatching("GET guilds/"); got > 3 {
			t.Errorf("looked the event up %d times, want at most 3", got)
		}
	})
}

func TestEndPoll_KeepsTheCompletionWhenTheEditButtonCannotBeAdded(t *testing.T) {
	endingTest(t, func(t *testing.T, discord *endingDiscord, session *discordgo.Session) {
		var logged bytes.Buffer
		log.SetOutput(&logged)
		defer log.SetOutput(os.Stderr)
		discord.end(t, session)
		synctest.Wait()
		discord.update(func() {
			discord.intercept = func(request *http.Request, path string) (*http.Response, error) {
				if strings.HasPrefix(path, "webhooks/") {
					return nil, errConnectionLost
				}
				return nil, nil
			}
		})
		discord.postResult(session, testGuildID, testPollMessageID)
		time.Sleep(afterEveryWait)

		discord.assertNoButton(t)
		if got := discord.requestsMatching("PATCH webhooks/"); got != 2 {
			t.Errorf("edited the reply %d times, want the completion and one attempt to add the button", got)
		}
		if !strings.Contains(logged.String(), errConnectionLost.Error()) {
			t.Errorf("log %q does not report the failure", logged.String())
		}
		if strings.Contains(logged.String(), endingTestToken) {
			t.Errorf("log %q contains the interaction token", logged.String())
		}
	})
}
