// Package wiring is the composition root: it builds the bounded contexts,
// their adapters and the platform, and runs the binary in one of its run
// modes (ADR-0009).
package wiring

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/google/uuid"
	"golang.org/x/sync/errgroup"

	householdshttp "github.com/mumia/wallet-accountant/internal/households/adapters/http"
	"github.com/mumia/wallet-accountant/internal/households/adapters/idp"
	householdsapp "github.com/mumia/wallet-accountant/internal/households/app"
	ingestionhttp "github.com/mumia/wallet-accountant/internal/ingestion/adapters/http"
	ledgerhttp "github.com/mumia/wallet-accountant/internal/ledger/adapters/http"
	planninghttp "github.com/mumia/wallet-accountant/internal/planning/adapters/http"
	"github.com/mumia/wallet-accountant/internal/platform/authn"
	"github.com/mumia/wallet-accountant/internal/platform/authn/oidc"
	"github.com/mumia/wallet-accountant/internal/platform/config"
	"github.com/mumia/wallet-accountant/internal/platform/database"
	"github.com/mumia/wallet-accountant/internal/platform/database/migrations"
	"github.com/mumia/wallet-accountant/internal/platform/eventstore"
	"github.com/mumia/wallet-accountant/internal/platform/forwarding"
	"github.com/mumia/wallet-accountant/internal/platform/httpapi"
	"github.com/mumia/wallet-accountant/internal/platform/periodic"
	"github.com/mumia/wallet-accountant/internal/platform/telemetry"
)

// Mode is a run mode of the binary (ADR-0009).
type Mode string

// The run modes.
const (
	ModeAPI       Mode = "api"
	ModeWorker    Mode = "worker"
	ModeAll       Mode = "all"
	ModeMigrate   Mode = "migrate"
	ModeRebuild   Mode = "rebuild"
	ModeBootstrap Mode = "bootstrap"
	ModeRealms    Mode = "realms"
)

// Modes lists every run mode.
var Modes = []Mode{ModeAPI, ModeWorker, ModeAll, ModeMigrate, ModeRebuild, ModeBootstrap, ModeRealms}

var (
	// ErrUnknownMode is returned by ParseMode for a name that is not a run mode.
	ErrUnknownMode = errors.New("unknown run mode")
	// ErrMissingDatabaseURL is returned when a run mode needs a connection
	// string that is not configured.
	ErrMissingDatabaseURL = errors.New("database URL is not configured")
)

// ParseMode returns the run mode called name.
func ParseMode(name string) (Mode, error) {
	m := Mode(name)
	if !slices.Contains(Modes, m) {
		return "", fmt.Errorf("%w %q (want one of %v)", ErrUnknownMode, name, Modes)
	}

	return m, nil
}

// Options replaces parts of the application, for tests.
type Options struct {
	// Authenticator replaces the OpenID Connect adapter.
	Authenticator authn.Authenticator
	// IdentityProvisioner replaces creating identities at the OpenID
	// Connect provider (ADR-0031), which is otherwise Zitadel's when the
	// configuration has a token and a users org, and off when not.
	IdentityProvisioner householdsapp.IdentityProvisioner
	// Listener replaces listening on cfg.HTTPAddr.
	Listener net.Listener
	// PollInterval replaces how often the worker looks for new events when
	// none is pending (default 1s).
	PollInterval time.Duration
	// Stdout replaces os.Stdout, where the bootstrap run mode prints the
	// Realm and its Invitation code, and the realms run mode the Realms.
	Stdout io.Writer
	// Args are the command-line arguments after the run mode. Only
	// bootstrap takes any: --realm <id>.
	Args []string
	// Now replaces time.Now as the clock the API's and the worker's sweeps'
	// transactions read, such as whether a month has ended (ADR-0024) or an
	// Occurrence is Overdue.
	Now func() time.Time
	// SweepInterval replaces how often the worker runs its sweeps, such as
	// planning.missing-payments, after running them at start (default 1h,
	// ADR-0029). A negative interval turns them off, for tests that sweep
	// when they choose.
	SweepInterval time.Duration
}

