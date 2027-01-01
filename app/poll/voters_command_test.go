package poll

import (
	"bytes"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/bwmarrin/discordgo"
)

const (
	votersTestPollURL    = "https://discord.com/channels/" + testGuildID + "/" + testPollChannelID + "/" + testPollMessageID
	votersTestFailure    = "Failed to get the voters. Please try again."
	votersTestTargetGone = "That poll message could not be found in this channel."
	interactionTokenTTL  = 15 * time.Minute
)

func isVotersPath(path string) bool {
	return strings.Contains(path, "/answers/")
}

func isMemberPath(path string) bool {
	return strings.Contains(path, "/members/")
}

func assertOnlyContent(t *testing.T, shown []shownMessage, want string) {
	t.Helper()
	if len(shown) != 1 || shown[0].content != want {
		t.Errorf("shown = %+v, want only %q", shown, want)
	}
}

func TestViewVoters_ShowsTheSameListFromEveryEntryPoint(t *testing.T) {
	want := "Voters for the poll \"Team dinner\": 2\n" + votersTestPollURL + "\n- Alice\n- Bob"
	for _, ended := range []bool{false, true} {
		discord := newVotersDiscord("08/29 (Fri)", "08/30 (Sat)")
		discord.addVoter("Bob", 1)
		discord.addVoter("Alice", 2)
		discord.poll().Poll.Results.Finalized = ended

		for name, interaction := range map[string]*discordgo.Interaction{
			"message menu":     viewVotersFromMenu(discord.poll()),
			"poll-voters ID":   viewVotersFromSlash(testPollMessageID),
			"poll-voters link": viewVotersFromSlash(votersTestPollURL),
		} {
			t.Run(fmt.Sprintf("%s ended=%v", name, ended), func(t *testing.T) {
				discord.shown = nil
				assertOnlyContent(t, viewVoters(t, discord, interaction), want)
			})
		}
	}
}

func TestViewVoters_FollowsTheLanguageOfTheUser(t *testing.T) {
	tests := []struct {
		locale       discordgo.Locale
		want         string
		wantNoVoters string
	}{
		{discordgo.Japanese, "投票「Team dinner」の投票者: 1人\n" + votersTestPollURL + "\n- Alice", "投票「Team dinner」の投票者はいません。\n" + votersTestPollURL},
		{discordgo.EnglishUS, "Voters for the poll \"Team dinner\": 1\n" + votersTestPollURL + "\n- Alice", "The poll \"Team dinner\" has no voters.\n" + votersTestPollURL},
		{discordgo.French, "Voters for the poll \"Team dinner\": 1\n" + votersTestPollURL + "\n- Alice", "The poll \"Team dinner\" has no voters.\n" + votersTestPollURL},
	}
	for _, tt := range tests {
		t.Run(string(tt.locale), func(t *testing.T) {
			discord := newVotersDiscord("08/29 (Fri)")
			interaction := viewVotersFromMenu(discord.poll())
			interaction.Locale = tt.locale
			assertOnlyContent(t, viewVoters(t, discord, interaction), tt.wantNoVoters)

			discord.addVoter("Alice", 1)
			discord.shown = nil
			assertOnlyContent(t, viewVoters(t, discord, interaction), tt.want)
		})
	}
}

func TestViewVoters_CountsEachVoterOnce(t *testing.T) {
	discord := newVotersDiscord("08/29 (金)", "08/30 (土)", "08/31 (日)", "欠席")
	discord.addVoter("Zoe", 1, 2, 3)
	discord.addVoter("Same name", 2)
	discord.addVoter("Same name", 1, 2)
	discord.addVoter("Absent", 4)

	shown := viewVoters(t, discord, viewVotersFromMenu(discord.poll()))

	if want := []string{"Absent", "Same name", "Same name", "Zoe"}; !reflect.DeepEqual(listedNames(t, shown), want) {
		t.Errorf("names = %q, want %q", listedNames(t, shown), want)
	}
	if want := "Voters for the poll \"Team dinner\": 4\n"; !strings.HasPrefix(shown[0].content, want) {
		t.Errorf("content = %q, want it to start with %q", shown[0].content, want)
	}
}

