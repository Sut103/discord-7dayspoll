package schedule

import "errors"

var (
	ErrInvalidScheduleFormat   = errors.New("invalid event date or time format")
	ErrScheduleEndsBeforeStart = errors.New("event must end after it starts")
)