// ErrUnexpectedArguments is returned for arguments to a run mode that takes
// none.
var ErrUnexpectedArguments = errors.New("unexpected arguments")

// Run runs the binary in mode until ctx is cancelled or the mode finishes.
func Run(ctx context.Context, mode Mode, cfg config.Config, tel *telemetry.Telemetry, opts Options) error {
	if mode != ModeBootstrap && len(opts.Args) > 0 {
		return fmt.Errorf("%w for run mode %s: %v", ErrUnexpectedArguments, mode, opts.Args)
	}

	// Once for both halves of the all run mode.
	if opts.IdentityProvisioner == nil && slices.Contains([]Mode{ModeAPI, ModeWorker, ModeAll}, mode) {
		opts.IdentityProvisioner = newIdentityProvisioner(ctx, cfg, tel)
	}

	switch mode {
	case ModeAPI:
		return runAPI(ctx, cfg, tel, opts)
	case ModeWorker:
		return runWorker(ctx, cfg, tel, opts)
	case ModeAll:
		g, ctx := errgroup.WithContext(ctx)
		g.Go(func() error { return runAPI(ctx, cfg, tel, opts) })
		g.Go(func() error { return runWorker(ctx, cfg, tel, opts) })

		return g.Wait() //nolint:wrapcheck // the run modes' errors are already wrapped
	case ModeMigrate:
		return runMigrate(ctx, cfg, tel)
	case ModeRebuild:
		return runRebuild(ctx, cfg, tel)
	case ModeBootstrap:
		return runBootstrap(ctx, cfg, tel, opts)
	case ModeRealms:
		return runRealms(ctx, cfg, opts)
	default:
		return fmt.Errorf("%w %q", ErrUnknownMode, mode)
	}
}

func runAPI(ctx context.Context, cfg config.Config, tel *telemetry.Telemetry, opts Options) error {
	pool, err := database.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		if ctx.Err() != nil {
			return nil // stopped while starting
		}

		return err //nolint:wrapcheck // already wrapped by database
	}
	defer pool.Close()

	auth := opts.Authenticator
	if auth == nil {
		auth = oidc.New(cfg.OIDCIssuer, cfg.OIDCAudience)
	}

	now := opts.Now
	if now == nil {
		now = time.Now
	}

	contexts := NewContexts(pool, now)

	handler, err := httpapi.NewHandler(apiHandler{
		Handler:             householdshttp.NewHandler(contexts.Users, contexts.Households, contexts.Realms),
		NotificationHandler: householdshttp.NewNotificationHandler(contexts.Notifications),
		InvitationHandler:   householdshttp.NewInvitationHandler(contexts.Invitations),
		InvitationAccountHandler: householdshttp.NewInvitationAccountHandler(
			NewInvitationAccounts(pool, opts.IdentityProvisioner, cfg.OIDCIssuer, now), tel.Logger),
		ledgerHandler:      ledgerhttp.NewHandler(contexts.Categories),
		AccountHandler:     ledgerhttp.NewAccountHandler(contexts.Accounts),
		ConnectionHandler:  ingestionhttp.NewConnectionHandler(contexts.Connections),
		RuleHandler:        ingestionhttp.NewRuleHandler(contexts.Rules, contexts.RuleApplications),
		TransactionHandler: ledgerhttp.NewTransactionHandler(contexts.Transactions),
		MonthHandler:       ledgerhttp.NewMonthHandler(contexts.Months),
		StatementImportHandler: ingestionhttp.NewStatementImportHandler(contexts.StatementImports,
			contexts.ImportedTransactions),
		BudgetHandler:    planninghttp.NewBudgetHandler(contexts.Budgets),
		ScheduledHandler: planninghttp.NewScheduledHandler(contexts.ScheduledTransactions),
		ForecastHandler:  planninghttp.NewForecastHandler(contexts.Forecasts),
		Errors:           httpapi.Errors{Logger: tel.Logger},
	}, auth, pool, tel)
	if err != nil {
		return err //nolint:wrapcheck // already wrapped by httpapi
	}

	ln := opts.Listener
	if ln == nil {
		ln, err = (&net.ListenConfig{}).Listen(ctx, "tcp", cfg.HTTPAddr)
		if err != nil {
			return fmt.Errorf("listen on %s: %w", cfg.HTTPAddr, err)
		}
	}

	srv := &http.Server{
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return context.WithoutCancel(ctx) },
	}

	served := make(chan error, 1)

	go func() { served <- srv.Serve(ln) }()

	tel.Logger.InfoContext(ctx, "api listening", "address", ln.Addr().String())

	select {
	case err := <-served:
		return fmt.Errorf("http server: %w", err)
	case <-ctx.Done():
	}

	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cfg.ShutdownTimeout)
	defer cancel()

	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("http shutdown: %w", err)
	}

	tel.Logger.InfoContext(ctx, "api stopped")

	return nil
}

