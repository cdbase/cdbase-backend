package handlers

import (
	"db-flow-backend/internal/models"
	"encoding/json"
	"testing"
)

func makeGroup(rules ...models.SQLValidationRule) []models.SQLValidationRuleGroupWithRules {
	return []models.SQLValidationRuleGroupWithRules{
		{
			SQLValidationRuleGroup: models.SQLValidationRuleGroup{Enabled: true},
			Rules:                  rules,
		},
	}
}

func rule(key, severity string) models.SQLValidationRule {
	return models.SQLValidationRule{
		Key:      key,
		Enabled:  true,
		Severity: severity,
		Message:  "test: " + key,
		Config:   json.RawMessage(`{}`),
	}
}

func TestRunSQLReview_DropDatabase(t *testing.T) {
	const ruleKey = "statement.disallow-drop-database"
	groups := makeGroup(rule(ruleKey, "error"))
	results := filterByKey(RunSQLReview("DROP DATABASE mydb;", groups), ruleKey)
	if len(results) == 0 {
		t.Fatal("expected result for DROP DATABASE")
	}
	results = filterByKey(RunSQLReview("SELECT 1;", groups), ruleKey)
	if len(results) != 0 {
		t.Errorf("expected 0 results for %q, got %d", ruleKey, len(results))
	}
}

func TestRunSQLReview_DropTable(t *testing.T) {
	groups := makeGroup(rule("statement.disallow-drop-table", "warning"))
	results := RunSQLReview("DROP TABLE users;", groups)
	if len(results) == 0 {
		t.Fatal("expected result for DROP TABLE")
	}
}

func TestRunSQLReview_Truncate(t *testing.T) {
	groups := makeGroup(rule("statement.disallow-truncate", "warning"))
	results := RunSQLReview("TRUNCATE TABLE users;", groups)
	if len(results) == 0 {
		t.Fatal("expected result for TRUNCATE")
	}
}

func TestRunSQLReview_DeleteWithoutWhere(t *testing.T) {
	groups := makeGroup(rule("statement.where-require-for-update-delete", "error"))

	results := RunSQLReview("DELETE FROM users;", groups)
	if len(results) == 0 {
		t.Fatal("expected result for DELETE without WHERE")
	}

	results = RunSQLReview("DELETE FROM users WHERE id = 1;", groups)
	if len(results) != 0 {
		t.Errorf("expected 0 results with WHERE, got %d", len(results))
	}
}

func TestRunSQLReview_UpdateWithoutWhere(t *testing.T) {
	const ruleKey = "statement.where-require-for-update-delete"
	groups := makeGroup(rule(ruleKey, "error"))

	results := filterByKey(RunSQLReview("UPDATE users SET name = 'x';", groups), ruleKey)
	if len(results) == 0 {
		t.Fatal("expected result for UPDATE without WHERE")
	}

	results = filterByKey(RunSQLReview("UPDATE users SET name = 'x' WHERE id = 1;", groups), ruleKey)
	if len(results) != 0 {
		t.Errorf("expected 0 results for %q with WHERE, got %d", ruleKey, len(results))
	}
}

func TestRunSQLReview_MultiLineUpdateWithoutWhere(t *testing.T) {
	const ruleKey = "statement.where-require-for-update-delete"
	groups := makeGroup(rule(ruleKey, "error"))

	// Multi-line UPDATE without WHERE — must still be caught
	results := filterByKey(RunSQLReview("UPDATE vm_disks\nSET is_deleted = true;", groups), ruleKey)
	if len(results) == 0 {
		t.Fatal("expected result for multi-line UPDATE without WHERE")
	}

	// Multi-line UPDATE with WHERE — should pass
	results = filterByKey(RunSQLReview("UPDATE vm_disks\nSET is_deleted = true\nWHERE id = 1;", groups), ruleKey)
	if len(results) != 0 {
		t.Errorf("expected 0 results for %q multi-line UPDATE with WHERE, got %d", ruleKey, len(results))
	}

	// Multi-line DELETE without WHERE
	results = filterByKey(RunSQLReview("DELETE\nFROM vm_disks;", groups), ruleKey)
	if len(results) == 0 {
		t.Fatal("expected result for multi-line DELETE without WHERE")
	}

	// Exact payload from production curl: trailing spaces before newline
	results = filterByKey(RunSQLReview("UPDATE vm_disks   \nSET is_deleted = true;", groups), ruleKey)
	if len(results) == 0 {
		t.Fatal("expected result for UPDATE with trailing spaces before newline")
	}
}

