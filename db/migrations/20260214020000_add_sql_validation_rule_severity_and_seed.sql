-- migrate:up

ALTER TABLE sql_validation_rules
  ADD COLUMN IF NOT EXISTS severity TEXT NOT NULL DEFAULT 'error';

-- Backfill existing rows if any were created before severity existed.
UPDATE sql_validation_rules
SET severity = 'error'
WHERE severity IS NULL OR severity = '';

-- Seed additional rules matching frontend validation behavior.
WITH common_group AS (
  SELECT id FROM sql_validation_rule_groups WHERE scope = 'common' AND database_type IS NULL AND name = 'Common' LIMIT 1
)
INSERT INTO sql_validation_rules (group_id, key, enabled, severity, rule_type, config, message)
SELECT id, 'drop_table', true, 'warning', 'regex_line', jsonb_build_object('pattern', 'drop\\s+table\\s+'), 'DROP TABLE detected - ensure this is intentional'
FROM common_group
ON CONFLICT (group_id, key) DO NOTHING;

WITH common_group AS (
  SELECT id FROM sql_validation_rule_groups WHERE scope = 'common' AND database_type IS NULL AND name = 'Common' LIMIT 1
)
INSERT INTO sql_validation_rules (group_id, key, enabled, severity, rule_type, config, message)
SELECT id, 'truncate', true, 'warning', 'regex_line', jsonb_build_object('pattern', '\\btruncate\\b'), 'TRUNCATE detected - this will delete all data'
FROM common_group
ON CONFLICT (group_id, key) DO NOTHING;

WITH common_group AS (
  SELECT id FROM sql_validation_rule_groups WHERE scope = 'common' AND database_type IS NULL AND name = 'Common' LIMIT 1
)
INSERT INTO sql_validation_rules (group_id, key, enabled, severity, rule_type, config, message)
SELECT id, 'delete_without_where', true, 'error', 'dml_without_where', jsonb_build_object('statement', 'delete'), 'DELETE without WHERE clause - will delete all rows'
FROM common_group
ON CONFLICT (group_id, key) DO NOTHING;

WITH common_group AS (
  SELECT id FROM sql_validation_rule_groups WHERE scope = 'common' AND database_type IS NULL AND name = 'Common' LIMIT 1
)
INSERT INTO sql_validation_rules (group_id, key, enabled, severity, rule_type, config, message)
SELECT id, 'update_without_where', true, 'error', 'dml_without_where', jsonb_build_object('statement', 'update'), 'UPDATE without WHERE clause - will update all rows'
FROM common_group
ON CONFLICT (group_id, key) DO NOTHING;

WITH common_group AS (
  SELECT id FROM sql_validation_rule_groups WHERE scope = 'common' AND database_type IS NULL AND name = 'Common' LIMIT 1
)
INSERT INTO sql_validation_rules (group_id, key, enabled, severity, rule_type, config, message)
SELECT id, 'mismatched_parentheses', true, 'error', 'paren_balance', '{}'::jsonb, 'Mismatched parentheses'
FROM common_group
ON CONFLICT (group_id, key) DO NOTHING;

WITH common_group AS (
  SELECT id FROM sql_validation_rule_groups WHERE scope = 'common' AND database_type IS NULL AND name = 'Common' LIMIT 1
)
INSERT INTO sql_validation_rules (group_id, key, enabled, severity, rule_type, config, message)
SELECT id, 'create_table_without_primary_key', true, 'warning', 'sql_regex', jsonb_build_object('when', 'create\\s+table', 'unless', 'primary\\s+key'), 'Table creation without PRIMARY KEY - consider adding one'
FROM common_group
ON CONFLICT (group_id, key) DO NOTHING;

WITH common_group AS (
  SELECT id FROM sql_validation_rule_groups WHERE scope = 'common' AND database_type IS NULL AND name = 'Common' LIMIT 1
)
INSERT INTO sql_validation_rules (group_id, key, enabled, severity, rule_type, config, message)
SELECT id, 'consider_timestamps', true, 'info', 'sql_regex', jsonb_build_object('when', 'create\\s+table', 'unless', 'created_at|updated_at'), 'Consider adding timestamp columns (created_at, updated_at)'
FROM common_group
ON CONFLICT (group_id, key) DO NOTHING;

WITH common_group AS (
  SELECT id FROM sql_validation_rule_groups WHERE scope = 'common' AND database_type IS NULL AND name = 'Common' LIMIT 1
)
INSERT INTO sql_validation_rules (group_id, key, enabled, severity, rule_type, config, message)
SELECT id, 'alter_drop_column_without_if_exists', true, 'warning', 'sql_regex', jsonb_build_object('when', 'alter\\s+table', 'must_have_if', 'if\\s+exists', 'only_if', 'drop\\s+column'), 'ALTER TABLE DROP COLUMN without IF EXISTS - may fail if column does not exist'
FROM common_group
ON CONFLICT (group_id, key) DO NOTHING;

WITH common_group AS (
  SELECT id FROM sql_validation_rule_groups WHERE scope = 'common' AND database_type IS NULL AND name = 'Common' LIMIT 1
)
INSERT INTO sql_validation_rules (group_id, key, enabled, severity, rule_type, config, message)
SELECT id, 'multiple_statements', true, 'info', 'multiple_statements', '{}'::jsonb, 'Multiple statements detected - ensure proper semicolon usage'
FROM common_group
ON CONFLICT (group_id, key) DO NOTHING;

-- migrate:down

-- best-effort rollback: remove only the added rules and column
DELETE FROM sql_validation_rules
WHERE key IN (
  'drop_table',
  'truncate',
  'delete_without_where',
  'update_without_where',
  'mismatched_parentheses',
  'create_table_without_primary_key',
  'consider_timestamps',
  'alter_drop_column_without_if_exists',
  'multiple_statements'
);

ALTER TABLE sql_validation_rules
  DROP COLUMN IF EXISTS severity;
