package privacy

import (
	"strings"
	"testing"
)

func TestNoticeDescribesMarkedFarmsAndTheirFiles(t *testing.T) {
	if Version != 6 {
		t.Errorf("version %d: farm files were introduced in 6", Version)
	}
	for _, want := range []string{"Marked farms:", "Platform Admin", "audit trail", "photos or PDF documents", "withdraws the verification", "apply to a program with one of your farms"} {
		if !strings.Contains(Text(), want) {
			t.Errorf("the notice lacks %q", want)
		}
	}
}