func TestRunSQLReview_ManualTransaction(t *testing.T) {
	groups := makeGroup(rule("statement.disallow-commit", "warning"))
	results := RunSQLReview("BEGIN;\nSELECT 1;\nCOMMIT;", groups)
	if len(results) < 2 {
		t.Errorf("expected at least 2 results (BEGIN + COMMIT), got %d", len(results))
	}
}

func TestRunSQLReview_TableRequirePK(t *testing.T) {
	const ruleKey = "table.require-pk"
	groups := makeGroup(rule(ruleKey, "warning"))

	results := filterByKey(RunSQLReview("CREATE TABLE t (id int);", groups), ruleKey)
	if len(results) == 0 {
		t.Fatal("expected result for table without PK")
	}

	results = filterByKey(RunSQLReview("CREATE TABLE t (id int PRIMARY KEY);", groups), ruleKey)
	if len(results) != 0 {
		t.Errorf("expected 0 results for %q with PK, got %d", ruleKey, len(results))
	}
}

func TestRunSQLReview_TableRequireTimestamps(t *testing.T) {
	const ruleKey = "quality.require-timestamps"
	groups := makeGroup(rule(ruleKey, "info"))

	results := filterByKey(RunSQLReview("CREATE TABLE t (id int);", groups), ruleKey)
	if len(results) == 0 {
		t.Fatal("expected result for table without timestamps")
	}

	results = filterByKey(RunSQLReview("CREATE TABLE t (id int, created_at timestamp, updated_at timestamp);", groups), ruleKey)
	if len(results) != 0 {
		t.Errorf("expected 0 results for %q with timestamps, got %d", ruleKey, len(results))
	}
}

func TestRunSQLReview_IndexRequireConcurrently(t *testing.T) {
	const ruleKey = "index.create-concurrently"
	groups := makeGroup(rule(ruleKey, "warning"))

	results := filterByKey(RunSQLReview("CREATE INDEX idx ON t (col);", groups), ruleKey)
	if len(results) == 0 {
		t.Fatal("expected result for index without CONCURRENTLY")
	}

	results = filterByKey(RunSQLReview("CREATE INDEX CONCURRENTLY idx ON t (col);", groups), ruleKey)
	if len(results) != 0 {
		t.Errorf("expected 0 results for %q with CONCURRENTLY, got %d", ruleKey, len(results))
	}
}

func TestRunSQLReview_SelectStar(t *testing.T) {
	const ruleKey = "statement.select-no-select-all"
	groups := makeGroup(rule(ruleKey, "info"))

	results := filterByKey(RunSQLReview("SELECT * FROM users;", groups), ruleKey)
	if len(results) == 0 {
		t.Fatal("expected result for SELECT *")
	}

	results = filterByKey(RunSQLReview("SELECT id, name FROM users;", groups), ruleKey)
	if len(results) != 0 {
		t.Errorf("expected 0 results for %q, got %d", ruleKey, len(results))
	}
}

func TestRunSQLReview_RequireIfExistsOnDrop(t *testing.T) {
	const ruleKey = "quality.require-if-exists-on-drop"
	groups := makeGroup(rule(ruleKey, "warning"))

	results := filterByKey(RunSQLReview("DROP TABLE users;", groups), ruleKey)
	if len(results) == 0 {
		t.Fatal("expected result for DROP without IF EXISTS")
	}

	results = filterByKey(RunSQLReview("DROP TABLE IF EXISTS users;", groups), ruleKey)
	if len(results) != 0 {
		t.Errorf("expected 0 results for %q with IF EXISTS, got %d", ruleKey, len(results))
	}
}

