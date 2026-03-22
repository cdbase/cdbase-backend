-- migrate:up
-- Add database_type and file_path columns to databases table
-- This supports multiple database types for dbmate compatibility

ALTER TABLE databases 
ADD COLUMN database_type VARCHAR(20) DEFAULT 'postgresql' NOT NULL,
ADD COLUMN file_path TEXT;

-- Add index for database_type for better query performance
CREATE INDEX idx_databases_database_type ON databases(database_type);

-- Add comment to document the supported database types
COMMENT ON COLUMN databases.database_type IS 'Database type: postgresql, mysql, sqlite, clickhouse';
COMMENT ON COLUMN databases.file_path IS 'File path for SQLite databases (null for other types)';

-- migrate:down
-- Remove index and columns to rollback migration

DROP INDEX IF EXISTS idx_databases_database_type;
ALTER TABLE databases DROP COLUMN IF EXISTS file_path;
ALTER TABLE databases DROP COLUMN IF EXISTS database_type;
