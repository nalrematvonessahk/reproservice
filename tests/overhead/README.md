# Proxy overhead (NFR04)

NFR04 target: p95 of the latency the proxy adds, with no fault active, ≤ 20 ms at 100 req/s on a described machine.

## What is measured

On every tick of an open-loop schedule (`-rate` per second) the tool sends two requests at once:
- one **directly** to the upstream (`payments /healthz`);
- one to the same endpoint **through the proxy**.

Both paths therefore see the same load at the same moments. The report gives p50/p95/p99 for each path and `added_p95_ms = proxied p95 − direct p95`. It is a difference of percentiles, not a percentile of per-request differences.

The proxied requests carry `X-Run-Id: overhead-probe`:
- No run is active, so no fault applies.
- The proxy still emits its event to the controller, which tries to insert it into the metadata database. The insert is rejected because the run does not exist, so the table stays clean.

So the proxied path includes the full event-emission cost of a real run.

## How to run

The test network is internal (NFR01), so the tool runs as a container on it. From the repository root with the stand up:

```bash
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o /tmp/overhead ./tests/overhead/
docker run --rm --network reproservice_repro-net \
  -v /tmp/overhead:/overhead:ro -v "$PWD/tests/overhead/reports:/reports" \
  busybox:1.36 /overhead -rate 100 -duration 60s \
  -docker-version "$(docker version --format '{{.Server.Version}}')" \
  -note "<host OS, CPU, RAM>" -out /reports/report-<date>.json
```

On Windows Git Bash, prefix `docker run` with `MSYS_NO_PATHCONV=1` and use absolute `C:/...` paths for the mounts.

### gRPC (FR15)

`-protocol grpc` measures a unary call instead: `LedgerService/GetBalance` for `-account acc-001`, which only reads. The direct path is `ledger:9200`, the proxied path `proxy:9100` (the ledger stand's gRPC listener) with the same selector metadata a demo client sends. Run it on the ledger stand's network:

```bash
docker run --rm --network reproservice-ledger_ledger-net \
  -v /tmp/overhead:/overhead:ro -v "$PWD/tests/overhead/reports:/reports" \
  busybox:1.36 /overhead -protocol grpc -rate 100 -duration 60s \
  -docker-version "$(docker version --format '{{.Server.Version}}')" \
  -note "<host OS, CPU, RAM>" -out /reports/report-<date>-grpc.json
```

Each path has one HTTP/2 connection with multiplexed calls; the HTTP probe uses a pool of HTTP/1.1 connections. That difference is part of what is measured.

## Recorded runs

| Report | Protocol | Direct p95 | Proxied p95 | Added p95 | Errors |
|---|---|---|---|---|---|
| `reports/report-2026-12-03.json` | HTTP | 1.570 ms | 7.472 ms | 5.902 ms | 0 of 6000 + 6000 |
| `reports/report-2026-12-11-http.json` | HTTP | 2.046 ms | 6.312 ms | 4.266 ms | 0 of 6000 + 6000 |
| `reports/report-2026-12-11-grpc.json` | unary gRPC | 2.570 ms | 6.858 ms | 4.288 ms | 0 of 6000 + 6000 |

The two 11 December runs were taken one after the other on the same machine (Windows 11 Pro, Intel Core 7 150U, 12 logical CPUs, 32 GB RAM, Docker Desktop 29.9.3), stands built from commit `298e9c1`. Only files produced by an actual run go into `reports/`.

## Limitations

- One machine.
- `/healthz` is not the business endpoint.
- Docker Desktop's VM networking is part of both paths.
- A single 60 s window after a 5 s warm-up.