func TestViewVoters_ReflectsChangedVotes(t *testing.T) {
	discord := newVotersDiscord("08/29 (Fri)", "08/30 (Sat)")
	alice := discord.addVoter("Alice", 1)
	discord.addVoter("Bob", 1)
	interaction := viewVotersFromMenu(discord.poll())
	viewVoters(t, discord, interaction)

	discord.votes = map[int][]string{2: {alice}}
	discord.shown = nil
	if got := listedNames(t, viewVoters(t, discord, interaction)); !reflect.DeepEqual(got, []string{"Alice"}) {
		t.Errorf("names = %q, want only Alice after Bob withdrew every choice", got)
	}

	discord.votes = nil
	discord.shown = nil
	assertOnlyContent(t, viewVoters(t, discord, interaction), "The poll \"Team dinner\" has no voters.\n"+votersTestPollURL)
}

func TestViewVoters_ListsEveryVoterOfACrowdedAnswer(t *testing.T) {
	for _, count := range []int{26, 100, 101, 250} {
		t.Run(fmt.Sprint(count), func(t *testing.T) {
			discord := newVotersDiscord("08/29 (Fri)", "08/30 (Sat)")
			for i := range count {
				discord.addVoter(fmt.Sprintf("Member %03d", i), 1)
			}
			discord.addVoter("Other answer", 2)

			shown := viewVoters(t, discord, viewVotersFromMenu(discord.poll()))

			if got, want := listedNames(t, shown), discord.nicknames(); !reflect.DeepEqual(sortedCopy(got), want) {
				t.Errorf("listed %d names, want %d: %q", len(got), len(want), got)
			}
			if want := fmt.Sprintf("Voters for the poll \"Team dinner\": %d\n", count+1); !strings.HasPrefix(shown[0].content, want) {
				t.Errorf("content = %q, want it to start with %q", shown[0].content, want)
			}
		})
	}
}

// A page shorter than requested does not prove that no voter follows it.
func TestViewVoters_ContinuesAfterAShortPage(t *testing.T) {
	discord := newVotersDiscord("08/29 (Fri)")
	for i := range 60 {
		discord.addVoter(fmt.Sprintf("Member %03d", i), 1)
	}
	discord.intercept = func(_, path string, query url.Values) (*http.Response, error) {
		if isVotersPath(path) {
			query.Set("limit", "7")
		}
		return nil, nil
	}

	if got, want := listedNames(t, viewVoters(t, discord, viewVotersFromMenu(discord.poll()))), discord.nicknames(); !reflect.DeepEqual(got, want) {
		t.Errorf("names = %q, want %q", got, want)
	}
}

func TestViewVoters_SplitsAListTooLongForOneMessage(t *testing.T) {
	discord := newVotersDiscord("08/29 (Fri)")
	title := strings.Repeat("*", pollQuestionMaxLength)
	discord.poll().Poll.Question.Text = title
	for i := range 130 {
		discord.addVoter(fmt.Sprintf("%03d%s", i, strings.Repeat("_", 29)), 1)
	}

	shown := viewVoters(t, discord, viewVotersFromMenu(discord.poll()))

	if len(shown) < 2 {
		t.Fatalf("the list was shown in %d message, want it split", len(shown))
	}
	if got, want := listedNames(t, shown), discord.nicknames(); !reflect.DeepEqual(got, want) {
		t.Errorf("names = %q, want %q", got, want)
	}
	heading := "Voters for the poll \"" + strings.Repeat(`\*`, pollQuestionMaxLength) + "\": 130\n" + votersTestPollURL + "\n"
	for i, message := range shown {
		if !strings.HasPrefix(message.content, heading) {
			t.Errorf("message %d = %q, want it to name the poll", i, message.content)
		}
	}
}

func TestViewVoters_AcknowledgesBeforeSlowLookups(t *testing.T) {
	for name, build := range map[string]func(*votersDiscord) *discordgo.Interaction{
		"message menu": func(d *votersDiscord) *discordgo.Interaction { return viewVotersFromMenu(d.poll()) },
		"poll-voters":  func(*votersDiscord) *discordgo.Interaction { return viewVotersFromSlash(testPollMessageID) },
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				discord := newVotersDiscord("08/29 (Fri)", "08/30 (Sat)")
				discord.addVoter("Alice", 1)
				discord.addVoter("Bob", 2)
				discord.intercept = func(method, _ string, _ url.Values) (*http.Response, error) {
					if method == http.MethodGet {
						time.Sleep(4 * time.Second)
					}
					return nil, nil
				}
				start := time.Now()

				shown := viewVoters(t, discord, build(discord))

				if got := listedNames(t, shown); !reflect.DeepEqual(got, []string{"Alice", "Bob"}) {
					t.Errorf("names = %q, want both voters", got)
				}
				if elapsed := discord.acknowledgedAt.Sub(start); elapsed >= 3*time.Second {
					t.Errorf("acknowledged after %v, want it within Discord's 3 seconds", elapsed)
				}
			})
		})
	}
}

