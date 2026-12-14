-- Data sharing between LinkRadar instances (see internal/federation).

-- Hub side: instances allowed to push data here and/or sync this library. Tokens are stored
-- only as SHA-256 hashes.
CREATE TABLE federation_peers (
    id            bigserial PRIMARY KEY,
    name          text NOT NULL,
    token_hash    text NOT NULL UNIQUE,
    token_hint    text NOT NULL DEFAULT '',
    can_push      boolean NOT NULL DEFAULT true,
    can_pull      boolean NOT NULL DEFAULT false,
    enabled       boolean NOT NULL DEFAULT true,
    source_id     text NOT NULL,          -- sources row that records what this instance pushed
    pushed_items  bigint NOT NULL DEFAULT 0,
    pulled_items  bigint NOT NULL DEFAULT 0,
    last_push_at  timestamptz,
    last_pull_at  timestamptz,
    created_at    timestamptz NOT NULL DEFAULT now()
);

-- Participant side: share local results with a hub, and/or sync the hub's library.
-- Both are off until the operator enables them (opt-in).
INSERT INTO sources (id, kind, name, enabled, interval_seconds, capabilities, item_budget, page_budget)
VALUES ('fed-push', 'federation_push', '共享到中心服务器', false, 900, '{incremental}', 4000, 20),
       ('fed-pull', 'federation_pull', '从中心服务器同步', false, 900, '{incremental}', 5000, 10)
ON CONFLICT (id) DO NOTHING;
