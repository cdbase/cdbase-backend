-- migrate:up
-- Add database_name column to migrations table for promotion workflow
ALTER TABLE migrations 
ADD COLUMN IF NOT EXISTS database_name VARCHAR(255);

-- migrate:down
-- Remove database_name column from migrations table
ALTER TABLE migrations 
DROP COLUMN IF EXISTS database_name;