// newIdentityProvisioner returns Zitadel's provisioner when it is configured,
// and the disabled one when not.
func newIdentityProvisioner(ctx context.Context, cfg config.Config, tel *telemetry.Telemetry) householdsapp.IdentityProvisioner {
	if cfg.IdentityProvisioning() {
		tel.Logger.InfoContext(ctx, "identity provisioning on", "api_url", cfg.IDPAPIURL, "users_org_id", cfg.IDPUsersOrgID)

		return idp.NewZitadel(cfg.IDPAPIURL, string(cfg.IDPProvisioningToken), cfg.IDPUsersOrgID)
	}

	if cfg.IDPProvisioningToken != "" || cfg.IDPUsersOrgID != "" {
		tel.Logger.WarnContext(ctx,
			"identity provisioning off: it needs both WA_IDP_PROVISIONING_TOKEN and WA_IDP_USERS_ORG_ID")
	}

	return idp.Disabled{}
}

// runWorker forwards events to every deferred handler, and runs every
// sweep at start and then every hour (ADR-0029), until it is stopped.
func runWorker(ctx context.Context, cfg config.Config, tel *telemetry.Telemetry, opts Options) error {
	if cfg.ReaderDatabaseURL == "" {
		return fmt.Errorf("%w: WA_READER_DATABASE_URL (worker)", ErrMissingDatabaseURL)
	}

	reader, err := database.Open(ctx, cfg.ReaderDatabaseURL)
	if err != nil {
		if ctx.Err() != nil {
			return nil // stopped while starting
		}

		return err //nolint:wrapcheck // already wrapped by database
	}
	defer reader.Close()

	// The sweeps run as wa_app, like the API: they have no event whose
	// Household forwarding would scope them to.
	pool, err := database.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		if ctx.Err() != nil {
			return nil // stopped while starting
		}

		return err //nolint:wrapcheck // already wrapped by database
	}
	defer pool.Close()

	now := opts.Now
	if now == nil {
		now = time.Now
	}

	// Off with provisioning: nothing could say which identities are unused.
	var unused *householdsapp.UnusedIdentities
	if opts.IdentityProvisioner.Available() {
		unused = NewUnusedIdentities(pool, opts.IdentityProvisioner, cfg.OIDCIssuer, now)
	}

	tasks, err := sweeps(NewContexts(pool, now), unused, tel, opts.SweepInterval)
	if err != nil {
		return err
	}

	tel.Logger.InfoContext(ctx, "worker started", "handlers", len(handlers()), "sweeps", len(tasks))

	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() error {
		return forwarding.Run(gctx, forwarding.Config{
			Reader:         reader,
			Handlers:       handlers(),
			Logger:         tel.Logger,
			TracerProvider: tel.TracerProvider,
			PollInterval:   opts.PollInterval,
			ResendInterval: opts.PollInterval,
			CloseTimeout:   cfg.ShutdownTimeout,
		})
	})
	g.Go(func() error {
		return periodic.Run(gctx, periodic.Config{
			Logger: tel.Logger, TracerProvider: tel.TracerProvider,
		}, tasks...)
	})

	if err := g.Wait(); err != nil {
		return err //nolint:wrapcheck // already wrapped by forwarding
	}

	tel.Logger.InfoContext(ctx, "worker stopped")

	return nil
}

