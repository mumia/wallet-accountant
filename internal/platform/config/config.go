// Package config reads the application's configuration. Configuration comes
// only from environment variables; telemetry exporters are configured with the
// standard OTEL_* variables, which the OpenTelemetry SDK reads itself.
package config

import (
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"
)

// Secret is a value that is never printed, logged or encoded: every way of
// formatting it gives a placeholder. Convert it to a string to use it.
type Secret string

const redacted = "[redacted]"

// String implements fmt.Stringer.
func (Secret) String() string { return redacted }

// GoString implements fmt.GoStringer.
func (Secret) GoString() string { return redacted }

// MarshalText implements encoding.TextMarshaler, which slog and
// encoding/json use.
func (Secret) MarshalText() ([]byte, error) { return []byte(redacted), nil }

// Config is the application's configuration.
type Config struct {
	// HTTPAddr is the address the api run mode listens on (WA_HTTP_ADDR).
	HTTPAddr string
	// DatabaseURL is the PostgreSQL connection string of wa_app
	// (WA_DATABASE_URL).
	DatabaseURL string
	// ReaderDatabaseURL is the connection string of wa_event_store_reader
	// (WA_READER_DATABASE_URL), which the worker, all and rebuild run modes
	// need.
	ReaderDatabaseURL string
	// OwnerDatabaseURL is the connection string of wa_owner
	// (WA_OWNER_DATABASE_URL), which only the migrate run mode needs.
	OwnerDatabaseURL string
	// OIDCIssuer is the OpenID Connect issuer whose tokens are accepted
	// (WA_OIDC_ISSUER).
	OIDCIssuer string
	// OIDCAudience is the audience (client ID) tokens must be issued for
	// (WA_OIDC_AUDIENCE).
	OIDCAudience string
	// IDPProvisioningToken is the token that creates identities at the
	// OpenID Connect provider (WA_IDP_PROVISIONING_TOKEN, ADR-0031).
	IDPProvisioningToken Secret
	// IDPUsersOrgID is the provider's organisation they are created in
	// (WA_IDP_USERS_ORG_ID).
	IDPUsersOrgID string
	// IDPAPIURL is the provider's API (WA_IDP_API_URL), by default the
	// OIDC issuer. It must be the public address, which the emailed links
	// are built from.
	IDPAPIURL string
	// ShutdownTimeout bounds a graceful shutdown (WA_SHUTDOWN_TIMEOUT).
	ShutdownTimeout time.Duration
}

// IdentityProvisioning reports whether the app can create identities at the
// OpenID Connect provider: both the token and the organisation are set.
func (c Config) IdentityProvisioning() bool {
	return c.IDPProvisioningToken != "" && c.IDPUsersOrgID != ""
}

const (
	defaultHTTPAddr        = ":8080"
	defaultShutdownTimeout = 10 * time.Second
)

// ErrMissing is wrapped by FromEnv for every required variable that is unset.
var ErrMissing = errors.New("required environment variable is not set")

// ErrNotURL is wrapped by FromEnv for an address that is not an http or
// https URL.
var ErrNotURL = errors.New("not an http or https URL")

// FromEnv reads the configuration through getenv, normally os.Getenv.
func FromEnv(getenv func(string) string) (Config, error) {
	cfg := Config{
		HTTPAddr:          getenv("WA_HTTP_ADDR"),
		DatabaseURL:       getenv("WA_DATABASE_URL"),
		ReaderDatabaseURL: getenv("WA_READER_DATABASE_URL"),
		OwnerDatabaseURL:  getenv("WA_OWNER_DATABASE_URL"),
		OIDCIssuer:        getenv("WA_OIDC_ISSUER"),
		OIDCAudience:      getenv("WA_OIDC_AUDIENCE"),
		// A token read from a file often ends in a newline, which no HTTP
		// header can hold.
		IDPProvisioningToken: Secret(strings.TrimSpace(getenv("WA_IDP_PROVISIONING_TOKEN"))),
		IDPUsersOrgID:        getenv("WA_IDP_USERS_ORG_ID"),
		IDPAPIURL:            getenv("WA_IDP_API_URL"),
		ShutdownTimeout:      defaultShutdownTimeout,
	}
	if cfg.HTTPAddr == "" {
		cfg.HTTPAddr = defaultHTTPAddr
	}

	if cfg.IDPAPIURL == "" {
		cfg.IDPAPIURL = cfg.OIDCIssuer
	} else if u, err := url.Parse(cfg.IDPAPIURL); err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return Config{}, fmt.Errorf("WA_IDP_API_URL: %w", ErrNotURL)
	}

	if raw := getenv("WA_SHUTDOWN_TIMEOUT"); raw != "" {
		d, err := time.ParseDuration(raw)
		if err != nil {
			return Config{}, fmt.Errorf("WA_SHUTDOWN_TIMEOUT: %w", err)
		}

		cfg.ShutdownTimeout = d
	}

	var errs []error

	for _, v := range []struct{ name, value string }{
		{"WA_DATABASE_URL", cfg.DatabaseURL},
		{"WA_OIDC_ISSUER", cfg.OIDCIssuer},
		{"WA_OIDC_AUDIENCE", cfg.OIDCAudience},
	} {
		if v.value == "" {
			errs = append(errs, fmt.Errorf("%s: %w", v.name, ErrMissing))
		}
	}

	return cfg, errors.Join(errs...)
}
