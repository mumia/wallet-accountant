package config_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/mumia/wallet-accountant/internal/platform/config"
)

func env(vars map[string]string) func(string) string {
	return func(k string) string { return vars[k] }
}

func TestFromEnvReadsEveryVariable(t *testing.T) {
	t.Parallel()

	cfg, err := config.FromEnv(env(map[string]string{
		"WA_HTTP_ADDR":              ":9090",
		"WA_DATABASE_URL":           "postgres://wa_app@db/wallet_accountant",
		"WA_READER_DATABASE_URL":    "postgres://wa_event_store_reader@db/wallet_accountant",
		"WA_OWNER_DATABASE_URL":     "postgres://wa_owner@db/wallet_accountant",
		"WA_OIDC_ISSUER":            "http://localhost:8081",
		"WA_OIDC_AUDIENCE":          "wallet-accountant",
		"WA_SHUTDOWN_TIMEOUT":       "3s",
		"WA_IDP_PROVISIONING_TOKEN": "pat\n",
		"WA_IDP_USERS_ORG_ID":       "users-org",
		"WA_IDP_API_URL":            "https://idp.example.org",
	}))
	if err != nil {
		t.Fatal(err)
	}

	want := config.Config{
		HTTPAddr:             ":9090",
		DatabaseURL:          "postgres://wa_app@db/wallet_accountant",
		ReaderDatabaseURL:    "postgres://wa_event_store_reader@db/wallet_accountant",
		OwnerDatabaseURL:     "postgres://wa_owner@db/wallet_accountant",
		OIDCIssuer:           "http://localhost:8081",
		OIDCAudience:         "wallet-accountant",
		ShutdownTimeout:      3 * time.Second,
		IDPProvisioningToken: "pat",
		IDPUsersOrgID:        "users-org",
		IDPAPIURL:            "https://idp.example.org",
	}
	if cfg != want {
		t.Fatalf("config = %+v, want %+v", cfg, want)
	}
}

func TestFromEnvDefaultsTheOptionalVariables(t *testing.T) {
	t.Parallel()

	cfg, err := config.FromEnv(env(map[string]string{
		"WA_DATABASE_URL":  "postgres://db",
		"WA_OIDC_ISSUER":   "http://idp",
		"WA_OIDC_AUDIENCE": "aud",
	}))
	if err != nil {
		t.Fatal(err)
	}

	if cfg.HTTPAddr != ":8080" || cfg.ShutdownTimeout != 10*time.Second {
		t.Fatalf("config = %+v", cfg)
	}

	if cfg.IDPAPIURL != "http://idp" {
		t.Errorf("IDPAPIURL = %q, want the issuer", cfg.IDPAPIURL)
	}
}

func TestIdentityProvisioningNeedsTheTokenAndTheOrg(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		token, org string
		want       bool
	}{{"", "", false}, {"pat", "", false}, {"\n", "org", false}, {"", "org", false}, {"pat", "org", true}} {
		cfg, err := config.FromEnv(env(map[string]string{
			"WA_DATABASE_URL": "postgres://db", "WA_OIDC_ISSUER": "http://idp", "WA_OIDC_AUDIENCE": "aud",
			"WA_IDP_PROVISIONING_TOKEN": tc.token, "WA_IDP_USERS_ORG_ID": tc.org,
		}))
		if err != nil {
			t.Fatal(err)
		}

		if got := cfg.IdentityProvisioning(); got != tc.want {
			t.Errorf("token %q, org %q: IdentityProvisioning = %t, want %t", tc.token, tc.org, got, tc.want)
		}
	}
}

func TestFromEnvRefusesAnAPIURLThatIsNone(t *testing.T) {
	t.Parallel()

	for _, raw := range []string{"auth.example.org", "ftp://auth.example.org", "https://", "auth:8080"} {
		if _, err := config.FromEnv(env(map[string]string{"WA_IDP_API_URL": raw})); !errors.Is(err, config.ErrNotURL) {
			t.Errorf("WA_IDP_API_URL=%q: err = %v, want ErrNotURL", raw, err)
		}
	}
}

func TestSecretIsNeverWrittenOut(t *testing.T) {
	t.Parallel()

	cfg := config.Config{IDPProvisioningToken: "hunter2"}

	encoded, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}

	var logged bytes.Buffer

	slog.New(slog.NewJSONHandler(&logged, nil)).Info("config", "config", cfg, "token", cfg.IDPProvisioningToken)
	slog.New(slog.NewTextHandler(&logged, nil)).Info("config", "config", cfg, "token", cfg.IDPProvisioningToken)

	for _, out := range []string{
		fmt.Sprintf("%v %+v %#v %s %q", cfg, cfg, cfg, cfg.IDPProvisioningToken, cfg.IDPProvisioningToken),
		string(encoded), logged.String(),
	} {
		if strings.Contains(out, "hunter2") {
			t.Errorf("the secret is in %s", out)
		}
	}
}

func TestFromEnvNamesEveryMissingVariable(t *testing.T) {
	t.Parallel()

	_, err := config.FromEnv(env(nil))
	if !errors.Is(err, config.ErrMissing) {
		t.Fatalf("err = %v, want ErrMissing", err)
	}

	for _, name := range []string{"WA_DATABASE_URL", "WA_OIDC_ISSUER", "WA_OIDC_AUDIENCE"} {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("error %q does not name %s", err, name)
		}
	}
}