func TestRunSQLReview_RequireIfNotExistsOnCreate(t *testing.T) {
	const ruleKey = "quality.require-if-not-exists-on-create"
	groups := makeGroup(rule(ruleKey, "info"))

	results := filterByKey(RunSQLReview("CREATE TABLE users (id int);", groups), ruleKey)
	if len(results) == 0 {
		t.Fatal("expected result for CREATE without IF NOT EXISTS")
	}

	results = filterByKey(RunSQLReview("CREATE TABLE IF NOT EXISTS users (id int);", groups), ruleKey)
	if len(results) != 0 {
		t.Errorf("expected 0 results for %q with IF NOT EXISTS, got %d", ruleKey, len(results))
	}
}

func TestRunSQLReview_ParenBalance(t *testing.T) {
	const ruleKey = "quality.paren-balance"
	groups := makeGroup(rule(ruleKey, "error"))

	results := filterByKey(RunSQLReview("SELECT (1", groups), ruleKey)
	if len(results) == 0 {
		t.Fatal("expected result for unbalanced parens")
	}

	results = filterByKey(RunSQLReview("SELECT (1)", groups), ruleKey)
	if len(results) != 0 {
		t.Errorf("expected 0 results for %q balanced parens, got %d", ruleKey, len(results))
	}
}

func TestRunSQLReview_MultipleStatements(t *testing.T) {
	const ruleKey = "quality.multiple-statements"
	groups := makeGroup(rule(ruleKey, "info"))

	results := filterByKey(RunSQLReview("SELECT 1; SELECT 2;", groups), ruleKey)
	if len(results) == 0 {
		t.Fatal("expected result for multiple statements")
	}

	results = filterByKey(RunSQLReview("SELECT 1;", groups), ruleKey)
	if len(results) != 0 {
		t.Errorf("expected 0 results for %q single statement, got %d", ruleKey, len(results))
	}
}

func TestRunSQLReview_DisallowCrossDBQueries_IpLiteralsNoHit(t *testing.T) {
	const ruleKey = "statement.disallow-cross-db-queries"
	groups := makeGroup(rule(ruleKey, "error"))

	sql := "INSERT INTO public.vm_networks (vm_id, modified_by, is_deleted, ip, mandarin_network_type_id, ip_version)\n" +
		"VALUES (53159, '-1', false, '149.13.36.207', 1, 'IPv4');\n\n" +
		"INSERT INTO public.vm_networks (vm_id, modified_by, is_deleted, ip, mandarin_network_type_id, ip_version)\n" +
		"VALUES (53159, '-1', false, '10.3.1.245', 2, 'IPv4');"

	results := filterByKey(RunSQLReview(sql, groups), ruleKey)
	if len(results) != 0 {
		t.Errorf("expected 0 results for %s with IPv4 literals, got %d", ruleKey, len(results))
	}
}

func TestRunSQLReview_DisallowCrossDBQueries_ThreePartNameHit(t *testing.T) {
	const ruleKey = "statement.disallow-cross-db-queries"
	groups := makeGroup(rule(ruleKey, "error"))

	results := filterByKey(RunSQLReview("SELECT 1 FROM otherdb.public.vm_networks;", groups), ruleKey)
	if len(results) == 0 {
		t.Fatalf("expected result for %s with 3-part name", ruleKey)
	}
}

func TestRunSQLReview_DisabledRuleSkipped(t *testing.T) {
	groups := []models.SQLValidationRuleGroupWithRules{
		{
			SQLValidationRuleGroup: models.SQLValidationRuleGroup{Enabled: true},
			Rules: []models.SQLValidationRule{
				{Key: "statement.disallow-drop-database", Enabled: false, Severity: "error", Message: "nope", Config: json.RawMessage(`{}`)},
			},
		},
	}
	results := RunSQLReview("DROP DATABASE x;", groups)
	if len(results) != 0 {
		t.Errorf("expected 0 results for disabled rule, got %d", len(results))
	}
}

func TestRunSQLReview_DisabledGroupSkipped(t *testing.T) {
	groups := []models.SQLValidationRuleGroupWithRules{
		{
			SQLValidationRuleGroup: models.SQLValidationRuleGroup{Enabled: false},
			Rules: []models.SQLValidationRule{
				{Key: "statement.disallow-drop-database", Enabled: true, Severity: "error", Message: "nope", Config: json.RawMessage(`{}`)},
			},
		},
	}
	results := RunSQLReview("DROP DATABASE x;", groups)
	if len(results) != 0 {
		t.Errorf("expected 0 results for disabled group, got %d", len(results))
	}
}