func TestViewVoters_WaitsOutARateLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		discord := newVotersDiscord("08/29 (Fri)")
		for i := range 30 {
			discord.addVoter(fmt.Sprintf("Member %03d", i), 1)
		}
		var lastLimited time.Time
		discord.intercept = func(_, path string, _ url.Values) (*http.Response, error) {
			if isMemberPath(path) && time.Since(lastLimited) > 5*time.Second {
				lastLimited = time.Now()
				return rateLimitedResponse(2 * time.Second), nil
			}
			return nil, nil
		}

		if got, want := listedNames(t, viewVoters(t, discord, viewVotersFromMenu(discord.poll()))), discord.nicknames(); !reflect.DeepEqual(got, want) {
			t.Errorf("names = %q, want %q", got, want)
		}
	})
}

func TestViewVoters_ShowsNoListWhenAnyVoterLookupFails(t *testing.T) {
	failOn := func(answerPath string, after bool, respond func() (*http.Response, error)) func(string, string, url.Values) (*http.Response, error) {
		return func(_, path string, query url.Values) (*http.Response, error) {
			if strings.HasSuffix(path, answerPath) && (query.Get("after") != "") == after {
				return respond()
			}
			return nil, nil
		}
	}
	serverError := func() (*http.Response, error) {
		return jsonResponse(http.StatusInternalServerError, map[string]any{}), nil
	}
	tests := []struct {
		name      string
		intercept func(method, path string, query url.Values) (*http.Response, error)
	}{
		{"the last answer fails", failOn("/answers/2", false, serverError)},
		{"a later page fails", failOn("/answers/1", true, serverError)},
		{"the connection is lost", failOn("/answers/2", false, func() (*http.Response, error) { return nil, errConnectionLost })},
		{"access is denied", failOn("/answers/2", false, func() (*http.Response, error) { return missingPermissionsResponse(), nil })},
		{"the response has no users", failOn("/answers/2", false, func() (*http.Response, error) { return jsonResponse(http.StatusOK, map[string]any{}), nil })},
		{"the response has an unreadable user", failOn("/answers/2", false, func() (*http.Response, error) {
			return jsonResponse(http.StatusOK, map[string]any{"users": []any{nil}}), nil
		})},
		{"paging does not advance", failOn("/answers/1", true, func() (*http.Response, error) {
			return jsonResponse(http.StatusOK, map[string]any{"users": []any{map[string]any{"id": "800000000000000119", "username": "last"}}}), nil
		})},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			discord := newVotersDiscord("08/29 (Fri)", "08/30 (Sat)")
			for i := range 120 {
				discord.addVoter(fmt.Sprintf("Member %03d", i), 1)
			}
			discord.intercept = tt.intercept

			assertOnlyContent(t, viewVoters(t, discord, viewVotersFromMenu(discord.poll())), votersTestFailure)
		})
	}

	t.Run("the poll has no answers to look up", func(t *testing.T) {
		discord := newVotersDiscord()
		assertOnlyContent(t, viewVoters(t, discord, viewVotersFromMenu(discord.poll())), votersTestFailure)
	})

	t.Run("in Japanese", func(t *testing.T) {
		discord := newVotersDiscord()
		interaction := viewVotersFromMenu(discord.poll())
		interaction.Locale = discordgo.Japanese
		assertOnlyContent(t, viewVoters(t, discord, interaction), "投票者を取得できませんでした。もう一度お試しください。")
	})
}

