package licensing

import (
	"context"
	"crypto/rsa"
	"embed"
	"encoding/json"
	"fmt"
	"io/fs"
	"log"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"gopkg.in/yaml.v3"
)

//go:embed all:keys
var keysFS embed.FS

//go:embed plan.yaml
var planConfigStr string

const (
	keyID    = "v1"
	issuer   = "cdbase"
	audience = "cdbase.license"
)

// planConfig represents the YAML plan configuration.
type planConfig struct {
	Plans []planEntry `yaml:"plans"`
}

type planEntry struct {
	Type       PlanType  `yaml:"type"`
	Features   []Feature `yaml:"features"`
	PlanLimits `yaml:",inline"`
}

// Subscription represents the current active subscription state.
type Subscription struct {
	Plan            PlanType   `json:"plan"`
	OrgName         string     `json:"org_name"`
	Seats           int        `json:"seats"`
	MaxEnvironments int        `json:"max_environments"`
	MaxDatabases    int        `json:"max_databases"`
	WorkspaceID     string     `json:"workspace_id"`
	Trialing        bool       `json:"trialing"`
	ExpiresAt       *time.Time `json:"expires_at"`
	Features        []Feature  `json:"features"`
}

// claims is the JWT claims structure for license keys.
type claims struct {
	Plan            string `json:"plan"`
	Seats           int    `json:"seat"`
	MaxEnvironments int    `json:"maxEnvironments"`
	MaxDatabases    int    `json:"maxDatabases"`
	OrgName         string `json:"orgName"`
	WorkspaceID     string `json:"workspaceId"`
	Trialing        bool   `json:"trialing"`
	jwt.RegisteredClaims
}

// LicenseService manages license validation and feature access control.
type LicenseService struct {
	pool          *pgxpool.Pool
	publicKey     *rsa.PublicKey
	featureMatrix map[PlanType]map[Feature]bool
	planLimits    map[PlanType]PlanLimits
	planFeatures  map[PlanType][]Feature

	mu        sync.RWMutex
	cachedSub *Subscription
	cacheTime time.Time
	cacheTTL  time.Duration
}

var defaultFreeSubscription *Subscription

func init() {
	var conf planConfig
	if err := yaml.Unmarshal([]byte(planConfigStr), &conf); err != nil {
		panic("failed to unmarshal plan.yaml: " + err.Error())
	}

	// Will be overridden per-service, but set a safe default.
	defaultFreeSubscription = &Subscription{
		Plan: PlanFree,
	}

	// Parse feature matrix from plan.yaml on init to validate config.
	for _, plan := range conf.Plans {
		if plan.Type == PlanFree {
			defaultFreeSubscription.MaxEnvironments = plan.MaxEnvironments
			defaultFreeSubscription.MaxDatabases = plan.MaxDatabases
			defaultFreeSubscription.Seats = plan.MaxSeats
			defaultFreeSubscription.Features = plan.Features
			break
		}
	}
}

// NewLicenseService creates a new license service.
func NewLicenseService(pool *pgxpool.Pool, mode string) (*LicenseService, error) {
	if mode == "" {
		mode = "dev"
	}

	pubKeyBytes, err := fs.ReadFile(keysFS, fmt.Sprintf("keys/%s.pub.pem", mode))
	if err != nil {
		return nil, fmt.Errorf("cannot read license public key for mode %s: %w", mode, err)
	}

	pubKey, err := jwt.ParseRSAPublicKeyFromPEM(pubKeyBytes)
	if err != nil {
		return nil, fmt.Errorf("failed to parse license public key: %w", err)
	}

	var conf planConfig
	if err := yaml.Unmarshal([]byte(planConfigStr), &conf); err != nil {
		return nil, fmt.Errorf("failed to parse plan.yaml: %w", err)
	}

	featureMatrix := make(map[PlanType]map[Feature]bool)
	limits := make(map[PlanType]PlanLimits)
	planFeatures := make(map[PlanType][]Feature)

	for _, plan := range conf.Plans {
		featureMatrix[plan.Type] = make(map[Feature]bool)
		for _, f := range plan.Features {
			featureMatrix[plan.Type][f] = true
		}
		limits[plan.Type] = plan.PlanLimits
		planFeatures[plan.Type] = plan.Features
	}

	return &LicenseService{
		pool:          pool,
		publicKey:     pubKey,
		featureMatrix: featureMatrix,
		planLimits:    limits,
		planFeatures:  planFeatures,
		cacheTTL:      1 * time.Minute,
	}, nil
}

