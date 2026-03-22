package handlers

import (
	"db-flow-backend/internal/models"
	"testing"

	"github.com/google/uuid"
)

// --- normalizeDatabaseType ---

func TestNormalizeDatabaseType(t *testing.T) {
	tests := []struct {
		name  string
		input *string
		want  string
	}{
		{"nil", nil, ""},
		{"empty", strPtr(""), ""},
		{"postgresql", strPtr("postgresql"), "postgresql"},
		{"postgres", strPtr("postgres"), "postgresql"},
		{"PostgreSQL", strPtr("PostgreSQL"), "postgresql"},
		{"POSTGRESQL", strPtr("POSTGRESQL"), "postgresql"},
		{"pg", strPtr("pg"), "postgresql"},
		{"psql", strPtr("psql"), "postgresql"},
		{"postgresql15", strPtr("postgresql15"), "postgresql"},
		{"postgres-14", strPtr("postgres-14"), "postgresql"},
		{"pg_16", strPtr("pg_16"), "postgresql"},
		{"mysql", strPtr("mysql"), "mysql"},
		{"clickhouse", strPtr("clickhouse"), "clickhouse"},
		{"sqlite", strPtr("sqlite"), "sqlite"},
		{"  postgresql  ", strPtr("  postgresql  "), "postgresql"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := normalizeDatabaseType(tt.input)
			if got != tt.want {
				t.Errorf("normalizeDatabaseType(%v) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}

// --- sanitizeSQLInput ---

func TestSanitizeSQLInput(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
	}{
		{"empty", "", ""},
		{"whitespace only", "   ", ""},
		{"plain SQL", "SELECT 1;", "SELECT 1;"},
		{"markdown fences", "```sql\nSELECT 1;\n```", "SELECT 1;"},
		{"markdown fences no lang", "```\nSELECT 1;\n```", "SELECT 1;"},
		{"leading sql token line", "sql\nSELECT 1;", "SELECT 1;"},
		{"leading sql token inline", "sql SELECT 1;", "SELECT 1;"},
		{"leading SQL uppercase", "SQL\nSELECT 1;", "SELECT 1;"},
		{"no stripping needed", "CREATE TABLE t (id int);", "CREATE TABLE t (id int);"},
		{"leading blank lines", "\n\n  SELECT 1;", "SELECT 1;"},
		{"literal backslash-n", `UPDATE t\nSET x = 1;`, "UPDATE t\nSET x = 1;"},
		{"literal backslash-r-n", `SELECT\r\n1;`, "SELECT\r\n1;"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := sanitizeSQLInput(tt.input)
			if got != tt.want {
				t.Errorf("sanitizeSQLInput(%q) = %q, want %q", tt.input, got, tt.want)
			}
		})
	}
}

// --- filterSQLValidationGroups ---

func TestFilterSQLValidationGroups_NoGroupIDs(t *testing.T) {
	groups := []models.SQLValidationRuleGroupWithRules{
		{SQLValidationRuleGroup: models.SQLValidationRuleGroup{ID: uuid.New(), Scope: "common"}},
		{SQLValidationRuleGroup: models.SQLValidationRuleGroup{ID: uuid.New(), Scope: "database"}},
	}

	// include_common = true (default)
	result, err := filterSQLValidationGroups(groups, nil, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result) != 2 {
		t.Errorf("expected 2 groups, got %d", len(result))
	}

	// include_common = false
	f := false
	result, err = filterSQLValidationGroups(groups, nil, &f)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result) != 1 {
		t.Errorf("expected 1 group (non-common), got %d", len(result))
	}
	if result[0].Scope == "common" {
		t.Errorf("expected non-common group, got common")
	}
}

func TestFilterSQLValidationGroups_WithGroupIDs(t *testing.T) {
	id1 := uuid.New()
	id2 := uuid.New()
	groups := []models.SQLValidationRuleGroupWithRules{
		{SQLValidationRuleGroup: models.SQLValidationRuleGroup{ID: id1, Scope: "common"}},
		{SQLValidationRuleGroup: models.SQLValidationRuleGroup{ID: id2, Scope: "database"}},
	}

	result, err := filterSQLValidationGroups(groups, []string{id1.String()}, nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result) != 1 {
		t.Errorf("expected 1 group, got %d", len(result))
	}
	if result[0].ID != id1 {
		t.Errorf("expected group %s, got %s", id1, result[0].ID)
	}
}

func TestFilterSQLValidationGroups_InvalidUUID(t *testing.T) {
	groups := []models.SQLValidationRuleGroupWithRules{}
	_, err := filterSQLValidationGroups(groups, []string{"not-a-uuid"}, nil)
	if err == nil {
		t.Error("expected error for invalid UUID, got nil")
	}
}

// --- validateSQLWithRules (wrapper used at apply-time) ---

func TestValidateSQLWithRules_ReturnsFirstBlockingError(t *testing.T) {
	groups := makeGroup(rule("quality.paren-balance", "error"))

	msg := validateSQLWithRules("SELECT (1", groups)
	if msg == "" {
		t.Error("expected non-empty error message")
	}
}

func TestValidateSQLWithRules_InfoSeverityNotBlocking(t *testing.T) {
	groups := makeGroup(rule("quality.multiple-statements", "info"))

	msg := validateSQLWithRules("SELECT 1; SELECT 2;", groups)
	if msg != "" {
		t.Errorf("expected empty message for info severity, got %q", msg)
	}
}

func strPtr(s string) *string {
	return &s
}