func TestViewVoters_ReportsAListThatCouldNotBeShownInFull(t *testing.T) {
	discord := newVotersDiscord("08/29 (Fri)")
	for i := range 250 {
		discord.addVoter(fmt.Sprintf("Member %03d", i), 1)
	}
	discord.intercept = func(method, path string, _ url.Values) (*http.Response, error) {
		if method == http.MethodPost && strings.HasPrefix(path, "webhooks/") {
			return missingPermissionsResponse(), nil
		}
		return nil, nil
	}

	assertOnlyContent(t, viewVoters(t, discord, viewVotersFromMenu(discord.poll())), votersTestFailure)
}

func rawResponse(body string) *http.Response {
	response := jsonResponse(http.StatusOK, nil)
	response.Body = io.NopCloser(strings.NewReader(body))
	return response
}

func TestViewVoters_NamesAVoterWhoseMemberResponseIsUnreadable(t *testing.T) {
	for name, body := range map[string]string{"null": "null", "empty": "", "truncated": `{"nick":`, "not JSON": "<html>"} {
		t.Run(name, func(t *testing.T) {
			discord := newVotersDiscord("08/29 (Fri)")
			discord.addVoter("Nickname", 1)
			unreadable := discord.addVoter("Unreadable nickname", 1)
			discord.users[unreadable].GlobalName = "Account name"
			usernameOnly := discord.addVoter("Another unreadable nickname", 1)
			discord.users[usernameOnly].GlobalName = ""
			discord.users[usernameOnly].Username = "username_only"
			discord.intercept = func(_, path string, _ url.Values) (*http.Response, error) {
				if strings.HasSuffix(path, "/members/"+unreadable) || strings.HasSuffix(path, "/members/"+usernameOnly) {
					return rawResponse(body), nil
				}
				return nil, nil
			}

			shown := viewVoters(t, discord, viewVotersFromMenu(discord.poll()))

			if got, want := listedNames(t, shown), []string{"Account name", "Nickname", "username_only"}; !reflect.DeepEqual(got, want) {
				t.Errorf("names = %q, want %q", got, want)
			}
			if want := "Voters for the poll \"Team dinner\": 3\n"; !strings.HasPrefix(shown[0].content, want) {
				t.Errorf("content = %q, want it to start with %q", shown[0].content, want)
			}
		})
	}
}

func TestViewVoters_SharesOneRateLimitAmongMemberLookups(t *testing.T) {
	const resetAfter = 5 * time.Second
	synctest.Test(t, func(t *testing.T) {
		discord := newVotersDiscord("08/29 (Fri)")
		discord.addVoter("Alice", 1)
		discord.addVoter("Bob", 1)
		var requestedAt []time.Time
		discord.intercept = func(_, path string, _ url.Values) (*http.Response, error) {
			if !isMemberPath(path) {
				return nil, nil
			}
			requestedAt = append(requestedAt, time.Now())
			response := jsonResponse(http.StatusOK, discord.members[path[strings.LastIndex(path, "/")+1:]])
			response.Header.Set("X-RateLimit-Remaining", "0")
			response.Header.Set("X-RateLimit-Reset-After", fmt.Sprint(resetAfter.Seconds()))
			return response, nil
		}

		viewVoters(t, discord, viewVotersFromMenu(discord.poll()))

		if len(requestedAt) != 2 || requestedAt[1].Sub(requestedAt[0]) < resetAfter {
			t.Errorf("members were requested at %v, want the second after the limit of the first is reset", requestedAt)
		}
	})
}

// newCrowdedVotersDiscord has enough voters that their list takes more than three messages.
func newCrowdedVotersDiscord() *votersDiscord {
	discord := newVotersDiscord("08/29 (Fri)")
	for i := range 200 {
		discord.addVoter(fmt.Sprintf("%03d%s", i, strings.Repeat("_", 29)), 1)
	}
	return discord
}

func isOriginalEdit(method, path string) bool {
	return method == http.MethodPatch && strings.HasSuffix(path, "/messages/@original")
}

func isFollowUpCreation(method, path string) bool {
	return method == http.MethodPost && strings.HasPrefix(path, "webhooks/")
}

func isFollowUpEdit(method, path string) bool {
	return method == http.MethodPatch && strings.HasPrefix(path, "webhooks/") && !isOriginalEdit(method, path)
}

