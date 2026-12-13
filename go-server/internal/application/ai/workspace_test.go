package ai

import (
	"testing"

	"go-server/internal/domain/curation"
)

func TestWorkspaceEvidence(t *testing.T) {
	refs := []curation.Evidence{{ID: 42}}
	for _, ids := range []string{"[]", "[0]", "[1,2]", "[-1]"} {
		if _, err := parseWorkspace(`{"title":"A","reason":"B","draft":"C","citations":`+ids+"}", refs); err == nil {
			t.Errorf("accepted %s", ids)
		}
	}
	r, err := parseWorkspace(`{"title":"A","reason":"B","draft":"C","citations":[1,1]}`, refs)
	if err != nil || len(r.Evidence) != 1 || r.Evidence[0].ID != 42 {
		t.Fatal("citation mapping failed")
	}
}