// LoadSubscription loads the current subscription from cache or database.
func (s *LicenseService) LoadSubscription(ctx context.Context) *Subscription {
	s.mu.RLock()
	if s.cachedSub != nil && time.Since(s.cacheTime) < s.cacheTTL {
		sub := s.cachedSub
		s.mu.RUnlock()
		return sub
	}
	s.mu.RUnlock()

	s.mu.Lock()
	defer s.mu.Unlock()

	// Double-check after acquiring write lock.
	if s.cachedSub != nil && time.Since(s.cacheTime) < s.cacheTTL {
		return s.cachedSub
	}

	sub := s.loadSubscriptionFromDB(ctx)
	s.cachedSub = sub
	s.cacheTime = time.Now()
	return sub
}

func (s *LicenseService) loadSubscriptionFromDB(ctx context.Context) *Subscription {
	var licenseKey string
	err := s.pool.QueryRow(ctx,
		`SELECT license_key FROM licenses WHERE is_active = true ORDER BY created_at DESC LIMIT 1`,
	).Scan(&licenseKey)

	if err != nil {
		if err == pgx.ErrNoRows {
			return s.defaultSubscription()
		}
		log.Printf("failed to load license from database: %v", err)
		return s.defaultSubscription()
	}

	var workspaceID string
	err = s.pool.QueryRow(ctx,
		`SELECT value FROM system_settings WHERE key = 'workspace_id'`,
	).Scan(&workspaceID)
	if err != nil {
		log.Printf("failed to load workspace_id: %v", err)
	}

	sub, err := s.parseLicense(licenseKey, workspaceID)
	if err != nil {
		log.Printf("failed to parse license: %v", err)
		return s.defaultSubscription()
	}

	// Check expiration.
	if sub.ExpiresAt != nil && sub.ExpiresAt.Before(time.Now()) {
		expired := s.defaultSubscription()
		expired.ExpiresAt = sub.ExpiresAt
		return expired
	}

	return sub
}

func (s *LicenseService) defaultSubscription() *Subscription {
	limits := s.planLimits[PlanFree]
	return &Subscription{
		Plan:            PlanFree,
		MaxEnvironments: limits.MaxEnvironments,
		MaxDatabases:    limits.MaxDatabases,
		Seats:           limits.MaxSeats,
		Features:        s.planFeatures[PlanFree],
	}
}

// GetEffectivePlan returns the current effective plan.
func (s *LicenseService) GetEffectivePlan() PlanType {
	return s.LoadSubscription(context.Background()).Plan
}

// IsFeatureEnabled checks if a feature is available under the current plan.
func (s *LicenseService) IsFeatureEnabled(feature Feature) error {
	plan := s.GetEffectivePlan()
	features, ok := s.featureMatrix[plan]
	if !ok || !features[feature] {
		minPlan := s.MinimalPlanForFeature(feature)
		return fmt.Errorf("feature %s requires %s plan, current plan is %s", feature, minPlan, plan)
	}
	return nil
}

// MinimalPlanForFeature returns the lowest plan that includes the given feature.
func (s *LicenseService) MinimalPlanForFeature(feature Feature) PlanType {
	// Check plans from lowest to highest.
	planOrder := []PlanType{PlanFree, PlanPro, PlanEnterprise}
	for _, plan := range planOrder {
		if features, ok := s.featureMatrix[plan]; ok && features[feature] {
			return plan
		}
	}
	return PlanEnterprise
}

// GetLimits returns the resource limits for the current plan.
func (s *LicenseService) GetLimits() PlanLimits {
	sub := s.LoadSubscription(context.Background())

	// License-specific limits override plan defaults.
	limits := s.planLimits[sub.Plan]
	if sub.MaxEnvironments != 0 {
		limits.MaxEnvironments = sub.MaxEnvironments
	}
	if sub.MaxDatabases != 0 {
		limits.MaxDatabases = sub.MaxDatabases
	}
	if sub.Seats != 0 {
		limits.MaxSeats = sub.Seats
	}
	return limits
}

// CheckEnvironmentLimit checks if creating a new environment is allowed.
func (s *LicenseService) CheckEnvironmentLimit(ctx context.Context, currentCount int) error {
	limits := s.GetLimits()
	if limits.MaxEnvironments == Unlimited {
		return nil
	}
	if currentCount >= limits.MaxEnvironments {
		return fmt.Errorf("environment limit reached (%d/%d). Upgrade to Pro for unlimited environments",
			currentCount, limits.MaxEnvironments)
	}
	return nil
}

// CheckDatabaseLimit checks if creating a new database connection is allowed.
func (s *LicenseService) CheckDatabaseLimit(ctx context.Context, currentCount int) error {
	limits := s.GetLimits()
	if limits.MaxDatabases == Unlimited {
		return nil
	}
	if currentCount >= limits.MaxDatabases {
		return fmt.Errorf("database limit reached (%d/%d). Upgrade to Pro for unlimited databases",
			currentCount, limits.MaxDatabases)
	}
	return nil
}

