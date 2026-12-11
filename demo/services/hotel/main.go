// hotel is a service of the second demo system under test (DEMO-79, booking domain).
// It quotes rooms and places holds on them. Like payments in the first demo it does
// NOT deduplicate: every POST /hold inserts a new hold, so a hold whose response is
// lost and retried by booking holds the same room twice for one booking. The oracle's
// hold_exactly_once check (deploy/booking/oracle-catalog.json) catches it.
package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"reproservice/internal/httpx"
)

type roomRequest struct {
	BookingID string `json:"booking_id"`
	Room      string `json:"room"`
}

func main() {
	dsn := os.Getenv("TESTAPP_DATABASE_URL")
	if dsn == "" {
		log.Fatal("TESTAPP_DATABASE_URL is required")
	}
	pool, err := pgxpool.New(context.Background(), dsn)
	if err != nil {
		log.Fatalf("hotel: connect db: %v", err)
	}
	defer pool.Close()

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		if err := pool.Ping(r.Context()); err != nil {
			httpx.WriteError(w, 503, "DB_UNAVAILABLE", err.Error(), "")
			return
		}
		httpx.WriteJSON(w, 200, map[string]string{"status": "ok"})
	})

	// Read-only: the nightly rate of a room from the static rooms table.
	mux.HandleFunc("POST /quote", func(w http.ResponseWriter, r *http.Request) {
		var req roomRequest
		if err := httpx.DecodeJSON(r, &req); err != nil || req.Room == "" {
			httpx.WriteError(w, 400, "INVALID_BODY", "room is required", "room")
			return
		}
		var rate int64
		err := pool.QueryRow(r.Context(), `SELECT nightly_rate_cents FROM rooms WHERE room = $1`, req.Room).Scan(&rate)
		if errors.Is(err, pgx.ErrNoRows) {
			httpx.WriteError(w, 404, "UNKNOWN_ROOM", "no such room", "room")
			return
		}
		if err != nil {
			httpx.WriteError(w, 500, "DB_ERROR", err.Error(), "")
			return
		}
		httpx.WriteJSON(w, 200, map[string]any{"room": req.Room, "nightly_rate_cents": rate})
	})

	// Not idempotent on purpose: see the package comment.
	mux.HandleFunc("POST /hold", func(w http.ResponseWriter, r *http.Request) {
		var req roomRequest
		if err := httpx.DecodeJSON(r, &req); err != nil || req.BookingID == "" || req.Room == "" {
			httpx.WriteError(w, 400, "INVALID_BODY", "booking_id and room are required", "")
			return
		}
		holdID := req.BookingID + "-hold-" + time.Now().UTC().Format("150405.000000000")
		_, err := pool.Exec(r.Context(),
			`INSERT INTO room_holds (hold_id, booking_id, room, status) VALUES ($1,$2,$3,'held')`,
			holdID, req.BookingID, req.Room)
		if err != nil {
			httpx.WriteError(w, 500, "DB_ERROR", err.Error(), "")
			return
		}
		httpx.WriteJSON(w, 200, map[string]string{"hold_id": holdID, "status": "held"})
	})

	addr := envDefault("LISTEN_ADDR", ":8092")
	log.Printf("hotel listening on %s", addr)
	log.Fatal(http.ListenAndServe(addr, mux))
}

func envDefault(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
