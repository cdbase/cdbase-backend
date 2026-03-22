-- migrate:up

-- Create rule groups by category (9 categories matching Bytebase-style catalog)
INSERT INTO sql_validation_rule_groups (name, scope, database_type, enabled, sort_order)
VALUES
  ('Safety',    'common', NULL, true, 5),
  ('Naming',    'common', NULL, true, 10),
  ('Statement', 'common', NULL, true, 20),
  ('Table',     'common', NULL, true, 30),
  ('Column',    'common', NULL, true, 40),
  ('Index',     'common', NULL, true, 50),
  ('Schema',    'common', NULL, true, 60),
  ('System',    'common', NULL, true, 70),
  ('Quality',   'common', NULL, true, 80)
ON CONFLICT DO NOTHING;

-- ═══ Safety ═══
WITH grp AS (
  SELECT id FROM sql_validation_rule_groups WHERE name = 'Safety' AND scope = 'common' AND database_type IS NULL LIMIT 1
)
INSERT INTO sql_validation_rules (group_id, key, enabled, severity, rule_type, config, message)
SELECT id, v.key, v.enabled, v.severity, 'builtin', '{}'::jsonb, v.message
FROM grp, (VALUES
  ('statement.disallow-drop-database',  true,  'error',   'Prevents accidental database deletion'),
  ('statement.disallow-drop-table',     true,  'warning', 'Flags DROP TABLE statements for review'),
  ('statement.disallow-truncate',       true,  'warning', 'Flags TRUNCATE statements that delete all data')
) AS v(key, enabled, severity, message)
ON CONFLICT (group_id, key) DO UPDATE SET severity = EXCLUDED.severity, message = EXCLUDED.message, rule_type = 'builtin';

-- ═══ Naming ═══
WITH grp AS (
  SELECT id FROM sql_validation_rule_groups WHERE name = 'Naming' AND scope = 'common' AND database_type IS NULL LIMIT 1
)
INSERT INTO sql_validation_rules (group_id, key, enabled, severity, rule_type, config, message)
SELECT id, v.key, v.enabled, v.severity, 'builtin', '{}'::jsonb, v.message
FROM grp, (VALUES
  ('naming.table',                  true,  'warning', 'Table names must follow snake_case convention'),
  ('naming.column',                 true,  'warning', 'Column names must follow snake_case convention'),
  ('naming.index-pk',               true,  'warning', 'Primary key should follow pk_<table> pattern'),
  ('naming.index-uk',               true,  'warning', 'Unique index should follow uk_<table>_<columns> pattern'),
  ('naming.index-idx',              true,  'warning', 'Index should follow idx_<table>_<columns> pattern'),
  ('naming.index-fk',               true,  'warning', 'Foreign key should follow fk_<table>_<ref_table> pattern'),
  ('naming.fully-qualified',        false, 'warning', 'Use schema-qualified names (e.g. public.users)'),
  ('naming.identifier-no-keyword',  true,  'warning', 'Identifiers should not use SQL reserved keywords'),
  ('naming.identifier-case',        false, 'info',    'Identifiers should use consistent case (lowercase recommended)')
) AS v(key, enabled, severity, message)
ON CONFLICT (group_id, key) DO UPDATE SET severity = EXCLUDED.severity, message = EXCLUDED.message, rule_type = 'builtin';

