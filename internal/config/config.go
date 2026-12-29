// Package config loads and validates the application's environment-based configuration.
package config

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // embedded zone data, so APP_TIMEZONE works where the OS has none (Windows, minimal images)
)

// Environment names accepted by APP_ENV.
const (
	EnvDev  = "dev"
	EnvProd = "prod"
)

// defaultMinConns is the pool's minimum size when DB_MIN_CONNS is not set and DB_MAX_CONNS allows it.
const defaultMinConns = 2

// Config holds every setting the API reads from the environment.
type Config struct {
	Env         string
	HTTPAddr    string
	DatabaseURL string
	// APIKeys names the callers that may read the reports, by the SHA-256 of their key, from API_KEYS.
	APIKeys            map[[sha256.Size]byte]string
	DBMaxConns         int32
	DBMinConns         int32
	DBStatementTimeout time.Duration
	ShutdownTimeout    time.Duration
	CORSAllowedOrigins []string
	LogLevel           string
	// Location is the business time zone, from APP_TIMEZONE. It decides which calendar month is "current" for
	// the reports' default date range. A nil Location means UTC.
	Location *time.Location
	// InvoiceTermsDays is how many days after its date an invoice falls due, from INVOICE_TERMS_DAYS. Accounts
	// Aging counts age from the due date; 0 means due on receipt.
	InvoiceTermsDays int32

	HTTPReadHeaderTimeout time.Duration
	HTTPReadTimeout       time.Duration
	HTTPWriteTimeout      time.Duration
	HTTPIdleTimeout       time.Duration
	// TrustedProxies lists the proxies (IPs or CIDRs) whose X-Forwarded-For header is believed.
	// Empty means no proxy is trusted and the client IP is the connection's remote address.
	TrustedProxies []string
}

// Lookup reports the value of an environment variable, like os.LookupEnv.
type Lookup func(key string) (string, bool)

// Load reads and validates the configuration. All problems are reported together,
// each naming the offending variable.
func Load(lookup Lookup) (Config, error) {
	l := loader{lookup: lookup}

	// The minimum pool size defaults to defaultMinConns, but never above the maximum, so setting only
	// DB_MAX_CONNS to a small value is not rejected over a minimum the operator never chose.
	maxConns := l.positiveInt32("DB_MAX_CONNS", 10)

	cfg := Config{
		Env:                l.oneOf("APP_ENV", EnvDev, EnvDev, EnvProd),
		HTTPAddr:           l.str("HTTP_ADDR", ":8080"),
		DatabaseURL:        l.required("DATABASE_URL"),
		APIKeys:            l.apiKeys("API_KEYS"),
		DBMaxConns:         maxConns,
		DBMinConns:         l.nonNegativeInt32("DB_MIN_CONNS", min(defaultMinConns, maxConns)),
		DBStatementTimeout: l.duration("DB_STATEMENT_TIMEOUT", 5*time.Second),
		ShutdownTimeout:    l.duration("SHUTDOWN_TIMEOUT", 15*time.Second),
		CORSAllowedOrigins: l.list("CORS_ALLOWED_ORIGINS"),
		LogLevel:           l.oneOf("LOG_LEVEL", "info", "debug", "info", "warn", "error"),
		Location:           l.location("APP_TIMEZONE", "UTC"),
		InvoiceTermsDays:   l.nonNegativeInt32("INVOICE_TERMS_DAYS", 0),

		HTTPReadHeaderTimeout: l.duration("HTTP_READ_HEADER_TIMEOUT", 5*time.Second),
		HTTPReadTimeout:       l.duration("HTTP_READ_TIMEOUT", 15*time.Second),
		HTTPWriteTimeout:      l.duration("HTTP_WRITE_TIMEOUT", 30*time.Second),
		HTTPIdleTimeout:       l.duration("HTTP_IDLE_TIMEOUT", 60*time.Second),
		TrustedProxies:        l.list("TRUSTED_PROXIES"),
	}

	if msg := checkListenAddr(cfg.HTTPAddr); msg != "" {
		l.fail("HTTP_ADDR", fmt.Sprintf("%q %s", cfg.HTTPAddr, msg))
	}
	for _, p := range cfg.TrustedProxies {
		if !validProxy(p) {
			l.fail("TRUSTED_PROXIES", fmt.Sprintf("%q must be an IP address or CIDR such as 10.0.0.0/8", p))
		}
	}
	for _, origin := range cfg.CORSAllowedOrigins {
		if msg := checkOrigin(origin); msg != "" {
			l.fail("CORS_ALLOWED_ORIGINS", fmt.Sprintf("%q %s", origin, msg))
		}
	}
	if cfg.DBMinConns > cfg.DBMaxConns {
		l.errs = append(l.errs, errors.New("DB_MIN_CONNS: must not exceed DB_MAX_CONNS"))
	}
	if cfg.DatabaseURL != "" {
		if _, err := url.Parse(cfg.DatabaseURL); err != nil {
			// url.Error includes the raw URL, which holds the password; report only the cause.
			var ue *url.Error
			if errors.As(err, &ue) {
				err = ue.Err
			}
			l.errs = append(l.errs, fmt.Errorf("DATABASE_URL: not a valid URL: %w", err))
		}
	}

	if err := errors.Join(l.errs...); err != nil {
		return Config{}, fmt.Errorf("invalid configuration: %w", err)
	}
	return cfg, nil
}