// CheckSeatLimit checks if adding a new user is allowed.
func (s *LicenseService) CheckSeatLimit(ctx context.Context, currentCount int) error {
	limits := s.GetLimits()
	if limits.MaxSeats == Unlimited {
		return nil
	}
	if currentCount >= limits.MaxSeats {
		return fmt.Errorf("user limit reached (%d/%d). Upgrade to Pro for unlimited users",
			currentCount, limits.MaxSeats)
	}
	return nil
}

// StoreLicense validates and stores a license key.
func (s *LicenseService) StoreLicense(ctx context.Context, licenseKey string) (*Subscription, error) {
	// Load workspace ID.
	var workspaceID string
	err := s.pool.QueryRow(ctx,
		`SELECT value FROM system_settings WHERE key = 'workspace_id'`,
	).Scan(&workspaceID)
	if err != nil && err != pgx.ErrNoRows {
		return nil, fmt.Errorf("failed to load workspace_id: %w", err)
	}

	// Parse and validate the license.
	sub, err := s.parseLicense(licenseKey, workspaceID)
	if err != nil {
		return nil, fmt.Errorf("invalid license key: %w", err)
	}

	// Deactivate existing licenses.
	_, err = s.pool.Exec(ctx, `UPDATE licenses SET is_active = false, updated_at = NOW()`)
	if err != nil {
		return nil, fmt.Errorf("failed to deactivate existing licenses: %w", err)
	}

	// Store the new license.
	_, err = s.pool.Exec(ctx,
		`INSERT INTO licenses (license_key, plan, org_name, seats, max_environments, max_databases, workspace_id, trialing, issued_at, expires_at, is_active)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, true)`,
		licenseKey,
		string(sub.Plan),
		sub.OrgName,
		sub.Seats,
		sub.MaxEnvironments,
		sub.MaxDatabases,
		sub.WorkspaceID,
		sub.Trialing,
		time.Now(),
		sub.ExpiresAt,
	)
	if err != nil {
		return nil, fmt.Errorf("failed to store license: %w", err)
	}

	// Invalidate cache.
	s.mu.Lock()
	s.cachedSub = nil
	s.mu.Unlock()

	return sub, nil
}

// RemoveLicense deactivates the current license.
func (s *LicenseService) RemoveLicense(ctx context.Context) error {
	_, err := s.pool.Exec(ctx, `UPDATE licenses SET is_active = false, updated_at = NOW()`)
	if err != nil {
		return fmt.Errorf("failed to deactivate license: %w", err)
	}

	// Invalidate cache.
	s.mu.Lock()
	s.cachedSub = nil
	s.mu.Unlock()

	return nil
}

// GetWorkspaceID returns the workspace ID from system settings.
func (s *LicenseService) GetWorkspaceID(ctx context.Context) (string, error) {
	var workspaceID string
	err := s.pool.QueryRow(ctx,
		`SELECT value FROM system_settings WHERE key = 'workspace_id'`,
	).Scan(&workspaceID)
	if err != nil {
		return "", fmt.Errorf("failed to load workspace_id: %w", err)
	}
	return workspaceID, nil
}

