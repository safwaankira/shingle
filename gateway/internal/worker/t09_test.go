package worker

import (
	"context"
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/safwaankira/shingle/gateway/internal/chain"
)

func govDAOHelp(t *testing.T) chain.HelpDoc {
	b, err := os.ReadFile("../../testdata/help_govdao.json")
	if err != nil {
		t.Fatal(err)
	}
	var h chain.HelpDoc
	if err := json.Unmarshal(b, &h); err != nil {
		t.Fatal(err)
	}
	return h
}

// copyingModel answers like the model that failed on r/gov/dao: it copies
// each function's params object from the prompt verbatim into its reply.
type copyingModel struct{ prompt string }

var fnsBlock = regexp.MustCompile(`(?s)Callable functions \(\$help&json\):\n<untrusted id="[0-9a-f]+">\n(.*?)\n</untrusted`)

func (m *copyingModel) Complete(ctx context.Context, system, user string) (Reply, error) {
	m.prompt = user
	sub := fnsBlock.FindStringSubmatch(user)
	var fns []map[string]json.RawMessage
	if len(sub) == 2 {
		_ = json.Unmarshal([]byte(sub[1]), &fns)
	}
	pick := map[string]string{"MustVoteOnProposalSimple": "write", "InAllowedDAOs": "read"}
	var skills []string
	for _, f := range fns {
		var name string
		_ = json.Unmarshal(f["name"], &name)
		kind, ok := pick[name]
		if !ok {
			continue
		}
		skills = append(skills, `{"id":"`+strings.ToLower(name)+`","kind":"`+kind+`","function":"`+name+`","params":`+string(f["params"])+`,"description":"Uses `+name+` on gno.land."}`)
	}
	return Reply{Text: `{"name":"GovDAO","description":"Governance proposals and votes on gno.land.","skills":[` + strings.Join(skills, ",") + `]}`,
		Provider: "fake", Model: "fake"}, nil
}

// T09 pre-step 1: with the recorded r/gov/dao $help&json, the params given
// to the model carry no "doc" field, so a reply that copies them validates.
func TestGovDAOParamsWithoutDoc(t *testing.T) {
	const dao = "gno.land/r/gov/dao"
	m := &copyingModel{}
	tx := &fakeTx{fail: map[string]error{}}
	w := &Worker{Chain: &fakeChain{tasks: []Task{task(4, dao, StateSubmitted)}, help: map[string]chain.HelpDoc{dao: govDAOHelp(t)}, height: 10},
		Query: &fakeQuery{}, Tx: tx, Model: m, Registry: reg}
	if err := w.Once(context.Background()); err != nil {
		t.Fatal(err)
	}
	sub := fnsBlock.FindStringSubmatch(m.prompt)
	if len(sub) != 2 || strings.Contains(sub[1], `"doc":""`) || !strings.Contains(sub[1], `"params":[{"name":"pid","type":"int64"},{"name":"option","type":"string"}]`) {
		t.Fatalf("functions block: %.400s", sub)
	}
	last := tx.calls[len(tx.calls)-1]
	if last.fn != "CompleteDraft" || !strings.Contains(last.args[3], "mustvoteonproposalsimple\twrite\tMustVoteOnProposalSimple\tpid:int64,option:string") {
		t.Fatalf("calls %+v", tx.calls)
	}
}

// T09 pre-step 2: the exact token gno.land is allowed; other bare domains
// and gno.land joined to a label or path are still refused.
func TestCheckTextGnoLand(t *testing.T) {
	ok := []string{"Wraps GNOT on gno.land.", "GNO.LAND governance", "gno.land", "(gno.land) and gno.land, too"}
	bad := []string{"see evil.com", "sub.gno.land", "gno.land/r/x", "gno.land.io", "gno.land.dev", "Visit gno.land or example.org", "x-gno.land", "gno.landing.com"}
	for _, s := range ok {
		var errs []string
		checkText(&errs, "d", s, 300, 300)
		if len(errs) != 0 {
			t.Errorf("%q refused: %v", s, errs)
		}
	}
	for _, s := range bad {
		var errs []string
		checkText(&errs, "d", s, 300, 300)
		if len(errs) == 0 {
			t.Errorf("%q allowed", s)
		}
	}
}
