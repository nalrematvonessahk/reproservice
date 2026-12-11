// Package proxy sits between the services of the system under test and implements the
// HTTP-level fault injection described in docs/07-architecture.md and ADR-001: it
// completes the request to upstream, records the event, THEN applies the fault action
// downstream -- this ordering is what makes "lose a successful response" (FR05) possible.
//
// Data plane (HTTP, LISTEN_ADDR): a request path /{target}/{rest...} is forwarded to the
// upstream registered for {target} (ROUTES_FILE or ROUTES, see routes.go). The caller sets
// X-Logical-Operation, X-Source and X-Attempt; these, plus the path and method, form the
// Selector used to match active interventions (ADR-002). X-Run-Id scopes matching to the
// active run; traffic of no run or an unknown run passes through unfaulted.
//
// Control plane (gRPC, CONTROL_ADDR): the controller drives one run's scope through
// reproservice.control.v1.ProxyControlService (control.go), and the proxy records every
// event through the controller's EventIngestService (sink.go). Both ports stay inside the
// stand network (NFR01, docs/17-architecture-v2.md).
package proxy
