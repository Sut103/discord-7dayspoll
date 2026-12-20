package poll

import (
	"os"
	"testing"
	"time"
)

func TestMain(m *testing.M) {
	time.Local = time.FixedZone("TestHost", 14*60*60)
	os.Exit(m.Run())
}
