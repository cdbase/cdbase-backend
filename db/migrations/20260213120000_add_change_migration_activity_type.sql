-- migrate:up
-- Allow change_migration activity type
ALTER TABLE activities
  DROP CONSTRAINT IF EXISTS activities_action_type_check;

ALTER TABLE activities
  ADD CONSTRAINT activities_action_type_check
  CHECK (action_type IN (
    'login',
    'create_migration',
    'change_migration',
    'approve_migration',
    'apply_migration',
    'reject_migration'
  ));

-- migrate:down
-- Revert to previous allowed activity types
ALTER TABLE activities
  DROP CONSTRAINT IF EXISTS activities_action_type_check;

ALTER TABLE activities
  ADD CONSTRAINT activities_action_type_check
  CHECK (action_type IN (
    'login',
    'create_migration',
    'approve_migration',
    'apply_migration',
    'reject_migration'
  ));
