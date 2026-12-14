package configuration

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/spf13/pflag"

	"github.com/savorum/savorum/internal/federation"
	"github.com/savorum/savorum/internal/identity"
	"github.com/savorum/savorum/internal/storage/filepolicy"
)

const environmentPrefix = "SAVORUM_"

// serveEnvironment contains only flags registered by BindServeFlags.
var serveEnvironment = func() map[string]string {
	flags := pflag.NewFlagSet("serve", pflag.ContinueOnError)
	BindServeFlags(flags)

	names := map[string]string{}

	flags.VisitAll(func(flag *pflag.Flag) {
		if flag.Name != "trusted-proxy" {
			names[environmentPrefix+strings.ToUpper(strings.ReplaceAll(flag.Name, "-", "_"))] = flag.Name
		}
	})

	return names
}()

// trustedProxyEnvironment carries a comma-separated list rather than one
// value, so it is resolved apart from serveEnvironment. ocrModelsEnvironment
// configures the external savorum-ocr helper process.
const (
	trustedProxyEnvironment = "SAVORUM_TRUSTED_PROXIES"
	ocrModelsEnvironment    = "SAVORUM_OCR_MODELS"
)

// Deployment is restart-bound process configuration, including secrets. It is
// never persisted or exposed by the public configuration endpoint.
type Deployment struct {
	DurableByteLimit      int64
	SQLiteMemoryLimit     int64
	SQLiteReaders         int
	BulkLimit             int
	SuggestionLimit       int
	LookupLimit           int
	GroceryAdditionLimit  int
	WebhookNetworks       []netip.Prefix
	WebhookFailureLimit   int
	Providers             federation.Config
	TokenPolicy           identity.TokenPolicy
	AuthEnabled           bool
	AssistantAllowLANHTTP bool
	SessionIdle           time.Duration
	SessionAbsolute       time.Duration
	DatabasePath          string
	AssetPath             string
	ListenAddress         string
	ConnectOrigin         string
	TrustedProxies        []netip.Prefix
	StoragePolicy         filepolicy.Policy
	Overrides             InstanceOverrides
	DNSSDEnabled          bool
	IdleTimeout           time.Duration
	MaintenanceSocket     string
	HostingBootstrapFile  string
	// Backup is set when a hosting service may collect backups.
	Backup BackupCollection
	// PrintCacheDirectory is empty when the environment names no cache
	// directory.
	PrintCacheDirectory string
	PrintRecipeLimit    int
}

// BackupCollection names the keys and issuer a hosting service signs backup
// requests with.
type BackupCollection struct {
	KeysFile string
	Issuer   string
}

// ServeFlags holds the deployment options bound to a command's flag set.
type ServeFlags struct {
	webhookNetworks    []string
	flags              *pflag.FlagSet
	providerFile       string
	displayName        string
	publicURL          string
	defaultLocale      string
	defaultMeasurement string
	storageAccess      string
	trustedProxies     []string
	values             Deployment
}

