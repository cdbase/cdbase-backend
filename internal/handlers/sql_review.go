package handlers

import (
	"regexp"
	"strings"

	"db-flow-backend/internal/models"
)

// sqlReviewResult is the outcome of a single review rule check.
type sqlReviewResult struct {
	Key      string `json:"key"`
	Severity string `json:"severity"`
	Message  string `json:"message"`
	Line     *int   `json:"line,omitempty"`
}

// sqlReviewCheckFunc is the signature every built-in check implements.
type sqlReviewCheckFunc func(sql string) []sqlReviewResult

// legacyKeyAliases maps old DB rule keys (from pre-seed migrations or
// intermediate naming) to the canonical builtin key used in builtinChecks.
// This ensures rules created before the seed migration
// (20260214030000) still resolve to the correct check functions.
var legacyKeyAliases = map[string]string{
	"update_without_where":                    "statement.where-require-for-update-delete",
	"delete_without_where":                    "statement.where-require-for-update-delete",
	"statement.disallow-update-without-where": "statement.where-require-for-update-delete",
	"statement.disallow-delete-without-where": "statement.where-require-for-update-delete",
	"drop_database":                           "statement.disallow-drop-database",
	"drop_table":                              "statement.disallow-drop-table",
	"truncate":                                "statement.disallow-truncate",
	"manual_transactions":                     "statement.disallow-commit",
	"statement.disallow-manual-transaction":   "statement.disallow-commit",
	"mismatched_parentheses":                  "quality.paren-balance",
	"multiple_statements":                     "quality.multiple-statements",
	"create_table_without_primary_key":        "table.require-pk",
	"schema.table-require-primary-key":        "table.require-pk",
	"consider_timestamps":                     "quality.require-timestamps",
	"schema.table-require-timestamps":         "quality.require-timestamps",
	"alter_drop_column_without_if_exists":     "quality.require-if-exists-on-drop",
	"quality.disallow-select-star":            "statement.select-no-select-all",
	"schema.column-disallow-nullable":         "column.no-null",
	"schema.index-require-concurrently":       "index.create-concurrently",
}

// builtinChecks maps rule key → check function.
var builtinChecks = map[string]sqlReviewCheckFunc{
	// ── Naming ─────────────────────────────────────────────
	"naming.table":                 checkNamingTable,
	"naming.column":                checkNamingColumn,
	"naming.index-pk":              checkNamingIndexPK,
	"naming.index-uk":              checkNamingIndexUK,
	"naming.index-idx":             checkNamingIndexIDX,
	"naming.index-fk":              checkNamingIndexFK,
	"naming.fully-qualified":       checkNamingFullyQualified,
	"naming.identifier-no-keyword": checkNamingNoKeyword,
	"naming.identifier-case":       checkNamingIdentifierCase,

	// ── Safety ─────────────────────────────────────────────
	"statement.disallow-drop-database": checkDropDatabase,
	"statement.disallow-drop-table":    checkDropTable,
	"statement.disallow-truncate":      checkTruncate,

	// ── Statement ──────────────────────────────────────────
	"statement.select-no-select-all":              checkSelectStar,
	"statement.where-require-for-select":          checkWhereRequireSelect,
	"statement.where-require-for-update-delete":   checkWhereRequireUpdateDelete,
	"statement.where-no-leading-wildcard-like":    checkNoLeadingWildcardLike,
	"statement.disallow-commit":                   checkManualTransaction,
	"statement.disallow-limit":                    checkDisallowLimit,
	"statement.disallow-order-by":                 checkDisallowOrderBy,
	"statement.merge-alter-table":                 checkMergeAlterTable,
	"statement.insert-must-specify-column":        checkInsertMustSpecifyColumn,
	"statement.insert-disallow-order-by-rand":     checkInsertDisallowOrderByRand,
	"statement.insert-row-limit":                  checkInsertRowLimit,
	"statement.disallow-add-column-with-default":  checkDisallowAddColumnWithDefault,
	"statement.add-check-not-valid":               checkAddCheckNotValid,
	"statement.add-foreign-key-not-valid":         checkAddForeignKeyNotValid,
	"statement.disallow-add-not-null":             checkDisallowAddNotNull,
	"statement.create-specify-schema":             checkCreateSpecifySchema,
	"statement.disallow-on-delete-cascade":        checkDisallowOnDeleteCascade,
	"statement.disallow-remove-table-cascade":     checkDisallowRemoveTableCascade,
	"statement.non-transactional":                 checkNonTransactional,
	"statement.maximum-limit-value":               checkMaximumLimitValue,
	"statement.maximum-join-table-count":          checkMaximumJoinTableCount,
	"statement.maximum-statements-in-transaction": checkMaxStatementsInTransaction,
	"statement.disallow-cross-db-queries":         checkDisallowCrossDBQueries,

	// ── Table ──────────────────────────────────────────────
	"table.require-pk":             checkTableRequirePK,
	"table.no-foreign-key":         checkTableNoFK,
	"table.drop-naming-convention": checkTableDropNaming,
	"table.comment":                checkTableComment,
	"table.disallow-partition":     checkTableDisallowPartition,
	"table.disallow-trigger":       checkTableDisallowTrigger,
	"table.no-duplicate-index":     checkTableNoDuplicateIndex,

	// ── Column ─────────────────────────────────────────────
	"column.required":                     checkColumnRequired,
	"column.no-null":                      checkColumnNoNull,
	"column.disallow-change-type":         checkColumnDisallowChangeType,
	"column.set-default-for-not-null":     checkColumnSetDefaultForNotNull,
	"column.disallow-drop":                checkColumnDisallowDrop,
	"column.comment":                      checkColumnComment,
	"column.type-disallow-list":           checkColumnTypeDisallowList,
	"column.maximum-varchar-length":       checkColumnMaxVarcharLength,
	"column.require-default":              checkColumnRequireDefault,
	"column.default-disallow-volatile":    checkColumnDefaultDisallowVolatile,
	"column.add-not-null-require-default": checkColumnAddNotNullRequireDefault,

	// ── Index ──────────────────────────────────────────────
	"index.no-duplicate-column":        checkIndexNoDuplicateColumn,
	"index.key-number-limit":           checkIndexKeyNumberLimit,
	"index.total-number-limit":         checkIndexTotalNumberLimit,
	"index.create-concurrently":        checkIndexRequireConcurrently,
	"index.primary-key-type-allowlist": checkIndexPKTypeAllowlist,
	"index.not-redundant":              checkIndexNotRedundant,

	// ── Schema ─────────────────────────────────────────────
	"schema.backward-compatibility": checkSchemaBackwardCompat,

	// ── System ─────────────────────────────────────────────
	"system.charset-allowlist":         checkSystemCharsetAllowlist,
	"system.collation-allowlist":       checkSystemCollationAllowlist,
	"system.comment-length":            checkSystemCommentLength,
	"system.procedure-disallow-create": checkSystemProcedureDisallowCreate,
	"system.event-disallow-create":     checkSystemEventDisallowCreate,
	"system.view-disallow-create":      checkSystemViewDisallowCreate,
	"system.function-disallow-create":  checkSystemFunctionDisallowCreate,

	// ── Quality (our additions) ────────────────────────────
	"quality.paren-balance":                   checkParenBalance,
	"quality.multiple-statements":             checkMultipleStatements,
	"quality.require-if-exists-on-drop":       checkRequireIfExistsOnDrop,
	"quality.require-if-not-exists-on-create": checkRequireIfNotExistsOnCreate,
	"quality.require-timestamps":              checkTableRequireTimestamps,
	"quality.double-quote-string-literal":     checkDoubleQuoteStringLiteral,
}

