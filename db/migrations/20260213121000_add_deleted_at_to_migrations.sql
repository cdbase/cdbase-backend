-- migrate:up
-- Soft-delete migrations by marking deleted_at
ALTER TABLE migrations
  ADD COLUMN IF NOT EXISTS deleted_at TIMESTAMP WITH TIME ZONE;

CREATE INDEX IF NOT EXISTS idx_migrations_deleted_at ON migrations(deleted_at);

-- migrate:down
DROP INDEX IF EXISTS idx_migrations_deleted_at;

ALTER TABLE migrations
  DROP COLUMN IF EXISTS deleted_at;
