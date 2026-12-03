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

## Recorded runs

- `reports/report-2026-12-03.json`. Only files produced by an actual run go into `reports/`.

## Limitations

- One machine.
- `/healthz` is not the business endpoint.
- Docker Desktop's VM networking is part of both paths.
- A single 60 s window after a 5 s warm-up.
