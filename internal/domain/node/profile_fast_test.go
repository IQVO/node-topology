package node

import (
	"errors"
	"reflect"
	"testing"

	"github.com/claudioed/node-topology/internal/domain/shared"
)

func fastDecl(v *int) ProfileDeclaration {
	return decl(func(d *ProfileDeclaration) { d.FastAssortmentVolumeDm3 = v })
}

func TestFastAssortmentVolumeIsOptionalAndBounded(t *testing.T) {
	ok := []int{1, 5000, MaxInboundLimit}
	for _, v := range ok {
		if _, err := NewOperationalProfile(fastDecl(intp(v)), t0); err != nil {
			t.Errorf("%d: %v", v, err)
		}
	}
	for _, v := range []int{0, -1, MaxInboundLimit + 1} {
		if _, err := NewOperationalProfile(fastDecl(intp(v)), t0); !errors.Is(err, shared.ErrValidation) {
			t.Errorf("%d: want ErrValidation, got %v", v, err)
		}
	}
	if _, err := NewOperationalProfile(fastDecl(nil), t0); err != nil {
		t.Fatalf("absent is legal: %v", err)
	}
}

func TestFastAssortmentVolumeOnlyOnAFulfilmentCenter(t *testing.T) {
	n := mustRegister(t, networkReg(SortationCenter))
	d := fastDecl(intp(1000))
	d.SortDwellMinutes = intp(5)
	if _, err := n.DeclareProfile(d, t1); !errors.Is(err, shared.ErrValidation) {
		t.Fatalf("want ErrValidation on a sortation centre, got %v", err)
	}
	fc := mustRegister(t, vendorReg())
	events, err := fc.DeclareProfile(fastDecl(intp(1000)), t1)
	if err != nil {
		t.Fatal(err)
	}
	ev := events[0].(NodeOperationalProfileDeclared)
	if ev.FastAssortmentVolumeDm3 == nil || *ev.FastAssortmentVolumeDm3 != 1000 {
		t.Fatalf("event misses the field: %+v", ev)
	}
	// the event and the stored profile do not alias
	*ev.FastAssortmentVolumeDm3 = 1
	if p, _ := fc.Profile(); *p.FastAssortmentVolumeDm3 != 1000 {
		t.Fatal("the event aliased the stored profile")
	}
	p, _ := fc.Profile()
	*p.FastAssortmentVolumeDm3 = 2
	if again, _ := fc.Profile(); *again.FastAssortmentVolumeDm3 != 1000 {
		t.Fatal("Profile() must return a copy")
	}
}

func TestFastAssortmentLegacyDeclarationUnchanged(t *testing.T) {
	fc := mustRegister(t, vendorReg())
	events, err := fc.DeclareProfile(validDecl(), t1)
	if err != nil {
		t.Fatal(err)
	}
	if events[0].(NodeOperationalProfileDeclared).FastAssortmentVolumeDm3 != nil {
		t.Fatal("a declaration without the field raises an event without it")
	}
	if p, _ := fc.Profile(); !reflect.DeepEqual(p.ProfileDeclaration, validDecl()) {
		t.Fatal("the stored profile must equal the declaration")
	}
}