// SlogLevel converts LogLevel to a slog.Level.
func (c Config) SlogLevel() slog.Level {
	switch c.LogLevel {
	case "debug":
		return slog.LevelDebug
	case "warn":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

// LogValue implements slog.LogValuer so the database password never reaches the logs.
func (c Config) LogValue() slog.Value {
	return slog.GroupValue(
		slog.String("env", c.Env),
		slog.String("http_addr", c.HTTPAddr),
		slog.String("database_url", redactURL(c.DatabaseURL)),
		slog.Int("db_max_conns", int(c.DBMaxConns)),
		slog.Int("db_min_conns", int(c.DBMinConns)),
		slog.Duration("db_statement_timeout", c.DBStatementTimeout),
		slog.Duration("shutdown_timeout", c.ShutdownTimeout),
		slog.Any("cors_allowed_origins", c.CORSAllowedOrigins),
		slog.String("log_level", c.LogLevel),
		slog.String("timezone", c.Location.String()), // a nil Location reports as UTC
		slog.Int("invoice_terms_days", int(c.InvoiceTermsDays)),
		slog.Duration("http_read_header_timeout", c.HTTPReadHeaderTimeout),
		slog.Duration("http_read_timeout", c.HTTPReadTimeout),
		slog.Duration("http_write_timeout", c.HTTPWriteTimeout),
		slog.Duration("http_idle_timeout", c.HTTPIdleTimeout),
		slog.Any("trusted_proxies", c.TrustedProxies),
	)
}

// checkListenAddr returns a problem description, or "" if addr is a host:port with a numeric port.
func checkListenAddr(addr string) string {
	_, port, err := net.SplitHostPort(addr)
	if err != nil {
		return "must be host:port, such as :8080"
	}
	if _, err := strconv.ParseUint(port, 10, 16); err != nil {
		return "must have a numeric port between 0 and 65535"
	}
	return ""
}

// validProxy reports whether s is an IP address or a CIDR prefix.
func validProxy(s string) bool {
	if _, err := netip.ParseAddr(s); err == nil {
		return true
	}
	_, err := netip.ParsePrefix(s)
	return err == nil
}

// checkOrigin returns a problem description, or "" if origin is a plain http(s) origin
// (scheme, host and optional port, nothing else).
func checkOrigin(origin string) string {
	if origin == "*" {
		return "is not allowed; list explicit origins such as https://app.example.com"
	}
	u, err := url.Parse(origin)
	switch {
	case err != nil:
		return "is not a valid URL"
	case u.Scheme != "http" && u.Scheme != "https":
		return "must start with http:// or https://"
	case u.Host == "" || u.Hostname() == "":
		return "must include a host"
	case u.User != nil:
		return "must not contain credentials"
	case u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/"):
		return "must be an origin only, without a path, query or fragment"
	}
	return ""
}

// redactedValue replaces secrets in logged output; it matches what url.URL.Redacted uses for a password.
const redactedValue = "xxxxx"

// redactURL hides every secret in a database URL: the userinfo password and a password query parameter
// (both of which pgx accepts). A value that is not a URL, such as a "host=... password=..." connection
// string, cannot be redacted piecemeal, so none of it is logged.
func redactURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return "<invalid>"
	}
	if u.Scheme == "" {
		return "<redacted>"
	}
	if q := u.Query(); q.Has("password") {
		q.Set("password", redactedValue)
		u.RawQuery = q.Encode()
	}
	return u.Redacted()
}

