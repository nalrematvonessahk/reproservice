# Integration tests

Stand-level tests (`//go:build integration`). They need the Compose stand
(`docker compose -f deploy/docker-compose.yml up -d --build`) and the Docker CLI on the machine
that runs them, because several tests call `docker compose exec/logs` themselves and the
control-plane tests start a `fullstorydev/grpcurl` container on the stand network.

With Go on the host, from the repository root:

```
go test -tags=integration ./tests/integration/...
```

Without Go on the host (Windows, Git Bash): cross-compile the test binary and reprocli in a
container, then run them on the host from this directory so the relative paths resolve:

```
MSYS_NO_PATHCONV=1 docker run --rm -v "$(pwd -W)":/src -w /src -e GOOS=windows -e GOARCH=amd64 golang:1.25 \
  sh -c 'go test -c -tags=integration -o tests/integration/integration.test.exe ./tests/integration &&
         go build -o tests/integration/reprocli.test.exe ./cmd/reprocli'
cd tests/integration
REPRO_CLI_BINARY="$(pwd -W)/reprocli.test.exe" ./integration.test.exe -test.v
```

Environment:

| Variable | Effect |
|---|---|
| `REPRO_CONTROLLER_URL` | Controller base URL (default `http://127.0.0.1:7000`) |
| `REPRO_CLI_BINARY` | Use this reprocli binary instead of building one with `go build` |
| `REPRO_BOOKING_CONTROLLER_URL` | Enables the booking-stand tests (`deploy/docker-compose.booking.yml`, port 7200) |
| `REPRO_LEDGER_CONTROLLER_URL` | Enables the ledger-stand (gRPC, FR15) tests (`deploy/docker-compose.ledger.yml`, port 7400) |
| `REPRO_DISRUPTIVE=1` | Enables the test that restarts the controller mid-run |
| `REPRO_CLI_DISRUPTIVE=1` | Enables the CLI test that stops a stand service |

A skipped test is not a passing test; report skips with the result.
