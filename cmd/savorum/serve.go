package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/savorum/savorum/internal/access"
	"github.com/savorum/savorum/internal/hosting"
	"github.com/savorum/savorum/internal/memoryspace"

	"github.com/spf13/cobra"

	"github.com/savorum/savorum/internal/administration"
	"github.com/savorum/savorum/internal/app"
	"github.com/savorum/savorum/internal/assets"
	"github.com/savorum/savorum/internal/automation"
	"github.com/savorum/savorum/internal/configuration"
	"github.com/savorum/savorum/internal/connect"
	"github.com/savorum/savorum/internal/dnssd"
	"github.com/savorum/savorum/internal/exchange"
	"github.com/savorum/savorum/internal/federation"
	"github.com/savorum/savorum/internal/hosting/backupstream"
	"github.com/savorum/savorum/internal/hosting/standby"
	"github.com/savorum/savorum/internal/httpsecurity"
	"github.com/savorum/savorum/internal/storage/files"
	"github.com/savorum/savorum/internal/storage/sqlite"
	"github.com/savorum/savorum/internal/storagebudget"
	"github.com/savorum/savorum/internal/units"
	"github.com/savorum/savorum/internal/webhook"
)

func newServeCommand(savorum *application) *cobra.Command {
	var options *configuration.ServeFlags

	command := &cobra.Command{
		Use:   "serve",
		Short: "Serve the API and web interface",
		Long: "Serve runs the API and web interface against one database and asset\n" +
			"directory. Its options are restart-bound deployment configuration: a flag\n" +
			"wins over the matching SAVORUM_* environment variable, which wins over the\n" +
			"built-in default.",
		Example: "  savorum serve --database /var/lib/savorum/savorum.db\n" +
			"  savorum serve --database /var/lib/savorum/savorum.db --listen 0.0.0.0:8080 \\\n" +
			"    --public-url https://recipes.example --trusted-proxy 192.0.2.10",
		Args: usageArgs(cobra.NoArgs),
		RunE: func(cmd *cobra.Command, _ []string) error {
			deployment, err := options.Deployment(savorum.environ)
			if err != nil {
				// A rejected flag and a rejected SAVORUM_* value are the same
				// mistake; neither is the server failing to start.
				return usageError{err: err}
			}

			return serve(cmd.Context(), deployment, memoryspace.RuntimeLimit(savorum.environ))
		},
	}

	options = configuration.BindServeFlags(command.Flags())
	markPathFlags(command, "database", "assets", "auth-providers-file")

	return command
}

