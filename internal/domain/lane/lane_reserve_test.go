package lane

import (
	"errors"
	"testing"

	"github.com/claudioed/node-topology/internal/domain/node"
)

// mkFC builds an ACTIVE fulfilment centre of the given subtype (ADR 0022).
func mkFC(t *testing.T, id string, sub node.Subtype) *node.Node {
	t.Helper()
	in := node.Registration{
		ID: node.ID(id), Type: node.FulfillmentCenter, Subtype: sub, Operator: node.OperatorVendor,
		Vendor:   &node.VendorRef{VendorID: "vendor-77", VendorNodeCode: "code-" + id},
		RegionID: "region-se", Timezone: "America/Sao_Paulo",
		Location: node.GeoLocation{PostalCode: "01310", CountryCode: "BR"},
	}
	n, _, err := node.Register(in, se(t), nil, t0)
	if err != nil {
		t.Fatal(err)
	}
	d := node.ProfileDeclaration{
		Revision: 1, Timezone: "America/Sao_Paulo", HandlingTimeMinutes: 60,
		OperatingHours: node.OperatingHours{node.Monday: {Start: "06:00", End: "22:00"}},
		Cutoffs:        []node.CutoffSlot{{LocalTime: "11:00"}},
		ThroughputCap:  node.ThroughputCap{Value: 10, TimeUnit: node.TimeUnitHour, Unit: node.UnitOrder},
		DeclaredBy:     node.DeclaredByVendor,
	}
	if _, err := n.DeclareProfile(d, t0); err != nil {
		t.Fatal(err)
	}
	if _, err := n.Activate(t0); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestReserveToForwardLane(t *testing.T) {
	cases := []struct {
		name     string
		from, to node.Subtype
		want     error
	}{
		{"reserve to sortable", node.SubtypeReserve, node.SubtypeSortable, nil},
		{"reserve to a fulfilment centre without subtype", node.SubtypeReserve, "", nil},
		{"reserve to reserve", node.SubtypeReserve, node.SubtypeReserve, ErrLaneTypePairNotAllowed},
		{"forward to reserve", node.SubtypeSortable, node.SubtypeReserve, ErrLaneTypePairNotAllowed},
		{"forward to forward", node.SubtypeSortable, node.SubtypeXL, ErrLaneTypePairNotAllowed},
		{"no subtype to no subtype", "", "", ErrLaneTypePairNotAllowed},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			o, d := mkFC(t, "node-a", c.from), mkFC(t, "node-b", c.to)
			l, events, err := Open(newLane(), o, d, t1)
			if !errors.Is(err, c.want) || (c.want == nil && (l == nil || len(events) != 1)) {
				t.Fatalf("Open() = %v, %v, want %v", l, err, c.want)
			}
		})
	}
}

func TestReserveRuleLeavesLegacyPairsUnchanged(t *testing.T) {
	// the type pair table is untouched: FC -> FC is still not in it, the
	// reserve rule is a separate subtype rule (ADR 0022)
	if PairAllowed(node.FulfillmentCenter, node.FulfillmentCenter) {
		t.Fatal("FULFILLMENT_CENTER to FULFILLMENT_CENTER must stay outside the pair table")
	}
	if len(AllowedPairs()) != 10 {
		t.Fatalf("want the 10 model pairs, got %d", len(AllowedPairs()))
	}
	// a reserve centre keeps every legacy pair as an origin
	r := mkFC(t, "node-r", node.SubtypeReserve)
	ds := mkNode(t, "node-ds", node.DeliveryStation, node.StatusActive)
	if _, _, err := Open(newLane(), r, ds, t1); err != nil {
		t.Fatalf("a RESERVE origin keeps the FC pairs: %v", err)
	}
}

func TestReserveRuleTable(t *testing.T) {
	if !ReserveLaneAllowed(node.SubtypeReserve, node.SubtypeSortable) ||
		ReserveLaneAllowed(node.SubtypeReserve, node.SubtypeReserve) ||
		ReserveLaneAllowed(node.SubtypeSortable, node.SubtypeSortable) ||
		ReserveLaneAllowed(node.SubtypeSortable, node.SubtypeReserve) {
		t.Fatal("ReserveLaneAllowed: only RESERVE -> non-RESERVE is allowed")
	}
}
