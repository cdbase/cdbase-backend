-- migrate:up
-- Add full_name column to users table
ALTER TABLE users ADD COLUMN IF NOT EXISTS full_name TEXT;

-- migrate:down
-- Remove full_name column
ALTER TABLE users DROP COLUMN IF EXISTS full_name;
