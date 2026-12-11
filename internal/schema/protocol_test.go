package schema

import "testing"

func TestIntervention_CheckProtocol(t *testing.T) {
	iv := func(a ActionType) Intervention {
		return Intervention{ID: "i", Selector: Selector{Target: "ledger"}, Action: Action{Type: a}}
	}
	for _, tc := range []struct {
		action  ActionType
		proto   Protocol
		wantErr bool
	}{
		{ActionDelay, ProtocolHTTP, false},
		{ActionDelay, ProtocolGRPC, false},
		{ActionDropResponseAfterSuccess, ProtocolHTTP, false},
		{ActionDropResponseAfterSuccess, ProtocolGRPC, false},
		{ActionHTTPError, ProtocolHTTP, false},
		{ActionHTTPError, ProtocolGRPC, true},
		{ActionGRPCError, ProtocolGRPC, false},
		{ActionGRPCError, ProtocolHTTP, true},
	} {
		t.Run(string(tc.action)+"/"+string(tc.proto), func(t *testing.T) {
			if err := iv(tc.action).CheckProtocol(tc.proto); (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, want error %v", err, tc.wantErr)
			}
		})
	}
}
