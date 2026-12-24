package http_test

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// writeSnapshot is every read the API offers over the world, concatenated: two equal snapshots mean no write got
// through.
func writeSnapshot(a *api, w world) string {
	var b strings.Builder
	for _, path := range []string{"/nodes", "/nodes/" + w.origin, "/nodes/" + w.station, "/lanes", "/regions", "/service-areas/013"} {
		b.WriteString(a.get(path).raw)
	}
	return b.String()
}

// FuzzWriteRequestBodies: any body sent to any state-changing route answers with a 2xx or a 4xx problem and never a
// 5xx: a 4xx is application/problem+json with a non-empty slug, a 2xx is JSON, and a refused write leaves the world
// byte-for-byte as it was (nothing half-applied, nothing persisted).
func FuzzWriteRequestBodies(f *testing.F) {
	bodies := []string{
		`{}`, ``, `null`, `[]`, `{"code":"NORTH","name":"North"}`, `{"reason":"dock closed"}`, `{"costPerUnitCents":100}`, `{"gCo2ePerUnit":100}`,
		`{"nodeType":"DELIVERY_STATION","operator":"NETWORK","regionId":"region-1","timezone":"America/Sao_Paulo","location":{"postalCode":"01310","countryCode":"BR"}}`,
		profileWith(`,"profileRevision":9`), `{"originNodeId":"node-1","destinationNodeId":"node-2","mode":"GROUND","nominalTransitMinutes":90}`,
		`{"deliveryStationNodeId":"node-3","assignmentVersion":2,"deliveryMode":"CARRIER_HANDOFF","carriers":[{"carrierId":"c1","handoffNodeId":"node-3","costPerPackageCents":1,"transitMinutes":1}]}`,
		`{"deliveryStationNodeId":"node-3","assignmentVersion":2}`, `{"a":1}`, `{}}`, `{"reason":"a\u0000b"}`,
	}
	for i := range 8 {
		for _, b := range bodies {
			f.Add(uint8(i), []byte(b))
		}
	}
	f.Fuzz(func(t *testing.T, route uint8, body []byte) {
		w := newWorld(t)
		open := w.a.keyed(http.MethodPost, "/lanes", `{"originNodeId":"`+w.origin+`","destinationNodeId":"`+w.dest+`","mode":"GROUND","nominalTransitMinutes":90}`)
		if open.status != http.StatusCreated {
			t.Fatalf("open lane: %d %s", open.status, open.raw)
		}
		lane := open.field("laneId")
		routes := []struct{ method, path string }{
			{http.MethodPost, "/nodes"}, {http.MethodPut, "/nodes/" + w.origin + "/operational-profile"}, {http.MethodPost, "/nodes/" + w.station + "/suspensions"},
			{http.MethodPost, "/lanes"}, {http.MethodPost, "/lanes/" + lane + "/cost-declarations"}, {http.MethodPost, "/lanes/" + lane + "/emission-declarations"},
			{http.MethodPut, "/service-areas/013"}, {http.MethodPost, "/regions"},
		}
		target := routes[int(route)%len(routes)]
		before := writeSnapshot(w.a, w)

		got := w.a.keyed(target.method, target.path, string(body))
		ctype := got.header.Get("Content-Type")
		switch {
		case got.status >= 500:
			t.Fatalf("%s %s with %q answered %d %s", target.method, target.path, body, got.status, got.raw)
		case got.status >= 400:
			if ctype != "application/problem+json" || got.slug() == "" {
				t.Fatalf("%s %s with %q answered %d %q (%s), want a problem+json with a slug", target.method, target.path, body, got.status, ctype, got.raw)
			}
			if after := writeSnapshot(w.a, w); after != before {
				t.Fatalf("%s %s with %q was refused with %d but changed the world", target.method, target.path, body, got.status)
			}
		default:
			if !json.Valid([]byte(got.raw)) {
				t.Fatalf("%s %s with %q answered %d with invalid JSON %q", target.method, target.path, body, got.status, got.raw)
			}
		}
	})
}