func TestRunSQLReview_UnknownKeySkipped(t *testing.T) {
	groups := makeGroup(models.SQLValidationRule{
		Key: "unknown.future-rule", Enabled: true, Severity: "error", Message: "future", Config: json.RawMessage(`{}`),
	})
	results := RunSQLReview("DROP DATABASE x;", groups)
	for _, r := range results {
		if r.Key == "unknown.future-rule" {
			t.Fatalf("unexpected result for unknown key: %q", r.Key)
		}
	}
}

func TestRunSQLReview_CommentsSkipped(t *testing.T) {
	const ruleKey = "statement.disallow-drop-table"
	groups := makeGroup(rule(ruleKey, "error"))
	results := filterByKey(RunSQLReview("-- DROP TABLE users\nSELECT 1;", groups), ruleKey)
	if len(results) != 0 {
		t.Errorf("expected 0 results for %q for commented line, got %d", ruleKey, len(results))
	}
}

// ─── New rule tests ────────────────────────────────────────────────────

func TestRunSQLReview_NamingTable(t *testing.T) {
	const ruleKey = "naming.table"
	groups := makeGroup(rule(ruleKey, "warning"))
	results := filterByKey(RunSQLReview("CREATE TABLE MyTable (id int);", groups), ruleKey)
	if len(results) == 0 {
		t.Fatal("expected result for non-snake_case table name")
	}
	results = filterByKey(RunSQLReview("CREATE TABLE my_table (id int);", groups), ruleKey)
	if len(results) != 0 {
		t.Errorf("expected 0 results for %q snake_case, got %d", ruleKey, len(results))
	}
}

func TestRunSQLReview_NamingIndexIDX(t *testing.T) {
	const ruleKey = "naming.index-idx"
	groups := makeGroup(rule(ruleKey, "warning"))
	results := filterByKey(RunSQLReview("CREATE INDEX my_index ON t (col);", groups), ruleKey)
	if len(results) == 0 {
		t.Fatal("expected result for index not prefixed with idx_")
	}
	results = filterByKey(RunSQLReview("CREATE INDEX idx_t_col ON t (col);", groups), ruleKey)
	if len(results) != 0 {
		t.Errorf("expected 0 results for %q idx_ prefix, got %d", ruleKey, len(results))
	}
}

func TestRunSQLReview_NoLeadingWildcardLike(t *testing.T) {
	const ruleKey = "statement.where-no-leading-wildcard-like"
	groups := makeGroup(rule(ruleKey, "warning"))
	results := filterByKey(RunSQLReview("SELECT * FROM t WHERE name LIKE '%foo';", groups), ruleKey)
	if len(results) == 0 {
		t.Fatal("expected result for leading wildcard LIKE")
	}
	results = filterByKey(RunSQLReview("SELECT * FROM t WHERE name LIKE 'foo%';", groups), ruleKey)
	if len(results) != 0 {
		t.Errorf("expected 0 results for %q trailing wildcard, got %d", ruleKey, len(results))
	}
}

func TestRunSQLReview_InsertMustSpecifyColumn(t *testing.T) {
	groups := makeGroup(rule("statement.insert-must-specify-column", "warning"))
	results := RunSQLReview("INSERT INTO users VALUES (1, 'x');", groups)
	if len(results) == 0 {
		t.Fatal("expected result for INSERT without columns")
	}
	results = RunSQLReview("INSERT INTO users (id, name) VALUES (1, 'x');", groups)
	if len(results) != 0 {
		t.Errorf("expected 0 results with columns, got %d", len(results))
	}
}

func TestRunSQLReview_MergeAlterTable(t *testing.T) {
	const ruleKey = "statement.merge-alter-table"
	groups := makeGroup(rule(ruleKey, "warning"))
	results := filterByKey(RunSQLReview("ALTER TABLE users ADD COLUMN a int;\nALTER TABLE users ADD COLUMN b int;", groups), ruleKey)
	if len(results) == 0 {
		t.Fatal("expected result for duplicate ALTER TABLE")
	}
	results = filterByKey(RunSQLReview("ALTER TABLE users ADD COLUMN a int;", groups), ruleKey)
	if len(results) != 0 {
		t.Errorf("expected 0 results for %q single ALTER TABLE, got %d", ruleKey, len(results))
	}
}