type catalogEntry struct {
	Key             string   `json:"key"`
	Category        string   `json:"category"`
	Engine          []string `json:"engine"`
	DefaultSeverity string   `json:"default_severity"`
	Title           string   `json:"title"`
	Description     string   `json:"description"`
}

// allEngines is a shortcut for rules that apply to all supported engines.
var allEngines = []string{"postgresql", "mysql", "clickhouse", "sqlite"}
var pgOnly = []string{"postgresql"}
var pgMySQL = []string{"postgresql", "mysql"}

// builtinCatalog — full built-in SQL review rule catalog.
var builtinCatalog = []catalogEntry{
	// ═══ Safety ═══
	{Key: "statement.disallow-drop-database", Category: "Safety", Engine: allEngines, DefaultSeverity: "error", Title: "Disallow DROP DATABASE", Description: "Prevents accidental database deletion"},
	{Key: "statement.disallow-drop-table", Category: "Safety", Engine: allEngines, DefaultSeverity: "warning", Title: "Disallow DROP TABLE", Description: "Flags DROP TABLE statements for review"},
	{Key: "statement.disallow-truncate", Category: "Safety", Engine: allEngines, DefaultSeverity: "warning", Title: "Disallow TRUNCATE", Description: "Flags TRUNCATE statements that delete all data"},

	// ═══ Naming ═══
	{Key: "naming.table", Category: "Naming", Engine: allEngines, DefaultSeverity: "warning", Title: "Table naming convention", Description: "Table names must follow snake_case convention"},
	{Key: "naming.column", Category: "Naming", Engine: allEngines, DefaultSeverity: "warning", Title: "Column naming convention", Description: "Column names must follow snake_case convention"},
	{Key: "naming.index-pk", Category: "Naming", Engine: allEngines, DefaultSeverity: "warning", Title: "Primary key naming convention", Description: "Primary key should follow pk_<table> pattern"},
	{Key: "naming.index-uk", Category: "Naming", Engine: allEngines, DefaultSeverity: "warning", Title: "Unique key naming convention", Description: "Unique index should follow uk_<table>_<columns> pattern"},
	{Key: "naming.index-idx", Category: "Naming", Engine: allEngines, DefaultSeverity: "warning", Title: "Index naming convention", Description: "Index should follow idx_<table>_<columns> pattern"},
	{Key: "naming.index-fk", Category: "Naming", Engine: pgMySQL, DefaultSeverity: "warning", Title: "Foreign key naming convention", Description: "Foreign key should follow fk_<table>_<ref_table> pattern"},
	{Key: "naming.fully-qualified", Category: "Naming", Engine: pgOnly, DefaultSeverity: "warning", Title: "Fully qualified object names", Description: "Use schema-qualified names (e.g. public.users)"},
	{Key: "naming.identifier-no-keyword", Category: "Naming", Engine: allEngines, DefaultSeverity: "warning", Title: "No reserved keywords as identifiers", Description: "Identifiers should not use SQL reserved keywords"},
	{Key: "naming.identifier-case", Category: "Naming", Engine: allEngines, DefaultSeverity: "info", Title: "Identifier case convention", Description: "Identifiers should use consistent case (lowercase recommended)"},

	// ═══ Statement ═══
	{Key: "statement.select-no-select-all", Category: "Statement", Engine: allEngines, DefaultSeverity: "warning", Title: "Disallow SELECT *", Description: "Prefer explicit column lists over SELECT *"},
	{Key: "statement.where-require-for-select", Category: "Statement", Engine: allEngines, DefaultSeverity: "warning", Title: "Require WHERE for SELECT", Description: "SELECT statements should have a WHERE clause"},
	{Key: "statement.where-require-for-update-delete", Category: "Statement", Engine: allEngines, DefaultSeverity: "error", Title: "Require WHERE for UPDATE/DELETE", Description: "UPDATE and DELETE must have a WHERE clause"},
	{Key: "statement.where-no-leading-wildcard-like", Category: "Statement", Engine: allEngines, DefaultSeverity: "warning", Title: "No leading wildcard in LIKE", Description: "LIKE patterns should not start with % (prevents index usage)"},
	{Key: "statement.disallow-commit", Category: "Statement", Engine: allEngines, DefaultSeverity: "warning", Title: "Disallow manual transaction control", Description: "Flags BEGIN/COMMIT/ROLLBACK — migration tool handles transactions"},
	{Key: "statement.disallow-limit", Category: "Statement", Engine: pgMySQL, DefaultSeverity: "warning", Title: "Disallow LIMIT in DML", Description: "UPDATE/DELETE with LIMIT can be non-deterministic"},
	{Key: "statement.disallow-order-by", Category: "Statement", Engine: pgMySQL, DefaultSeverity: "warning", Title: "Disallow ORDER BY in DML", Description: "UPDATE/DELETE with ORDER BY can be non-deterministic"},
	{Key: "statement.merge-alter-table", Category: "Statement", Engine: allEngines, DefaultSeverity: "warning", Title: "Merge ALTER TABLE statements", Description: "Multiple ALTER TABLE on same table should be merged into one"},
	{Key: "statement.insert-must-specify-column", Category: "Statement", Engine: allEngines, DefaultSeverity: "warning", Title: "INSERT must specify columns", Description: "INSERT INTO should explicitly list column names"},
	{Key: "statement.insert-disallow-order-by-rand", Category: "Statement", Engine: pgMySQL, DefaultSeverity: "warning", Title: "Disallow ORDER BY RAND() in INSERT", Description: "INSERT with ORDER BY RANDOM() is non-deterministic"},
	{Key: "statement.insert-row-limit", Category: "Statement", Engine: allEngines, DefaultSeverity: "warning", Title: "INSERT row limit", Description: "Bulk INSERT should not exceed row limit"},
	{Key: "statement.disallow-add-column-with-default", Category: "Statement", Engine: pgOnly, DefaultSeverity: "warning", Title: "Disallow ADD COLUMN with DEFAULT", Description: "Adding column with DEFAULT on large tables rewrites the table (PG < 11)"},
	{Key: "statement.add-check-not-valid", Category: "Statement", Engine: pgOnly, DefaultSeverity: "warning", Title: "ADD CHECK should use NOT VALID", Description: "Adding CHECK constraint should use NOT VALID to avoid table scan"},
	{Key: "statement.add-foreign-key-not-valid", Category: "Statement", Engine: pgOnly, DefaultSeverity: "warning", Title: "ADD FOREIGN KEY should use NOT VALID", Description: "Adding FK constraint should use NOT VALID to avoid table scan"},
	{Key: "statement.disallow-add-not-null", Category: "Statement", Engine: pgOnly, DefaultSeverity: "warning", Title: "Disallow ADD NOT NULL without DEFAULT", Description: "Adding NOT NULL to existing column requires DEFAULT or data migration"},
	{Key: "statement.create-specify-schema", Category: "Statement", Engine: pgOnly, DefaultSeverity: "info", Title: "CREATE should specify schema", Description: "CREATE TABLE/INDEX should specify schema explicitly"},
	{Key: "statement.disallow-on-delete-cascade", Category: "Statement", Engine: pgMySQL, DefaultSeverity: "warning", Title: "Disallow ON DELETE CASCADE", Description: "ON DELETE CASCADE can cause unexpected data loss"},
	{Key: "statement.disallow-remove-table-cascade", Category: "Statement", Engine: pgOnly, DefaultSeverity: "warning", Title: "Disallow DROP TABLE CASCADE", Description: "DROP TABLE CASCADE removes dependent objects"},
	{Key: "statement.non-transactional", Category: "Statement", Engine: pgOnly, DefaultSeverity: "info", Title: "Non-transactional statement", Description: "Some statements (CREATE INDEX CONCURRENTLY) cannot run in a transaction"},
	{Key: "statement.maximum-limit-value", Category: "Statement", Engine: allEngines, DefaultSeverity: "warning", Title: "Maximum LIMIT value", Description: "LIMIT value should not exceed 1000"},
	{Key: "statement.maximum-join-table-count", Category: "Statement", Engine: allEngines, DefaultSeverity: "warning", Title: "Maximum JOIN table count", Description: "Queries should not join more than 5 tables"},
	{Key: "statement.maximum-statements-in-transaction", Category: "Statement", Engine: allEngines, DefaultSeverity: "info", Title: "Maximum statements in migration", Description: "Migration should not contain too many statements"},
	{Key: "statement.disallow-cross-db-queries", Category: "Statement", Engine: pgMySQL, DefaultSeverity: "error", Title: "Disallow cross-database queries", Description: "Queries should not reference other databases"},

	// ═══ Table ═══
	{Key: "table.require-pk", Category: "Table", Engine: allEngines, DefaultSeverity: "warning", Title: "Require PRIMARY KEY", Description: "Every table should have a primary key"},
	{Key: "table.no-foreign-key", Category: "Table", Engine: allEngines, DefaultSeverity: "warning", Title: "Disallow foreign keys", Description: "Foreign keys can cause performance issues and deployment complexity"},
	{Key: "table.drop-naming-convention", Category: "Table", Engine: allEngines, DefaultSeverity: "warning", Title: "DROP TABLE naming convention", Description: "Tables to be dropped should be renamed with _del suffix first"},
	{Key: "table.comment", Category: "Table", Engine: pgMySQL, DefaultSeverity: "info", Title: "Require table comment", Description: "Tables should have a COMMENT describing their purpose"},
	{Key: "table.disallow-partition", Category: "Table", Engine: pgMySQL, DefaultSeverity: "warning", Title: "Disallow table partitioning", Description: "Table partitioning should be reviewed carefully"},
	{Key: "table.disallow-trigger", Category: "Table", Engine: pgMySQL, DefaultSeverity: "warning", Title: "Disallow triggers", Description: "Triggers make debugging difficult and should be avoided"},
	{Key: "table.no-duplicate-index", Category: "Table", Engine: pgMySQL, DefaultSeverity: "warning", Title: "No duplicate indexes", Description: "Table should not have indexes with identical column lists"},

	// ═══ Column ═══
	{Key: "column.required", Category: "Column", Engine: allEngines, DefaultSeverity: "warning", Title: "Required columns", Description: "Tables must include id, created_at, updated_at columns"},
	{Key: "column.no-null", Category: "Column", Engine: allEngines, DefaultSeverity: "warning", Title: "Disallow NULL columns", Description: "Columns should use NOT NULL with a default value"},
	{Key: "column.disallow-change-type", Category: "Column", Engine: allEngines, DefaultSeverity: "warning", Title: "Disallow changing column type", Description: "Changing column type can cause data loss or table rewrite"},
	{Key: "column.set-default-for-not-null", Category: "Column", Engine: allEngines, DefaultSeverity: "warning", Title: "NOT NULL columns must have DEFAULT", Description: "Adding NOT NULL column requires a DEFAULT value"},
	{Key: "column.disallow-drop", Category: "Column", Engine: allEngines, DefaultSeverity: "warning", Title: "Disallow DROP COLUMN", Description: "Dropping columns can break applications"},
	{Key: "column.comment", Category: "Column", Engine: pgMySQL, DefaultSeverity: "info", Title: "Require column comment", Description: "Columns should have a COMMENT describing their purpose"},
	{Key: "column.type-disallow-list", Category: "Column", Engine: allEngines, DefaultSeverity: "warning", Title: "Disallowed column types", Description: "Certain column types (e.g. TEXT, BLOB) should be avoided"},
	{Key: "column.maximum-varchar-length", Category: "Column", Engine: allEngines, DefaultSeverity: "warning", Title: "Maximum VARCHAR length", Description: "VARCHAR length should not exceed 10485760"},
	{Key: "column.require-default", Category: "Column", Engine: allEngines, DefaultSeverity: "info", Title: "Require column DEFAULT", Description: "Columns should have a DEFAULT value"},
	{Key: "column.default-disallow-volatile", Category: "Column", Engine: pgOnly, DefaultSeverity: "warning", Title: "Disallow volatile DEFAULT", Description: "Column DEFAULT should not use volatile functions like now()"},
	{Key: "column.add-not-null-require-default", Category: "Column", Engine: pgOnly, DefaultSeverity: "warning", Title: "ADD NOT NULL requires DEFAULT", Description: "Adding NOT NULL constraint requires DEFAULT to avoid breaking inserts"},

	// ═══ Index ═══
	{Key: "index.no-duplicate-column", Category: "Index", Engine: allEngines, DefaultSeverity: "warning", Title: "No duplicate columns in index", Description: "Index should not contain the same column twice"},
	{Key: "index.key-number-limit", Category: "Index", Engine: allEngines, DefaultSeverity: "warning", Title: "Index key number limit", Description: "Index should not have more than 5 columns"},
	{Key: "index.total-number-limit", Category: "Index", Engine: allEngines, DefaultSeverity: "warning", Title: "Total index number limit", Description: "Table should not have more than 10 indexes"},
	{Key: "index.create-concurrently", Category: "Index", Engine: pgOnly, DefaultSeverity: "warning", Title: "CREATE INDEX CONCURRENTLY", Description: "CREATE INDEX should use CONCURRENTLY to avoid table locks"},
	{Key: "index.primary-key-type-allowlist", Category: "Index", Engine: pgMySQL, DefaultSeverity: "warning", Title: "Primary key type allowlist", Description: "Primary key should use UUID or SERIAL/BIGSERIAL types"},
	{Key: "index.not-redundant", Category: "Index", Engine: pgMySQL, DefaultSeverity: "warning", Title: "No redundant indexes", Description: "Index should not be a prefix of another index"},

	// ═══ Schema ═══
	{Key: "schema.backward-compatibility", Category: "Schema", Engine: allEngines, DefaultSeverity: "warning", Title: "Backward compatibility", Description: "Schema changes should be backward compatible (no column drops/renames)"},

	// ═══ System ═══
	{Key: "system.charset-allowlist", Category: "System", Engine: pgMySQL, DefaultSeverity: "warning", Title: "Charset allowlist", Description: "Only UTF-8 compatible charsets should be used"},
	{Key: "system.collation-allowlist", Category: "System", Engine: pgMySQL, DefaultSeverity: "warning", Title: "Collation allowlist", Description: "Only approved collations should be used"},
	{Key: "system.comment-length", Category: "System", Engine: allEngines, DefaultSeverity: "info", Title: "Comment length limit", Description: "Comments should not exceed 256 characters"},
	{Key: "system.procedure-disallow-create", Category: "System", Engine: pgMySQL, DefaultSeverity: "warning", Title: "Disallow CREATE PROCEDURE", Description: "Stored procedures should be avoided in migrations"},
	{Key: "system.event-disallow-create", Category: "System", Engine: pgMySQL, DefaultSeverity: "warning", Title: "Disallow CREATE EVENT", Description: "Events should be managed outside of migrations"},
	{Key: "system.view-disallow-create", Category: "System", Engine: allEngines, DefaultSeverity: "info", Title: "Disallow CREATE VIEW", Description: "Views in migrations should be reviewed carefully"},
	{Key: "system.function-disallow-create", Category: "System", Engine: pgMySQL, DefaultSeverity: "warning", Title: "Disallow CREATE FUNCTION", Description: "Functions should be reviewed carefully before adding to migrations"},

	// ═══ Quality (our additions) ═══
	{Key: "quality.paren-balance", Category: "Quality", Engine: allEngines, DefaultSeverity: "error", Title: "Parentheses balance", Description: "Opening and closing parentheses must match"},
	{Key: "quality.multiple-statements", Category: "Quality", Engine: allEngines, DefaultSeverity: "info", Title: "Multiple statements", Description: "Flags migrations containing more than one SQL statement"},
	{Key: "quality.require-if-exists-on-drop", Category: "Quality", Engine: allEngines, DefaultSeverity: "warning", Title: "Require IF EXISTS on DROP", Description: "DROP statements should include IF EXISTS for safety"},
	{Key: "quality.require-if-not-exists-on-create", Category: "Quality", Engine: allEngines, DefaultSeverity: "info", Title: "Require IF NOT EXISTS on CREATE", Description: "CREATE TABLE/INDEX should include IF NOT EXISTS"},
	{Key: "quality.require-timestamps", Category: "Quality", Engine: allEngines, DefaultSeverity: "info", Title: "Require timestamp columns", Description: "Tables should have created_at / updated_at columns"},
	{Key: "quality.double-quote-string-literal", Category: "Quality", Engine: pgOnly, DefaultSeverity: "error", Title: "Double-quoted string literal", Description: "In PostgreSQL double quotes denote identifiers, not strings. Use single quotes for string values."},
}

