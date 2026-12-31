package schedule

import "time"

// minPollDurationHours is the lower bound this bot enforces for a poll's
// duration when clamping it to fit before a linked scheduled event.
const minPollDurationHours = 1

// ClampPollDurationToEvent floors durationHours so the poll's expiry never
// exceeds eventStart, guaranteeing pollDeadline <= eventStart. Falls back to
// minPollDurationHours instead of a non-positive value when eventStart is
// imminent or already passed.
func ClampPollDurationToEvent(durationHours int, eventStart, now time.Time) int {
	remainingHours := int(eventStart.Sub(now).Hours()) // truncates toward zero == floor
	if remainingHours < minPollDurationHours {
		remainingHours = minPollDurationHours
	}
	if durationHours > remainingHours {
		durationHours = remainingHours
	}
	return durationHours
}
