package licensing

import (
	"crypto/rand"
	"crypto/rsa"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"gopkg.in/yaml.v3"
)

func TestPlanYAMLParsing(t *testing.T) {
	// plan.yaml is parsed at init time. If we get here, parsing succeeded.
	if defaultFreeSubscription == nil {
		t.Fatal("defaultFreeSubscription should not be nil after init")
	}

	if defaultFreeSubscription.Plan != PlanFree {
		t.Errorf("expected plan FREE, got %s", defaultFreeSubscription.Plan)
	}

	if defaultFreeSubscription.MaxEnvironments != 3 {
		t.Errorf("expected maxEnvironments 3, got %d", defaultFreeSubscription.MaxEnvironments)
	}

	if defaultFreeSubscription.MaxDatabases != 3 {
		t.Errorf("expected maxDatabases 3, got %d", defaultFreeSubscription.MaxDatabases)
	}

	if defaultFreeSubscription.Seats != 5 {
		t.Errorf("expected seats 5, got %d", defaultFreeSubscription.Seats)
	}
}

func TestFeatureMatrix(t *testing.T) {
	service := newTestService(t)

	tests := []struct {
		name    string
		plan    PlanType
		feature Feature
		enabled bool
	}{
		{"free has basic migrations", PlanFree, FeatureBasicMigrations, true},
		{"free has postgresql", PlanFree, FeaturePostgreSQL, true},
		{"free lacks sql validation", PlanFree, FeatureSQLValidation, false},
		{"free lacks mysql", PlanFree, FeatureMySQL, false},
		{"free lacks activity log", PlanFree, FeatureActivityLog, false},
		{"pro has sql validation", PlanPro, FeatureSQLValidation, true},
		{"pro has mysql", PlanPro, FeatureMySQL, true},
		{"pro has activity log", PlanPro, FeatureActivityLog, true},
		{"pro lacks custom branding", PlanPro, FeatureCustomBranding, false},
		{"enterprise has custom branding", PlanEnterprise, FeatureCustomBranding, true},
		{"enterprise has api access", PlanEnterprise, FeatureAPIAccess, true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			features, ok := service.featureMatrix[tc.plan]
			if !ok {
				t.Fatalf("plan %s not found in feature matrix", tc.plan)
			}
			if features[tc.feature] != tc.enabled {
				t.Errorf("feature %s for plan %s: expected %v, got %v", tc.feature, tc.plan, tc.enabled, features[tc.feature])
			}
		})
	}
}

func TestMinimalPlanForFeature(t *testing.T) {
	service := newTestService(t)

	tests := []struct {
		feature  Feature
		expected PlanType
	}{
		{FeatureBasicMigrations, PlanFree},
		{FeaturePostgreSQL, PlanFree},
		{FeatureSQLValidation, PlanPro},
		{FeatureMySQL, PlanPro},
		{FeatureActivityLog, PlanPro},
		{FeatureCustomBranding, PlanEnterprise},
		{FeatureAPIAccess, PlanEnterprise},
	}

	for _, tc := range tests {
		t.Run(string(tc.feature), func(t *testing.T) {
			result := service.MinimalPlanForFeature(tc.feature)
			if result != tc.expected {
				t.Errorf("expected %s, got %s", tc.expected, result)
			}
		})
	}
}