// GetLicenseStatus returns the full license status for API responses.
func (s *LicenseService) GetLicenseStatus(ctx context.Context) (*LicenseStatusResponse, error) {
	sub := s.LoadSubscription(ctx)

	// Count current usage.
	var envCount, dbCount, userCount int
	_ = s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM environments`).Scan(&envCount)
	_ = s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM databases`).Scan(&dbCount)
	_ = s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM users WHERE is_active = true`).Scan(&userCount)

	limits := s.GetLimits()

	var trialDaysRemaining int
	if sub.Trialing && sub.ExpiresAt != nil {
		remaining := time.Until(*sub.ExpiresAt)
		if remaining > 0 {
			trialDaysRemaining = int(remaining.Hours() / 24)
		}
	}

	return &LicenseStatusResponse{
		Plan:                string(sub.Plan),
		OrgName:             sub.OrgName,
		Seats:               limits.MaxSeats,
		MaxEnvironments:     limits.MaxEnvironments,
		MaxDatabases:        limits.MaxDatabases,
		CurrentEnvironments: envCount,
		CurrentDatabases:    dbCount,
		CurrentUsers:        userCount,
		Trialing:            sub.Trialing,
		TrialDaysRemaining:  trialDaysRemaining,
		ExpiresAt:           sub.ExpiresAt,
		Features:            sub.Features,
	}, nil
}

// LicenseStatusResponse is the API response for license status.
type LicenseStatusResponse struct {
	Plan                string     `json:"plan"`
	OrgName             string     `json:"org_name"`
	Seats               int        `json:"seats"`
	MaxEnvironments     int        `json:"max_environments"`
	MaxDatabases        int        `json:"max_databases"`
	CurrentEnvironments int        `json:"current_environments"`
	CurrentDatabases    int        `json:"current_databases"`
	CurrentUsers        int        `json:"current_users"`
	Trialing            bool       `json:"trialing"`
	TrialDaysRemaining  int        `json:"trial_days_remaining"`
	ExpiresAt           *time.Time `json:"expires_at"`
	Features            []Feature  `json:"features"`
}

// parseLicense parses and validates a JWT license key.
func (s *LicenseService) parseLicense(license, workspaceID string) (*Subscription, error) {
	claim := &claims{}
	token, err := jwt.ParseWithClaims(license, claim, func(token *jwt.Token) (interface{}, error) {
		if _, ok := token.Method.(*jwt.SigningMethodRSA); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", token.Header["alg"])
		}

		kid, ok := token.Header["kid"].(string)
		if !ok || kid != keyID {
			return nil, fmt.Errorf("invalid key version '%v', expected %s", token.Header["kid"], keyID)
		}

		return s.publicKey, nil
	})
	if err != nil {
		return nil, fmt.Errorf("failed to parse license token: %w", err)
	}

	if !token.Valid {
		return nil, fmt.Errorf("invalid license token")
	}

	if claim.Issuer != issuer {
		return nil, fmt.Errorf("invalid issuer: expected %s, got %s", issuer, claim.Issuer)
	}

	validAudience := false
	for _, aud := range claim.Audience {
		if aud == audience {
			validAudience = true
			break
		}
	}
	if !validAudience {
		return nil, fmt.Errorf("invalid audience: expected %s", audience)
	}

	planType := PlanType(claim.Plan)
	if !ValidPlanTypes[planType] {
		return nil, fmt.Errorf("invalid plan type: %s", claim.Plan)
	}

	// Validate workspace ID for enterprise non-trial licenses.
	if claim.WorkspaceID != "" && planType == PlanEnterprise && !claim.Trialing {
		if workspaceID != claim.WorkspaceID {
			return nil, fmt.Errorf("workspace ID mismatch")
		}
	}

	var expiresAt *time.Time
	if claim.ExpiresAt != nil && !claim.ExpiresAt.IsZero() {
		t := claim.ExpiresAt.Time
		expiresAt = &t
	}

	// Get limits: prefer license-specific, fall back to plan defaults.
	limits := s.planLimits[planType]
	maxEnv := limits.MaxEnvironments
	if claim.MaxEnvironments != 0 {
		maxEnv = claim.MaxEnvironments
	}
	maxDB := limits.MaxDatabases
	if claim.MaxDatabases != 0 {
		maxDB = claim.MaxDatabases
	}
	seats := limits.MaxSeats
	if claim.Seats != 0 {
		seats = claim.Seats
	}

	return &Subscription{
		Plan:            planType,
		OrgName:         claim.OrgName,
		Seats:           seats,
		MaxEnvironments: maxEnv,
		MaxDatabases:    maxDB,
		WorkspaceID:     claim.WorkspaceID,
		Trialing:        claim.Trialing,
		ExpiresAt:       expiresAt,
		Features:        s.planFeatures[planType],
	}, nil
}

// GenerateLicenseKey creates a signed JWT license key (used by the licensing server, not the app).
// This is provided as a utility and requires the RSA private key.
func GenerateLicenseKey(privateKey *rsa.PrivateKey, sub *Subscription) (string, error) {
	now := time.Now()
	c := claims{
		Plan:            string(sub.Plan),
		Seats:           sub.Seats,
		MaxEnvironments: sub.MaxEnvironments,
		MaxDatabases:    sub.MaxDatabases,
		OrgName:         sub.OrgName,
		WorkspaceID:     sub.WorkspaceID,
		Trialing:        sub.Trialing,
		RegisteredClaims: jwt.RegisteredClaims{
			Issuer:   issuer,
			Audience: jwt.ClaimStrings{audience},
			IssuedAt: jwt.NewNumericDate(now),
		},
	}

	if sub.ExpiresAt != nil {
		c.ExpiresAt = jwt.NewNumericDate(*sub.ExpiresAt)
	}

	token := jwt.NewWithClaims(jwt.SigningMethodRS256, c)
	token.Header["kid"] = keyID

	signedString, err := token.SignedString(privateKey)
	if err != nil {
		return "", fmt.Errorf("failed to sign license token: %w", err)
	}

	return signedString, nil
}

// MarshalJSON implements custom JSON marshaling for Feature.
func (f Feature) MarshalJSON() ([]byte, error) {
	return json.Marshal(string(f))
}