func TestRunSQLReview_TableNoFK(t *testing.T) {
	groups := makeGroup(rule("table.no-foreign-key", "warning"))
	_ = RunSQLReview("CREATE TABLE t (id int, user_id int REFERENCES users(id));", groups)
	// no FOREIGN KEY keyword, so no hit from this check
	results := RunSQLReview("ALTER TABLE t ADD CONSTRAINT fk_user FOREIGN KEY (user_id) REFERENCES users(id);", groups)
	if len(results) == 0 {
		t.Fatal("expected result for FOREIGN KEY")
	}
}

func TestRunSQLReview_ColumnDisallowDrop(t *testing.T) {
	const ruleKey = "column.disallow-drop"
	groups := makeGroup(rule(ruleKey, "warning"))
	results := filterByKey(RunSQLReview("ALTER TABLE users DROP COLUMN email;", groups), ruleKey)
	if len(results) == 0 {
		t.Fatal("expected result for DROP COLUMN")
	}
	results = filterByKey(RunSQLReview("ALTER TABLE users ADD COLUMN email text;", groups), ruleKey)
	if len(results) != 0 {
		t.Errorf("expected 0 results for %q ADD COLUMN, got %d", ruleKey, len(results))
	}
}

func TestRunSQLReview_ColumnDisallowChangeType(t *testing.T) {
	groups := makeGroup(rule("column.disallow-change-type", "warning"))
	results := RunSQLReview("ALTER TABLE users ALTER COLUMN name TYPE varchar(500);", groups)
	if len(results) == 0 {
		t.Fatal("expected result for ALTER COLUMN TYPE")
	}
}

func TestRunSQLReview_SchemaBackwardCompat(t *testing.T) {
	const ruleKey = "schema.backward-compatibility"
	groups := makeGroup(rule(ruleKey, "warning"))
	results := filterByKey(RunSQLReview("ALTER TABLE users DROP COLUMN email;", groups), ruleKey)
	if len(results) == 0 {
		t.Fatal("expected result for backward-incompatible change")
	}
	results = filterByKey(RunSQLReview("ALTER TABLE users ADD COLUMN email text;", groups), ruleKey)
	if len(results) != 0 {
		t.Errorf("expected 0 results for %q ADD COLUMN, got %d", ruleKey, len(results))
	}
}

func TestRunSQLReview_SystemFunctionDisallowCreate(t *testing.T) {
	const ruleKey = "system.function-disallow-create"
	groups := makeGroup(rule(ruleKey, "warning"))
	results := filterByKey(RunSQLReview("CREATE FUNCTION my_func() RETURNS void AS $$ BEGIN END; $$ LANGUAGE plpgsql;", groups), ruleKey)
	if len(results) == 0 {
		t.Fatal("expected result for CREATE FUNCTION")
	}
	results = filterByKey(RunSQLReview("SELECT 1;", groups), ruleKey)
	if len(results) != 0 {
		t.Errorf("expected 0 results for %q, got %d", ruleKey, len(results))
	}
}

func TestRunSQLReview_DisallowOnDeleteCascade(t *testing.T) {
	groups := makeGroup(rule("statement.disallow-on-delete-cascade", "warning"))
	results := RunSQLReview("ALTER TABLE t ADD CONSTRAINT fk FOREIGN KEY (uid) REFERENCES users(id) ON DELETE CASCADE;", groups)
	if len(results) == 0 {
		t.Fatal("expected result for ON DELETE CASCADE")
	}
}

func TestRunSQLReview_AddCheckNotValid(t *testing.T) {
	groups := makeGroup(rule("statement.add-check-not-valid", "warning"))
	results := RunSQLReview("ALTER TABLE t ADD CONSTRAINT chk CHECK (col > 0);", groups)
	if len(results) == 0 {
		t.Fatal("expected result for ADD CHECK without NOT VALID")
	}
	results = RunSQLReview("ALTER TABLE t ADD CONSTRAINT chk CHECK (col > 0) NOT VALID;", groups)
	if len(results) != 0 {
		t.Errorf("expected 0 results with NOT VALID, got %d", len(results))
	}
}

