// booking is the entry point of the second demo system under test (DEMO-79, booking
// domain). POST /book records a booking, asks hotel for a quote, then places a hold on
// the room. Both calls go through the ReproService proxy with the selector headers
// (X-Logical-Operation, X-Source, X-Run-Id, X-Attempt), and like orders in the first
// demo, booking retries a call once, without jitter, on a transport failure or a 5xx
// answer. hotel does not deduplicate holds, so a lost hold response doubles the hold:
// the same kind of bug as the double charge, in another domain, found by the same
// core configured only through the stand profile (deploy/docker-compose.booking.yml).
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"reproservice/internal/httpx"
)

type bookRequest struct {
	BookingID        string `json:"booking_id"`
	LogicalOperation string `json:"logical_operation"`
	RunID            string `json:"run_id"`
	Room             string `json:"room"`
}

const maxAttempts = 2

func main() {
	dsn := os.Getenv("TESTAPP_DATABASE_URL")
	if dsn == "" {
		log.Fatal("TESTAPP_DATABASE_URL is required")
	}
	pool, err := pgxpool.New(context.Background(), dsn)
	if err != nil {
		log.Fatalf("booking: connect db: %v", err)
	}
	defer pool.Close()

	quoteURL := envDefault("HOTEL_QUOTE_URL", "http://localhost:9000/hotel/quote")
	holdURL := envDefault("HOTEL_HOLD_URL", "http://localhost:9000/hotel/hold")
	client := &http.Client{Timeout: 3 * time.Second}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		if err := pool.Ping(r.Context()); err != nil {
			httpx.WriteError(w, 503, "DB_UNAVAILABLE", err.Error(), "")
			return
		}
		httpx.WriteJSON(w, 200, map[string]string{"status": "ok"})
	})

	mux.HandleFunc("POST /book", func(w http.ResponseWriter, r *http.Request) {
		var req bookRequest
		if err := httpx.DecodeJSON(r, &req); err != nil || req.BookingID == "" || req.LogicalOperation == "" || req.RunID == "" || req.Room == "" {
			httpx.WriteError(w, 400, "INVALID_BODY", "booking_id, logical_operation, run_id and room are required", "")
			return
		}
		ctx := r.Context()
		if _, err := pool.Exec(ctx, `INSERT INTO bookings (booking_id, room, status) VALUES ($1,$2,'pending')
			ON CONFLICT (booking_id) DO NOTHING`, req.BookingID, req.Room); err != nil {
			httpx.WriteError(w, 500, "DB_ERROR", err.Error(), "")
			return
		}
		body, _ := json.Marshal(map[string]string{"booking_id": req.BookingID, "room": req.Room})

		var quote struct {
			NightlyRateCents int64 `json:"nightly_rate_cents"`
		}
		if err := callWithRetry(ctx, client, quoteURL, body, req, &quote); err != nil {
			pool.Exec(ctx, `UPDATE bookings SET status='quote_failed' WHERE booking_id=$1`, req.BookingID)
			httpx.WriteError(w, 502, "UPSTREAM_QUOTE_FAILED", err.Error(), "")
			return
		}
		var hold struct {
			HoldID string `json:"hold_id"`
		}
		if err := callWithRetry(ctx, client, holdURL, body, req, &hold); err != nil {
			pool.Exec(ctx, `UPDATE bookings SET status='hold_failed' WHERE booking_id=$1`, req.BookingID)
			httpx.WriteError(w, 502, "UPSTREAM_HOLD_FAILED", err.Error(), "")
			return
		}
		pool.Exec(ctx, `UPDATE bookings SET status='confirmed', nightly_rate_cents=$2 WHERE booking_id=$1`, req.BookingID, quote.NightlyRateCents)
		httpx.WriteJSON(w, 200, map[string]any{"booking_id": req.BookingID, "status": "confirmed", "hold_id": hold.HoldID})
	})

	addr := envDefault("LISTEN_ADDR", ":8091")
	log.Printf("booking listening on %s", addr)
	log.Fatal(http.ListenAndServe(addr, mux))
}

// callWithRetry posts body to url with the deterministic retry policy described in
// the package comment and decodes a successful answer into out. A 4xx answer is a
// request error and is not retried.
func callWithRetry(ctx context.Context, client *http.Client, url string, body []byte, req bookRequest, out any) error {
	var err error
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		httpReq, _ := http.NewRequestWithContext(ctx, "POST", url, bytes.NewReader(body))
		httpReq.Header.Set("Content-Type", "application/json")
		httpReq.Header.Set("X-Logical-Operation", req.LogicalOperation)
		httpReq.Header.Set("X-Source", "booking")
		httpReq.Header.Set("X-Run-Id", req.RunID)
		httpReq.Header.Set("X-Attempt", strconv.Itoa(attempt))

		resp, reqErr := client.Do(httpReq)
		if reqErr != nil {
			err = reqErr
			if ctx.Err() != nil {
				return ctx.Err() // the caller gave up (cancel/timeout): do not retry
			}
			continue // transport failure (e.g. a dropped response): deterministic retry
		}
		status := resp.StatusCode
		if status < 400 {
			json.NewDecoder(resp.Body).Decode(out)
		}
		resp.Body.Close()
		switch {
		case status >= 500:
			err = statusErr(status)
			continue
		case status >= 400:
			return statusErr(status)
		}
		return nil
	}
	return err
}

type statusErr int

func (e statusErr) Error() string { return "upstream returned status " + strconv.Itoa(int(e)) }

func envDefault(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