// runMigrate applies the migrations as wa_owner and sets the passwords of
// wa_app and wa_event_store_reader to those in their connection strings.
func runMigrate(ctx context.Context, cfg config.Config, tel *telemetry.Telemetry) error {
	if cfg.OwnerDatabaseURL == "" {
		return fmt.Errorf("%w: WA_OWNER_DATABASE_URL (migrate)", ErrMissingDatabaseURL)
	}

	logins := []string{cfg.DatabaseURL}
	if cfg.ReaderDatabaseURL != "" {
		logins = append(logins, cfg.ReaderDatabaseURL)
	}

	if err := migrations.Up(ctx, cfg.OwnerDatabaseURL, logins...); err != nil {
		return err //nolint:wrapcheck // already wrapped by migrations
	}

	tel.Logger.InfoContext(ctx, "migrations applied")

	return nil
}

// runRebuild rebuilds every registered fold from the event store.
func runRebuild(ctx context.Context, cfg config.Config, tel *telemetry.Telemetry) error {
	if cfg.ReaderDatabaseURL == "" {
		return fmt.Errorf("%w: WA_READER_DATABASE_URL (rebuild)", ErrMissingDatabaseURL)
	}

	reader, err := database.Open(ctx, cfg.ReaderDatabaseURL)
	if err != nil {
		return err //nolint:wrapcheck // already wrapped by database
	}
	defer reader.Close()

	app, err := database.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err //nolint:wrapcheck // already wrapped by database
	}
	defer app.Close()

	targets := rebuildTargets()
	if err := eventstore.Rebuild(ctx, reader, eventstore.NewStore(app), targets...); err != nil {
		return err //nolint:wrapcheck // already wrapped by eventstore
	}

	tel.Logger.InfoContext(ctx, "folds rebuilt", "aggregates", len(targets))

	return nil
}

// runBootstrap creates a Realm and issues its bootstrap Invitation, or,
// with --realm <id>, reissues that Realm's code with a new one while it is
// unredeemed and, once the Realm has an Operator, issues or reissues its
// recovery code instead. It prints the Realm's ID and the code with fmt.
// The code is never logged, so it can't reach telemetry (ADR-0017,
// ADR-0030).
func runBootstrap(ctx context.Context, cfg config.Config, tel *telemetry.Telemetry, opts Options) error {
	realm, err := bootstrapRealm(opts.Args)
	if err != nil {
		return err
	}

	pool, err := database.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err //nolint:wrapcheck // already wrapped by database
	}
	defer pool.Close()

	realms := NewRealms(pool, time.Now)

	var issued householdsapp.BootstrapCode
	if realm == uuid.Nil {
		issued, err = realms.Create(ctx)
	} else {
		issued, err = realms.Reissue(ctx, realm)
	}

	if err != nil {
		return fmt.Errorf("bootstrap: %w", err)
	}

	kind, use := "Bootstrap", "naming the Realm, to become its first Operator. "+
		"Keep the Realm's ID: recovering the Realm needs it."
	if issued.Recovery {
		kind, use = "Recovery", "to become an Operator of the Realm. Nobody is demoted, "+
			"and every Operator is notified."
	}

	tel.Logger.InfoContext(ctx, strings.ToLower(kind)+" Invitation issued", "realm", issued.RealmID.String(),
		"expires_at", issued.ExpiresAt)

	_, err = fmt.Fprintf(stdout(opts), "realm: %s\n\n"+
		"%s Invitation code (valid until %s, single use; any earlier code for this Realm no longer works):\n\n"+
		"    %s\n\n"+
		"Sign in, then redeem it with POST /registrations (or POST /redemptions, if you already use a Realm),\n%s\n",
		issued.RealmID, kind, issued.ExpiresAt.UTC().Format(time.RFC3339), issued.Code, use)
	if err != nil {
		return fmt.Errorf("print %s code: %w", strings.ToLower(kind), err)
	}

	return nil
}

