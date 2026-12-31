package poll

import "testing"

func TestScheduleFieldMaxLengths(t *testing.T) {
	if dateFieldMaxLength != 5 {
		t.Errorf("dateFieldMaxLength = %d, want 5", dateFieldMaxLength)
	}
	if timeFieldMaxLength != 5 {
		t.Errorf("timeFieldMaxLength = %d, want 5", timeFieldMaxLength)
	}
}
