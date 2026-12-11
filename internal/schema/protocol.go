package schema

import "fmt"

// Protocol is how the proxy carries traffic to a target (FR15): plain HTTP, or unary
// gRPC through the target's own h2c listener.
type Protocol string

const (
	ProtocolHTTP Protocol = "http"
	ProtocolGRPC Protocol = "grpc"
)

// CheckProtocol reports whether the intervention's action can be applied to a target
// carried over p. delay and drop_response_after_success work on both; http_error only
// on HTTP, grpc_error only on gRPC. The proxy applies this rule when a run starts and
// the controller when a scenario is imported, so both refuse the same scenarios.
func (iv Intervention) CheckProtocol(p Protocol) error {
	switch {
	case iv.Action.Type == ActionGRPCError && p != ProtocolGRPC:
		return fmt.Errorf("intervention %s: grpc_error needs a gRPC target, %q is not one", iv.ID, iv.Selector.Target)
	case iv.Action.Type == ActionHTTPError && p == ProtocolGRPC:
		return fmt.Errorf("intervention %s: http_error cannot apply to gRPC target %q; use grpc_error", iv.ID, iv.Selector.Target)
	}
	return nil
}
