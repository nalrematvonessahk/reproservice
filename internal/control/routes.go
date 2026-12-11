package control

import (
	"fmt"
	"sort"

	controlv1 "reproservice/internal/gen/reproservice/control/v1"
	"reproservice/internal/schema"
)

// RoutesToPB converts the proxy's targets and their protocols, sorted by target so the
// answer is stable.
func RoutesToPB(routes map[string]schema.Protocol) ([]*controlv1.Route, error) {
	names := make([]string, 0, len(routes))
	for n := range routes {
		names = append(names, n)
	}
	sort.Strings(names)
	out := make([]*controlv1.Route, 0, len(names))
	for _, n := range names {
		var p controlv1.Protocol
		switch routes[n] {
		case schema.ProtocolHTTP:
			p = controlv1.Protocol_PROTOCOL_HTTP
		case schema.ProtocolGRPC:
			p = controlv1.Protocol_PROTOCOL_GRPC
		default:
			return nil, fmt.Errorf("control: route %q: unknown protocol %q", n, routes[n])
		}
		out = append(out, &controlv1.Route{Target: n, Protocol: p})
	}
	return out, nil
}

// RoutesFromPB is the inverse of RoutesToPB. An unspecified or unknown protocol is an
// error: guessing one would let the wrong action through.
func RoutesFromPB(routes []*controlv1.Route) (map[string]schema.Protocol, error) {
	out := make(map[string]schema.Protocol, len(routes))
	for _, r := range routes {
		switch r.GetProtocol() {
		case controlv1.Protocol_PROTOCOL_HTTP:
			out[r.GetTarget()] = schema.ProtocolHTTP
		case controlv1.Protocol_PROTOCOL_GRPC:
			out[r.GetTarget()] = schema.ProtocolGRPC
		default:
			return nil, fmt.Errorf("control: route %q: unknown protocol %v", r.GetTarget(), r.GetProtocol())
		}
	}
	return out, nil
}
