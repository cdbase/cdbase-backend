package models

import (
	"database/sql/driver"
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

type AppRole string

const (
	RoleAdmin     AppRole = "admin"
	RoleModerator AppRole = "moderator"
	RoleUser      AppRole = "user"
)

func (r *AppRole) Scan(value interface{}) error {
	*r = AppRole(value.(string))
	return nil
}

func (r AppRole) Value() (driver.Value, error) {
	return string(r), nil
}

type Profile struct {
	ID        uuid.UUID `json:"id" db:"id"`
	UserID    uuid.UUID `json:"user_id" db:"user_id"`
	FullName  *string   `json:"full_name" db:"full_name"`
	AvatarURL *string   `json:"avatar_url" db:"avatar_url"`
	CreatedAt time.Time `json:"created_at" db:"created_at"`
	UpdatedAt time.Time `json:"updated_at" db:"updated_at"`
}

type UserRole struct {
	ID        uuid.UUID `json:"id" db:"id"`
	UserID    uuid.UUID `json:"user_id" db:"user_id"`
	Role      AppRole   `json:"role" db:"role"`
	CreatedAt time.Time `json:"created_at" db:"created_at"`
}

type Environment struct {
	ID          uuid.UUID  `json:"id" db:"id"`
	Name        string     `json:"name" db:"name"`
	Description *string    `json:"description" db:"description"`
	Color       string     `json:"color" db:"color"`
	CreatedBy   *uuid.UUID `json:"created_by" db:"created_by"`
	CreatedAt   time.Time  `json:"created_at" db:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at" db:"updated_at"`
}

type Database struct {
	ID               uuid.UUID  `json:"id" db:"id"`
	EnvironmentID    uuid.UUID  `json:"environment_id" db:"environment_id"`
	Name             string     `json:"name" db:"name"`
	DatabaseType     string     `json:"database_type" db:"database_type"`
	Host             string     `json:"host" db:"host"`
	Port             int        `json:"port" db:"port"`
	DatabaseName     string     `json:"database_name" db:"database_name"`
	FilePath         string     `json:"file_path" db:"file_path"`
	Username         string     `json:"username" db:"username"`
	Password         string     `json:"-" db:"password"`
	ConnectionString *string    `json:"connection_string" db:"connection_string"`
	SSLMode          string     `json:"ssl_mode" db:"ssl_mode"`
	IsActive         bool       `json:"is_active" db:"is_active"`
	CreatedBy        *uuid.UUID `json:"created_by" db:"created_by"`
	CreatedAt        time.Time  `json:"created_at" db:"created_at"`
	UpdatedAt        time.Time  `json:"updated_at" db:"updated_at"`
}

type Migration struct {
	ID                   uuid.UUID             `json:"id" db:"id"`
	Version              string                `json:"version" db:"version"`
	Name                 string                `json:"name" db:"name"`
	Description          *string               `json:"description" db:"description"`
	SQL                  string                `json:"sql" db:"sql"`
	DatabaseName         *string               `json:"database_name" db:"database_name"`
	AuthorID             uuid.UUID             `json:"author_id" db:"author_id"`
	CreatedAt            time.Time             `json:"created_at" db:"created_at"`
	UpdatedAt            time.Time             `json:"updated_at" db:"updated_at"`
	MigrationDeployments []MigrationDeployment `json:"migration_deployments,omitempty"`
}

type MigrationWithAuthor struct {
	Migration
	Author *User `json:"author,omitempty"`
}

type MigrationDeploymentStatus string

const (
	StatusPending  MigrationDeploymentStatus = "pending"
	StatusApproved MigrationDeploymentStatus = "approved"
	StatusApplied  MigrationDeploymentStatus = "applied"
	StatusFailed   MigrationDeploymentStatus = "failed"
	StatusRejected MigrationDeploymentStatus = "rejected"
)

func (s *MigrationDeploymentStatus) Scan(value interface{}) error {
	*s = MigrationDeploymentStatus(value.(string))
	return nil
}

func (s MigrationDeploymentStatus) Value() (driver.Value, error) {
	return string(s), nil
}

type MigrationDeployment struct {
	ID            uuid.UUID                 `json:"id" db:"id"`
	MigrationID   uuid.UUID                 `json:"migration_id" db:"migration_id"`
	EnvironmentID uuid.UUID                 `json:"environment_id" db:"environment_id"`
	DatabaseID    *uuid.UUID                `json:"database_id" db:"database_id"`
	Status        MigrationDeploymentStatus `json:"status" db:"status"`
	ApprovedBy    *uuid.UUID                `json:"approved_by" db:"approved_by"`
	ApprovedAt    *time.Time                `json:"approved_at" db:"approved_at"`
	AppliedBy     *uuid.UUID                `json:"applied_by" db:"applied_by"`
	AppliedAt     *time.Time                `json:"applied_at" db:"applied_at"`
	ExecutionTime *int                      `json:"execution_time" db:"execution_time"`
	ErrorMessage  *string                   `json:"error_message" db:"error_message"`
	CreatedAt     time.Time                 `json:"created_at" db:"created_at"`
	UpdatedAt     time.Time                 `json:"updated_at" db:"updated_at"`
}

type MigrationDeploymentWithEnvironment struct {
	MigrationDeployment
	Environment Environment `json:"environments"`
	Database    *Database   `json:"database,omitempty"`
}

type MigrationWithDeployment struct {
	Migration
	Deployments []MigrationDeploymentWithEnvironment `json:"deployment"`
}

type EnvironmentWithDatabases struct {
	Environment
	Databases []Database `json:"databases"`
}

type ActivityType string

const (
	ActivityLogin            ActivityType = "login"
	ActivityCreateMigration  ActivityType = "create_migration"
	ActivityChangeMigration  ActivityType = "change_migration"
	ActivityRemoveMigration  ActivityType = "remove_migration"
	ActivityApproveMigration ActivityType = "approve_migration"
	ActivityApplyMigration   ActivityType = "apply_migration"
	ActivityRejectMigration  ActivityType = "reject_migration"
)

type Activity struct {
	ID           uuid.UUID    `json:"id" db:"id"`
	UserID       uuid.UUID    `json:"user_id" db:"user_id"`
	ActionType   ActivityType `json:"action_type" db:"action_type"`
	ResourceType string       `json:"resource_type" db:"resource_type"`
	ResourceID   *string      `json:"resource_id" db:"resource_id"`
	Details      *string      `json:"details" db:"details"`
	IPAddress    *string      `json:"ip_address" db:"ip_address"`
	UserAgent    *string      `json:"user_agent" db:"user_agent"`
	CreatedAt    time.Time    `json:"created_at" db:"created_at"`
}

type ActivityWithUser struct {
	Activity
	User *User `json:"user,omitempty"`
}

type User struct {
	ID       uuid.UUID `json:"id"`
	Email    string    `json:"email"`
	Profile  *Profile  `json:"profile"`
	Roles    []AppRole `json:"roles"`
	GoogleID *string   `json:"google_id" db:"google_id"`
}

type SSOSettings struct {
	ID             uuid.UUID `json:"id" db:"id"`
	Provider       string    `json:"provider" db:"provider"`
	Enabled        bool      `json:"enabled" db:"enabled"`
	ClientID       *string   `json:"client_id" db:"client_id"`
	ClientSecret   *string   `json:"client_secret" db:"client_secret"`
	RedirectURI    *string   `json:"redirect_uri" db:"redirect_uri"`
	AllowedDomains *string   `json:"allowed_domains" db:"allowed_domains"`
	CreatedAt      time.Time `json:"created_at" db:"created_at"`
	UpdatedAt      time.Time `json:"updated_at" db:"updated_at"`
}

type SlackSettings struct {
	ID                uuid.UUID `json:"id" db:"id"`
	WebhookURL        *string   `json:"webhook_url" db:"webhook_url"`
	Enabled           bool      `json:"enabled" db:"enabled"`
	NotificationTypes *string   `json:"notification_types" db:"notification_types"` // JSON array of event types
	CreatedAt         time.Time `json:"created_at" db:"created_at"`
	UpdatedAt         time.Time `json:"updated_at" db:"updated_at"`
}

type UserSSOAccount struct {
	ID             uuid.UUID `json:"id" db:"id"`
	UserID         uuid.UUID `json:"user_id" db:"user_id"`
	Provider       string    `json:"provider" db:"provider"`
	ProviderUserID string    `json:"provider_user_id" db:"provider_user_id"`
	ProviderData   *string   `json:"provider_data" db:"provider_data"`
	CreatedAt      time.Time `json:"created_at" db:"created_at"`
}

type SQLValidationRuleGroup struct {
	ID           uuid.UUID `json:"id" db:"id"`
	Name         string    `json:"name" db:"name"`
	Scope        string    `json:"scope" db:"scope"`
	DatabaseType *string   `json:"database_type" db:"database_type"`
	Enabled      bool      `json:"enabled" db:"enabled"`
	SortOrder    int       `json:"sort_order" db:"sort_order"`
	CreatedAt    time.Time `json:"created_at" db:"created_at"`
	UpdatedAt    time.Time `json:"updated_at" db:"updated_at"`
}

type SQLValidationRule struct {
	ID        uuid.UUID       `json:"id" db:"id"`
	GroupID   uuid.UUID       `json:"group_id" db:"group_id"`
	Key       string          `json:"key" db:"key"`
	Enabled   bool            `json:"enabled" db:"enabled"`
	Severity  string          `json:"severity" db:"severity"`
	RuleType  string          `json:"rule_type" db:"rule_type"`
	Config    json.RawMessage `json:"config" db:"config"`
	Message   string          `json:"message" db:"message"`
	CreatedAt time.Time       `json:"created_at" db:"created_at"`
	UpdatedAt time.Time       `json:"updated_at" db:"updated_at"`
}

type SQLValidationRuleGroupWithRules struct {
	SQLValidationRuleGroup
	Rules []SQLValidationRule `json:"rules"`
}

type License struct {
	ID              uuid.UUID  `json:"id" db:"id"`
	LicenseKey      string     `json:"-" db:"license_key"`
	Plan            string     `json:"plan" db:"plan"`
	OrgName         *string    `json:"org_name" db:"org_name"`
	Seats           int        `json:"seats" db:"seats"`
	MaxEnvironments int        `json:"max_environments" db:"max_environments"`
	MaxDatabases    int        `json:"max_databases" db:"max_databases"`
	WorkspaceID     *string    `json:"workspace_id" db:"workspace_id"`
	Trialing        bool       `json:"trialing" db:"trialing"`
	IssuedAt        *time.Time `json:"issued_at" db:"issued_at"`
	ExpiresAt       *time.Time `json:"expires_at" db:"expires_at"`
	IsActive        bool       `json:"is_active" db:"is_active"`
	CreatedAt       time.Time  `json:"created_at" db:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at" db:"updated_at"`
}

type BrandingSettings struct {
	ID           uuid.UUID `json:"id" db:"id"`
	LogoURL      *string   `json:"logo_url" db:"logo_url"`
	AppName      string    `json:"app_name" db:"app_name"`
	PrimaryColor string    `json:"primary_color" db:"primary_color"`
	FaviconURL   *string   `json:"favicon_url" db:"favicon_url"`
	CreatedAt    time.Time `json:"created_at" db:"created_at"`
	UpdatedAt    time.Time `json:"updated_at" db:"updated_at"`
}

type SystemSetting struct {
	Key       string    `json:"key" db:"key"`
	Value     string    `json:"value" db:"value"`
	CreatedAt time.Time `json:"created_at" db:"created_at"`
	UpdatedAt time.Time `json:"updated_at" db:"updated_at"`
}
