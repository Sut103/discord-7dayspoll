package poll

import (
	"os"
	"testing"
	"time"
)

// The host zone is pinned to UTC+14, which is never UTC and gives a different calendar date than UTC
// for the test instants. Without it, a UTC host would make the default-time-zone tests pass even if
// the default were the host zone.
func TestMain(m *testing.M) {
	time.Local = time.FixedZone("TestHost", 14*60*60)
	os.Exit(m.Run())
}
