package control

import (
	"reflect"
	"testing"

	controlv1 "reproservice/internal/gen/reproservice/control/v1"
	"reproservice/internal/schema"
)

func TestRoutes_RoundTripSorted(t *testing.T) {
	in := map[string]schema.Protocol{"payments": schema.ProtocolHTTP, "ledger": schema.ProtocolGRPC, "inventory": schema.ProtocolHTTP}
	pb, err := RoutesToPB(in)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, r := range pb {
		names = append(names, r.GetTarget())
	}
	if !reflect.DeepEqual(names, []string{"inventory", "ledger", "payments"}) {
		t.Fatalf("order = %v", names)
	}
	back, err := RoutesFromPB(pb)
	if err != nil || !reflect.DeepEqual(back, in) {
		t.Fatalf("round trip = %v, %v", back, err)
	}
}

func TestRoutes_RejectUnknownProtocol(t *testing.T) {
	if _, err := RoutesToPB(map[string]schema.Protocol{"x": "smtp"}); err == nil {
		t.Fatal("unknown schema protocol accepted")
	}
	if _, err := RoutesFromPB([]*controlv1.Route{{Target: "x"}}); err == nil {
		t.Fatal("PROTOCOL_UNSPECIFIED accepted")
	}
}
