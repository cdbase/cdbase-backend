-- migrate:up

-- Remove legacy DSL-based validation rules that are now fully covered
-- by builtin Bytebase-style checks in the Go code.
-- Legacy rule_types: contains, contains_with_override, regex_line,
-- dml_without_where, delete_without_where, manual_transactions,
-- paren_balance, multiple_statements, sql_regex.

DELETE FROM sql_validation_rules
WHERE rule_type IN (
  'contains',
  'contains_with_override',
  'regex_line',
  'dml_without_where',
  'delete_without_where',
  'manual_transactions',
  'paren_balance',
  'multiple_statements',
  'sql_regex'
);

-- Also remove any rules with old-style keys that don't match
-- the builtin check keys (e.g. statement.disallow-update-without-where
-- vs the correct statement.where-require-for-update-delete).
DELETE FROM sql_validation_rules
WHERE key IN (
  'statement.disallow-update-without-where',
  'statement.disallow-delete-without-where',
  'statement.disallow-manual-transaction',
  'schema.column-disallow-nullable',
  'schema.index-require-concurrently',
  'schema.table-require-primary-key',
  'schema.table-require-timestamps',
  'quality.disallow-select-star'
)
AND key NOT IN (
  SELECT key FROM (VALUES
    ('statement.where-require-for-update-delete'),
    ('statement.disallow-commit'),
    ('quality.paren-balance'),
    ('quality.multiple-statements'),
    ('quality.require-if-exists-on-drop'),
    ('quality.require-if-not-exists-on-create'),
    ('quality.require-timestamps'),
    ('statement.select-no-select-all'),
    ('index.create-concurrently'),
    ('table.require-pk'),
    ('column.no-null')
  ) AS builtin(key)
);

-- Remove the old "Common" group if it's now empty
-- (the new seed creates separate groups: Safety, Statement, Quality, etc.)
DELETE FROM sql_validation_rule_groups
WHERE name = 'Common'
  AND scope = 'common'
  AND database_type IS NULL
  AND NOT EXISTS (
    SELECT 1 FROM sql_validation_rules WHERE group_id = sql_validation_rule_groups.id
  );

-- migrate:down

-- Re-seeding legacy rules would require running the old migrations again.
-- This is intentionally left empty — rolling back means re-applying
-- 20260213123000 and 20260214020000 seed migrations manually.
