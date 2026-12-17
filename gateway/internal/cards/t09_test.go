package cards

import (
	"context"
	"encoding/json"
	"testing"
)

// T09: a realm with more than 32 exported functions (r/gnoland/boards2/v0
// has 51) still gets an UNVERIFIED auto card, capped at 32 skills.
func TestAutoCardCapsSkills(t *testing.T) {
	const boards = "gno.land/r/gnoland/boards2/v0"
	f := newFake(t)
	f.rpc["vm/qrender|"+boards+":agent-card"] = "qrender_wugnot_agentcard_404.json"
	f.web["/r/gnoland/boards2/v0$help&json"] = "help_boards2.json"
	c, err := f.resolver().Resolve(context.Background(), boards)
	if err != nil || c.Trust != Unverified {
		t.Fatalf("%v %v", c.Trust, err)
	}
	var m struct {
		Skills []any `json:"skills"`
	}
	if err := json.Unmarshal(c.JSON, &m); err != nil || len(m.Skills) != maxSkills {
		t.Fatalf("skills %d (%v), want %d", len(m.Skills), err, maxSkills)
	}
}