// GetBuiltinCatalog returns the full ordered catalog for the admin UI.
func GetBuiltinCatalog() []catalogEntry {
	return builtinCatalog
}

// GetBuiltinCatalogForEngine returns catalog entries applicable to a specific engine.
func GetBuiltinCatalogForEngine(engine string) []catalogEntry {
	if engine == "" {
		return builtinCatalog
	}
	eng := strings.ToLower(strings.TrimSpace(engine))
	var filtered []catalogEntry
	for _, e := range builtinCatalog {
		for _, supported := range e.Engine {
			if supported == eng {
				filtered = append(filtered, e)
				break
			}
		}
	}
	return filtered
}

// RunSQLReview executes all enabled rules from the DB against the given SQL.
// Any builtin catalog rules that have no matching DB entry are backfilled
// with their catalog defaults, ensuring critical checks always run even
// when the seed migration is incomplete. Rules explicitly present in the DB
// (even if disabled) are never backfilled — user overrides are respected.
func RunSQLReview(sql string, groups []models.SQLValidationRuleGroupWithRules) []sqlReviewResult {
	var results []sqlReviewResult

	// Track which canonical builtin keys were covered by DB rules so we can
	// backfill any missing ones with catalog defaults afterwards.
	coveredKeys := make(map[string]bool)

	// First pass: mark all DB rule keys as covered (even disabled ones)
	// so the backfill respects user decisions to disable specific rules.
	for _, g := range groups {
		for _, r := range g.Rules {
			key := r.Key
			if alias, ok := legacyKeyAliases[key]; ok {
				key = alias
			}
			if _, ok := builtinChecks[key]; ok {
				coveredKeys[key] = true
			}
		}
	}

	// Second pass: execute only enabled rules from enabled groups.
	for _, g := range groups {
		if !g.Enabled {
			continue
		}
		for _, r := range g.Rules {
			if !r.Enabled {
				continue
			}
			key := r.Key
			if alias, ok := legacyKeyAliases[key]; ok {
				key = alias
			}
			checkFn, ok := builtinChecks[key]
			if !ok {
				continue
			}

			severity := strings.ToLower(strings.TrimSpace(r.Severity))
			if severity == "" {
				severity = "error"
			}
			msg := r.Message
			if msg == "" {
				msg = "SQL review issue"
			}

			hits := checkFn(sql)
			for _, h := range hits {
				h.Severity = severity
				h.Message = msg
				h.Key = r.Key
				results = append(results, h)
			}
		}
	}

	// Backfill: run any builtin catalog rules that had no matching DB rule,
	// using their catalog defaults. This ensures critical checks (e.g.
	// WHERE-require) always run even when the seed migration is incomplete.
	for _, entry := range builtinCatalog {
		if coveredKeys[entry.Key] {
			continue
		}
		checkFn, ok := builtinChecks[entry.Key]
		if !ok {
			continue
		}
		severity := strings.ToLower(entry.DefaultSeverity)
		if severity == "" {
			severity = "warning"
		}
		msg := entry.Description
		if msg == "" {
			msg = entry.Title
		}

		hits := checkFn(sql)
		for _, h := range hits {
			h.Severity = severity
			h.Message = msg
			h.Key = entry.Key
			results = append(results, h)
		}
	}

	return results
}

