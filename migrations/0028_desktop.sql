-- Separate non-login principals keep local subscriptions independent of web admins.
CREATE TABLE client_instance (
 singleton boolean PRIMARY KEY DEFAULT true CHECK(singleton),
 id uuid NOT NULL UNIQUE DEFAULT gen_random_uuid()
);
INSERT INTO client_instance DEFAULT VALUES;
CREATE TABLE client_devices (
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
 name text NOT NULL,
 token_digest bytea UNIQUE,
 permissions text[] NOT NULL DEFAULT '{}',
 created_at timestamptz NOT NULL DEFAULT now(),
 revoked_at timestamptz,
 is_local boolean NOT NULL DEFAULT false,
 CHECK (is_local = (token_digest IS NULL))
);
CREATE UNIQUE INDEX one_local_client ON client_devices(is_local) WHERE is_local;
CREATE TABLE client_pairings (
 digest bytea PRIMARY KEY,
 permissions text[] NOT NULL,
 expires_at timestamptz NOT NULL DEFAULT now()+interval '5 minutes'
);
ALTER TABLE saved_searches ALTER COLUMN owner DROP NOT NULL,
 ADD COLUMN device_id uuid REFERENCES client_devices ON DELETE CASCADE,
 ADD CONSTRAINT saved_single_owner CHECK (num_nonnulls(owner,device_id)=1);
CREATE INDEX saved_by_device ON saved_searches(device_id);
