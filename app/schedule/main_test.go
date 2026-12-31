package schedule

import (
	"os"
	"testing"
	"time"
)

// The host zone is pinned to UTC+14, which is never UTC. Without it, a UTC host would let a
// calculation that falls back to the host zone pass the cases that expect UTC.
func TestMain(m *testing.M) {
	time.Local = time.FixedZone("TestHost", 14*60*60)
	os.Exit(m.Run())
}