func TestRunSQLReview_IndexNotRedundant(t *testing.T) {
	const ruleKey = "index.not-redundant"
	groups := makeGroup(rule(ruleKey, "warning"))
	results := filterByKey(RunSQLReview("CREATE INDEX idx_a ON t (a);\nCREATE INDEX idx_ab ON t (a, b);", groups), ruleKey)
	if len(results) == 0 {
		t.Fatal("expected result for redundant index")
	}
	results = filterByKey(RunSQLReview("CREATE INDEX idx_a ON t (a);\nCREATE INDEX idx_b ON t (b);", groups), ruleKey)
	if len(results) != 0 {
		t.Errorf("expected 0 results for %q non-redundant, got %d", ruleKey, len(results))
	}
}

func TestRunSQLReview_TableDisallowTrigger(t *testing.T) {
	groups := makeGroup(rule("table.disallow-trigger", "warning"))
	results := RunSQLReview("CREATE TRIGGER my_trigger AFTER INSERT ON t FOR EACH ROW EXECUTE FUNCTION f();", groups)
	if len(results) == 0 {
		t.Fatal("expected result for CREATE TRIGGER")
	}
}

func TestGetBuiltinCatalogForEngine(t *testing.T) {
	pgCatalog := GetBuiltinCatalogForEngine("postgresql")
	if len(pgCatalog) == 0 {
		t.Fatal("PG catalog should not be empty")
	}
	allCatalog := GetBuiltinCatalog()
	// PG supports all rules, so pgCatalog == allCatalog
	if len(pgCatalog) != len(allCatalog) {
		t.Errorf("PG catalog (%d) should equal full catalog (%d) since all rules support PG", len(pgCatalog), len(allCatalog))
	}
	// sqlite should have fewer rules than PG (no pgOnly/pgMySQL rules)
	sqliteCatalog := GetBuiltinCatalogForEngine("sqlite")
	if len(sqliteCatalog) >= len(pgCatalog) {
		t.Errorf("SQLite catalog (%d) should be smaller than PG catalog (%d)", len(sqliteCatalog), len(pgCatalog))
	}
	// empty engine returns full catalog
	emptyCatalog := GetBuiltinCatalogForEngine("")
	if len(emptyCatalog) != len(allCatalog) {
		t.Errorf("empty engine catalog (%d) should equal full catalog (%d)", len(emptyCatalog), len(allCatalog))
	}
}

