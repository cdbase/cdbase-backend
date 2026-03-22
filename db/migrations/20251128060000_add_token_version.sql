-- migrate:up
-- Add token_version column to users table for JWT token invalidation
ALTER TABLE users ADD COLUMN token_version INTEGER DEFAULT 1;

-- Create index for faster token_version lookups
CREATE INDEX IF NOT EXISTS idx_users_token_version ON users(token_version);

-- migrate:down
-- Remove index and token_version column
DROP INDEX IF EXISTS idx_users_token_version;
ALTER TABLE users DROP COLUMN IF EXISTS token_version;
