-- migrate:up

DO $$ BEGIN
    CREATE TYPE sql_validation_rule_scope AS ENUM ('common', 'database');
EXCEPTION
    WHEN duplicate_object THEN null;
END $$;

CREATE TABLE IF NOT EXISTS sql_validation_rule_groups (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  name TEXT NOT NULL,
  scope sql_validation_rule_scope NOT NULL DEFAULT 'common',
  database_type TEXT,
  enabled BOOLEAN NOT NULL DEFAULT true,
  sort_order INTEGER NOT NULL DEFAULT 0,
  created_at TIMESTAMP WITH TIME ZONE DEFAULT now(),
  updated_at TIMESTAMP WITH TIME ZONE DEFAULT now()
);

CREATE UNIQUE INDEX IF NOT EXISTS sql_validation_rule_groups_common_uniq
  ON sql_validation_rule_groups (scope, name)
  WHERE database_type IS NULL;

CREATE UNIQUE INDEX IF NOT EXISTS sql_validation_rule_groups_database_uniq
  ON sql_validation_rule_groups (scope, database_type, name)
  WHERE database_type IS NOT NULL;

CREATE TABLE IF NOT EXISTS sql_validation_rules (
  id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  group_id UUID NOT NULL REFERENCES sql_validation_rule_groups(id) ON DELETE CASCADE,
  key TEXT NOT NULL,
  enabled BOOLEAN NOT NULL DEFAULT true,
  rule_type TEXT NOT NULL,
  config JSONB NOT NULL DEFAULT '{}'::jsonb,
  message TEXT NOT NULL,
  created_at TIMESTAMP WITH TIME ZONE DEFAULT now(),
  updated_at TIMESTAMP WITH TIME ZONE DEFAULT now(),
  UNIQUE (group_id, key)
);

DO $$ BEGIN
    CREATE TRIGGER update_sql_validation_rule_groups_updated_at
        BEFORE UPDATE ON sql_validation_rule_groups
        FOR EACH ROW
        EXECUTE FUNCTION update_updated_at_column();
EXCEPTION
    WHEN duplicate_object THEN null;
END $$;

DO $$ BEGIN
    CREATE TRIGGER update_sql_validation_rules_updated_at
        BEFORE UPDATE ON sql_validation_rules
        FOR EACH ROW
        EXECUTE FUNCTION update_updated_at_column();
EXCEPTION
    WHEN duplicate_object THEN null;
END $$;

INSERT INTO sql_validation_rule_groups (name, scope, database_type, enabled, sort_order)
VALUES ('Common', 'common', NULL, true, 0)
ON CONFLICT DO NOTHING;

WITH common_group AS (
  SELECT id FROM sql_validation_rule_groups WHERE scope = 'common' AND database_type IS NULL AND name = 'Common' LIMIT 1
)
INSERT INTO sql_validation_rules (group_id, key, enabled, rule_type, config, message)
SELECT id, 'drop_database', true, 'contains', jsonb_build_object('needle', 'drop database'), 'Dangerous operation detected: DROP DATABASE'
FROM common_group
ON CONFLICT (group_id, key) DO NOTHING;

WITH common_group AS (
  SELECT id FROM sql_validation_rule_groups WHERE scope = 'common' AND database_type IS NULL AND name = 'Common' LIMIT 1
)
INSERT INTO sql_validation_rules (group_id, key, enabled, rule_type, config, message)
SELECT id, 'truncate', true, 'contains_with_override', jsonb_build_object('needle', 'truncate', 'override_comment', '-- allow truncate'), 'Potentially dangerous operation detected: TRUNCATE'
FROM common_group
ON CONFLICT (group_id, key) DO NOTHING;

WITH common_group AS (
  SELECT id FROM sql_validation_rule_groups WHERE scope = 'common' AND database_type IS NULL AND name = 'Common' LIMIT 1
)
INSERT INTO sql_validation_rules (group_id, key, enabled, rule_type, config, message)
SELECT id, 'delete_without_where', true, 'delete_without_where', jsonb_build_object('override_comment', '-- allow delete without where'), 'Dangerous DELETE without WHERE clause detected'
FROM common_group
ON CONFLICT (group_id, key) DO NOTHING;

WITH common_group AS (
  SELECT id FROM sql_validation_rule_groups WHERE scope = 'common' AND database_type IS NULL AND name = 'Common' LIMIT 1
)
INSERT INTO sql_validation_rules (group_id, key, enabled, rule_type, config, message)
SELECT id, 'manual_transactions', true, 'manual_transactions', '{}'::jsonb, 'Manual transaction control detected - dbmate handles transactions automatically'
FROM common_group
ON CONFLICT (group_id, key) DO NOTHING;

-- migrate:down

DROP TABLE IF EXISTS sql_validation_rules;
DROP TABLE IF EXISTS sql_validation_rule_groups;
DROP TYPE IF EXISTS sql_validation_rule_scope;