func TestViewVoters_LeavesNoNamesWhenTheRestOfTheListCannotBeSent(t *testing.T) {
	discord := newCrowdedVotersDiscord()
	followUps := 0
	discord.intercept = func(method, path string, _ url.Values) (*http.Response, error) {
		if isFollowUpCreation(method, path) {
			if followUps++; followUps == 3 {
				return missingPermissionsResponse(), nil
			}
		}
		return nil, nil
	}

	shown := viewVoters(t, discord, viewVotersFromMenu(discord.poll()))

	if len(shown) != 3 {
		t.Fatalf("%d messages were shown, want the first one and two follow-ups", len(shown))
	}
	for i, message := range shown {
		if message.content != votersTestFailure {
			t.Errorf("message %d = %q, want %q", i, message.content, votersTestFailure)
		}
	}
}

func TestViewVoters_WithdrawsWhatItCanOfAnIncompleteList(t *testing.T) {
	tests := []struct {
		name      string
		intercept func(followUps int, method, path string) (*http.Response, error)
	}{
		{"a sent part cannot be edited", func(_ int, method, path string) (*http.Response, error) {
			if isFollowUpEdit(method, path) && strings.HasSuffix(path, "/messages/1") {
				return nil, errConnectionLost
			}
			return nil, nil
		}},
		{"a sent part is not returned", func(followUps int, method, path string) (*http.Response, error) {
			if isFollowUpCreation(method, path) && followUps == 1 {
				return rawResponse("null"), nil
			}
			return nil, nil
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			discord := newCrowdedVotersDiscord()
			followUps := 0
			discord.intercept = func(method, path string, _ url.Values) (*http.Response, error) {
				if isFollowUpCreation(method, path) {
					if followUps++; followUps == 3 {
						return missingPermissionsResponse(), nil
					}
				}
				return tt.intercept(followUps, method, path)
			}

			shown := viewVoters(t, discord, viewVotersFromMenu(discord.poll()))

			for _, i := range []int{0, len(shown) - 1} {
				if shown[i].content != votersTestFailure {
					t.Errorf("message %d = %q, want %q", i, shown[i].content, votersTestFailure)
				}
			}
		})
	}
}

// assertNoRequestURLLogged runs the handler and logs its error as the bot does.
func assertNoRequestURLLogged(t *testing.T, handle func() error) {
	t.Helper()
	var logged bytes.Buffer
	log.SetOutput(&logged)
	defer log.SetOutput(os.Stderr)

	if err := handle(); err != nil {
		log.Println(err)
	}

	if !strings.Contains(logged.String(), errConnectionLost.Error()) {
		t.Errorf("log %q does not report the failure", logged.String())
	}
	for _, secret := range []string{votersTestToken, "https://"} {
		if strings.Contains(logged.String(), secret) {
			t.Errorf("log %q contains %q", logged.String(), secret)
		}
	}
}

func TestViewVoters_LogsNoInteractionToken(t *testing.T) {
	fromMenu := func(d *votersDiscord) *discordgo.Interaction { return viewVotersFromMenu(d.poll()) }
	failedFollowUp := false
	followUps := 0
	tests := []struct {
		name        string
		interaction func(*votersDiscord) *discordgo.Interaction
		lost        func(method, path string) bool
	}{
		{"deferring the reply", fromMenu, func(method, path string) bool {
			return method == http.MethodPost && strings.HasPrefix(path, "interactions/")
		}},
		{"refusing an unusable reference", func(*votersDiscord) *discordgo.Interaction {
			return viewVotersFromSlash("not a message")
		}, isOriginalEdit},
		{"refusing a message without a poll", func(d *votersDiscord) *discordgo.Interaction {
			d.poll().Poll = nil
			return viewVotersFromMenu(d.poll())
		}, isOriginalEdit},
		{"reporting a failed lookup", fromMenu, func(method, path string) bool {
			return isVotersPath(path) || isOriginalEdit(method, path)
		}},
		{"showing the list", fromMenu, isOriginalEdit},
		{"sending the rest of the list", fromMenu, isFollowUpCreation},
		{"reporting the rest as missing", fromMenu, func(method, path string) bool {
			failedFollowUp = failedFollowUp || isFollowUpCreation(method, path)
			return isFollowUpCreation(method, path) || failedFollowUp && isOriginalEdit(method, path)
		}},
		{"withdrawing a sent part", fromMenu, func(method, path string) bool {
			if isFollowUpCreation(method, path) {
				followUps++
				return followUps == 2
			}
			return isFollowUpEdit(method, path)
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			discord := newCrowdedVotersDiscord()
			interaction := tt.interaction(discord)
			discord.intercept = func(method, path string, _ url.Values) (*http.Response, error) {
				if tt.lost(method, path) {
					return nil, errConnectionLost
				}
				return nil, nil
			}

			assertNoRequestURLLogged(t, func() error {
				return HandleCommand(discord.session(t), interaction, testBotUser)
			})
		})
	}

	t.Run("suggesting polls", func(t *testing.T) {
		discord := newVotersDiscord("08/29 (Fri)")
		interaction := viewVotersFromSlash("")
		interaction.Type = discordgo.InteractionApplicationCommandAutocomplete
		// The candidates are cached by channel, so this one is shared with no other test.
		interaction.ChannelID = "111111111111111117"
		discord.intercept = func(method, _ string, _ url.Values) (*http.Response, error) {
			if method == http.MethodGet {
				return jsonResponse(http.StatusOK, []any{}), nil
			}
			return nil, errConnectionLost
		}

		assertNoRequestURLLogged(t, func() error {
			return HandleAutocomplete(discord.session(t), interaction, testBotUser)
		})
	})
}