// BindServeFlags registers the deployment options on a command's flag set with
// their built-in defaults, so help describes the same command whatever the
// process environment holds. Deployment applies the environment afterwards.
func BindServeFlags(flags *pflag.FlagSet) *ServeFlags {
	options := &ServeFlags{flags: flags}

	flags.IntVar(&options.values.SuggestionLimit, "suggestion-limit", 50, "maximum suggestion page size")
	flags.IntVar(&options.values.LookupLimit, "lookup-limit", 200, "maximum explicit-ID lookup size")
	flags.IntVar(&options.values.GroceryAdditionLimit, "grocery-addition-limit", 200, "maximum atomic grocery additions")
	flags.IntVar(&options.values.BulkLimit, "bulk-limit", 100, "maximum synchronous bulk items (1-500); larger work becomes a durable job")
	flags.IntVar(&options.values.PrintRecipeLimit, "print-recipe-limit", DefaultPrintRecipeLimit, "most recipes one printed document holds (1-1000000); memory still bounds each document")
	flags.StringSliceVar(&options.webhookNetworks, "webhook-trusted-networks", nil, "explicit private destination CIDRs for HTTPS webhooks (empty permits public addresses only)")
	flags.IntVar(&options.values.WebhookFailureLimit, "webhook-failure-limit", 10, "consecutive failed deliveries before a webhook automatically pauses (1-100)")
	flags.StringVar(&options.providerFile, "auth-providers-file", "", "JSON authentication provider configuration with secret-file references")
	flags.IntVar(&options.values.TokenPolicy.DefaultDays, "token-default-days", 90, "default personal token lifetime in days")
	flags.IntVar(&options.values.TokenPolicy.MaximumDays, "token-maximum-days", 365, "maximum personal token lifetime in days")
	flags.BoolVar(&options.values.TokenPolicy.AllowNonexpiring, "token-allow-nonexpiring", false, "allow explicitly nonexpiring personal tokens")
	flags.BoolVar(&options.values.AssistantAllowLANHTTP, "assistant-allow-lan-http", false, "allow assistant authorization over unencrypted HTTP on private IP addresses for LAN testing")
	flags.BoolVar(&options.values.AuthEnabled, "auth-enabled", false, "require account authentication (bootstrap administrator with savorum user create-admin)")
	flags.DurationVar(&options.values.SessionIdle, "session-idle", 720*time.Hour, "browser session idle lifetime")
	flags.DurationVar(&options.values.SessionAbsolute, "session-absolute", 4320*time.Hour, "browser session maximum lifetime")
	flags.StringVar(&options.values.DatabasePath, "database", "", "path to the SQLite database")
	flags.StringVar(&options.values.AssetPath, "assets", "", "content-addressed asset storage directory")
	flags.StringVar(&options.values.ListenAddress, "listen", "127.0.0.1:8080", "HTTP listen address")
	flags.StringVar(&options.displayName, "display-name", "", "deployment override for the instance display name")
	flags.StringVar(&options.publicURL, "public-url", "", "deployment override for the canonical public URL")
	flags.StringVar(&options.values.ConnectOrigin, "connect-origin", "", "optional Savorum Connect remote origin")
	flags.StringVar(&options.defaultLocale, "default-locale", "", "deployment override for the default BCP 47 locale")
	flags.StringVar(&options.defaultMeasurement, "default-measurement", "", "deployment override: original, metric, us, or au")
	flags.StringVar(&options.storageAccess, "storage-access", string(filepolicy.OwnerOnly), "sensitive file access: owner or group")
	flags.StringArrayVar(&options.trustedProxies, "trusted-proxy", nil, "immediate reverse-proxy IP address or CIDR; repeat for more than one")
	flags.BoolVar(&options.values.DNSSDEnabled, "dns-sd", true, "advertise instance via DNS-SD (Bonjour / mDNS)")
	flags.DurationVar(&options.values.IdleTimeout, "idle-timeout", 0, "exit cleanly after inactivity and background work drain (0 disables; minimum 1m)")

	flags.StringVar(&options.values.MaintenanceSocket, "maintenance-socket", "", "private local operator socket for maintenance and managed members")

	flags.StringVar(&options.values.HostingBootstrapFile, "hosting-bootstrap-file", "", "optional immutable hosting bootstrap request applied before the listener opens")

	flags.Int64Var(&options.values.DurableByteLimit, "durable-byte-limit", 0, "Maximum expanded native backup bytes; zero disables durable admission")
	flags.Int64Var(&options.values.SQLiteMemoryLimit, "sqlite-memory-limit", 0, "Process SQLite allocation budget in bytes; zero derives it from available memory")
	flags.IntVar(&options.values.SQLiteReaders, "sqlite-readers", 0, "Read-only SQLite connections serving reads beside the writer; zero uses the CPU count, clamped between 2 and 8")
	flags.StringVar(&options.values.Backup.KeysFile, "backup-keys-file", "", "ML-DSA-65 JWKS trusted to sign hosting backup requests (requires hosting-bootstrap-file)")
	flags.StringVar(&options.values.Backup.Issuer, "backup-issuer", "", "issuer required in hosting backup requests")

	return options
}