func serve(rootContext context.Context, deployment configuration.Deployment, memoryLimit int64) error {
	rootContext, stop := context.WithCancel(rootContext)
	defer stop()

	// Print budgets are derived from this limit when the application is built.
	if memoryLimit > 0 {
		debug.SetMemoryLimit(memoryLimit)
		slog.Info("memory budget set from host memory; set GOMEMLIMIT to choose another", "bytes", memoryLimit)
	}

	if err := configureSQLiteMemory(deployment.SQLiteMemoryLimit); err != nil {
		return err
	}

	instanceLock, err := administration.AcquireInstanceLock(deployment.DatabasePath, deployment.AssetPath, deployment.StoragePolicy)
	if err != nil {
		return err
	}
	defer instanceLock.Close()

	var durableBudget *storagebudget.Coordinator

	storeOptions := []sqlite.OpenOption{sqlite.WithFilePolicy(deployment.StoragePolicy), sqlite.WithSQLiteHeadroom(), sqlite.WithReaders(deployment.SQLiteReaders)}
	if deployment.DurableByteLimit > 0 {
		durableBudget = storagebudget.New(deployment.AssetPath, deployment.DurableByteLimit)
		durableBudget.AddRetainedRoot(deployment.DatabasePath + ".webhook-secrets")
		storeOptions = append(storeOptions, sqlite.WithDurableBudget(durableBudget))
	}

	// background carries system authority for work outside any request.
	// Request contexts never derive from it.
	background := access.SystemContext(rootContext)

	store, err := sqlite.Open(background, deployment.DatabasePath, storeOptions...)
	if err != nil {
		return err
	}
	defer store.Close()

	if err := bootstrapBeforeServing(background, store, deployment); err != nil {
		return err
	}

	blobStore, err := files.NewAssetStore(deployment.AssetPath, files.DefaultMaximumAssetSize, files.WithFilePolicy(deployment.StoragePolicy), files.WithDurableBudget(durableBudget))
	if err != nil {
		return err
	}

	defer blobStore.Close()

	assetService, err := assets.NewService(sqlite.NewAssetStore(store), blobStore, assets.WithDurableBudget(durableBudget))
	if err != nil {
		return err
	}

	configurationService, err := configuration.NewService(sqlite.NewInstanceStore(store), deployment.Overrides)
	if err != nil {
		return fmt.Errorf("construct configuration service: %w", err)
	}
	// Resolve once before starting any listener so corrupt persisted settings or
	// invalid deployment overrides produce a startup error rather than a failing
	// API route after the process appears healthy.
	if _, err := configurationService.Current(background); err != nil {
		return fmt.Errorf("resolve instance configuration: %w", err)
	}

	remote := connect.New(deployment.DatabasePath+".connect", deployment.AuthEnabled)
	resolveConnectOrigin := connectOrigin(remote, deployment.ConnectOrigin)

	application, err := app.New(app.SQLite(store), units.DefaultCatalog(), app.Options{
		EventStreamShutdown: rootContext.Done(),
		AutomationDirectory: automation.ArtifactDirectory(deployment.DatabasePath),
		BulkLimit:           deployment.BulkLimit,
		SuggestionLimit:     deployment.SuggestionLimit, LookupLimit: deployment.LookupLimit, GroceryAdditionLimit: deployment.GroceryAdditionLimit,
		WebhookDirectory:    deployment.DatabasePath + ".webhook-secrets",
		DurableBudget:       durableBudget,
		StoragePath:         deployment.DatabasePath,
		WebhookPolicy:       webhook.DestinationPolicy{TrustedNetworks: deployment.WebhookNetworks},
		WebhookFailureLimit: deployment.WebhookFailureLimit,
		Assets:              assetService, Configuration: configurationService,
		Providers: deployment.Providers, TokenPolicy: deployment.TokenPolicy, AuthEnabled: deployment.AuthEnabled, AssistantAllowLANHTTP: deployment.AssistantAllowLANHTTP, SessionIdle: deployment.SessionIdle, SessionAbsolute: deployment.SessionAbsolute,
		ConnectOrigin: deployment.ConnectOrigin,
		Connect:       remote, ResolveConnectOrigin: resolveConnectOrigin,
		PrintCacheDirectory: deployment.PrintCacheDirectory,
		PrintRecipeLimit:    deployment.PrintRecipeLimit,
	})
	if err != nil {
		return fmt.Errorf("construct application: %w", err)
	}
	defer application.Renderer.Close()
	// Recover interrupted imports before the listener opens.
	if application.ImportJobs != nil {
		if _, err := application.ImportJobs.Recover(background); err != nil {
			return fmt.Errorf("recover interrupted import jobs: %w", err)
		}
		defer application.ImportJobs.Close()
	}

	closePhotographs := fetchDeferredPhotographs(background, application.Exchange)
	defer closePhotographs()

	workers := startIntegrationWorkers(background, application)
	defer workers.close()

	backups, err := backupCollection(background, deployment, store)
	if err != nil {
		return err
	}

	idle, closeStandby, err := standbyMonitor(background, deployment, application, store, backups, stop)
	if err != nil {
		return err
	}

	closeStandby = closeOnce(closeStandby)
	defer func() { _ = closeStandby() }()

	handler := idle(withBackups(application.Handler, backups))

	handler = httpsecurity.NewHandler(handler, httpsecurity.Options{
		SAMLACSPaths: deployment.Providers.SAMLACSPaths(), TrustedProxies: deployment.TrustedProxies,
		ListenAddress:  deployment.ListenAddress,
		LocalHostnames: httpsecurity.LocalListenerHostnames(rootContext, deployment.ListenAddress),
		ApplicationOrigin: func(ctx context.Context) (string, error) {
			settings, err := configurationService.Current(ctx)
			return settings.PublicURL, err
		},
		ConnectOrigin: deployment.ConnectOrigin, ResolveConnectOrigin: resolveConnectOrigin,
	})

	connectContext, stopConnect := context.WithCancel(rootContext)

	connectDone := make(chan struct{})
	go func() { defer close(connectDone); remote.Run(connectContext, httpsecurity.ConnectTransport(handler)) }()

	stopRemote := func() { stopConnect(); <-connectDone }
	defer stopRemote()

	server := httpsecurity.NewServer(deployment.ListenAddress, handler)
	serverErrors := make(chan error, 1)

	advertiser := startDNSSD(background, deployment, store, configurationService)
	if advertiser != nil {
		defer advertiser.Shutdown()
	}

	go func() {
		slog.Info("Savorum is listening", "address", deployment.ListenAddress)

		serverErrors <- server.ListenAndServe()
	}()

	var serveErr error

	serverDone := false

	select {
	case <-rootContext.Done():
	case err := <-workers.done:
		workers.count--

		if rootContext.Err() == nil {
			_ = server.Close()

			if err == nil {
				err = errors.New("background worker stopped unexpectedly")
			}

			serveErr = fmt.Errorf("integration worker: %w", err)
		}
	case err := <-serverErrors:
		serverDone = true

		if !errors.Is(err, http.ErrServerClosed) {
			serveErr = fmt.Errorf("serve HTTP: %w", err)
		}
	}

	stop()

	return shutdownServe(server, serverDone, serverErrors, serveErr, stopRemote, application, backups, closeStandby, workers, closePhotographs, store.Shutdown)
}

