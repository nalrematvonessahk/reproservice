// overhead measures the latency the proxy adds to a request when no fault is active
// (NFR04: p95 of the added latency at 100 req/s, on a described machine).
//
// It sends an open-loop schedule of requests (one direct and one through the proxy on
// every tick, so both paths see the same load and the same moment in time) and
// reports p50/p95/p99 for each path and AddedP95Ms = proxied p95 - direct p95.
// See README.md in this directory for how to run it on the stand.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"runtime"
	"strings"
	"sync"
	"time"
)

// Machine records where the numbers came from (NFR04 requires the machine spec).
type Machine struct {
	GOOS          string `json:"goos"`
	GOARCH        string `json:"goarch"`
	NumCPU        int    `json:"num_cpu"`
	CPUModel      string `json:"cpu_model"`
	DockerVersion string `json:"docker_version"`
	Note          string `json:"note"`
}

// Report is the tool's output.
type Report struct {
	Protocol   string  `json:"protocol"`
	StartedAt  string  `json:"started_at"`
	Rate       int     `json:"rate_per_path"`
	Duration   string  `json:"duration"`
	Direct     Summary `json:"direct"`
	Proxied    Summary `json:"proxied"`
	DirectURL  string  `json:"direct_url"`
	ProxiedURL string  `json:"proxied_url"`
	RunID      string  `json:"run_id_header"`
	AddedP95Ms float64 `json:"added_p95_ms"`
	TargetMs   float64 `json:"target_ms"`
	TargetMet  bool    `json:"target_met"`
	Machine    Machine `json:"machine"`
}

func main() {
	protocol := flag.String("protocol", "http", "http, or grpc for a unary gRPC call (FR15)")
	direct := flag.String("direct", "", "upstream called directly: a URL for http (default http://payments:8082/healthz), host:port for grpc (default ledger:9200)")
	proxied := flag.String("proxied", "", "the same upstream through the proxy (defaults http://proxy:9000/payments/healthz, proxy:9100)")
	account := flag.String("account", "acc-001", "grpc: the account LedgerService/GetBalance reads (read-only, no side effect)")
	rate := flag.Int("rate", 100, "requests per second on each path")
	duration := flag.Duration("duration", 60*time.Second, "measurement length")
	warmup := flag.Duration("warmup", 5*time.Second, "unrecorded warm-up before measuring")
	runID := flag.String("run-id", "overhead-probe", "X-Run-Id sent through the proxy (no active run: no fault applies, the proxy still emits its event)")
	dockerVersion := flag.String("docker-version", "", "docker version of the host, recorded in the report")
	note := flag.String("note", "", "free-text machine description recorded in the report (host CPU, RAM, OS)")
	out := flag.String("out", "", "also write the JSON report to this file")
	flag.Parse()

	defaults := map[string][2]string{"http": {"http://payments:8082/healthz", "http://proxy:9000/payments/healthz"}, "grpc": {"ledger:9200", "proxy:9100"}}
	def, ok := defaults[*protocol]
	if !ok {
		fmt.Fprintln(os.Stderr, "-protocol must be http or grpc")
		os.Exit(2)
	}
	if *direct == "" {
		*direct = def[0]
	}
	if *proxied == "" {
		*proxied = def[1]
	}

	client := &http.Client{Timeout: 5 * time.Second, Transport: &http.Transport{MaxIdleConnsPerHost: 64}}
	getHTTP := func(url string, proxiedPath bool) sample {
		req, _ := http.NewRequest("GET", url, nil)
		if proxiedPath {
			req.Header.Set("X-Run-Id", *runID)
			req.Header.Set("X-Logical-Operation", "overhead-probe")
			req.Header.Set("X-Source", "overhead")
		}
		start := time.Now()
		resp, err := client.Do(req)
		if err != nil {
			return sample{err: true}
		}
		io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		d := time.Since(start)
		if resp.StatusCode != 200 {
			return sample{err: true}
		}
		return sample{d: d}
	}

	probe := func(proxiedPath bool) sample {
		if proxiedPath {
			return getHTTP(*proxied, true)
		}
		return getHTTP(*direct, false)
	}
	if *protocol == "grpc" {
		g, err := newGRPCProbe(*direct, *proxied, *account, *runID)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		defer g.close()
		probe = g.call
	}

	run := func(length time.Duration) (d, p []sample) {
		var mu sync.Mutex
		var wg sync.WaitGroup
		tick := time.NewTicker(time.Second / time.Duration(*rate))
		defer tick.Stop()
		stop := time.After(length)
		for {
			select {
			case <-stop:
				wg.Wait()
				return d, p
			case <-tick.C:
				wg.Add(2)
				go func() { defer wg.Done(); s := probe(false); mu.Lock(); d = append(d, s); mu.Unlock() }()
				go func() { defer wg.Done(); s := probe(true); mu.Lock(); p = append(p, s); mu.Unlock() }()
			}
		}
	}

	run(*warmup)
	started := time.Now()
	d, p := run(*duration)

	r := Report{
		Protocol: *protocol, StartedAt: started.UTC().Format(time.RFC3339), Rate: *rate, Duration: duration.String(),
		Direct: summarize(d), Proxied: summarize(p), DirectURL: *direct, ProxiedURL: *proxied, RunID: *runID,
		TargetMs: 20,
		Machine: Machine{GOOS: runtime.GOOS, GOARCH: runtime.GOARCH, NumCPU: runtime.NumCPU(),
			CPUModel: cpuModel(), DockerVersion: *dockerVersion, Note: *note},
	}
	r.AddedP95Ms = r.Proxied.P95Ms - r.Direct.P95Ms
	r.TargetMet = r.AddedP95Ms <= r.TargetMs && r.Direct.Errors == 0 && r.Proxied.Errors == 0

	b, _ := json.MarshalIndent(r, "", "  ")
	fmt.Println(string(b))
	if *out != "" {
		if err := os.WriteFile(*out, append(b, '\n'), 0o644); err != nil {
			fmt.Fprintln(os.Stderr, "write report:", err)
			os.Exit(1)
		}
	}
}

// cpuModel reads the CPU model on Linux (the tool runs in a container on the stand);
// elsewhere it returns "".
func cpuModel() string {
	b, err := os.ReadFile("/proc/cpuinfo")
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(line, "model name") {
			if i := strings.Index(line, ":"); i >= 0 {
				return strings.TrimSpace(line[i+1:])
			}
		}
	}
	return ""
}
