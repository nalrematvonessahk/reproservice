-- TODO: the schema of your test database (or remove this file and the volume in
-- docker-compose.yml if your services create their own schema).
CREATE TABLE IF NOT EXISTS operations (
    operation_id TEXT PRIMARY KEY,   -- the run id from the workload
    status       TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS side_effects (
    effect_id    TEXT PRIMARY KEY,
    operation_id TEXT NOT NULL,      -- the run id, copied by the dependency
    status       TEXT NOT NULL
);
