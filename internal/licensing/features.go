// Package licensing implements the enterprise license service for DB Flow.
package licensing

// Feature represents a licensable feature in DB Flow.
type Feature string

const (
	// Free tier features.
	FeatureBasicMigrations Feature = "FEATURE_BASIC_MIGRATIONS"
	FeatureBasicRBAC       Feature = "FEATURE_BASIC_RBAC"
	FeatureEmailAuth       Feature = "FEATURE_EMAIL_AUTH"
	FeaturePostgreSQL      Feature = "FEATURE_POSTGRESQL"

	// Pro tier features.
	FeatureFullRBAC          Feature = "FEATURE_FULL_RBAC"
	FeatureMySQL             Feature = "FEATURE_MYSQL"
	FeatureSQLite            Feature = "FEATURE_SQLITE"
	FeatureClickHouse        Feature = "FEATURE_CLICKHOUSE"
	FeatureSQLValidation     Feature = "FEATURE_SQL_VALIDATION"
	FeatureSSOGoogle         Feature = "FEATURE_SSO_GOOGLE"
	FeatureSlackIntegration  Feature = "FEATURE_SLACK_INTEGRATION"
	FeatureActivityLog       Feature = "FEATURE_ACTIVITY_LOG"
	FeatureStatistics        Feature = "FEATURE_STATISTICS"
	FeatureMigrationRollback Feature = "FEATURE_MIGRATION_ROLLBACK"

	// Enterprise tier features.
	FeatureCustomBranding Feature = "FEATURE_CUSTOM_BRANDING"
	FeatureCustomSSO      Feature = "FEATURE_CUSTOM_SSO"
	FeatureAdvancedAudit  Feature = "FEATURE_ADVANCED_AUDIT"
	FeatureAPIAccess      Feature = "FEATURE_API_ACCESS"
	FeatureCustomSQLRules Feature = "FEATURE_CUSTOM_SQL_RULES"
	FeatureMultiTeam      Feature = "FEATURE_MULTI_TEAM"
)

// PlanType represents a subscription plan.
type PlanType string

const (
	PlanFree       PlanType = "FREE"
	PlanPro        PlanType = "PRO"
	PlanEnterprise PlanType = "ENTERPRISE"
)

// ValidPlanTypes contains all valid plan types for validation.
var ValidPlanTypes = map[PlanType]bool{
	PlanFree:       true,
	PlanPro:        true,
	PlanEnterprise: true,
}

// PlanLimits defines resource limits for a plan.
type PlanLimits struct {
	MaxEnvironments int `yaml:"maxEnvironments" json:"max_environments"`
	MaxDatabases    int `yaml:"maxDatabases" json:"max_databases"`
	MaxSeats        int `yaml:"maxSeats" json:"max_seats"`
}

// Unlimited represents no limit on a resource.
const Unlimited = -1