// Deployment resolves the parsed flags into restart-bound configuration. It is
// the only reader of SAVORUM_* variables and rejects unknown names, so a
// misspelled variable cannot look accepted. A flag the operator passed wins
// over the environment, which wins over the built-in default. It reads the
// provider configuration file and fails if any value is invalid.
func (options *ServeFlags) Deployment(environment []string) (Deployment, error) {
	environmentValues, err := parseEnvironment(environment)
	if err != nil {
		return Deployment{}, err
	}

	if err := options.applyEnvironment(environmentValues); err != nil {
		return Deployment{}, err
	}

	trustedProxyValues := options.trustedProxies
	if !options.flags.Changed("trusted-proxy") {
		trustedProxyValues = splitCommaSeparated(environmentValues[trustedProxyEnvironment])
	}

	if strings.TrimSpace(options.values.DatabasePath) == "" {
		return Deployment{}, errors.New("database path is required; use --database or SAVORUM_DATABASE")
	}

	if err := validateListenAddress(options.values.ListenAddress); err != nil {
		return Deployment{}, err
	}

	if err := validateConnectOrigin(options.values.ConnectOrigin, options.values.AuthEnabled); err != nil {
		return Deployment{}, err
	}

	trustedProxies, err := parseNetworks(trustedProxyValues)
	if err != nil {
		return Deployment{}, fmt.Errorf("trusted proxy configuration: %w", err)
	}

	storagePolicy, err := filepolicy.Parse(options.storageAccess)
	if err != nil {
		return Deployment{}, err
	}

	resolvedAssets := strings.TrimSpace(options.values.AssetPath)
	if resolvedAssets == "" {
		resolvedAssets = filepath.Join(filepath.Dir(strings.TrimSpace(options.values.DatabasePath)), "assets")
	}

	overrides, err := options.instanceOverrides()
	if err != nil {
		return Deployment{}, err
	}

	if err := options.validateLifetimes(); err != nil {
		return Deployment{}, err
	}

	providers, err := federation.Load(options.providerFile)
	if err != nil {
		return Deployment{}, err
	}

	if len(providers.Providers) > 0 && !options.values.AuthEnabled {
		return Deployment{}, errors.New("external providers require auth-enabled")
	}

	if err := options.validateLimits(); err != nil {
		return Deployment{}, err
	}

	webhookNetworks, err := parseNetworks(options.webhookNetworks)
	if err != nil {
		return Deployment{}, fmt.Errorf("webhook trusted networks: %w", err)
	}

	result := options.values
	result.DatabasePath = filepath.Clean(strings.TrimSpace(result.DatabasePath))
	result.AssetPath = filepath.Clean(resolvedAssets)
	result.ListenAddress = strings.TrimSpace(result.ListenAddress)
	result.TrustedProxies = trustedProxies
	result.StoragePolicy = storagePolicy
	result.Overrides = overrides
	result.Providers = providers

	result.WebhookNetworks = webhookNetworks
	if root, err := os.UserCacheDir(); err == nil && filepath.IsAbs(root) {
		result.PrintCacheDirectory = filepath.Join(root, "savorum", "typst")
	}

	return result, nil
}

func validateConnectOrigin(connectOrigin string, authEnabled bool) error {
	if connectOrigin == "" {
		return nil
	}

	if !authEnabled {
		return errors.New("connect-origin requires auth-enabled")
	}

	origin, err := url.Parse(connectOrigin)
	if err != nil || origin.Scheme != "https" || origin.Hostname() == "" || origin.User != nil || origin.Path != "" || origin.RawQuery != "" || origin.Fragment != "" || origin.Port() != "" {
		return errors.New("connect-origin must be an HTTPS origin without a port or path")
	}

	return nil
}