func shutdownServe(
	server *http.Server,
	serverDone bool,
	serverErrors <-chan error,
	serveErr error,
	stopRemote func(),
	application *app.Application,
	backups *backupstream.Handler,
	closeStandby func() error,
	workers *integrationWorkers,
	closePhotographs func(),
	shutdownStore func(context.Context) error,
) error {
	shutdownContext, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	var shutdownErr error

	if !serverDone {
		if err := server.Shutdown(shutdownContext); err != nil {
			_ = server.Close()
			shutdownErr = fmt.Errorf("shut down HTTP server: %w", err)
		}
	}

	stopRemote()

	drainErr := drainStoreUsers(shutdownContext, application, backups, closeStandby, workers, closePhotographs)

	var storeErr error
	if err := shutdownStore(shutdownContext); err != nil {
		storeErr = fmt.Errorf("drain SQLite: %w", err)
	}

	if err := firstError(serveErr, shutdownErr, drainErr, storeErr); err != nil {
		return err
	}

	if !serverDone {
		if err := <-serverErrors; err != nil && !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("serve HTTP: %w", err)
		}
	}

	return nil
}

func firstError(errs ...error) error {
	for _, err := range errs {
		if err != nil {
			return err
		}
	}

	return nil
}

// drainStoreUsers stops everything that reads or writes SQLite, after the
// listeners and the Connect tunnel, so the store drains last.
func drainStoreUsers(ctx context.Context, application *app.Application, backups *backupstream.Handler, closeStandby func() error, workers *integrationWorkers, closePhotographs func()) error {
	var errs []error
	if err := closeStandby(); err != nil {
		errs = append(errs, fmt.Errorf("close maintenance socket: %w", err))
	}

	if err := application.Printing.Shutdown(ctx); err != nil {
		errs = append(errs, err)
	}

	if backups != nil {
		if err := backups.Shutdown(ctx); err != nil {
			errs = append(errs, err)
		}
	}

	workers.stop()

	if application.ImportJobs != nil {
		application.ImportJobs.Close()
	}

	closePhotographs()

	return errors.Join(errs...)
}

func configureSQLiteMemory(limit int64) error {
	if limit > 0 {
		return sqlite.ConfigureMemoryBudget(limit)
	}

	space, err := memoryspace.Inspect()
	if err != nil {
		return fmt.Errorf("inspect SQLite memory capacity: %w", err)
	}

	bytes := space.TotalBytes / 4

	goLimit := debug.SetMemoryLimit(-1)
	if goLimit > 0 {
		bytes = min(bytes, uint64(goLimit)/4)
	}

	if bytes == 0 || bytes > ^uint64(0)>>1 {
		return errors.New("SQLite memory capacity unavailable")
	}

	return sqlite.ConfigureMemoryBudget(int64(bytes))
}

