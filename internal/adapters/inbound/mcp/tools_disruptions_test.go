package mcp_test

import (
	"context"
	"testing"
	"time"

	"github.com/claudioed/node-topology/internal/application/usecases"
	"github.com/claudioed/node-topology/internal/domain/disruption"
	"github.com/claudioed/node-topology/internal/domain/region"
)

func TestDisruptionToolsReadTheDeclaredDisruption(t *testing.T) {
	h, w := withWorld(t)
	empty := h.ok(t, "list_disruptions", map[string]any{})
	if got, ok := empty["disruptions"].([]any); !ok || len(got) != 0 {
		t.Fatalf("list_disruptions = %#v, want an empty list", empty)
	}

	start := time.Date(2026, 10, 24, 0, 0, 0, 0, time.UTC)
	declared, err := usecases.NewDeclareDisruption(h.deps).Execute(context.Background(), usecases.DeclareDisruptionCommand{
		Kind: disruption.KindStrike, Note: "port strike",
		Forecast: disruption.Forecast{
			Scope:    disruption.Scope{RegionIDs: []region.ID{region.ID(w.regionID)}},
			StartsAt: start, EndsAt: start.Add(48 * time.Hour), ExpectedDelayMinutes: 1440,
		},
	})
	if err != nil {
		t.Fatalf("declare: %v", err)
	}

	got := h.ok(t, "get_disruption", map[string]any{"disruptionId": declared.DisruptionID})
	if got["state"] != "DECLARED" || got["startsAt"] != "2026-10-24T00:00:00Z" || got["note"] != "port strike" {
		t.Fatalf("get_disruption = %v", got)
	}
	if _, present := got["endedAt"]; present {
		t.Fatalf("a declared disruption carries no endedAt: %v", got)
	}

	if _, err := usecases.NewEndDisruption(h.deps).Execute(context.Background(), disruption.ID(declared.DisruptionID)); err != nil {
		t.Fatalf("end: %v", err)
	}
	listed, ok := h.ok(t, "list_disruptions", map[string]any{})["disruptions"].([]any)
	if !ok || len(listed) != 1 {
		t.Fatalf("list_disruptions = %v", listed)
	}
	ended, _ := listed[0].(map[string]any)
	if ended["state"] != "ENDED" || ended["endedAt"] == nil {
		t.Fatalf("ended disruption = %v", ended)
	}

	if res := call(t, h.session, "get_disruption", map[string]any{"disruptionId": "disruption-404"}); !res.IsError {
		t.Fatal("an unknown disruption must fail")
	}
}