// ═══════════════════════════════════════════════════════════════════════
// Helpers
// ═══════════════════════════════════════════════════════════════════════

// splitStatements splits SQL text into individual statements by semicolons,
// stripping comments and returning only non-empty statements.
func splitStatements(sql string) []string {
	raw := strings.Split(sql, ";")
	var stmts []string
	for _, s := range raw {
		// Remove single-line comments and collapse whitespace
		var cleaned []string
		for _, line := range strings.Split(s, "\n") {
			trimmed := strings.TrimSpace(line)
			if trimmed == "" || strings.HasPrefix(trimmed, "--") {
				continue
			}
			cleaned = append(cleaned, trimmed)
		}
		joined := strings.Join(cleaned, " ")
		if strings.TrimSpace(joined) != "" {
			stmts = append(stmts, joined)
		}
	}
	return stmts
}

// ═══════════════════════════════════════════════════════════════════════
// Check implementations
// ═══════════════════════════════════════════════════════════════════════

// ─── Naming ────────────────────────────────────────────────────────────

var reSnakeCase = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

func checkNamingTable(sql string) []sqlReviewResult {
	re := regexp.MustCompile(`(?i)\bcreate\s+table\s+(?:if\s+not\s+exists\s+)?(?:\w+\.)?(\w+)`)
	return checkNamingPattern(sql, re)
}

func checkNamingColumn(sql string) []sqlReviewResult {
	re := regexp.MustCompile(`(?i)\badd\s+column\s+(?:if\s+not\s+exists\s+)?(\w+)`)
	return checkNamingPattern(sql, re)
}

func checkNamingPattern(sql string, re *regexp.Regexp) []sqlReviewResult {
	matches := re.FindAllStringSubmatch(sql, -1)
	var results []sqlReviewResult
	for _, m := range matches {
		if len(m) > 1 {
			name := m[1]
			if !reSnakeCase.MatchString(name) && !strings.HasPrefix(name, "\"") {
				results = append(results, sqlReviewResult{})
			}
		}
	}
	return results
}

func checkNamingIndexPK(sql string) []sqlReviewResult {
	re := regexp.MustCompile(`(?i)\bconstraint\s+(\w+)\s+primary\s+key`)
	matches := re.FindAllStringSubmatch(sql, -1)
	var results []sqlReviewResult
	for _, m := range matches {
		if len(m) > 1 && !strings.HasPrefix(strings.ToLower(m[1]), "pk_") {
			results = append(results, sqlReviewResult{})
		}
	}
	return results
}