func TestViewVoters_NamesVotersAsTheServerDoes(t *testing.T) {
	discord := newVotersDiscord("08/29 (Fri)")
	discord.addVoter("Nickname", 1)
	noNickname := discord.addVoter("", 1)
	discord.users[noNickname].GlobalName = "Account name"
	usernameOnly := discord.addVoter("", 1)
	discord.users[usernameOnly].GlobalName = ""
	discord.users[usernameOnly].Username = "username_only"
	left := discord.addVoter("Forgotten nickname", 1)
	discord.users[left].GlobalName = "Left the server"
	delete(discord.members, left)
	unavailable := discord.addVoter("Unavailable nickname", 1)
	discord.users[unavailable].GlobalName = "Lookup failed"
	discord.intercept = func(_, path string, _ url.Values) (*http.Response, error) {
		if strings.HasSuffix(path, "/members/"+unavailable) {
			return jsonResponse(http.StatusServiceUnavailable, map[string]any{}), nil
		}
		return nil, nil
	}

	shown := viewVoters(t, discord, viewVotersFromMenu(discord.poll()))

	if got, want := listedNames(t, shown), []string{"Account name", "Left the server", "Lookup failed", "Nickname", "username_only"}; !reflect.DeepEqual(got, want) {
		t.Errorf("names = %q, want %q", got, want)
	}
	if want := "Voters for the poll \"Team dinner\": 5\n"; !strings.HasPrefix(shown[0].content, want) {
		t.Errorf("content = %q, want it to start with %q", shown[0].content, want)
	}
}

func TestViewVoters_AnswersWhileTheInteractionIsValid(t *testing.T) {
	tests := []struct {
		name  string
		stuck func(path string) bool
		block func() (*http.Response, error)
		want  []string
	}{
		{
			name:  "member lookups are rate limited for too long",
			stuck: isMemberPath,
			block: func() (*http.Response, error) { return rateLimitedResponse(time.Hour), nil },
			want:  []string{"Account 800000000000000000", "Account 800000000000000001"},
		},
		{
			name:  "member lookups hang",
			stuck: isMemberPath,
			block: func() (*http.Response, error) { time.Sleep(time.Hour); return nil, errConnectionLost },
			want:  []string{"Account 800000000000000000", "Account 800000000000000001"},
		},
		{
			name:  "voter lookups are rate limited for too long",
			stuck: isVotersPath,
			block: func() (*http.Response, error) { return rateLimitedResponse(time.Hour), nil },
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				discord := newVotersDiscord("08/29 (Fri)")
				discord.addVoter("Alice", 1)
				discord.addVoter("Bob", 1)
				discord.intercept = func(_, path string, _ url.Values) (*http.Response, error) {
					if tt.stuck(path) {
						return tt.block()
					}
					return nil, nil
				}
				start := time.Now()

				shown := viewVoters(t, discord, viewVotersFromMenu(discord.poll()))

				if tt.want == nil {
					assertOnlyContent(t, shown, votersTestFailure)
				} else if got := listedNames(t, shown); !reflect.DeepEqual(got, tt.want) {
					t.Errorf("names = %q, want the account names %q", got, tt.want)
				}
				if elapsed := shown[len(shown)-1].shownAt.Sub(start); elapsed >= interactionTokenTTL {
					t.Errorf("answered after %v, want it before the interaction expires", elapsed)
				}
				// The request given up on must end within the test.
				time.Sleep(2 * time.Hour)
			})
		})
	}
}

