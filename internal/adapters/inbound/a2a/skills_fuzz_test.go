package a2a

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/a2aproject/a2a-go/v2/a2a"
	"github.com/a2aproject/a2a-go/v2/a2asrv"

	"github.com/claudioed/node-topology/internal/adapters/outbound/memory"
	"github.com/claudioed/node-topology/internal/application/usecases"
	"github.com/claudioed/node-topology/internal/domain/node"
	"github.com/claudioed/node-topology/internal/domain/region"
	"github.com/claudioed/node-topology/internal/domain/servicearea"
)

var fuzzNow = time.Date(2026, 10, 24, 12, 0, 0, 0, time.UTC)

// fuzzWorld is two regions: the north one holds an ACTIVE delivery station that serves postal prefix 013 and a PROPOSED
// one, the south one an ACTIVE sortation centre. It runs over the in-memory repositories (the real use cases, no
// database) and is only read afterwards, so one copy serves every fuzz iteration. It returns the north region's id.
func fuzzWorld(tb testing.TB) (Deps, string) {
	tb.Helper()
	store := memory.NewStore()
	d := usecases.Deps{
		Nodes: store.Nodes(), Lanes: store.Lanes(), ServiceAreas: store.ServiceAreas(), Regions: store.Regions(),
		Outbox: store.Outbox(), UoW: store.UnitOfWork(), Clock: memory.NewClock(fuzzNow), IDs: &memory.SequentialIDs{},
	}
	ctx := context.Background()
	reg, err := usecases.NewDefineRegion(d).Execute(ctx, usecases.DefineRegionCommand{Code: "NORTH", Name: "North"})
	if err != nil {
		tb.Fatalf("region: %v", err)
	}
	south, err := usecases.NewDefineRegion(d).Execute(ctx, usecases.DefineRegionCommand{Code: "SOUTH", Name: "South"})
	if err != nil {
		tb.Fatalf("region: %v", err)
	}
	register := func(typ node.Type, regionID string, postal string) usecases.RegisterNodeCommand {
		return usecases.RegisterNodeCommand{
			Type: typ, Operator: node.OperatorNetwork, RegionID: region.ID(regionID), Timezone: "America/Sao_Paulo",
			Location: node.GeoLocation{PostalCode: postal, CountryCode: "BR"},
		}
	}
	ds, err := usecases.NewRegisterNode(d).Execute(ctx, register(node.DeliveryStation, reg.RegionID, "01550"))
	if err != nil {
		tb.Fatalf("node: %v", err)
	}
	if _, err = usecases.NewRegisterNode(d).Execute(ctx, register(node.DeliveryStation, reg.RegionID, "01551")); err != nil {
		tb.Fatalf("node: %v", err)
	}
	sc, err := usecases.NewRegisterNode(d).Execute(ctx, register(node.SortationCenter, south.RegionID, "80010"))
	if err != nil {
		tb.Fatalf("node: %v", err)
	}
	for _, id := range []string{ds.NodeID, sc.NodeID} {
		if _, err = usecases.NewActivateNode(d).Execute(ctx, node.ID(id)); err != nil {
			tb.Fatalf("activate: %v", err)
		}
	}
	if _, err = usecases.NewAssignServiceArea(d).Execute(ctx, usecases.AssignServiceAreaCommand{
		PostalPrefix: servicearea.PostalPrefix("013"), DeliveryStationNodeID: node.ID(ds.NodeID), AssignmentVersion: 1,
	}); err != nil {
		tb.Fatalf("assign: %v", err)
	}
	return Deps{
		GetNode: usecases.NewGetNode(d.Nodes), ListNodes: usecases.NewListNodes(d.Nodes), ResolveServiceArea: usecases.NewResolveServiceArea(d.ServiceAreas),
	}, reg.RegionID
}

// FuzzParseSkillRequestText: a text part holding any string never panics the request parser; an accepted request names
// a skill and came from valid JSON; a rejected one is a 400 malformed-skill-request problem and a zero request.
func FuzzParseSkillRequestText(f *testing.F) {
	for _, s := range []string{
		``, `{}`, `{"skill":"serving_station","arguments":{"postalPrefix":"013"}}`, `{"skill":""}`, `{"skill":"x"} {}`,
		`{"skill":"x","extra":1}`, `[]`, `null`, "\x00", `{"skill":"x"}}`,
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, text string) {
		ec := &a2asrv.ExecutorContext{Message: a2a.NewMessage(a2a.MessageRoleUser, a2a.NewTextPart(text))}
		req, p := parseSkillRequest(ec)
		if p != nil {
			if p.Status != 400 || p.Type != "malformed-skill-request" || req.Skill != "" || req.Arguments != nil {
				t.Fatalf("rejected %q with %+v and a non-zero request %+v", text, p, req)
			}
			return
		}
		if req.Skill == "" || !json.Valid([]byte(text)) {
			t.Fatalf("accepted %q as %+v", text, req)
		}
	})
}