func checkNamingIndexUK(sql string) []sqlReviewResult {
	re := regexp.MustCompile(`(?i)\bconstraint\s+(\w+)\s+unique`)
	matches := re.FindAllStringSubmatch(sql, -1)
	var results []sqlReviewResult
	for _, m := range matches {
		if len(m) > 1 && !strings.HasPrefix(strings.ToLower(m[1]), "uk_") && !strings.HasPrefix(strings.ToLower(m[1]), "uq_") {
			results = append(results, sqlReviewResult{})
		}
	}
	return results
}

func checkNamingIndexIDX(sql string) []sqlReviewResult {
	re := regexp.MustCompile(`(?i)\bcreate\s+(?:unique\s+)?index\s+(?:concurrently\s+)?(?:if\s+not\s+exists\s+)?(\w+)`)
	matches := re.FindAllStringSubmatch(sql, -1)
	var results []sqlReviewResult
	for _, m := range matches {
		if len(m) > 1 {
			name := strings.ToLower(m[1])
			if !strings.HasPrefix(name, "idx_") && !strings.HasPrefix(name, "ix_") {
				results = append(results, sqlReviewResult{})
			}
		}
	}
	return results
}

func checkNamingIndexFK(sql string) []sqlReviewResult {
	re := regexp.MustCompile(`(?i)\bconstraint\s+(\w+)\s+foreign\s+key`)
	matches := re.FindAllStringSubmatch(sql, -1)
	var results []sqlReviewResult
	for _, m := range matches {
		if len(m) > 1 && !strings.HasPrefix(strings.ToLower(m[1]), "fk_") {
			results = append(results, sqlReviewResult{})
		}
	}
	return results
}

func checkNamingFullyQualified(sql string) []sqlReviewResult {
	re := regexp.MustCompile(`(?i)\bcreate\s+table\s+(?:if\s+not\s+exists\s+)?([a-z_]\w*)[\s(]`)
	matches := re.FindAllStringSubmatch(sql, -1)
	var results []sqlReviewResult
	for _, m := range matches {
		if len(m) > 1 && !strings.Contains(m[1], ".") {
			results = append(results, sqlReviewResult{})
		}
	}
	return results
}

var sqlKeywords = map[string]bool{
	"select": true, "insert": true, "update": true, "delete": true, "create": true,
	"drop": true, "alter": true, "table": true, "index": true, "column": true,
	"where": true, "from": true, "join": true, "on": true, "and": true, "or": true,
	"not": true, "null": true, "primary": true, "key": true, "foreign": true,
	"references": true, "unique": true, "check": true, "default": true, "constraint": true,
	"order": true, "by": true, "group": true, "having": true, "limit": true, "offset": true,
	"union": true, "all": true, "as": true, "in": true, "between": true, "like": true,
	"is": true, "exists": true, "case": true, "when": true, "then": true, "else": true,
	"end": true, "begin": true, "commit": true, "rollback": true, "grant": true, "revoke": true,
	"user": true, "role": true, "schema": true, "database": true, "type": true, "view": true,
	"function": true, "procedure": true, "trigger": true, "sequence": true, "cascade": true,
}

func checkNamingNoKeyword(sql string) []sqlReviewResult {
	re := regexp.MustCompile(`(?i)\bcreate\s+table\s+(?:if\s+not\s+exists\s+)?(?:\w+\.)?(\w+)`)
	matches := re.FindAllStringSubmatch(sql, -1)
	var results []sqlReviewResult
	for _, m := range matches {
		if len(m) > 1 && sqlKeywords[strings.ToLower(m[1])] {
			results = append(results, sqlReviewResult{})
		}
	}
	return results
}

func checkNamingIdentifierCase(sql string) []sqlReviewResult {
	re := regexp.MustCompile(`(?i)\bcreate\s+table\s+(?:if\s+not\s+exists\s+)?(?:\w+\.)?(\w+)`)
	matches := re.FindAllStringSubmatch(sql, -1)
	var results []sqlReviewResult
	for _, m := range matches {
		if len(m) > 1 {
			name := m[1]
			if name != strings.ToLower(name) {
				results = append(results, sqlReviewResult{})
			}
		}
	}
	return results
}

// ─── Safety ────────────────────────────────────────────────────────────

func checkDropDatabase(sql string) []sqlReviewResult {
	return matchLines(sql, func(line string) bool {
		return strings.Contains(line, "drop database")
	})
}

func checkDropTable(sql string) []sqlReviewResult {
	re := regexp.MustCompile(`(?i)\bdrop\s+table\b`)
	return matchLinesRegex(sql, re)
}

func checkTruncate(sql string) []sqlReviewResult {
	return matchLines(sql, func(line string) bool {
		return strings.Contains(line, "truncate")
	})
}

// ─── Statement ─────────────────────────────────────────────────────────

func checkSelectStar(sql string) []sqlReviewResult {
	re := regexp.MustCompile(`(?i)\bselect\s+\*`)
	return matchLinesRegex(sql, re)
}

func checkWhereRequireSelect(sql string) []sqlReviewResult {
	re := regexp.MustCompile(`(?i)\bselect\b`)
	reWhere := regexp.MustCompile(`(?i)\bwhere\b`)
	lower := strings.ToLower(sql)
	if re.MatchString(lower) && !reWhere.MatchString(lower) && !regexp.MustCompile(`(?i)\bcreate\b`).MatchString(lower) {
		return []sqlReviewResult{{}}
	}
	return nil
}

func checkWhereRequireUpdateDelete(sql string) []sqlReviewResult {
	var results []sqlReviewResult
	for _, stmt := range splitStatements(sql) {
		s := strings.ToLower(stmt)
		if strings.Contains(s, "delete from") && !strings.Contains(s, "where") {
			results = append(results, sqlReviewResult{})
		}
		if strings.Contains(s, "update") && strings.Contains(s, " set ") && !strings.Contains(s, "where") {
			results = append(results, sqlReviewResult{})
		}
	}
	return results
}

func checkNoLeadingWildcardLike(sql string) []sqlReviewResult {
	re := regexp.MustCompile(`(?i)\blike\s+['"]%`)
	return matchLinesRegex(sql, re)
}

func checkManualTransaction(sql string) []sqlReviewResult {
	re := regexp.MustCompile(`(?i)^\s*(begin|commit|rollback)\s*;?\s*$`)
	return matchLinesRegex(sql, re)
}

func checkDisallowLimit(sql string) []sqlReviewResult {
	re := regexp.MustCompile(`(?i)\b(update|delete)\b`)
	reLim := regexp.MustCompile(`(?i)\blimit\b`)
	if re.MatchString(sql) && reLim.MatchString(sql) {
		return []sqlReviewResult{{}}
	}
	return nil
}

func checkDisallowOrderBy(sql string) []sqlReviewResult {
	re := regexp.MustCompile(`(?i)\b(update|delete)\b`)
	reOrd := regexp.MustCompile(`(?i)\border\s+by\b`)
	if re.MatchString(sql) && reOrd.MatchString(sql) {
		return []sqlReviewResult{{}}
	}
	return nil
}

func checkMergeAlterTable(sql string) []sqlReviewResult {
	re := regexp.MustCompile(`(?i)\balter\s+table\s+(?:\w+\.)?(\w+)`)
	matches := re.FindAllStringSubmatch(sql, -1)
	seen := make(map[string]bool)
	for _, m := range matches {
		if len(m) > 1 {
			name := strings.ToLower(m[1])
			if seen[name] {
				return []sqlReviewResult{{}}
			}
			seen[name] = true
		}
	}
	return nil
}

func checkInsertMustSpecifyColumn(sql string) []sqlReviewResult {
	re := regexp.MustCompile(`(?i)\binsert\s+into\s+\w+\s+values\b`)
	if re.MatchString(sql) {
		return []sqlReviewResult{{}}
	}
	return nil
}