// runRealms lists every Realm with its ID, name ("(unnamed)" until its
// bootstrap code is redeemed) and creation time, so whoever runs the
// deployment can find the ID bootstrap --realm needs. It only reads, in
// instance scope (ADR-0030).
func runRealms(ctx context.Context, cfg config.Config, opts Options) error {
	pool, err := database.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err //nolint:wrapcheck // already wrapped by database
	}
	defer pool.Close()

	list, err := NewRealms(pool, time.Now).Registry(ctx)
	if err != nil {
		return fmt.Errorf("realms: %w", err)
	}

	w := tabwriter.NewWriter(stdout(opts), 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(w, "ID\tNAME\tCREATED")

	for _, realm := range list {
		name := realm.Name
		if name == "" {
			name = "(unnamed)"
		}

		_, _ = fmt.Fprintf(w, "%s\t%s\t%s\n", realm.ID, name, realm.CreatedAt.UTC().Format(time.RFC3339))
	}

	if err := w.Flush(); err != nil {
		return fmt.Errorf("print realms: %w", err)
	}

	return nil
}

func stdout(opts Options) io.Writer {
	if opts.Stdout == nil {
		return os.Stdout
	}

	return opts.Stdout
}

// ErrInvalidRealmArgument is returned for bootstrap arguments other than
// --realm with a Realm's ID.
var ErrInvalidRealmArgument = errors.New("bootstrap takes no arguments, or --realm <id>")

// bootstrapRealm parses the bootstrap run mode's arguments: none creates a
// Realm (uuid.Nil), --realm <id> names one.
func bootstrapRealm(args []string) (uuid.UUID, error) {
	flags := flag.NewFlagSet(string(ModeBootstrap), flag.ContinueOnError)
	flags.SetOutput(io.Discard)

	realm := flags.String("realm", "", "the Realm whose bootstrap code to reissue")

	if err := flags.Parse(args); err != nil || flags.NArg() > 0 {
		return uuid.Nil, fmt.Errorf("%w: %v", ErrInvalidRealmArgument, args)
	}

	given := false
	flags.Visit(func(f *flag.Flag) { given = given || f.Name == "realm" })

	if !given {
		return uuid.Nil, nil
	}

	id, err := uuid.Parse(*realm)
	if err != nil || id == uuid.Nil {
		return uuid.Nil, fmt.Errorf("%w: %q is not a Realm ID", ErrInvalidRealmArgument, *realm)
	}

	return id, nil
}

// apiHandler is the ogen handler: every context's HTTP adapter plus the
// problem+json error hooks.
type apiHandler struct {
	*householdshttp.Handler
	*householdshttp.NotificationHandler
	*householdshttp.InvitationHandler
	*householdshttp.InvitationAccountHandler
	*ledgerHandler
	*ledgerhttp.AccountHandler
	*ingestionhttp.ConnectionHandler
	*ingestionhttp.RuleHandler
	*ledgerhttp.TransactionHandler
	*ledgerhttp.MonthHandler
	*ingestionhttp.StatementImportHandler
	*planninghttp.BudgetHandler
	*planninghttp.ScheduledHandler
	*planninghttp.ForecastHandler
	httpapi.CurrencyHandler
	httpapi.Errors
}

// ledgerHandler is the Ledger HTTP adapter, renamed so it can be embedded
// beside the Households one.
type ledgerHandler = ledgerhttp.Handler