func TestRunSQLReview_FallbackWhenNoDBRules(t *testing.T) {
	// When no DB groups are provided, fallback should run all builtin rules
	results := RunSQLReview("UPDATE vm_disks\nSET is_deleted = true;", nil)
	found := false
	for _, r := range results {
		if r.Key == "statement.where-require-for-update-delete" {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("expected fallback to catch UPDATE without WHERE when no DB rules exist")
	}

	// Empty groups slice should also trigger fallback
	results = RunSQLReview("DROP DATABASE x;", []models.SQLValidationRuleGroupWithRules{})
	found = false
	for _, r := range results {
		if r.Key == "statement.disallow-drop-database" {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("expected fallback to catch DROP DATABASE when groups are empty")
	}
}

func TestRunSQLReview_BackfillMissingRules(t *testing.T) {
	// Simulate production scenario: DB has only Safety + Quality rules,
	// but Statement group (with where-require) is missing.
	// The backfill should still catch UPDATE without WHERE.
	groups := makeGroup(
		rule("statement.disallow-drop-database", "error"),
		rule("quality.paren-balance", "error"),
	)

	results := RunSQLReview("UPDATE users SET name = 'x';", groups)
	found := false
	for _, r := range results {
		if r.Key == "statement.where-require-for-update-delete" {
			found = true
			break
		}
	}
	if !found {
		t.Fatal("expected backfill to catch UPDATE without WHERE when rule is missing from DB")
	}
}

func TestRunSQLReview_DisabledRuleNotBackfilled(t *testing.T) {
	// If a rule exists in DB but is disabled, backfill must NOT re-run it.
	groups := []models.SQLValidationRuleGroupWithRules{
		{
			SQLValidationRuleGroup: models.SQLValidationRuleGroup{Enabled: true},
			Rules: []models.SQLValidationRule{
				{Key: "statement.where-require-for-update-delete", Enabled: false, Severity: "error", Message: "disabled", Config: json.RawMessage(`{}`)},
			},
		},
	}
	results := RunSQLReview("UPDATE users SET name = 'x';", groups)
	for _, r := range results {
		if r.Key == "statement.where-require-for-update-delete" {
			t.Fatal("disabled rule should not be backfilled")
		}
	}
}

func TestRunSQLReview_LegacyKeyAliases(t *testing.T) {
	// Rules with old-style keys should still trigger checks via legacyKeyAliases
	tests := []struct {
		name    string
		key     string
		sql     string
		wantHit bool
	}{
		{"update_without_where", "update_without_where", "UPDATE users SET name = 'x';", true},
		{"delete_without_where", "delete_without_where", "DELETE FROM users;", true},
		{"statement.disallow-update-without-where", "statement.disallow-update-without-where", "UPDATE users SET name = 'x';", true},
		{"statement.disallow-delete-without-where", "statement.disallow-delete-without-where", "DELETE FROM users;", true},
		{"drop_database", "drop_database", "DROP DATABASE mydb;", true},
		{"mismatched_parentheses", "mismatched_parentheses", "SELECT (1", true},
		{"manual_transactions", "manual_transactions", "BEGIN;", true},
		{"update_with_where_no_hit", "update_without_where", "UPDATE users SET name = 'x' WHERE id = 1;", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			groups := makeGroup(rule(tt.key, "error"))
			// RunSQLReview uses legacyKeyAliases only to pick the check function,
			// but preserves the configured key in returned results.
			results := filterByKey(RunSQLReview(tt.sql, groups), tt.key)
			if tt.wantHit && len(results) == 0 {
				t.Errorf("expected hit for legacy key %q with sql %q, got 0 results", tt.key, tt.sql)
			}
			if !tt.wantHit && len(results) != 0 {
				t.Errorf("expected no hit for legacy key %q with sql %q, got %d results", tt.key, tt.sql, len(results))
			}
		})
	}
}

func TestGetBuiltinCatalog(t *testing.T) {
	catalog := GetBuiltinCatalog()
	if len(catalog) == 0 {
		t.Fatal("catalog should not be empty")
	}
	// Every catalog entry must have a matching check function
	for _, entry := range catalog {
		if _, ok := builtinChecks[entry.Key]; !ok {
			t.Errorf("catalog entry %q has no matching check function", entry.Key)
		}
		if entry.Category == "" {
			t.Errorf("catalog entry %q has empty category", entry.Key)
		}
		if entry.Title == "" {
			t.Errorf("catalog entry %q has empty title", entry.Key)
		}
	}
}

// --- validateSQLWithRules ---

func filterByKey(results []sqlReviewResult, key string) []sqlReviewResult {
	var filtered []sqlReviewResult
	for _, r := range results {
		if r.Key == key {
			filtered = append(filtered, r)
		}
	}
	return filtered
}

func TestRunSQLReview_DoubleQuoteStringLiteral(t *testing.T) {
	const ruleKey = "quality.double-quote-string-literal"
	groups := makeGroup(rule(ruleKey, "error"))

	// Should catch: double-quoted values with spaces (likely string literals)
	results := filterByKey(RunSQLReview(`UPDATE companies SET name = "NAYA AI LTD" WHERE id = 1;`, groups), ruleKey)
	if len(results) == 0 {
		t.Fatal("expected result for double-quoted string literal in SET")
	}

	// Should catch: multiple double-quoted values
	results = filterByKey(RunSQLReview("UPDATE t SET name = \"Foo Bar\", email = \"a@b.com\" WHERE id = 1;", groups), ruleKey)
	if len(results) == 0 {
		t.Fatal("expected result for double-quoted values")
	}

	// Should NOT catch: single-quoted strings (correct PostgreSQL)
	results = filterByKey(RunSQLReview("UPDATE companies SET name = 'NAYA AI LTD' WHERE id = 1;", groups), ruleKey)
	if len(results) != 0 {
		t.Errorf("expected 0 results for single-quoted string, got %d", len(results))
	}

	// Should NOT catch: double-quoted identifiers without spaces (legitimate)
	results = filterByKey(RunSQLReview(`SELECT "column_name" FROM "table_name";`, groups), ruleKey)
	if len(results) != 0 {
		t.Errorf("expected 0 results for double-quoted identifier, got %d", len(results))
	}

	// Should catch: the exact failing migration SQL
	results = filterByKey(RunSQLReview("UPDATE project.companies\nSET name = \"NAYA AI LTD\",\n  shown_name = \"NAYA AI LTD\",\n  email = \"noreply+naya.ai@emma.ms\"\nWHERE\n  id = 1241;", groups), ruleKey)
	if len(results) == 0 {
		t.Fatal("expected result for the exact failing migration SQL")
	}
}

func TestValidateSQLWithRules_DoubleQuoteBlocksApply(t *testing.T) {
	// This rule has error severity — it MUST block apply
	groups := makeGroup(rule("quality.double-quote-string-literal", "error"))
	result := validateSQLWithRules(`UPDATE companies SET name = "NAYA AI LTD" WHERE id = 1;`, groups)
	if result == "" {
		t.Fatal("expected non-empty error for double-quoted string literal")
	}
}

func TestValidateSQLWithRules_WarningDoesNotBlock(t *testing.T) {
	// A warning-severity rule should NOT block apply
	groups := makeGroup(rule("statement.disallow-drop-table", "warning"))
	result := validateSQLWithRules("DROP TABLE users;", groups)
	if result != "" {
		t.Errorf("expected empty (no block) for warning severity, got %q", result)
	}
}

func TestValidateSQLWithRules_ErrorBlocks(t *testing.T) {
	// An error-severity rule MUST block apply
	groups := makeGroup(rule("statement.disallow-drop-database", "error"))
	result := validateSQLWithRules("DROP DATABASE mydb;", groups)
	if result == "" {
		t.Fatal("expected non-empty error for error severity, got empty")
	}
}

func TestValidateSQLWithRules_EmptySeverityBlocks(t *testing.T) {
	// A rule with empty severity should be treated as error and block apply
	groups := makeGroup(rule("statement.disallow-drop-database", ""))
	result := validateSQLWithRules("DROP DATABASE mydb;", groups)
	if result == "" {
		t.Fatal("expected non-empty error for empty severity, got empty")
	}
}

func TestValidateSQLWithRules_InfoDoesNotBlock(t *testing.T) {
	// An info-severity rule should NOT block apply
	groups := makeGroup(rule("statement.select-no-select-all", "info"))
	result := validateSQLWithRules("SELECT * FROM users;", groups)
	if result != "" {
		t.Errorf("expected empty (no block) for info severity, got %q", result)
	}
}

func TestValidateSQLWithRules_MixedSeverity_ErrorBlocks(t *testing.T) {
	// When both warning and error rules fire, the error should block
	groups := []models.SQLValidationRuleGroupWithRules{
		{
			SQLValidationRuleGroup: models.SQLValidationRuleGroup{Enabled: true},
			Rules: []models.SQLValidationRule{
				rule("statement.disallow-drop-table", "warning"),
				rule("statement.where-require-for-update-delete", "error"),
			},
		},
	}
	result := validateSQLWithRules("DELETE FROM users;", groups)
	if result == "" {
		t.Fatal("expected non-empty error when error-severity rule fires alongside warning")
	}
}

func TestValidateSQLWithRules_NoViolations(t *testing.T) {
	// Clean SQL should pass validation
	groups := makeGroup(rule("statement.where-require-for-update-delete", "error"))
	result := validateSQLWithRules("UPDATE users SET name = 'x' WHERE id = 1;", groups)
	if result != "" {
		t.Errorf("expected empty for clean SQL, got %q", result)
	}
}

func TestValidateSQLWithRules_WarningOnlyRules_UpdateWithTextColumn(t *testing.T) {
	// This is the exact scenario from the bug: a warning-severity rule about
	// column types (TEXT/BLOB) should NOT block migration apply.
	// The UPDATE statement itself doesn't trigger column-type checks, but
	// this test ensures warning rules never block regardless of the SQL.
	groups := makeGroup(rule("column.disallow-column-type", "warning"))
	result := validateSQLWithRules("UPDATE companies SET name = 'NAYA AI LTD' WHERE id = 1241;", groups)
	if result != "" {
		t.Errorf("expected empty (no block) for warning-severity column rule, got %q", result)
	}
}
