ALTER TABLE sessions ADD COLUMN auth_rav_digest BYTEA CHECK (auth_rav_digest IS NULL OR length(auth_rav_digest) = 32);
CREATE UNIQUE INDEX sessions_auth_rav_digest_key ON sessions (auth_rav_digest) WHERE auth_rav_digest IS NOT NULL;
