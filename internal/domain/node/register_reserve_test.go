package node

import (
	"errors"
	"testing"
)

func TestRegisterReserveFulfilmentCenter(t *testing.T) {
	in := vendorReg()
	in.Subtype = SubtypeReserve
	n := mustRegister(t, in)
	if n.Subtype() != SubtypeReserve {
		t.Fatalf("subtype = %s", n.Subtype())
	}
	// a reserve centre is still a vendor-run FC with the FC capabilities (Q1)
	if !n.Type().AllowsOperator(OperatorVendor) || !n.Type().Capabilities().Outbound {
		t.Fatal("a reserve centre is a vendor-run fulfilment centre")
	}
}

func TestReserveSubtypeOnlyOnAFulfilmentCenter(t *testing.T) {
	in := networkReg(SortationCenter)
	in.Subtype = SubtypeReserve
	if _, _, err := Register(in, sudeste(t), nil, t0); !errors.Is(err, ErrSubtypeNotAllowed) {
		t.Fatalf("want ErrSubtypeNotAllowed, got %v", err)
	}
}
