-- Store only hashed router identifiers and their BEP 51 expiry. Avoid
-- serializing several hours of entries on every cursor checkpoint.
CREATE TABLE dht_sampler_cooldowns (
    router_key text PRIMARY KEY CHECK (length(router_key)=24),
    expires_at bigint NOT NULL
);
CREATE INDEX dht_sampler_cooldowns_expiry ON dht_sampler_cooldowns(expires_at);