-- ═══ Statement ═══
WITH grp AS (
  SELECT id FROM sql_validation_rule_groups WHERE name = 'Statement' AND scope = 'common' AND database_type IS NULL LIMIT 1
)
INSERT INTO sql_validation_rules (group_id, key, enabled, severity, rule_type, config, message)
SELECT id, v.key, v.enabled, v.severity, 'builtin', '{}'::jsonb, v.message
FROM grp, (VALUES
  ('statement.select-no-select-all',              true,  'warning', 'Prefer explicit column lists over SELECT *'),
  ('statement.where-require-for-select',          false, 'warning', 'SELECT statements should have a WHERE clause'),
  ('statement.where-require-for-update-delete',   true,  'error',   'UPDATE and DELETE must have a WHERE clause'),
  ('statement.where-no-leading-wildcard-like',    true,  'warning', 'LIKE patterns should not start with % (prevents index usage)'),
  ('statement.disallow-commit',                   true,  'warning', 'Flags BEGIN/COMMIT/ROLLBACK — migration tool handles transactions'),
  ('statement.disallow-limit',                    false, 'warning', 'UPDATE/DELETE with LIMIT can be non-deterministic'),
  ('statement.disallow-order-by',                 false, 'warning', 'UPDATE/DELETE with ORDER BY can be non-deterministic'),
  ('statement.merge-alter-table',                 true,  'warning', 'Multiple ALTER TABLE on same table should be merged into one'),
  ('statement.insert-must-specify-column',        true,  'warning', 'INSERT INTO should explicitly list column names'),
  ('statement.insert-disallow-order-by-rand',     true,  'warning', 'INSERT with ORDER BY RANDOM() is non-deterministic'),
  ('statement.insert-row-limit',                  false, 'warning', 'Bulk INSERT should not exceed row limit'),
  ('statement.disallow-add-column-with-default',  false, 'warning', 'Adding column with DEFAULT on large tables rewrites the table (PG < 11)'),
  ('statement.add-check-not-valid',               true,  'warning', 'Adding CHECK constraint should use NOT VALID to avoid table scan'),
  ('statement.add-foreign-key-not-valid',         true,  'warning', 'Adding FK constraint should use NOT VALID to avoid table scan'),
  ('statement.disallow-add-not-null',             true,  'warning', 'Adding NOT NULL to existing column requires DEFAULT or data migration'),
  ('statement.create-specify-schema',             false, 'info',    'CREATE TABLE/INDEX should specify schema explicitly'),
  ('statement.disallow-on-delete-cascade',        true,  'warning', 'ON DELETE CASCADE can cause unexpected data loss'),
  ('statement.disallow-remove-table-cascade',     true,  'warning', 'DROP TABLE CASCADE removes dependent objects'),
  ('statement.non-transactional',                 false, 'info',    'Some statements (CREATE INDEX CONCURRENTLY) cannot run in a transaction'),
  ('statement.maximum-limit-value',               false, 'warning', 'LIMIT value should not exceed 1000'),
  ('statement.maximum-join-table-count',          false, 'warning', 'Queries should not join more than 5 tables'),
  ('statement.maximum-statements-in-transaction', false, 'info',    'Migration should not contain too many statements'),
  ('statement.disallow-cross-db-queries',         true,  'error',   'Queries should not reference other databases')
) AS v(key, enabled, severity, message)
ON CONFLICT (group_id, key) DO UPDATE SET severity = EXCLUDED.severity, message = EXCLUDED.message, rule_type = 'builtin';

-- ═══ Table ═══
WITH grp AS (
  SELECT id FROM sql_validation_rule_groups WHERE name = 'Table' AND scope = 'common' AND database_type IS NULL LIMIT 1
)
INSERT INTO sql_validation_rules (group_id, key, enabled, severity, rule_type, config, message)
SELECT id, v.key, v.enabled, v.severity, 'builtin', '{}'::jsonb, v.message
FROM grp, (VALUES
  ('table.require-pk',               true,  'warning', 'Every table should have a primary key'),
  ('table.no-foreign-key',           false, 'warning', 'Foreign keys can cause performance issues and deployment complexity'),
  ('table.drop-naming-convention',   false, 'warning', 'Tables to be dropped should be renamed with _del suffix first'),
  ('table.comment',                  false, 'info',    'Tables should have a COMMENT describing their purpose'),
  ('table.disallow-partition',       false, 'warning', 'Table partitioning should be reviewed carefully'),
  ('table.disallow-trigger',         true,  'warning', 'Triggers make debugging difficult and should be avoided'),
  ('table.no-duplicate-index',       true,  'warning', 'Table should not have indexes with identical column lists')
) AS v(key, enabled, severity, message)
ON CONFLICT (group_id, key) DO UPDATE SET severity = EXCLUDED.severity, message = EXCLUDED.message, rule_type = 'builtin';

-- ═══ Column ═══
WITH grp AS (
  SELECT id FROM sql_validation_rule_groups WHERE name = 'Column' AND scope = 'common' AND database_type IS NULL LIMIT 1
)
INSERT INTO sql_validation_rules (group_id, key, enabled, severity, rule_type, config, message)
SELECT id, v.key, v.enabled, v.severity, 'builtin', '{}'::jsonb, v.message
FROM grp, (VALUES
  ('column.required',                     false, 'warning', 'Tables must include id, created_at, updated_at columns'),
  ('column.no-null',                      false, 'warning', 'Columns should use NOT NULL with a default value'),
  ('column.disallow-change-type',         true,  'warning', 'Changing column type can cause data loss or table rewrite'),
  ('column.set-default-for-not-null',     true,  'warning', 'Adding NOT NULL column requires a DEFAULT value'),
  ('column.disallow-drop',               true,  'warning', 'Dropping columns can break applications'),
  ('column.comment',                      false, 'info',    'Columns should have a COMMENT describing their purpose'),
  ('column.type-disallow-list',           true,  'warning', 'Certain column types (e.g. BLOB, ENUM) should be avoided'),
  ('column.maximum-varchar-length',       false, 'warning', 'VARCHAR length should not exceed 10485760'),
  ('column.require-default',              false, 'info',    'Columns should have a DEFAULT value'),
  ('column.default-disallow-volatile',    true,  'warning', 'Column DEFAULT should not use volatile functions like now()'),
  ('column.add-not-null-require-default', true,  'warning', 'Adding NOT NULL constraint requires DEFAULT to avoid breaking inserts')
) AS v(key, enabled, severity, message)
ON CONFLICT (group_id, key) DO UPDATE SET severity = EXCLUDED.severity, message = EXCLUDED.message, rule_type = 'builtin';