func checkInsertDisallowOrderByRand(sql string) []sqlReviewResult {
	re := regexp.MustCompile(`(?i)\border\s+by\s+(random|rand)\s*\(`)
	if re.MatchString(sql) {
		return []sqlReviewResult{{}}
	}
	return nil
}

func checkInsertRowLimit(sql string) []sqlReviewResult {
	re := regexp.MustCompile(`(?i)\binsert\s+into\b`)
	if !re.MatchString(sql) {
		return nil
	}
	reValues := regexp.MustCompile(`(?i)\)\s*,\s*\(`)
	matches := reValues.FindAllString(sql, -1)
	if len(matches) > 99 {
		return []sqlReviewResult{{}}
	}
	return nil
}

func checkDisallowAddColumnWithDefault(sql string) []sqlReviewResult {
	re := regexp.MustCompile(`(?i)\badd\s+column\b.*\bdefault\b`)
	if re.MatchString(sql) {
		return []sqlReviewResult{{}}
	}
	return nil
}

func checkAddCheckNotValid(sql string) []sqlReviewResult {
	re := regexp.MustCompile(`(?i)\badd\s+(?:constraint\s+\w+\s+)?check\b`)
	if re.MatchString(sql) && !regexp.MustCompile(`(?i)\bnot\s+valid\b`).MatchString(sql) {
		return []sqlReviewResult{{}}
	}
	return nil
}

func checkAddForeignKeyNotValid(sql string) []sqlReviewResult {
	re := regexp.MustCompile(`(?i)\badd\s+(?:constraint\s+\w+\s+)?foreign\s+key\b`)
	if re.MatchString(sql) && !regexp.MustCompile(`(?i)\bnot\s+valid\b`).MatchString(sql) {
		return []sqlReviewResult{{}}
	}
	return nil
}

func checkDisallowAddNotNull(sql string) []sqlReviewResult {
	re := regexp.MustCompile(`(?i)\balter\s+table\b.*\bset\s+not\s+null\b`)
	if re.MatchString(sql) {
		return []sqlReviewResult{{}}
	}
	return nil
}

func checkCreateSpecifySchema(sql string) []sqlReviewResult {
	re := regexp.MustCompile(`(?i)\bcreate\s+table\s+(?:if\s+not\s+exists\s+)?([a-z_]\w*)[\s(]`)
	matches := re.FindAllStringSubmatch(sql, -1)
	var results []sqlReviewResult
	for _, m := range matches {
		if len(m) > 1 && !strings.Contains(m[1], ".") {
			results = append(results, sqlReviewResult{})
		}
	}
	return results
}

func checkDisallowOnDeleteCascade(sql string) []sqlReviewResult {
	re := regexp.MustCompile(`(?i)\bon\s+delete\s+cascade\b`)
	return matchLinesRegex(sql, re)
}

func checkDisallowRemoveTableCascade(sql string) []sqlReviewResult {
	re := regexp.MustCompile(`(?i)\bdrop\s+table\b.*\bcascade\b`)
	if re.MatchString(sql) {
		return []sqlReviewResult{{}}
	}
	return nil
}

func checkNonTransactional(sql string) []sqlReviewResult {
	re := regexp.MustCompile(`(?i)\bcreate\s+index\s+concurrently\b`)
	if re.MatchString(sql) {
		return []sqlReviewResult{{}}
	}
	return nil
}

func checkMaximumLimitValue(sql string) []sqlReviewResult {
	re := regexp.MustCompile(`(?i)\blimit\s+(\d+)`)
	matches := re.FindAllStringSubmatch(sql, -1)
	for _, m := range matches {
		if len(m) > 1 {
			// Simple check: if > 4 digits, likely > 1000
			if len(m[1]) > 4 {
				return []sqlReviewResult{{}}
			}
		}
	}
	return nil
}

func checkMaximumJoinTableCount(sql string) []sqlReviewResult {
	re := regexp.MustCompile(`(?i)\bjoin\b`)
	matches := re.FindAllString(sql, -1)
	if len(matches) > 5 {
		return []sqlReviewResult{{}}
	}
	return nil
}

func checkMaxStatementsInTransaction(sql string) []sqlReviewResult {
	parts := strings.Split(strings.TrimSpace(sql), ";")
	count := 0
	for _, p := range parts {
		if strings.TrimSpace(p) != "" {
			count++
		}
	}
	if count > 20 {
		return []sqlReviewResult{{}}
	}
	return nil
}

func checkDisallowCrossDBQueries(sql string) []sqlReviewResult {
	// This check is intentionally lightweight (regex-based), but we must avoid
	// false positives on dotted numeric literals (e.g. IPv4 '149.13.36.207').
	//
	// 1) First remove SQL string literals so values don't get scanned.
	// 2) Then match only identifier-like 3-part names: db.schema.table
	//    where each part starts with a letter/underscore.
	stripped := regexp.MustCompile(`(?s)'(?:''|[^'])*'`).ReplaceAllString(sql, "''")
	re := regexp.MustCompile(`(?i)\b[a-z_][a-z0-9_]*\.[a-z_][a-z0-9_]*\.[a-z_][a-z0-9_]*\b`)
	if re.MatchString(stripped) {
		return []sqlReviewResult{{}}
	}
	return nil
}

// ─── Table ─────────────────────────────────────────────────────────────

func checkTableRequirePK(sql string) []sqlReviewResult {
	if regexp.MustCompile(`(?i)\bcreate\s+table\b`).MatchString(sql) &&
		!regexp.MustCompile(`(?i)\bprimary\s+key\b`).MatchString(sql) {
		return []sqlReviewResult{{}}
	}
	return nil
}

func checkTableNoFK(sql string) []sqlReviewResult {
	re := regexp.MustCompile(`(?i)\bforeign\s+key\b`)
	if re.MatchString(sql) {
		return []sqlReviewResult{{}}
	}
	return nil
}

func checkTableDropNaming(sql string) []sqlReviewResult {
	re := regexp.MustCompile(`(?i)\bdrop\s+table\s+(?:if\s+exists\s+)?(?:\w+\.)?(\w+)`)
	matches := re.FindAllStringSubmatch(sql, -1)
	var results []sqlReviewResult
	for _, m := range matches {
		if len(m) > 1 && !strings.HasSuffix(strings.ToLower(m[1]), "_del") {
			results = append(results, sqlReviewResult{})
		}
	}
	return results
}

func checkTableComment(sql string) []sqlReviewResult {
	if regexp.MustCompile(`(?i)\bcreate\s+table\b`).MatchString(sql) &&
		!regexp.MustCompile(`(?i)\bcomment\b`).MatchString(sql) {
		return []sqlReviewResult{{}}
	}
	return nil
}

func checkTableDisallowPartition(sql string) []sqlReviewResult {
	re := regexp.MustCompile(`(?i)\bpartition\s+by\b`)
	if re.MatchString(sql) {
		return []sqlReviewResult{{}}
	}
	return nil
}

func checkTableDisallowTrigger(sql string) []sqlReviewResult {
	re := regexp.MustCompile(`(?i)\bcreate\s+(?:or\s+replace\s+)?trigger\b`)
	if re.MatchString(sql) {
		return []sqlReviewResult{{}}
	}
	return nil
}

func checkTableNoDuplicateIndex(sql string) []sqlReviewResult {
	re := regexp.MustCompile(`(?i)\bcreate\s+(?:unique\s+)?index\b[^;]*\(([^)]+)\)`)
	matches := re.FindAllStringSubmatch(sql, -1)
	seen := make(map[string]bool)
	for _, m := range matches {
		if len(m) > 1 {
			cols := strings.ToLower(strings.ReplaceAll(m[1], " ", ""))
			if seen[cols] {
				return []sqlReviewResult{{}}
			}
			seen[cols] = true
		}
	}
	return nil
}

