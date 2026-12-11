-- Test application database of the third demo system under test (FR15, ledger over
-- gRPC). accounts is static reference data created here and never written by a run,
-- so it is not in the reset profile; transfers and debits are owned by the platform
-- and restored before every run (deploy/ledger/reset-profile.json).

CREATE TABLE IF NOT EXISTS accounts (
    account        TEXT PRIMARY KEY,
    opening_cents  BIGINT NOT NULL
);

INSERT INTO accounts (account, opening_cents) VALUES
    ('acc-001', 100000), ('acc-002', 500)
ON CONFLICT (account) DO NOTHING;

CREATE TABLE IF NOT EXISTS transfers (
    transfer_id   TEXT PRIMARY KEY,
    account       TEXT NOT NULL,
    amount_cents  BIGINT NOT NULL,
    status        TEXT NOT NULL,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Deliberately no unique constraint on transfer_id: ledger does not deduplicate
-- debits, which is the bug the double-debit scenario reproduces (demo/services/ledger).
CREATE TABLE IF NOT EXISTS debits (
    debit_id      TEXT PRIMARY KEY,
    transfer_id   TEXT NOT NULL,
    account       TEXT NOT NULL,
    amount_cents  BIGINT NOT NULL,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS idx_debits_transfer_id ON debits(transfer_id);
