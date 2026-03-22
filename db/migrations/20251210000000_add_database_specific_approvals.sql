-- migrate:up
-- Add database_id column to migration_deployments for database-specific approvals
ALTER TABLE migration_deployments 
ADD COLUMN IF NOT EXISTS database_id UUID REFERENCES databases(id);

-- Add applied_by column to track who applied the migration
ALTER TABLE migration_deployments 
ADD COLUMN IF NOT EXISTS applied_by UUID REFERENCES users(id);

-- Drop existing unique constraint for environment-specific deployments
ALTER TABLE migration_deployments 
DROP CONSTRAINT IF EXISTS migration_deployments_migration_id_environment_id_key;

-- Add new unique constraint for database-specific deployments
ALTER TABLE migration_deployments 
ADD CONSTRAINT migration_deployments_migration_id_database_id_key 
UNIQUE (migration_id, database_id);

-- migrate:down
-- Remove new unique constraint
ALTER TABLE migration_deployments 
DROP CONSTRAINT IF EXISTS migration_deployments_migration_id_database_id_key;

-- Restore original unique constraint for environment-specific deployments
ALTER TABLE migration_deployments 
ADD CONSTRAINT migration_deployments_migration_id_environment_id_key 
UNIQUE (migration_id, environment_id);

-- Remove new columns
ALTER TABLE migration_deployments 
DROP COLUMN IF EXISTS applied_by;

ALTER TABLE migration_deployments 
DROP COLUMN IF EXISTS database_id;
