DROP INDEX IF EXISTS sessions_expires_at_idx;
ALTER TABLE sessions DROP COLUMN IF EXISTS expires_at;