func TestViewVoters_ShowsTitlesAndNamesLiterallyWithoutNotifying(t *testing.T) {
	texts := []string{
		"@everyone", "@here", "<@800000000000000000>", "<@&800000000000000000>", "<#800000000000000000>",
		"**bold** _it_ ~~no~~ ||spoiler||", "`code`", "# heading", "-# small", "- item", "1. item", "> quote",
		"[link](https://example.com)", "https://example.com", `back\slash`, "<t:0:R>", ":smile:", "100% %s",
	}
	discord := newVotersDiscord("08/29 (Fri)")
	for _, text := range texts {
		discord.addVoter(text, 1)
	}

	for _, title := range texts {
		discord.poll().Poll.Question.Text = title
		discord.shown = nil
		shown := viewVoters(t, discord, viewVotersFromMenu(discord.poll()))

		if got, want := listedNames(t, shown), sortedCopy(texts); !reflect.DeepEqual(got, want) {
			t.Errorf("names = %q, want %q", got, want)
		}
		if want := "Voters for the poll \"" + escapeMarkdown(title) + "\": "; !strings.HasPrefix(shown[0].content, want) {
			t.Errorf("content = %q, want it to start with %q", shown[0].content, want)
		}
		for _, message := range shown {
			if mentions := message.allowedMentions; mentions == nil || len(mentions.Parse)+len(mentions.Roles)+len(mentions.Users) != 0 {
				t.Errorf("allowed mentions = %+v, want none allowed", mentions)
			}
		}
	}
}

func TestViewVoters_NeverAllowsMentionsInFollowUps(t *testing.T) {
	discord := newVotersDiscord("08/29 (Fri)")
	for i := range 250 {
		discord.addVoter(fmt.Sprintf("@everyone %03d", i), 1)
	}

	shown := viewVoters(t, discord, viewVotersFromMenu(discord.poll()))

	if len(shown) < 2 {
		t.Fatalf("the list was shown in %d message, want it split", len(shown))
	}
	for i, message := range shown {
		if mentions := message.allowedMentions; mentions == nil || len(mentions.Parse) != 0 {
			t.Errorf("message %d: allowed mentions = %+v, want none allowed", i, mentions)
		}
	}
}

func TestViewVoters_RejectsOtherTargets(t *testing.T) {
	const otherMessageID = "222222222222222223"
	message := func(change func(*discordgo.Message)) func(*votersDiscord) *discordgo.Message {
		return func(d *votersDiscord) *discordgo.Message {
			changed := *d.poll()
			changed.ID = otherMessageID
			change(&changed)
			d.messages[otherMessageID] = &changed
			return &changed
		}
	}
	tests := []struct {
		name   string
		target func(*votersDiscord) *discordgo.Message
		want   string
		wantJa string
	}{
		{
			name:   "message without a poll",
			target: message(func(m *discordgo.Message) { m.Poll = nil }),
			want:   "This message doesn't have a poll.",
			wantJa: "このメッセージには投票がありません。",
		},
		{
			name:   "poll of another user or bot",
			target: message(func(m *discordgo.Message) { m.Author = &discordgo.User{ID: "someone-else"} }),
			want:   "Only polls created by this bot can be used here.",
			wantJa: "対象にできるのは、このBotが作成した投票のみです。",
		},
		{
			name:   "poll of an unknown author",
			target: message(func(m *discordgo.Message) { m.Author = nil }),
			want:   "Only polls created by this bot can be used here.",
			wantJa: "対象にできるのは、このBotが作成した投票のみです。",
		},
		{
			name: "deleted poll",
			target: func(d *votersDiscord) *discordgo.Message {
				deleted := d.poll()
				delete(d.messages, deleted.ID)
				return deleted
			},
			want:   votersTestTargetGone,
			wantJa: "このチャンネルでその投票メッセージを見つけられませんでした。",
		},
	}
	for _, tt := range tests {
		for locale, want := range map[discordgo.Locale]string{discordgo.EnglishUS: tt.want, discordgo.Japanese: tt.wantJa} {
			t.Run(fmt.Sprintf("%s %s", tt.name, locale), func(t *testing.T) {
				discord := newVotersDiscord("08/29 (Fri)")
				discord.addVoter("Alice", 1)
				target := tt.target(discord)
				for _, interaction := range []*discordgo.Interaction{viewVotersFromMenu(target), viewVotersFromSlash(target.ID)} {
					interaction.Locale = locale
					discord.shown = nil
					assertOnlyContent(t, viewVoters(t, discord, interaction), want)
				}
			})
		}
	}
}