// validateLifetimes checks the session, idle, maintenance, and bootstrap
// settings that depend on one another.
func (options *ServeFlags) validateLifetimes() error {
	if options.values.SessionIdle < time.Minute || options.values.SessionIdle > 180*24*time.Hour ||
		options.values.SessionAbsolute < options.values.SessionIdle || options.values.SessionAbsolute > 365*24*time.Hour {
		return errors.New("invalid session lifetimes")
	}

	if options.values.IdleTimeout < 0 || options.values.IdleTimeout > 0 && options.values.IdleTimeout < time.Minute {
		return errors.New("idle-timeout must be 0 or at least 1m")
	}

	if options.values.MaintenanceSocket != "" && !filepath.IsAbs(options.values.MaintenanceSocket) {
		return errors.New("maintenance-socket requires an absolute path")
	}

	if options.values.DurableByteLimit < 0 || options.values.DurableByteLimit == 1<<63-1 || options.values.SQLiteMemoryLimit < 0 || options.values.SQLiteReaders < 0 {
		return errors.New("execution budgets must be nonnegative and durable-byte-limit must leave room for overflow checks")
	}

	if (options.values.Backup.KeysFile != "" || options.values.Backup.Issuer != "") &&
		(!filepath.IsAbs(options.values.Backup.KeysFile) || options.values.Backup.Issuer == "" || options.values.HostingBootstrapFile == "") {
		return errors.New("backup-keys-file requires an absolute path, backup-issuer, and hosting-bootstrap-file")
	}

	if options.values.HostingBootstrapFile != "" && !options.values.AuthEnabled {
		return errors.New("hosting-bootstrap-file requires auth-enabled")
	}

	return nil
}

// validateLimits checks the token, bulk, webhook, and print bounds.
func (options *ServeFlags) validateLimits() error {
	if options.values.TokenPolicy.DefaultDays < 1 || options.values.TokenPolicy.MaximumDays < options.values.TokenPolicy.DefaultDays || options.values.TokenPolicy.MaximumDays > 3650 {
		return errors.New("token lifetimes require 1 <= default <= maximum <= 3650 days")
	}

	if options.values.SuggestionLimit < 10 || options.values.LookupLimit < 1 || options.values.GroceryAdditionLimit < 1 {
		return errors.New("selection and grocery limits must be positive; suggestion limit must be at least 10")
	}

	if options.values.BulkLimit < 1 || options.values.BulkLimit > 500 || options.values.WebhookFailureLimit < 1 || options.values.WebhookFailureLimit > 100 {
		return errors.New("bulk-limit requires 1-500 and webhook-failure-limit requires 1-100")
	}

	if options.values.PrintRecipeLimit < 1 || options.values.PrintRecipeLimit > maximumPrintRecipeLimit {
		return errors.New("print-recipe-limit requires 1-1000000")
	}

	return nil
}

// DefaultPrintRecipeLimit is the default most recipes one printed document holds.
const DefaultPrintRecipeLimit = 250

// maximumPrintRecipeLimit keeps per-document budgets, which grow with the
// recipe limit, within integer range.
const maximumPrintRecipeLimit = 1_000_000

// applyEnvironment sets each flag the operator left out from its SAVORUM_*
// counterpart. Setting through the flag set reuses one parser per type and
// marks the value as supplied, which is what override detection reads.
func (options *ServeFlags) applyEnvironment(values map[string]string) error {
	for variable, name := range serveEnvironment {
		value, found := values[variable]
		if !found || options.flags.Changed(name) {
			continue
		}

		if err := options.flags.Set(name, value); err != nil {
			return fmt.Errorf("invalid %s: %w", variable, err)
		}
	}

	return nil
}

