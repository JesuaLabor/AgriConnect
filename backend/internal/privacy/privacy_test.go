package privacy

import (
	"strings"
	"testing"
)

func TestNoticeVersionFiveDescribesMarkedFarms(t *testing.T) {
	if Version != 5 {
		t.Errorf("version %d: marked farms were introduced in 5", Version)
	}
	for _, want := range []string{"Marked farms:", "Platform Admin", "audit trail"} {
		if !strings.Contains(Text(), want) {
			t.Errorf("the notice lacks %q", want)
		}
	}
}