func startDNSSD(ctx context.Context, deployment configuration.Deployment, store *sqlite.DB, configurationService *configuration.Service) *dnssd.Advertiser {
	if !deployment.DNSSDEnabled {
		return nil
	}

	host, portStr, err := net.SplitHostPort(deployment.ListenAddress)
	if err != nil {
		return nil
	}

	port, err := strconv.Atoi(portStr)
	if err != nil || port <= 0 {
		return nil
	}

	instanceID, err := sqlite.NewInstanceStore(store).InstanceID(ctx)
	if err != nil {
		slog.Warn("DNS-SD advertisement unavailable: failed to resolve instance ID", "error", err)
		return nil
	}

	settings, err := configurationService.Current(ctx)
	if err != nil {
		slog.Warn("DNS-SD advertisement unavailable: failed to resolve configuration", "error", err)
		return nil
	}

	advertiser, err := dnssd.Start(dnssd.Options{
		Name:       settings.DisplayName,
		Address:    host,
		Port:       port,
		InstanceID: instanceID,
	})
	if err != nil {
		slog.Warn("DNS-SD advertisement unavailable", "error", err)
		return nil
	}

	slog.Info("advertising DNS-SD service", "type", dnssd.ServiceType, "name", settings.DisplayName, "port", port)

	return advertiser
}

type integrationWorkers struct {
	cancel      context.CancelFunc
	done        chan error
	count       int
	application *app.Application
}

func startIntegrationWorkers(ctx context.Context, application *app.Application) *integrationWorkers {
	ctx, cancel := context.WithCancel(ctx)

	w := &integrationWorkers{cancel: cancel, done: make(chan error, 2), application: application}
	if application.Automation != nil {
		w.count++
		go func() { w.done <- runIntegrationWorker(ctx, application.Automation.Run) }()
	}

	if application.Webhooks != nil {
		w.count++
		go func() { w.done <- runIntegrationWorker(ctx, application.Webhooks.Run) }()
	}

	return w
}

// Integration workers back off this long after exhausting storage capacity,
// doubling up to the maximum while it stays exhausted.
const (
	capacityBackoff        = 5 * time.Second
	maximumCapacityBackoff = 5 * time.Minute
)

func runIntegrationWorker(ctx context.Context, run func(context.Context) error) error {
	backoff := capacityBackoff

	for {
		started := time.Now()
		err := run(ctx)

		capacity := sqlite.IsCapacity(err)
		if !sqlite.IsBusy(err) && !capacity {
			return err
		}

		// Cancellation can land while an attempt is still contending for the
		// writer; that attempt's busy error is then a shutdown, not a failure.
		if ctx.Err() != nil {
			return ctx.Err()
		}

		// Each worker resumes through its durable recovery contract.
		delay := time.Second

		if capacity {
			if time.Since(started) >= backoff {
				backoff = capacityBackoff
			}

			delay = backoff
			backoff = min(2*backoff, maximumCapacityBackoff)

			slog.Warn("integration worker paused: storage capacity exhausted", "retry_in", delay, "error", err)
		} else {
			backoff = capacityBackoff

			slog.Warn("integration worker waiting for SQLite writer")
		}

		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}

func (w *integrationWorkers) stop() {
	w.cancel()

	for w.count > 0 {
		<-w.done //nolint:errcheck // Workers stop because they were cancelled.
		w.count--
	}
}

func (w *integrationWorkers) close() {
	w.stop()

	if w.application.Automation != nil {
		_ = w.application.Automation.Close()
	}

	if w.application.Webhooks != nil {
		_ = w.application.Webhooks.Close()
	}
}

// standbyMonitor returns a wrapper that counts requests as activity, so idle
// standby never stops the process while one is in progress.
func standbyMonitor(ctx context.Context, deployment configuration.Deployment, application *app.Application, store *sqlite.DB, backups *backupstream.Handler, stop context.CancelFunc) (func(http.Handler) http.Handler, func() error, error) {
	instance := sqlite.NewInstanceStore(store)

	closeStandby := func() error { return nil }
	if deployment.IdleTimeout == 0 && deployment.MaintenanceSocket == "" {
		return func(handler http.Handler) http.Handler { return handler }, closeStandby, nil
	}

	idle := standby.New()

	if deployment.MaintenanceSocket != "" {
		var err error

		closeStandby, err = idle.Maintenance(ctx, deployment.MaintenanceSocket, deployment.DatabasePath+".maintenance-leases", administration.OperatorHandler(administration.OperatorCallbacks{Member: instance.BootstrapHostingMember, CheckOwner: instance.CheckHostedOwner, RevokeMember: instance.RevokeHostedMember, EraseUser: instance.EraseHostedUser}))
		if err != nil {
			return nil, nil, err
		}
	}

	if deployment.IdleTimeout > 0 {
		idleContext, cancelIdle := context.WithCancel(ctx)

		idleDone := make(chan struct{})
		go func() {
			defer close(idleDone)

			idle.Run(idleContext, deployment.IdleTimeout, func(ctx context.Context) (bool, error) {
				stats := application.Printing.WorkloadStats()
				if stats.Active > 0 || stats.Queued > 0 || backups != nil && backups.Busy() || fetchingPhotographs(application.Exchange) {
					return true, nil
				}

				return store.HasBackgroundWork(ctx)
			}, stop)
		}()

		closeMaintenance := closeStandby
		closeStandby = func() error {
			cancelIdle()
			<-idleDone

			return closeMaintenance()
		}
	}

	return idle.Handler, closeStandby, nil
}

// backupCollection lets the hosting service collect backups when the
// deployment trusts a backup signing key.
func backupCollection(ctx context.Context, deployment configuration.Deployment, store *sqlite.DB) (*backupstream.Handler, error) {
	if deployment.Backup.KeysFile == "" {
		return nil, nil
	}

	keys, err := federation.LoadManagedKeys(deployment.Backup.KeysFile)
	if err != nil {
		return nil, fmt.Errorf("load backup keys: %w", err)
	}

	tenant, err := sqlite.NewInstanceStore(store).HostingTenant(ctx)
	if err != nil {
		return nil, fmt.Errorf("backups need a hosting bootstrap: %w", err)
	}

	return &backupstream.Handler{
		Keys: keys, Issuer: deployment.Backup.Issuer, Audience: tenant.TenantID,
		Store: store, AssetRoot: deployment.AssetPath, WebhookDirectory: deployment.DatabasePath + ".webhook-secrets",
		Workspace: filepath.Dir(deployment.DatabasePath), Policy: deployment.StoragePolicy, Context: ctx, Logger: slog.Default(),
	}, nil
}

func withBackups(next http.Handler, backups *backupstream.Handler) http.Handler {
	if backups == nil {
		return next
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == backupstream.Path || strings.HasPrefix(r.URL.Path, backupstream.Path+"/") {
			backups.ServeHTTP(w, r)
			return
		}

		next.ServeHTTP(w, r)
	})
}