func TestViewVoters_RejectsReferencesOutsideTheChannel(t *testing.T) {
	const otherChannelID = "111111111111111119"
	discord := newVotersDiscord("08/29 (Fri)")
	discord.addVoter("Alice", 1)
	elsewhere := *discord.poll()
	elsewhere.ID = "222222222222222224"
	elsewhere.ChannelID = otherChannelID
	discord.messages[elsewhere.ID] = &elsewhere

	invalid := "That doesn't look like a message in this channel. Use a message link or ID from this channel."
	for reference, want := range map[string]string{
		elsewhere.ID: votersTestTargetGone,
		buildMessageURL(testGuildID, otherChannelID, elsewhere.ID): invalid,
		"not a message": invalid,
	} {
		discord.shown = nil
		assertOnlyContent(t, viewVoters(t, discord, viewVotersFromSlash(reference)), want)
	}
}

func TestViewVoters_LogsNothingAboutVoters(t *testing.T) {
	var logged bytes.Buffer
	log.SetOutput(&logged)
	defer log.SetOutput(os.Stderr)

	for _, failing := range []func(path string) bool{isVotersPath, isMemberPath} {
		discord := newVotersDiscord("08/29 (Fri)")
		for range 3 {
			discord.addVoter("Secret nickname", 1)
		}
		discord.intercept = func(_, path string, query url.Values) (*http.Response, error) {
			if failing(path) && (isMemberPath(path) || query.Get("after") != "") {
				return nil, errConnectionLost
			}
			return nil, nil
		}
		logged.Reset()

		viewVoters(t, discord, viewVotersFromMenu(discord.poll()))

		if logged.Len() == 0 {
			t.Error("the failure was not logged")
		}
		for id, user := range discord.users {
			for _, secret := range []string{id, user.Username, user.GlobalName, "Secret nickname"} {
				if strings.Contains(logged.String(), secret) {
					t.Errorf("log %q names the voter with %q", logged.String(), secret)
				}
			}
		}
	}
}

func TestViewVotersCommands(t *testing.T) {
	definitions := CommandDefinitions()
	find := func(name string) *discordgo.ApplicationCommand {
		i := slices.IndexFunc(definitions, func(c *discordgo.ApplicationCommand) bool { return c.Name == name })
		if i < 0 {
			t.Fatalf("command %q is not defined", name)
		}
		return definitions[i]
	}

	menu := find("View Voters")
	if menu.Type != discordgo.MessageApplicationCommand {
		t.Errorf("View Voters has type %v, want a message command", menu.Type)
	}
	if menu.NameLocalizations == nil || (*menu.NameLocalizations)[discordgo.Japanese] != "投票者を表示" {
		t.Errorf("View Voters localizations = %v, want 投票者を表示 in Japanese", menu.NameLocalizations)
	}

	slash := find("poll-voters")
	assertCommandDescriptions(t, slash,
		descriptionCase{"poll-voters", "Show who has voted in a poll (only you see the list)", "投票者の人数と名前を表示する（自分にのみ表示）"},
		[]descriptionCase{{"message", messageOptionDescription, messageOptionDescriptionJa}})
	if slash.Type != discordgo.ChatApplicationCommand {
		t.Errorf("poll-voters has type %v, want a slash command", slash.Type)
	}
	if want := []*discordgo.ApplicationCommandOption{messageOption()}; !reflect.DeepEqual(slash.Options, want) {
		t.Errorf("poll-voters options = %+v, want the message option of the other commands", slash.Options)
	}
	for _, command := range []*discordgo.ApplicationCommand{menu, slash} {
		if command.DefaultMemberPermissions != nil {
			t.Errorf("%s is restricted to permissions %d, want it open to everyone", command.Name, *command.DefaultMemberPermissions)
		}
	}
}
