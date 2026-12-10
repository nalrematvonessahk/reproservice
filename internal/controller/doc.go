// Package controller owns the REST API and the run lifecycle described in
// docs/07-architecture.md: scenario versions, the run state machine, reduction, export
// and the stand's recovery. Runner, oracle and reducer run in this process behind the
// orchestrator's interfaces (ADR-006); the proxy is driven over gRPC (ADR-007).
//
// Listeners. The public REST API (LISTEN_ADDR, default ":7000") binds all interfaces
// inside its container: 127.0.0.1 there would refer to the container itself. NFR01
// ("the API listens on localhost") is enforced by deploy/docker-compose.yml, which
// publishes the port as "127.0.0.1:7000:7000" -- reachable from the engineer's browser,
// not from other hosts. The internal EventIngestService (EVENTS_ADDR, default ":7001")
// is never published: only processes on the stand network can record events.
package controller