// instanceOverrides collects the deployment overrides for persisted instance
// settings. Only a value the operator actually supplied becomes an override,
// so an untouched flag leaves the administrator's saved setting alone.
func (options *ServeFlags) instanceOverrides() (InstanceOverrides, error) {
	overrides := InstanceOverrides{}
	setStringOverride(&overrides.DisplayName, options.displayName, options.flags.Changed("display-name"))
	setStringOverride(&overrides.PublicURL, options.publicURL, options.flags.Changed("public-url"))
	setStringOverride(&overrides.DefaultLocale, options.defaultLocale, options.flags.Changed("default-locale"))

	if options.flags.Changed("default-measurement") {
		value := MeasurementPresentation(strings.TrimSpace(options.defaultMeasurement))
		overrides.DefaultMeasurement = &value
	}

	if _, err := (&Service{overrides: overrides}).applyOverrides(DefaultInstanceSettings()); err != nil {
		return InstanceOverrides{}, fmt.Errorf("deployment setting override: %w", err)
	}

	return overrides, nil
}

// ParseStoragePolicy resolves the one deployment value shared by serve and
// offline maintenance commands without letting those commands interpret
// SAVORUM_* variables independently.
func ParseStoragePolicy(environment []string) (filepolicy.Policy, error) {
	values, err := parseEnvironment(environment)
	if err != nil {
		return filepolicy.Policy{}, err
	}

	return filepolicy.Parse(valueOr(values, "SAVORUM_STORAGE_ACCESS", string(filepolicy.OwnerOnly)))
}

func parseEnvironment(entries []string) (map[string]string, error) {
	values := make(map[string]string)

	for _, entry := range entries {
		name, value, found := strings.Cut(entry, "=")
		if !found || !strings.HasPrefix(name, environmentPrefix) {
			continue
		}

		if _, known := serveEnvironment[name]; !known && name != trustedProxyEnvironment && name != ocrModelsEnvironment {
			return nil, fmt.Errorf("unknown Savorum environment variable %s", name)
		}

		values[name] = value
	}

	return values, nil
}

func validateListenAddress(value string) error {
	host, port, err := net.SplitHostPort(strings.TrimSpace(value))
	if err != nil {
		return fmt.Errorf("listen address %q must use host:port form", value)
	}

	parsedPort, err := strconv.ParseUint(port, 10, 16)
	if err != nil || parsedPort == 0 {
		return fmt.Errorf("listen address %q has an invalid port", value)
	}

	if host != "" && host != "localhost" {
		if _, err := netip.ParseAddr(host); err != nil {
			return fmt.Errorf("listen address %q has an invalid host; use an IP address, localhost, or an empty host", value)
		}
	}

	return nil
}

func valueOr(values map[string]string, name, fallback string) string {
	if value, found := values[name]; found {
		return value
	}

	return fallback
}

func setStringOverride(target **string, value string, supplied bool) {
	if !supplied {
		return
	}

	copied := value
	*target = &copied
}

func splitCommaSeparated(value string) []string {
	if strings.TrimSpace(value) == "" {
		return nil
	}

	parts := strings.Split(value, ",")

	result := make([]string, 0, len(parts))
	for _, part := range parts {
		result = append(result, strings.TrimSpace(part))
	}

	return result
}

// parseNetworks accepts IP addresses and CIDR prefixes. An address becomes a
// one-address prefix.
func parseNetworks(values []string) ([]netip.Prefix, error) {
	networks := make([]netip.Prefix, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value == "" {
			return nil, errors.New("network cannot be empty")
		}

		if prefix, err := netip.ParsePrefix(value); err == nil {
			networks = append(networks, prefix.Masked())
			continue
		}

		address, err := netip.ParseAddr(value)
		if err != nil {
			return nil, fmt.Errorf("invalid network %q: use an IP address or CIDR prefix", value)
		}

		networks = append(networks, netip.PrefixFrom(address, address.BitLen()))
	}

	return networks, nil
}
