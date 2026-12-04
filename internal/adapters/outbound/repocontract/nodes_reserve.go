package repocontract

import (
	"context"
	"testing"

	"github.com/claudioed/node-topology/internal/domain/node"
)

// reserveNodeCases are the node repository cases of ADR 0021 and ADR 0022.
var reserveNodeCases = []named{
	{"the fast assortment volume is kept per revision and absent stays absent", nodeFastAssortmentPerRevision},
	{"a RESERVE subtype round-trips", nodeReserveSubtypeRoundTrip},
}

func nodeFastAssortmentPerRevision(t *testing.T, f Fixture) {
	ctx := context.Background()
	reg := seedRegion(t, f, regionOne, "SP")
	n := saveActive(t, f, reg, node.FulfillmentCenter, "node-1", "FC-1") // revision 1: none
	volume := 4200
	second := Declaration(2)
	second.FastAssortmentVolumeDm3 = &volume
	_, err := n.DeclareProfile(second, Now)
	noErr(t, err)
	noErr(t, f.Nodes.Save(ctx, n))
	_, err = n.DeclareProfile(Declaration(3), Now) // declares none again
	noErr(t, err)
	noErr(t, f.Nodes.Save(ctx, n))

	rows, err := f.Nodes.ProfileRevisions(ctx, "node-1")
	noErr(t, err)
	if len(rows) != 3 || rows[0].FastAssortmentVolumeDm3 != nil || rows[2].FastAssortmentVolumeDm3 != nil {
		t.Fatalf("revisions 1 and 3 declare no fast assortment: %+v", rows)
	}
	if got := rows[1].FastAssortmentVolumeDm3; got == nil || *got != volume {
		t.Fatalf("revision 2 fast assortment = %v, want %d", got, volume)
	}
}

func nodeReserveSubtypeRoundTrip(t *testing.T, f Fixture) {
	ctx := context.Background()
	reg := seedRegion(t, f, regionOne, "SP")
	in := node.Registration{
		ID: "node-r", Type: node.FulfillmentCenter, Subtype: node.SubtypeReserve, Operator: node.OperatorVendor,
		Vendor: &node.VendorRef{VendorID: "vendor-res", VendorNodeCode: "RES-1"}, RegionID: reg.ID(),
		Timezone: "America/Sao_Paulo", Location: node.GeoLocation{PostalCode: "01310", CountryCode: "BR"},
	}
	n, _, err := node.Register(in, reg, nil, Now)
	noErr(t, err)
	noErr(t, f.Nodes.Save(ctx, n))
	got, err := f.Nodes.Get(ctx, "node-r")
	noErr(t, err)
	if got.Subtype() != node.SubtypeReserve {
		t.Fatalf("subtype = %q, want RESERVE", got.Subtype())
	}
}
