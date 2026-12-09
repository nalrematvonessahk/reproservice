-- Test application database of the second demo system under test (DEMO-79, booking).
-- rooms is static reference data created here and never written by a run, so it is
-- not in the reset profile; bookings and room_holds are owned by the platform and
-- restored before every run (deploy/booking/reset-profile.json).

CREATE TABLE IF NOT EXISTS rooms (
    room                TEXT PRIMARY KEY,
    nightly_rate_cents  BIGINT NOT NULL
);

INSERT INTO rooms (room, nightly_rate_cents) VALUES
    ('101', 9000), ('102', 9000), ('201', 12500)
ON CONFLICT (room) DO NOTHING;

CREATE TABLE IF NOT EXISTS bookings (
    booking_id          TEXT PRIMARY KEY,
    room                TEXT NOT NULL,
    status              TEXT NOT NULL,
    nightly_rate_cents  BIGINT,
    created_at          TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Deliberately no unique constraint on booking_id: hotel does not deduplicate holds,
-- which is the bug the double-hold scenario reproduces (src/services/hotel).
CREATE TABLE IF NOT EXISTS room_holds (
    hold_id     TEXT PRIMARY KEY,
    booking_id  TEXT NOT NULL,
    room        TEXT NOT NULL,
    status      TEXT NOT NULL,
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_room_holds_booking_id ON room_holds(booking_id);