func TestParseLicense(t *testing.T) {
	privateKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal("failed to generate test RSA key:", err)
	}

	service := newTestServiceWithKey(t, &privateKey.PublicKey)

	t.Run("valid pro license", func(t *testing.T) {
		expires := time.Now().Add(30 * 24 * time.Hour)
		token := createTestToken(t, privateKey, &claims{
			Plan:    "PRO",
			Seats:   10,
			OrgName: "Test Corp",
			RegisteredClaims: jwt.RegisteredClaims{
				Issuer:    issuer,
				Audience:  jwt.ClaimStrings{audience},
				ExpiresAt: jwt.NewNumericDate(expires),
				IssuedAt:  jwt.NewNumericDate(time.Now()),
			},
		})

		sub, err := service.parseLicense(token, "")
		if err != nil {
			t.Fatal("unexpected error:", err)
		}

		if sub.Plan != PlanPro {
			t.Errorf("expected PRO, got %s", sub.Plan)
		}
		if sub.OrgName != "Test Corp" {
			t.Errorf("expected 'Test Corp', got %s", sub.OrgName)
		}
		if sub.Seats != 10 {
			t.Errorf("expected 10 seats, got %d", sub.Seats)
		}
	})

	t.Run("invalid issuer", func(t *testing.T) {
		token := createTestToken(t, privateKey, &claims{
			Plan: "PRO",
			RegisteredClaims: jwt.RegisteredClaims{
				Issuer:    "wrong-issuer",
				Audience:  jwt.ClaimStrings{audience},
				ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
				IssuedAt:  jwt.NewNumericDate(time.Now()),
			},
		})

		_, err := service.parseLicense(token, "")
		if err == nil {
			t.Fatal("expected error for invalid issuer")
		}
	})

	t.Run("invalid audience", func(t *testing.T) {
		token := createTestToken(t, privateKey, &claims{
			Plan: "PRO",
			RegisteredClaims: jwt.RegisteredClaims{
				Issuer:    issuer,
				Audience:  jwt.ClaimStrings{"wrong.audience"},
				ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
				IssuedAt:  jwt.NewNumericDate(time.Now()),
			},
		})

		_, err := service.parseLicense(token, "")
		if err == nil {
			t.Fatal("expected error for invalid audience")
		}
	})

	t.Run("invalid plan type", func(t *testing.T) {
		token := createTestToken(t, privateKey, &claims{
			Plan: "INVALID",
			RegisteredClaims: jwt.RegisteredClaims{
				Issuer:    issuer,
				Audience:  jwt.ClaimStrings{audience},
				ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
				IssuedAt:  jwt.NewNumericDate(time.Now()),
			},
		})

		_, err := service.parseLicense(token, "")
		if err == nil {
			t.Fatal("expected error for invalid plan type")
		}
	})

	t.Run("enterprise workspace id mismatch", func(t *testing.T) {
		token := createTestToken(t, privateKey, &claims{
			Plan:        "ENTERPRISE",
			WorkspaceID: "ws-123",
			RegisteredClaims: jwt.RegisteredClaims{
				Issuer:    issuer,
				Audience:  jwt.ClaimStrings{audience},
				ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
				IssuedAt:  jwt.NewNumericDate(time.Now()),
			},
		})

		_, err := service.parseLicense(token, "ws-456")
		if err == nil {
			t.Fatal("expected error for workspace ID mismatch")
		}
	})

	t.Run("enterprise workspace id matches", func(t *testing.T) {
		token := createTestToken(t, privateKey, &claims{
			Plan:        "ENTERPRISE",
			WorkspaceID: "ws-123",
			RegisteredClaims: jwt.RegisteredClaims{
				Issuer:    issuer,
				Audience:  jwt.ClaimStrings{audience},
				ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
				IssuedAt:  jwt.NewNumericDate(time.Now()),
			},
		})

		sub, err := service.parseLicense(token, "ws-123")
		if err != nil {
			t.Fatal("unexpected error:", err)
		}
		if sub.Plan != PlanEnterprise {
			t.Errorf("expected ENTERPRISE, got %s", sub.Plan)
		}
	})

	t.Run("trial enterprise skips workspace check", func(t *testing.T) {
		token := createTestToken(t, privateKey, &claims{
			Plan:        "ENTERPRISE",
			WorkspaceID: "ws-123",
			Trialing:    true,
			RegisteredClaims: jwt.RegisteredClaims{
				Issuer:    issuer,
				Audience:  jwt.ClaimStrings{audience},
				ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
				IssuedAt:  jwt.NewNumericDate(time.Now()),
			},
		})

		sub, err := service.parseLicense(token, "ws-456")
		if err != nil {
			t.Fatal("unexpected error:", err)
		}
		if !sub.Trialing {
			t.Error("expected trialing to be true")
		}
	})
}

func TestGenerateLicenseKey(t *testing.T) {
	privateKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal("failed to generate RSA key:", err)
	}

	service := newTestServiceWithKey(t, &privateKey.PublicKey)

	expires := time.Now().Add(30 * 24 * time.Hour)
	sub := &Subscription{
		Plan:            PlanPro,
		Seats:           25,
		MaxEnvironments: Unlimited,
		MaxDatabases:    Unlimited,
		OrgName:         "Test Corp",
		WorkspaceID:     "ws-test",
		ExpiresAt:       &expires,
	}

	token, err := GenerateLicenseKey(privateKey, sub)
	if err != nil {
		t.Fatal("failed to generate license key:", err)
	}

	// Verify the generated key can be parsed.
	parsed, err := service.parseLicense(token, "")
	if err != nil {
		t.Fatal("failed to parse generated key:", err)
	}

	if parsed.Plan != PlanPro {
		t.Errorf("expected PRO, got %s", parsed.Plan)
	}
	if parsed.OrgName != "Test Corp" {
		t.Errorf("expected 'Test Corp', got %s", parsed.OrgName)
	}
	if parsed.Seats != 25 {
		t.Errorf("expected 25 seats, got %d", parsed.Seats)
	}
}

func TestLimits(t *testing.T) {
	service := newTestService(t)

	t.Run("free plan limits", func(t *testing.T) {
		limits := service.planLimits[PlanFree]
		if limits.MaxEnvironments != 3 {
			t.Errorf("expected 3, got %d", limits.MaxEnvironments)
		}
		if limits.MaxDatabases != 3 {
			t.Errorf("expected 3, got %d", limits.MaxDatabases)
		}
		if limits.MaxSeats != 5 {
			t.Errorf("expected 5, got %d", limits.MaxSeats)
		}
	})

	t.Run("pro plan unlimited", func(t *testing.T) {
		limits := service.planLimits[PlanPro]
		if limits.MaxEnvironments != Unlimited {
			t.Errorf("expected %d, got %d", Unlimited, limits.MaxEnvironments)
		}
		if limits.MaxDatabases != Unlimited {
			t.Errorf("expected %d, got %d", Unlimited, limits.MaxDatabases)
		}
	})
}

// --- helpers ---

func newTestService(t *testing.T) *LicenseService {
	t.Helper()
	privateKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	return newTestServiceWithKey(t, &privateKey.PublicKey)
}

func newTestServiceWithKey(t *testing.T, pubKey *rsa.PublicKey) *LicenseService {
	t.Helper()

	var conf planConfig
	if err := yaml.Unmarshal([]byte(planConfigStr), &conf); err != nil {
		t.Fatal("failed to parse plan.yaml:", err)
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
		publicKey:     pubKey,
		featureMatrix: featureMatrix,
		planLimits:    limits,
		planFeatures:  planFeatures,
		cacheTTL:      1 * time.Minute,
	}
}

func createTestToken(t *testing.T, key *rsa.PrivateKey, c *claims) string {
	t.Helper()
	token := jwt.NewWithClaims(jwt.SigningMethodRS256, c)
	token.Header["kid"] = keyID
	s, err := token.SignedString(key)
	if err != nil {
		t.Fatal("failed to sign test token:", err)
	}
	return s
}