func bootstrapBeforeServing(ctx context.Context, store *sqlite.DB, deployment configuration.Deployment) error {
	if deployment.HostingBootstrapFile == "" {
		return nil
	}

	if !deployment.AuthEnabled {
		return errors.New("hosting bootstrap requires authentication")
	}

	var request hosting.Bootstrap

	file, err := os.Open(deployment.HostingBootstrapFile)
	if err != nil {
		return fmt.Errorf("open hosting bootstrap: %w", err)
	}
	defer file.Close()

	d := json.NewDecoder(io.LimitReader(file, 65536))
	d.DisallowUnknownFields()

	if err := d.Decode(&request); err != nil {
		return fmt.Errorf("decode hosting bootstrap: %w", err)
	}

	var extra any
	if !errors.Is(d.Decode(&extra), io.EOF) {
		return errors.New("hosting bootstrap must be one JSON object")
	}

	if err := request.Validate(); err != nil {
		return err
	}

	if _, err := sqlite.NewInstanceStore(store).BootstrapHosting(ctx, request); err != nil {
		return err
	}

	return nil
}

func closeOnce(closer func() error) func() error {
	var (
		once sync.Once
		err  error
	)

	return func() error {
		once.Do(func() { err = closer() })
		return err
	}
}

func connectOrigin(remote *connect.Service, fallback string) func() string {
	return func() string {
		if origin := remote.Origin(); origin != "" {
			return origin
		}

		return fallback
	}
}

// fetchDeferredPhotographs fetches photographs earlier imports deferred and
// returns a func that stops it.
func fetchDeferredPhotographs(ctx context.Context, exchanger *exchange.Service) func() {
	if exchanger == nil {
		return func() {}
	}

	if err := exchanger.FetchPendingPhotographs(ctx); err != nil {
		slog.Warn("could not look for deferred photographs", "error", err)
	}

	return exchanger.Close
}

func fetchingPhotographs(exchanger *exchange.Service) bool {
	return exchanger != nil && exchanger.FetchingPhotographs()
}