// FuzzSkillArguments: arbitrary argument bytes to either skill never panic and never end in an internal error: they come
// back as a result or as a 400 (unusable arguments) / 404 (unassigned prefix) / 422 (a filter that is not an enumeration
// value) problem. Over a healthy store an unusable argument is never a 500.
func FuzzSkillArguments(f *testing.F) {
	deps, _ := fuzzWorld(f)
	for _, s := range []string{
		``, `{}`, `{"postalPrefix":"013"}`, `{"postalPrefix":"999"}`, `{"postalPrefix":" "}`, `{"postalPrefix":"a\u0000b"}`, `{"postalPrefix":1}`,
		`{"type":"DELIVERY_STATION","status":"ACTIVE"}`, `{"type":"x"}`, `{"regionId":"r","status":"NOPE"}`, `{"type":null}`, `[]`, `{"x":1}`, `{}}`,
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, raw []byte) {
		ctx := context.Background()
		if _, p := deps.servingStation(ctx, raw); p != nil && p.Status != 400 && p.Status != 404 {
			t.Fatalf("serving_station(%q) = %+v, want a result, 400 or 404", raw, p)
		}
		if _, p := deps.findNodes(ctx, raw); p != nil && p.Status != 400 && p.Status != 422 {
			t.Fatalf("find_nodes(%q) = %+v, want a result, 400 or 422", raw, p)
		}
	})
}

// FuzzAnswerTextPart: a whole delegation (any text in the first part) is always answered, never raised: the reply is one
// agent message with a data part and a text summary, whose envelope carries exactly one of a result and a problem.
func FuzzAnswerTextPart(f *testing.F) {
	deps, _ := fuzzWorld(f)
	for _, s := range []string{
		``, `{"skill":"serving_station","arguments":{"postalPrefix":"013"}}`, `{"skill":"find_nodes","arguments":{}}`,
		`{"skill":"find_nodes","arguments":{"type":"x"}}`, `{"skill":"nope"}`, `not json`, `{"skill":"find_nodes","arguments":[]}`,
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, text string) {
		ec := &a2asrv.ExecutorContext{Message: a2a.NewMessage(a2a.MessageRoleUser, a2a.NewTextPart(text))}
		msg, ok := answer(context.Background(), deps, ec).(*a2a.Message)
		if !ok || msg.Role != a2a.MessageRoleAgent || len(msg.Parts) != 2 {
			t.Fatalf("answer(%q) = %#v, want one agent message with a data and a text part", text, msg)
		}
		data, isData := msg.Parts[0].Content.(a2a.Data)
		if _, isText := msg.Parts[1].Content.(a2a.Text); !isData || !isText {
			t.Fatalf("answer(%q) parts are %T and %T", text, msg.Parts[0].Content, msg.Parts[1].Content)
		}
		raw, err := json.Marshal(data.Value)
		if err != nil {
			t.Fatalf("envelope does not marshal: %v", err)
		}
		var env struct {
			Data    map[string]any `json:"data"`
			Problem map[string]any `json:"problem"`
		}
		if err := json.Unmarshal(raw, &env); err != nil {
			t.Fatalf("envelope %s: %v", raw, err)
		}
		if hasData, hasProblem := len(env.Data) > 0, env.Problem != nil; hasData == hasProblem {
			t.Fatalf("answer(%q) envelope %s has data=%v problem=%v, want exactly one", text, raw, hasData, hasProblem)
		}
		if p := env.Problem; p != nil && strings.HasPrefix(p["type"].(string), "internal") {
			t.Fatalf("answer(%q) is an internal error over a healthy store: %v", text, p)
		}
	})
}

// FuzzFindNodesFilters: a type or status that is not an enumeration value is a 422 problem; any other combination
// answers with a count that matches its list, and every node listed matches every filter that is set (the filters
// combine with AND; the adapter drops and rewrites none of them).
func FuzzFindNodesFilters(f *testing.F) {
	deps, north := fuzzWorld(f)
	for _, s := range [][3]string{
		{"", "", ""}, {"DELIVERY_STATION", "", "ACTIVE"}, {"DELIVERY_STATION", "", "PROPOSED"}, {"SORTATION_CENTER", "", ""}, {"", "@", ""},
		{"", "@", "ACTIVE"}, {"delivery_station", "", ""}, {"", "region-2", "ACTIVE"}, {"", "\u00e9", ""},
	} {
		f.Add(s[0], s[1], s[2])
	}
	f.Fuzz(func(t *testing.T, typ, regionID, status string) {
		if regionID == "@" { // the north region
			regionID = north
		}
		raw, err := json.Marshal(findNodesArgs{Type: typ, RegionID: regionID, Status: status})
		if err != nil || !utf8.ValidString(typ+regionID+status) {
			t.Skip() // JSON text is UTF-8; a client would have replaced the bytes
		}
		got, p := deps.findNodes(context.Background(), raw)
		switch {
		case strings.ContainsRune(typ+regionID+status, 0):
			wantProblem(t, p, 400, typ, regionID, status)
		case typ != "" && !node.Type(typ).Valid() || status != "" && !node.Status(status).Valid():
			wantProblem(t, p, 422, typ, regionID, status)
		default:
			checkFound(t, got, p, typ, regionID, status)
		}
	})
}

func wantProblem(t *testing.T, p *problem, status int, filters ...string) {
	t.Helper()
	if p == nil || p.Status != status {
		t.Fatalf("find_nodes(%q) = %+v, want a %d problem", filters, p, status)
	}
}

// checkFound: an answer is a result whose count matches its list and whose every node matches every filter set.
func checkFound(t *testing.T, got nodeList, p *problem, typ, regionID, status string) {
	t.Helper()
	if p != nil || got.Count != len(got.Nodes) {
		t.Fatalf("find_nodes(%q, %q, %q) = %+v, %+v", typ, regionID, status, got, p)
	}
	for _, n := range got.Nodes {
		if typ != "" && n.NodeType != typ || status != "" && n.Status != status || regionID != "" && n.RegionID != regionID {
			t.Fatalf("find_nodes(%q, %q, %q) returned %+v", typ, regionID, status, n)
		}
	}
}
