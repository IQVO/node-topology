package region

import (
	"encoding/json"
	"errors"
	"reflect"
	"regexp"
	"testing"
	"time"

	"pgregory.net/rapid"

	"github.com/claudioed/node-topology/internal/domain/shared"
)

var (
	codeShape = regexp.MustCompile(`^[A-Z0-9_-]{1,16}$`)
	idShape   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,63}$`)
)

// TestDefineAcceptsExactlyValidRegionsProp: Define succeeds exactly when the id, the code (1 to 16 of A-Z 0-9 _ -) and
// the name (trimmed, non-blank, at most 120 characters, no control characters) are valid; a success is version 1 with
// one RegionDefined event at the given instant, and the region restores unchanged from its own snapshot; a refusal is
// a validation error with no region and no events.
func TestDefineAcceptsExactlyValidRegionsProp(t *testing.T) {
	text := rapid.OneOf(
		rapid.StringMatching(`[A-Za-z][A-Za-z ]{0,30}[A-Za-z]`),
		rapid.SampledFrom([]string{"", " ", " x", "x ", "a\tb", "a\x00", "é"}),
		rapid.String(),
	)
	rapid.Check(t, func(t *rapid.T) {
		in := NewRegion{
			ID:   ID(rapid.OneOf(rapid.StringMatching(`[a-z0-9][a-z0-9-]{0,10}`), rapid.String()).Draw(t, "id")),
			Code: rapid.OneOf(rapid.StringMatching(`[A-Z0-9_-]{1,16}`), rapid.StringMatching(`[A-Za-z0-9_ -]{0,18}`)).Draw(t, "code"),
			Name: text.Draw(t, "name"),
		}
		at := time.Unix(rapid.Int64Range(1, 4_000_000_000).Draw(t, "at"), 0)
		valid := idShape.MatchString(string(in.ID)) && codeShape.MatchString(in.Code) && shared.ValidTextN(in.Name, MaxName)

		r, events, err := Define(in, at)
		if !valid {
			if !errors.Is(err, shared.ErrValidation) || r != nil || events != nil {
				t.Fatalf("Define(%+v) = %v, %v, %v; want a validation error", in, r, events, err)
			}
			return
		}
		if err != nil || r.Version() != 1 || len(events) != 1 || events[0].EventName() != "RegionDefined" || !events[0].OccurredAt().Equal(at) || events[0].AggregateVersion() != 1 {
			t.Fatalf("Define(%+v): %v, events %+v", in, err, events)
		}
		snap := r.Snapshot()
		back, err := Restore(snap)
		if err != nil || !reflect.DeepEqual(back.Snapshot(), snap) {
			t.Fatalf("snapshot does not restore unchanged: %v", err)
		}
	})
}

// FuzzRestoreSnapshotJSON: a persisted region, however corrupt, never panics Restore; a refusal is an invalid-snapshot
// error; an accepted row snapshots back to itself.
func FuzzRestoreSnapshotJSON(f *testing.F) {
	for _, s := range []string{
		``, `{}`, `null`,
		`{"ID":"region-se","Code":"SE","Name":"Southeast","DefinedAt":"2026-10-22T12:00:00Z","Version":1}`,
		`{"ID":"region-se","Code":"se","Name":"Southeast","DefinedAt":"2026-10-22T12:00:00Z","Version":1}`,
		`{"ID":"region-se","Code":"SE","Name":" Southeast","DefinedAt":"2026-10-22T12:00:00Z","Version":0}`,
	} {
		f.Add([]byte(s))
	}
	f.Fuzz(func(t *testing.T, raw []byte) {
		var s Snapshot
		if json.Unmarshal(raw, &s) != nil {
			t.Skip()
		}
		r, err := Restore(s)
		if err != nil {
			if !errors.Is(err, shared.ErrInvalidSnapshot) {
				t.Fatalf("refusal is not an invalid-snapshot error: %v", err)
			}
			return
		}
		snap := r.Snapshot()
		back, err := Restore(snap)
		if err != nil || !reflect.DeepEqual(back.Snapshot(), snap) {
			t.Fatalf("an accepted row does not restore from its own snapshot: %v", err)
		}
	})
}