// ─── Column ────────────────────────────────────────────────────────────

func checkColumnRequired(sql string) []sqlReviewResult {
	if !regexp.MustCompile(`(?i)\bcreate\s+table\b`).MatchString(sql) {
		return nil
	}
	lower := strings.ToLower(sql)
	missing := false
	for _, col := range []string{"id", "created_at", "updated_at"} {
		if !strings.Contains(lower, col) {
			missing = true
			break
		}
	}
	if missing {
		return []sqlReviewResult{{}}
	}
	return nil
}

func checkColumnNoNull(sql string) []sqlReviewResult {
	if !regexp.MustCompile(`(?i)\bcreate\s+table\b`).MatchString(sql) {
		return nil
	}
	lower := strings.ToLower(sql)
	if !strings.Contains(lower, "not null") &&
		regexp.MustCompile(`(?i)\b(integer|text|varchar|boolean|uuid|timestamp|bigint|serial|int|smallint|real|numeric|decimal|char|bytea|jsonb|json|date|time|interval)\b`).MatchString(lower) {
		return []sqlReviewResult{{}}
	}
	return nil
}

func checkColumnDisallowChangeType(sql string) []sqlReviewResult {
	re := regexp.MustCompile(`(?i)\balter\s+table\b.*\balter\s+column\b.*\btype\b`)
	if re.MatchString(sql) {
		return []sqlReviewResult{{}}
	}
	return nil
}

func checkColumnSetDefaultForNotNull(sql string) []sqlReviewResult {
	re := regexp.MustCompile(`(?i)\badd\s+column\b[^;]*\bnot\s+null\b`)
	if re.MatchString(sql) && !regexp.MustCompile(`(?i)\bdefault\b`).MatchString(sql) {
		return []sqlReviewResult{{}}
	}
	return nil
}

func checkColumnDisallowDrop(sql string) []sqlReviewResult {
	re := regexp.MustCompile(`(?i)\bdrop\s+column\b`)
	if re.MatchString(sql) {
		return []sqlReviewResult{{}}
	}
	return nil
}

func checkColumnComment(sql string) []sqlReviewResult {
	if regexp.MustCompile(`(?i)\badd\s+column\b`).MatchString(sql) &&
		!regexp.MustCompile(`(?i)\bcomment\b`).MatchString(sql) {
		return []sqlReviewResult{{}}
	}
	return nil
}

func checkColumnTypeDisallowList(sql string) []sqlReviewResult {
	disallowed := regexp.MustCompile(`(?i)\b(blob|longblob|mediumblob|tinyblob|longtext|mediumtext|tinytext|enum|set)\b`)
	if disallowed.MatchString(sql) {
		return []sqlReviewResult{{}}
	}
	return nil
}

func checkColumnMaxVarcharLength(sql string) []sqlReviewResult {
	re := regexp.MustCompile(`(?i)\bvarchar\s*\(\s*(\d+)\s*\)`)
	matches := re.FindAllStringSubmatch(sql, -1)
	for _, m := range matches {
		if len(m) > 1 && len(m[1]) > 7 {
			return []sqlReviewResult{{}}
		}
	}
	return nil
}

func checkColumnRequireDefault(sql string) []sqlReviewResult {
	if !regexp.MustCompile(`(?i)\bcreate\s+table\b`).MatchString(sql) {
		return nil
	}
	if regexp.MustCompile(`(?i)\b(integer|text|varchar|boolean|uuid|timestamp|bigint|serial)\b`).MatchString(sql) &&
		!regexp.MustCompile(`(?i)\bdefault\b`).MatchString(sql) {
		return []sqlReviewResult{{}}
	}
	return nil
}

func checkColumnDefaultDisallowVolatile(sql string) []sqlReviewResult {
	re := regexp.MustCompile(`(?i)\bdefault\s+(now|current_timestamp|random|gen_random_uuid|clock_timestamp|timeofday)\s*\(`)
	if re.MatchString(sql) {
		return []sqlReviewResult{{}}
	}
	return nil
}

func checkColumnAddNotNullRequireDefault(sql string) []sqlReviewResult {
	re := regexp.MustCompile(`(?i)\badd\s+column\b[^;]*\bnot\s+null\b`)
	if re.MatchString(sql) && !regexp.MustCompile(`(?i)\bdefault\b`).MatchString(sql) {
		return []sqlReviewResult{{}}
	}
	return nil
}

// ─── Index ─────────────────────────────────────────────────────────────

func checkIndexNoDuplicateColumn(sql string) []sqlReviewResult {
	re := regexp.MustCompile(`(?i)\bcreate\s+(?:unique\s+)?index\b[^;]*\(([^)]+)\)`)
	matches := re.FindAllStringSubmatch(sql, -1)
	for _, m := range matches {
		if len(m) > 1 {
			cols := strings.Split(m[1], ",")
			seen := make(map[string]bool)
			for _, c := range cols {
				col := strings.ToLower(strings.TrimSpace(c))
				col = strings.Fields(col)[0]
				if seen[col] {
					return []sqlReviewResult{{}}
				}
				seen[col] = true
			}
		}
	}
	return nil
}

func checkIndexKeyNumberLimit(sql string) []sqlReviewResult {
	re := regexp.MustCompile(`(?i)\bcreate\s+(?:unique\s+)?index\b[^;]*\(([^)]+)\)`)
	matches := re.FindAllStringSubmatch(sql, -1)
	for _, m := range matches {
		if len(m) > 1 {
			cols := strings.Split(m[1], ",")
			if len(cols) > 5 {
				return []sqlReviewResult{{}}
			}
		}
	}
	return nil
}

func checkIndexTotalNumberLimit(sql string) []sqlReviewResult {
	re := regexp.MustCompile(`(?i)\bcreate\s+(?:unique\s+)?index\b`)
	matches := re.FindAllString(sql, -1)
	if len(matches) > 10 {
		return []sqlReviewResult{{}}
	}
	return nil
}

func checkIndexRequireConcurrently(sql string) []sqlReviewResult {
	re := regexp.MustCompile(`(?i)\bcreate\s+(?:unique\s+)?index\b`)
	if re.MatchString(sql) && !regexp.MustCompile(`(?i)\bcreate\s+(?:unique\s+)?index\s+concurrently\b`).MatchString(sql) {
		return []sqlReviewResult{{}}
	}
	return nil
}

func checkIndexPKTypeAllowlist(sql string) []sqlReviewResult {
	if !regexp.MustCompile(`(?i)\bcreate\s+table\b`).MatchString(sql) {
		return nil
	}
	if !regexp.MustCompile(`(?i)\bprimary\s+key\b`).MatchString(sql) {
		return nil
	}
	if !regexp.MustCompile(`(?i)\b(uuid|serial|bigserial|bigint|integer)\b`).MatchString(sql) {
		return []sqlReviewResult{{}}
	}
	return nil
}

func checkIndexNotRedundant(sql string) []sqlReviewResult {
	re := regexp.MustCompile(`(?i)\bcreate\s+(?:unique\s+)?index\b[^;]*\(([^)]+)\)`)
	matches := re.FindAllStringSubmatch(sql, -1)
	var colLists [][]string
	for _, m := range matches {
		if len(m) > 1 {
			var cols []string
			for _, c := range strings.Split(m[1], ",") {
				cols = append(cols, strings.ToLower(strings.TrimSpace(strings.Fields(strings.TrimSpace(c))[0])))
			}
			colLists = append(colLists, cols)
		}
	}
	for i, a := range colLists {
		for j, b := range colLists {
			if i != j && isPrefix(a, b) {
				return []sqlReviewResult{{}}
			}
		}
	}
	return nil
}