// loader reads variables and accumulates validation errors.
type loader struct {
	lookup Lookup
	errs   []error
}

func (l *loader) get(key string) (string, bool) {
	v, ok := l.lookup(key)
	v = strings.TrimSpace(v)
	return v, ok && v != ""
}

func (l *loader) fail(key, msg string) {
	l.errs = append(l.errs, fmt.Errorf("%s: %s", key, msg))
}

func (l *loader) str(key, def string) string {
	if v, ok := l.get(key); ok {
		return v
	}
	return def
}

func (l *loader) required(key string) string {
	v, ok := l.get(key)
	if !ok {
		l.fail(key, "is required")
	}
	return v
}

func (l *loader) oneOf(key, def string, allowed ...string) string {
	v, ok := l.get(key)
	if !ok {
		return def
	}
	for _, a := range allowed {
		if v == a {
			return v
		}
	}
	l.fail(key, fmt.Sprintf("must be one of %s", strings.Join(allowed, ", ")))
	return def
}

func (l *loader) positiveInt32(key string, def int32) int32 {
	return l.int32(key, def, 1, "a positive integer")
}

func (l *loader) nonNegativeInt32(key string, def int32) int32 {
	return l.int32(key, def, 0, "a non-negative integer")
}

func (l *loader) int32(key string, def, minimum int32, what string) int32 {
	v, ok := l.get(key)
	if !ok {
		return def
	}
	n, err := strconv.ParseInt(v, 10, 32)
	if err != nil || n < int64(minimum) {
		l.fail(key, "must be "+what)
		return def
	}
	return int32(n)
}

func (l *loader) duration(key string, def time.Duration) time.Duration {
	v, ok := l.get(key)
	if !ok {
		return def
	}
	d, err := time.ParseDuration(v)
	if err != nil || d <= 0 {
		l.fail(key, "must be a positive duration such as 5s or 1m")
		return def
	}
	return d
}

// location reads an IANA time zone name such as "UTC" or "America/New_York". "Local" is refused: it would make
// the reports depend on the host's setting instead of on configuration.
func (l *loader) location(key, def string) *time.Location {
	name := l.str(key, def)
	loc, err := time.LoadLocation(name)
	if err != nil || name == "Local" {
		l.fail(key, fmt.Sprintf("%q must be an IANA time zone name such as UTC or America/New_York", name))
		return time.UTC
	}
	return loc
}

var keyName = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)

// apiKeys reads comma-separated name:hash entries, the hash being the SHA-256 of the key in hex. At least one is
// required, so a forgotten setting cannot leave the reports open. Problems name an entry by its position and never
// quote it, because it may hold a key pasted in place of its hash.
func (l *loader) apiKeys(key string) map[[sha256.Size]byte]string {
	entries := l.list(key)
	if len(entries) == 0 {
		l.fail(key, "is required, as name:sha256 entries; .env.example shows how to make one")
	}
	keys, names := map[[sha256.Size]byte]string{}, map[string]bool{}
	for i, entry := range entries {
		name, hexHash, _ := strings.Cut(entry, ":")
		hash, err := hex.DecodeString(hexHash)
		if !keyName.MatchString(name) || err != nil || len(hash) != sha256.Size {
			l.fail(key, fmt.Sprintf("entry %d must be name:hash, the hash being 64 hex digits", i+1))
			continue
		}
		sum := [sha256.Size]byte(hash)
		if sum == sha256.Sum256(nil) { // the key command prints this when openssl is missing; a bare "Bearer" would match it
			l.fail(key, fmt.Sprintf("entry %d was made from an empty key; make a new one", i+1))
			continue
		}
		if _, used := keys[sum]; used || names[name] {
			l.fail(key, fmt.Sprintf("entry %d repeats an earlier name or key", i+1))
			continue
		}
		keys[sum], names[name] = name, true
	}
	return keys
}

func (l *loader) list(key string) []string {
	v, ok := l.get(key)
	if !ok {
		return nil
	}
	var out []string
	for _, part := range strings.Split(v, ",") {
		if p := strings.TrimSpace(part); p != "" {
			out = append(out, p)
		}
	}
	return out
}