-- ═══ Index ═══
WITH grp AS (
  SELECT id FROM sql_validation_rule_groups WHERE name = 'Index' AND scope = 'common' AND database_type IS NULL LIMIT 1
)
INSERT INTO sql_validation_rules (group_id, key, enabled, severity, rule_type, config, message)
SELECT id, v.key, v.enabled, v.severity, 'builtin', '{}'::jsonb, v.message
FROM grp, (VALUES
  ('index.no-duplicate-column',       true,  'warning', 'Index should not contain the same column twice'),
  ('index.key-number-limit',          false, 'warning', 'Index should not have more than 5 columns'),
  ('index.total-number-limit',        false, 'warning', 'Table should not have more than 10 indexes'),
  ('index.create-concurrently',       true,  'warning', 'CREATE INDEX should use CONCURRENTLY to avoid table locks'),
  ('index.primary-key-type-allowlist', false, 'warning', 'Primary key should use UUID or SERIAL/BIGSERIAL types'),
  ('index.not-redundant',             true,  'warning', 'Index should not be a prefix of another index')
) AS v(key, enabled, severity, message)
ON CONFLICT (group_id, key) DO UPDATE SET severity = EXCLUDED.severity, message = EXCLUDED.message, rule_type = 'builtin';

-- ═══ Schema ═══
WITH grp AS (
  SELECT id FROM sql_validation_rule_groups WHERE name = 'Schema' AND scope = 'common' AND database_type IS NULL LIMIT 1
)
INSERT INTO sql_validation_rules (group_id, key, enabled, severity, rule_type, config, message)
SELECT id, v.key, v.enabled, v.severity, 'builtin', '{}'::jsonb, v.message
FROM grp, (VALUES
  ('schema.backward-compatibility', true, 'warning', 'Schema changes should be backward compatible (no column drops/renames)')
) AS v(key, enabled, severity, message)
ON CONFLICT (group_id, key) DO UPDATE SET severity = EXCLUDED.severity, message = EXCLUDED.message, rule_type = 'builtin';

-- ═══ System ═══
WITH grp AS (
  SELECT id FROM sql_validation_rule_groups WHERE name = 'System' AND scope = 'common' AND database_type IS NULL LIMIT 1
)
INSERT INTO sql_validation_rules (group_id, key, enabled, severity, rule_type, config, message)
SELECT id, v.key, v.enabled, v.severity, 'builtin', '{}'::jsonb, v.message
FROM grp, (VALUES
  ('system.charset-allowlist',         false, 'warning', 'Only UTF-8 compatible charsets should be used'),
  ('system.collation-allowlist',       false, 'warning', 'Only approved collations should be used'),
  ('system.comment-length',            false, 'info',    'Comments should not exceed 256 characters'),
  ('system.procedure-disallow-create', true,  'warning', 'Stored procedures should be avoided in migrations'),
  ('system.event-disallow-create',     true,  'warning', 'Events should be managed outside of migrations'),
  ('system.view-disallow-create',      false, 'info',    'Views in migrations should be reviewed carefully'),
  ('system.function-disallow-create',  false, 'warning', 'Functions should be reviewed carefully before adding to migrations')
) AS v(key, enabled, severity, message)
ON CONFLICT (group_id, key) DO UPDATE SET severity = EXCLUDED.severity, message = EXCLUDED.message, rule_type = 'builtin';

-- ═══ Quality ═══
WITH grp AS (
  SELECT id FROM sql_validation_rule_groups WHERE name = 'Quality' AND scope = 'common' AND database_type IS NULL LIMIT 1
)
INSERT INTO sql_validation_rules (group_id, key, enabled, severity, rule_type, config, message)
SELECT id, v.key, v.enabled, v.severity, 'builtin', '{}'::jsonb, v.message
FROM grp, (VALUES
  ('quality.paren-balance',                   true,  'error',   'Opening and closing parentheses must match'),
  ('quality.multiple-statements',             false, 'info',    'Flags migrations containing more than one SQL statement'),
  ('quality.require-if-exists-on-drop',       true,  'warning', 'DROP statements should include IF EXISTS for safety'),
  ('quality.require-if-not-exists-on-create', false, 'info',    'CREATE TABLE/INDEX should include IF NOT EXISTS'),
  ('quality.require-timestamps',              false, 'info',    'Tables should have created_at / updated_at columns')
) AS v(key, enabled, severity, message)
ON CONFLICT (group_id, key) DO UPDATE SET severity = EXCLUDED.severity, message = EXCLUDED.message, rule_type = 'builtin';

-- migrate:down

DELETE FROM sql_validation_rules WHERE key LIKE 'statement.%' OR key LIKE 'schema.%' OR key LIKE 'quality.%' OR key LIKE 'naming.%' OR key LIKE 'table.%' OR key LIKE 'column.%' OR key LIKE 'index.%' OR key LIKE 'system.%';
DELETE FROM sql_validation_rule_groups WHERE name IN ('Safety', 'Naming', 'Statement', 'Table', 'Column', 'Index', 'Schema', 'System', 'Quality') AND scope = 'common' AND database_type IS NULL;