func isPrefix(short, long []string) bool {
	if len(short) >= len(long) {
		return false
	}
	for i, s := range short {
		if s != long[i] {
			return false
		}
	}
	return true
}

// ─── Schema ────────────────────────────────────────────────────────────

func checkSchemaBackwardCompat(sql string) []sqlReviewResult {
	var results []sqlReviewResult
	if regexp.MustCompile(`(?i)\bdrop\s+column\b`).MatchString(sql) {
		results = append(results, sqlReviewResult{})
	}
	if regexp.MustCompile(`(?i)\brename\s+column\b`).MatchString(sql) {
		results = append(results, sqlReviewResult{})
	}
	if regexp.MustCompile(`(?i)\brename\s+table\b`).MatchString(sql) {
		results = append(results, sqlReviewResult{})
	}
	if regexp.MustCompile(`(?i)\balter\s+table\b.*\brename\s+to\b`).MatchString(sql) {
		results = append(results, sqlReviewResult{})
	}
	if regexp.MustCompile(`(?i)\balter\s+column\b.*\btype\b`).MatchString(sql) {
		results = append(results, sqlReviewResult{})
	}
	return results
}

// ─── System ────────────────────────────────────────────────────────────

func checkSystemCharsetAllowlist(sql string) []sqlReviewResult {
	re := regexp.MustCompile(`(?i)\b(charset|character\s+set|encoding)\s*=?\s*'?(\w+)`)
	matches := re.FindAllStringSubmatch(sql, -1)
	for _, m := range matches {
		if len(m) > 2 {
			cs := strings.ToLower(m[2])
			if cs != "utf8" && cs != "utf8mb4" && cs != "utf-8" {
				return []sqlReviewResult{{}}
			}
		}
	}
	return nil
}

func checkSystemCollationAllowlist(sql string) []sqlReviewResult {
	re := regexp.MustCompile(`(?i)\bcollation\s*=?\s*'?(\w+)`)
	if re.MatchString(sql) {
		return []sqlReviewResult{{}}
	}
	return nil
}

func checkSystemCommentLength(sql string) []sqlReviewResult {
	re := regexp.MustCompile(`(?i)\bcomment\s+(on\s+\w+\s+\w+\s+is\s+)?'([^']*)'`)
	matches := re.FindAllStringSubmatch(sql, -1)
	for _, m := range matches {
		if len(m) > 2 && len(m[2]) > 256 {
			return []sqlReviewResult{{}}
		}
	}
	return nil
}

func checkSystemProcedureDisallowCreate(sql string) []sqlReviewResult {
	re := regexp.MustCompile(`(?i)\bcreate\s+(?:or\s+replace\s+)?procedure\b`)
	if re.MatchString(sql) {
		return []sqlReviewResult{{}}
	}
	return nil
}

func checkSystemEventDisallowCreate(sql string) []sqlReviewResult {
	re := regexp.MustCompile(`(?i)\bcreate\s+event\b`)
	if re.MatchString(sql) {
		return []sqlReviewResult{{}}
	}
	return nil
}

func checkSystemViewDisallowCreate(sql string) []sqlReviewResult {
	re := regexp.MustCompile(`(?i)\bcreate\s+(?:or\s+replace\s+)?(?:materialized\s+)?view\b`)
	if re.MatchString(sql) {
		return []sqlReviewResult{{}}
	}
	return nil
}

func checkSystemFunctionDisallowCreate(sql string) []sqlReviewResult {
	re := regexp.MustCompile(`(?i)\bcreate\s+(?:or\s+replace\s+)?function\b`)
	if re.MatchString(sql) {
		return []sqlReviewResult{{}}
	}
	return nil
}

// ─── Quality ───────────────────────────────────────────────────────────

func checkParenBalance(sql string) []sqlReviewResult {
	if strings.Count(sql, "(") != strings.Count(sql, ")") {
		return []sqlReviewResult{{}}
	}
	return nil
}

func checkMultipleStatements(sql string) []sqlReviewResult {
	parts := strings.Split(strings.TrimSpace(sql), ";")
	count := 0
	for _, p := range parts {
		if strings.TrimSpace(p) != "" {
			count++
		}
	}
	if count > 1 {
		return []sqlReviewResult{{}}
	}
	return nil
}

func checkRequireIfExistsOnDrop(sql string) []sqlReviewResult {
	re := regexp.MustCompile(`(?i)\bdrop\s+(table|index|column|view|schema|sequence|function|trigger)\b`)
	if re.MatchString(sql) && !regexp.MustCompile(`(?i)\bif\s+exists\b`).MatchString(sql) {
		return []sqlReviewResult{{}}
	}
	return nil
}

func checkRequireIfNotExistsOnCreate(sql string) []sqlReviewResult {
	re := regexp.MustCompile(`(?i)\bcreate\s+(table|index)\b`)
	if re.MatchString(sql) && !regexp.MustCompile(`(?i)\bif\s+not\s+exists\b`).MatchString(sql) {
		return []sqlReviewResult{{}}
	}
	return nil
}

func checkTableRequireTimestamps(sql string) []sqlReviewResult {
	lower := strings.ToLower(sql)
	if regexp.MustCompile(`(?i)\bcreate\s+table\b`).MatchString(lower) &&
		!strings.Contains(lower, "created_at") && !strings.Contains(lower, "updated_at") {
		return []sqlReviewResult{{}}
	}
	return nil
}

// checkDoubleQuoteStringLiteral detects double-quoted values that look like
// string literals rather than identifiers. In PostgreSQL, double quotes denote
// identifiers (column/table names), while string values must use single quotes.
// Pattern: = "..." where the content contains spaces or looks like a value.
var reDoubleQuotedValue = regexp.MustCompile(`=\s*"([^"]*\s[^"]*)"`)      // = "something with spaces"
var reDoubleQuotedAfterComma = regexp.MustCompile(`,\s*"([^"]*\s[^"]*)"`) // , "something with spaces" (in VALUES)

func checkDoubleQuoteStringLiteral(sql string) []sqlReviewResult {
	var results []sqlReviewResult
	for i, raw := range strings.Split(sql, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "--") {
			continue
		}
		if reDoubleQuotedValue.MatchString(line) || reDoubleQuotedAfterComma.MatchString(line) {
			ln := i + 1
			results = append(results, sqlReviewResult{Line: &ln})
		}
	}
	return results
}

// ═══════════════════════════════════════════════════════════════════════
// Helpers
// ═══════════════════════════════════════════════════════════════════════

func matchLines(sql string, pred func(line string) bool) []sqlReviewResult {
	var results []sqlReviewResult
	for i, raw := range strings.Split(sql, "\n") {
		line := strings.ToLower(strings.TrimSpace(raw))
		if line == "" || strings.HasPrefix(line, "--") {
			continue
		}
		if pred(line) {
			ln := i + 1
			results = append(results, sqlReviewResult{Line: &ln})
		}
	}
	return results
}

func matchLinesRegex(sql string, re *regexp.Regexp) []sqlReviewResult {
	var results []sqlReviewResult
	for i, raw := range strings.Split(sql, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(strings.ToLower(line), "--") {
			continue
		}
		if re.MatchString(line) {
			ln := i + 1
			results = append(results, sqlReviewResult{Line: &ln})
		}
	}
	return results
}
