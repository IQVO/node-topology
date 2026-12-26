package mcp_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/claudioed/node-topology/internal/application/usecases"
	"github.com/claudioed/node-topology/internal/domain/node"
	"github.com/claudioed/node-topology/internal/domain/region"
)

var fuzzTools = []string{"get_node", "list_nodes", "list_lanes", "resolve_service_area", "get_region", "list_regions", "get_disruption", "list_disruptions", "no_such_tool"}

// FuzzToolCallRawArguments: any JSON arguments to any tool name never panic the server and never poison the session: a
// well-formed call afterwards still answers from the seeded world.
func FuzzToolCallRawArguments(f *testing.F) {
	for i, s := range []string{
		`{}`, `{"nodeId":"node-1"}`, `{"type":"DELIVERY_STATION","status":"ACTIVE"}`, `{"origin":"a","destination":"b"}`, `{"postalPrefix":"013"}`,
		`{"regionId":1}`, `{"type":["x"]}`, `{"nodeId":1e999}`, `[]`, `null`, `"x"`, `{"nodeId":null,"unknown":true}`,
	} {
		f.Add(uint8(i), []byte(s))
	}
	f.Fuzz(func(t *testing.T, toolIdx uint8, args []byte) {
		if !json.Valid(args) {
			t.Skip()
		}
		h, w := withWorld(t)
		_, _ = h.session.CallTool(context.Background(), &sdk.CallToolParams{Name: fuzzTools[int(toolIdx)%len(fuzzTools)], Arguments: json.RawMessage(args)})
		if got := h.ok(t, "get_region", map[string]any{"regionId": w.regionID}); got["regionId"] != w.regionID {
			t.Fatalf("the session answers %v after a fuzzed call", got)
		}
	})
}

// FuzzListNodesFilters: a type or status that is not an enumeration value is refused as validation-failed (a tool
// error, never a transport error) and any other combination answers; every node an answer carries matches every set
// filter (the filters combine with AND, none is dropped or rewritten by the adapter).
func FuzzListNodesFilters(f *testing.F) {
	f.Add("", "", "")
	f.Add("DELIVERY_STATION", "", "ACTIVE")
	f.Add("SORTATION_CENTER", "region", "")
	f.Add("DELIVERY_STATION", "@", "ACTIVE")
	f.Add("", "@", "PROPOSED")
	f.Add("", "@", "")
	f.Add("SORTATION_CENTER", "", "ACTIVE")
	f.Add("", "region-2", "")
	f.Add("delivery_station", " ", "active")
	f.Add("PICKUP_POINT", "\u00e9", "RETIRED")
	f.Fuzz(func(t *testing.T, typ, regionID, status string) {
		if !utf8.ValidString(typ) || !utf8.ValidString(regionID) || !utf8.ValidString(status) {
			t.Skip() // JSON text is UTF-8; a client would have replaced the bytes
		}
		h, w := withWorld(t)
		addSouth(t, h)
		if regionID == "@" { // the one region the seeded world has
			regionID = w.regionID
		}
		args := map[string]any{"type": typ, "regionId": regionID, "status": status}
		if (typ != "" && !node.Type(typ).Valid()) || (status != "" && !node.Status(status).Valid()) {
			failWith(t, h.session, "list_nodes", args, "validation-failed")
			return
		}
		for _, n := range h.ok(t, "list_nodes", args)["nodes"].([]any) {
			if got := n.(map[string]any); !matchesFilters(got, typ, regionID, status) {
				t.Fatalf("list_nodes(%q, %q, %q) returned %v", typ, regionID, status, got)
			}
		}
	})
}

// addSouth adds a second region with one ACTIVE sortation centre, so a region filter that is dropped changes the answer.
func addSouth(t *testing.T, h *harness) {
	t.Helper()
	south, err := usecases.NewDefineRegion(h.deps).Execute(t.Context(), usecases.DefineRegionCommand{Code: "SOUTH", Name: "South"})
	must(t, err)
	sc, err := usecases.NewRegisterNode(h.deps).Execute(t.Context(), usecases.RegisterNodeCommand{
		Type: node.SortationCenter, Operator: node.OperatorNetwork, RegionID: region.ID(south.RegionID), Timezone: "America/Sao_Paulo",
		Location: node.GeoLocation{PostalCode: "80010", CountryCode: "BR"},
	})
	must(t, err)
	_, err = usecases.NewActivateNode(h.deps).Execute(t.Context(), node.ID(sc.NodeID))
	must(t, err)
}

// matchesFilters reports whether a listed node satisfies every filter that is set.
func matchesFilters(got map[string]any, typ, regionID, status string) bool {
	return (typ == "" || got["nodeType"] == typ) && (status == "" || got["status"] == status) && (regionID == "" || got["regionId"] == regionID)
}

// FuzzResolveServiceAreaPrefix: a postal prefix is matched exactly: only the assigned one resolves, every other string
// is a not-found tool error, and the answer to the assigned one names the delivery station of the seeded world.
func FuzzResolveServiceAreaPrefix(f *testing.F) {
	for _, s := range []string{"013", "01", "0130", " 013", "013 ", "013\x00", "", "A", "\u00e9", "0\u0663\u0661"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, prefix string) {
		if !utf8.ValidString(prefix) {
			t.Skip()
		}
		h, w := withWorld(t)
		args := map[string]any{"postalPrefix": prefix}
		if prefix != "013" {
			failWith(t, h.session, "resolve_service_area", args, "not-found")
			return
		}
		if got := h.ok(t, "resolve_service_area", args); got["deliveryStationNodeId"] != w.dsNodeID || got["postalPrefix"] != prefix {
			t.Fatalf("resolve_service_area(%q) = %v, want the station %s", prefix, got, w.dsNodeID)
		}
	})
}

// FuzzNodeIDLookup: a node id is matched exactly: only an id the registry holds is found, every other string is a
// not-found tool error, never a transport error.
func FuzzNodeIDLookup(f *testing.F) {
	for _, s := range []string{"", "node-1", "NODE-1", " node-1", "\x00", "a/b", "\u00e9", strings.Repeat("x", 300)} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, id string) {
		if !utf8.ValidString(id) {
			t.Skip()
		}
		h, w := withWorld(t)
		known := id == w.fcNodeID || id == w.scNodeID || id == w.dsNodeID
		if known {
			if got := h.ok(t, "get_node", map[string]any{"nodeId": id}); got["nodeId"] != id {
				t.Fatalf("get_node(%q) = %v", id, got)
			}
			return
		}
		failWith(t, h.session, "get_node", map[string]any{"nodeId": id}, "not-found")
	})
}
