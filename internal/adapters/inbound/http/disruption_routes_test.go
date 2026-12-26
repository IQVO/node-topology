package http_test

import (
	"net/http"
	"testing"

	"github.com/claudioed/node-topology/internal/adapters/outbound/memory"
)

func disruptionBody(extra, scope, ends string, delay string) string {
	return `{` + extra + `"scope":` + scope + `,"startsAt":"2026-10-24T00:00:00-03:00","endsAt":"` + ends + `","expectedDelayMinutes":` + delay + `}`
}

// disruptionAPI is a router with one defined region and the scope naming it.
func disruptionAPI(t *testing.T) (*api, *memory.Store, string) {
	t.Helper()
	srv, store := memoryServer()
	a := &api{t: t, h: routerOf(t, srv)}
	region := a.keyed(http.MethodPost, "/regions", `{"code":"NE","name":"Northeast"}`).field("regionId")
	return a, store, `{"regionIds":["` + region + `"]}`
}

// wantReply fails unless got has the status and every named field.
func wantReply(t *testing.T, what string, got reply, status int, fields map[string]string) {
	t.Helper()
	if got.status != status {
		t.Fatalf("%s = %d %s, want %d", what, got.status, got.raw, status)
	}
	for name, want := range fields {
		if got.field(name) != want {
			t.Fatalf("%s: %s = %q, want %q: %s", what, name, got.field(name), want, got.raw)
		}
	}
}

func TestDisruptionRoutesEndToEnd(t *testing.T) {
	a, store, scope := disruptionAPI(t)
	const ends = "2026-10-26T00:00:00Z"

	made := a.keyed(http.MethodPost, "/disruptions", disruptionBody(`"kind":"STRIKE","note":"port strike",`, scope, ends, "1440"))
	id := made.field("disruptionId")
	wantReply(t, "declare", made, http.StatusCreated, map[string]string{"state": "DECLARED", "revision": "1", "startsAt": "2026-10-24T03:00:00Z"})
	path := "/disruptions/" + id

	revised := a.keyed(http.MethodPost, path+"/revisions", disruptionBody(`"revision":2,`, scope, "2026-10-27T00:00:00Z", "720"))
	wantReply(t, "revise", revised, http.StatusOK, map[string]string{"revision": "2", "expectedDelayMinutes": "720", "note": "port strike"})
	stale := a.keyed(http.MethodPost, path+"/revisions", disruptionBody(`"revision":2,`, scope, ends, "720"))
	wantReply(t, "stale revision", stale, http.StatusConflict, map[string]string{"type": "stale-disruption-revision"})

	ended := a.keyed(http.MethodPost, path+"/endings", "")
	wantReply(t, "end", ended, http.StatusOK, map[string]string{"state": "ENDED", "revision": "3"})
	again := a.keyed(http.MethodPost, path+"/revisions", disruptionBody(`"revision":9,`, scope, ends, "1"))
	wantReply(t, "revise after the ending", again, http.StatusConflict, map[string]string{"type": "disruption-ended"})
	twice := a.keyed(http.MethodPost, path+"/endings", "")
	wantReply(t, "end twice", twice, http.StatusConflict, map[string]string{"type": "disruption-ended"})

	wantReply(t, "get", a.get(path), http.StatusOK, map[string]string{"state": "ENDED", "disruptionId": id})
	list := a.get("/disruptions")
	items, _ := list.decoded.(map[string]any)["items"].([]any)
	if list.status != http.StatusOK || len(items) != 1 {
		t.Fatalf("list = %d %s", list.status, list.raw)
	}
	if got := len(store.Outbox().Events()); got != 4 {
		t.Fatalf("outbox holds %d events, want RegionDefined and the three disruption events", got)
	}
}

func TestDisruptionRefusals(t *testing.T) {
	srv, store := memoryServer()
	a := &api{t: t, h: routerOf(t, srv)}
	const ends = "2026-10-26T00:00:00Z"
	declare := func(scope string) string { return disruptionBody(`"kind":"OTHER",`, scope, ends, "5") }
	cases := []struct {
		name, path, body string
		status           int
		slug             string
	}{
		{"unknown node", "/disruptions", declare(`{"nodeIds":["node-404"]}`), 422, "unknown-scope-node"},
		{"unknown lane", "/disruptions", declare(`{"laneIds":["lane-404"]}`), 422, "unknown-scope-lane"},
		{"unknown region", "/disruptions", declare(`{"regionIds":["region-404"]}`), 422, "unknown-region"},
		{"empty scope", "/disruptions", declare(`{}`), 422, "validation-failed"},
		{"bad instant", "/disruptions", disruptionBody(`"kind":"OTHER",`, `{}`, "tomorrow", "5"), 400, "malformed-request-body"},
		{"unknown field", "/disruptions", `{"severity":1}`, 400, "malformed-request-body"},
		{"revise unknown", "/disruptions/disruption-404/revisions", disruptionBody(`"revision":2,`, `{}`, ends, "5"), 404, "not-found"},
		{"end unknown", "/disruptions/disruption-404/endings", "", 404, "not-found"},
	}
	for _, c := range cases {
		got := a.keyed(http.MethodPost, c.path, c.body)
		if got.status != c.status || got.slug() != c.slug || !got.isProblem() {
			t.Errorf("%s = %d %s, want %d %s", c.name, got.status, got.raw, c.status, c.slug)
		}
	}
	if n := len(store.Outbox().Events()); n != 0 {
		t.Fatalf("refused requests appended %d events", n)
	}
	if miss := a.get("/disruptions/disruption-404"); miss.status != http.StatusNotFound {
		t.Fatalf("get unknown = %d %s", miss.status, miss.raw)
	}
}
