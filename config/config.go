// Package config loads settings from .env and the environment (oneenv).
package config

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/bakhod1r/oneenv"
)

// Development-only values. Validate refuses them outside APP_ENV=dev.
const (
	DevMFAKey         = "dev-mfa-key-change-me-0123456789abcdef"
	DevUnsubscribeKey = "dev-unsubscribe-key-change-me-0123456789"
	// DevMQTTPassword and DevMQTTSecret are the development broker login and
	// internal secret; the compose stack's EMQX is configured with the same.
	DevMQTTPassword = "dev-mqtt-password-change-me-0123456789"
	DevMQTTSecret   = "dev-mqtt-internal-secret-change-me-0123456789"
	// DevAccessTokenSecret signs access tokens in development.
	DevAccessTokenSecret = "dev-access-token-secret-change-me-0123456789"
)

// weakSecrets are well-known defaults that must never reach production.
var weakSecrets = map[string]bool{
	"": true, "dev-mfa-key-change-me": true, DevMFAKey: true, DevUnsubscribeKey: true, DevMQTTPassword: true, DevMQTTSecret: true, DevAccessTokenSecret: true,
	"admin12345": true, "minio12345": true, "blog": true, "minio": true, "admin": true, "password": true,
}

type Config struct {
	Env         string `env:"APP_ENV" default:"production" desc:"dev or production; production refuses default secrets"`
	Port        string `env:"PORT" default:"8080" desc:"listen port"`
	DatabaseURL string `env:"DATABASE_URL,secret" default:"postgres://blog:blog@localhost:5433/blog?sslmode=disable" desc:"Postgres DSN"`
	RedisURL    string `env:"REDIS_URL,secret" default:"redis://localhost:6380/0" desc:"Redis URL (cache, sessions, queue, pub/sub)"`

	AdminUsername string `env:"ADMIN_USERNAME" desc:"super admin seeded on start (with ADMIN_EMAIL, ADMIN_PASSWORD)"`
	AdminEmail    string `env:"ADMIN_EMAIL" desc:"super admin email"`
	AdminPassword string `env:"ADMIN_PASSWORD,secret" desc:"super admin password"`

	S3Endpoint  string `env:"S3_ENDPOINT" default:"localhost:9000" desc:"MinIO endpoint host:port"`
	S3AccessKey string `env:"S3_ACCESS_KEY,secret" default:"minio" desc:"MinIO access key"`
	S3SecretKey string `env:"S3_SECRET_KEY,secret" default:"minio12345" desc:"MinIO secret key"`
	S3Bucket    string `env:"S3_BUCKET" default:"uploads" desc:"bucket for uploads"`
	S3UseSSL    bool   `env:"S3_USE_SSL" default:"false" desc:"use HTTPS to reach MinIO"`

	SMTPAddr     string `env:"SMTP_ADDR" desc:"SMTP host:port (Mailpit in dev); empty keeps mail in memory"`
	SMTPUsername string `env:"SMTP_USERNAME" desc:"SMTP AUTH user; needs SMTP_TLS=starttls or tls"`
	SMTPPassword string `env:"SMTP_PASSWORD,secret" desc:"SMTP AUTH password"`
	SMTPTLS      string `env:"SMTP_TLS" default:"none" desc:"none (plain, Mailpit), starttls (required) or tls (implicit, port 465)"`
	MailFrom     string `env:"MAIL_FROM" default:"no-reply@iwillbegoogler.local" desc:"sender address"`

	SiteURL        string `env:"SITE_URL" default:"http://localhost:8081" desc:"public client site, for links in email, RSS and sitemap"`
	ModeratorIPs   string `env:"ACCESS_MODERATOR_IPS" desc:"comma-separated client IPs moderators may use the API from; empty = any"`
	ModeratorHours string `env:"ACCESS_MODERATOR_HOURS" desc:"HH:MM-HH:MM window (ACCESS_TIMEZONE) moderators may use the API in; empty = any time"`
	AccessTimezone string `env:"ACCESS_TIMEZONE" default:"Asia/Tashkent" desc:"time zone of env.time / env.weekday in access policies"`
	TrustProxy     bool   `env:"TRUST_PROXY" default:"false" desc:"read client IP from X-Real-IP (set by nginx)"`
	// TrustedProxies limits TRUST_PROXY: X-Real-IP is honoured only from these peers.
	TrustedProxies string `env:"TRUSTED_PROXIES" default:"127.0.0.1/32,::1/128,10.0.0.0/8,172.16.0.0/12,192.168.0.0/16" desc:"comma-separated CIDRs allowed to set X-Real-IP"`
	CORSOrigins    string `env:"CORS_ORIGINS" desc:"comma-separated browser origins allowed by CORS; empty = SITE_URL (plus http://localhost:8082 in dev)"`
	Worker         bool   `env:"WORKER" default:"true" desc:"run background jobs in this process"`
	MetricsAddr    string `env:"METRICS_ADDR" default:":9090" desc:"private listener for /metrics; empty disables it"`
	// MetricsToken additionally serves /metrics on the public port, behind
	// "Authorization: Bearer <token>". Empty keeps /metrics off the public port.
	MetricsToken string `env:"METRICS_TOKEN,secret" desc:"bearer token for /metrics on the public port (>= 32 chars); empty = not served there"`

	MigrateOnStart     bool          `env:"MIGRATE_ON_START" default:"true" desc:"apply app + Guard migrations and the access seed at start, under advisory locks (dev convenience); set false in prod and run cmd/migrate as a release job"`
	DBMaxConns         int32         `env:"DB_MAX_CONNS" default:"20" desc:"Postgres pool size"`
	DBMinConns         int32         `env:"DB_MIN_CONNS" default:"2" desc:"Postgres idle connections kept open"`
	DBMaxConnLifetime  time.Duration `env:"DB_MAX_CONN_LIFETIME" default:"30m" desc:"recycle Postgres connections after this"`
	DBStatementTimeout time.Duration `env:"DB_STATEMENT_TIMEOUT" default:"5s" desc:"Postgres statement_timeout; 0 disables"`

	// MFAKey encrypts TOTP secrets at rest. Changing it disables every
	// user's two-factor setup (secrets no longer decrypt).
	MFAKey string `env:"MFA_KEY,secret" desc:"key (>= 32 chars) that encrypts two-factor secrets; generate with: openssl rand -hex 32"`
	// UnsubscribeKey signs one-click unsubscribe links.
	// Empty outside dev falls back to the legacy derivation from MFA_KEY
	// (sha256("unsubscribe:"+MFA_KEY)) so links already emailed keep working;
	// setting it invalidates those links.
	UnsubscribeKey string `env:"UNSUBSCRIBE_KEY,secret" desc:"key (>= 32 chars) that signs unsubscribe links; generate with: openssl rand -hex 32; empty = derived from MFA_KEY (legacy)"`

	// Argon2id password hashing (Guard). Changing these rehashes each
	// password on its next login; don't change them casually in production.
	PasswordHashMemoryKiB uint32 `env:"PASSWORD_HASH_MEMORY_KIB" default:"65536" desc:"argon2id memory in KiB (min 19456)"`
	PasswordHashTime      uint32 `env:"PASSWORD_HASH_TIME" default:"3" desc:"argon2id iterations (min 2)"`
	PasswordHashThreads   uint8  `env:"PASSWORD_HASH_THREADS" default:"2" desc:"argon2id parallelism (min 1)"`
	// AuditEmailKey keys the email fingerprint in Guard's audit events (HMAC
	// instead of plain SHA-256). Generate with: openssl rand -hex 32
	AuditEmailKey string `env:"AUDIT_EMAIL_KEY,secret" desc:"hex key, >= 32 bytes, for email HMAC in audit events"`

	// Tokens (Guard). Login returns a short-lived access token (HS256 JWT,
	// ACCESS_TOKEN_TTL) and sets the refresh token (the Guard session) in an
	// HttpOnly cookie. POST /api/auth/refresh rotates the refresh token and
	// returns a new access token. The session (refresh token) ends after
	// SESSION_IDLE_TIMEOUT without a refresh and at the latest
	// SESSION_ABSOLUTE_TIMEOUT after login; an expired one needs a new login.
	AccessTokenTTL            time.Duration `env:"ACCESS_TOKEN_TTL" default:"1h" desc:"access token lifetime (min 1m, shorter than SESSION_IDLE_TIMEOUT)"`
	AccessTokenSecret         string        `env:"ACCESS_TOKEN_SECRET,secret" desc:"HMAC key (>= 32 characters) signing access tokens: openssl rand -hex 32"`
	AccessTokenPreviousSecret string        `env:"ACCESS_TOKEN_PREVIOUS_SECRET,secret" desc:"previous ACCESS_TOKEN_SECRET, still accepted during a rotation (one ACCESS_TOKEN_TTL)"`
	SessionIdleTimeout        time.Duration `env:"SESSION_IDLE_TIMEOUT" default:"720h" desc:"refresh token: end the session after this long without a refresh (min 1m)"`
	SessionAbsoluteTimeout    time.Duration `env:"SESSION_ABSOLUTE_TIMEOUT" default:"720h" desc:"refresh token: longest a session lasts from login, whatever the activity (>= SESSION_IDLE_TIMEOUT)"`

	SiteName string `env:"SITE_NAME" default:"IWillBeGoogler" desc:"product name in feeds and prerendered pages"`

	// Cloudflare Turnstile CAPTCHA on signup. Both empty disables it.
	TurnstileSiteKey string `env:"TURNSTILE_SITE_KEY" desc:"public Turnstile site key sent to the client; empty disables CAPTCHA"`
	TurnstileSecret  string `env:"TURNSTILE_SECRET,secret" desc:"Turnstile secret key that verifies signup tokens"`
	// TurnstileVerifyURL overrides Cloudflare's siteverify endpoint (tests).
	TurnstileVerifyURL string `env:"TURNSTILE_VERIFY_URL" desc:"siteverify endpoint override (tests only)"`
	CaptchaFailOpen    bool   `env:"CAPTCHA_FAIL_OPEN" default:"false" desc:"accept signups when Turnstile is unreachable (logged); default refuses them with 503"`

	GTMContainerID string `env:"GTM_CONTAINER_ID" desc:"Google Tag Manager container id (GTM-XXXXXXX) sent to the client; empty disables Tag Manager"`
	Analytics      bool   `env:"ANALYTICS" default:"true" desc:"record product analytics events (POST /api/events)"`

	RequireVerifiedEmail bool `env:"REQUIRE_VERIFIED_EMAIL" default:"true" desc:"block posting, commenting and new publications until the email is confirmed"`

	// Diagram workspace (/api/diagrams).
	DiagramVersionsKeepLast int `env:"DIAGRAM_VERSIONS_KEEP_LAST" default:"50" desc:"newest snapshots kept per diagram file (named versions are always kept)"`
	DiagramVersionsKeepDays int `env:"DIAGRAM_VERSIONS_KEEP_DAYS" default:"30" desc:"also keep the newest snapshot of each day for this many days"`
	DiagramMaxProjectMB     int `env:"DIAGRAM_MAX_PROJECT_MB" default:"10" desc:"largest diagram document accepted, in MiB"`
	DiagramMaxAssetMB       int `env:"DIAGRAM_MAX_ASSET_MB" default:"5" desc:"largest diagram image upload accepted, in MiB"`
	// UploadQuotaMB caps what one account stores through POST /api/uploads
	// (originals; thumbnails and variants are not counted).
	// UploadUnusedDays is how long an uploaded image nothing refers to is kept.
	UploadUnusedDays int `env:"UPLOAD_UNUSED_DAYS" default:"3" desc:"delete an uploaded image no story, comment or profile uses once it is this many days old; 0 = keep all"`
	UploadQuotaMB    int `env:"UPLOAD_QUOTA_MB" default:"2048" desc:"most image storage one account may use through /api/uploads, in MiB; 0 = unlimited"`
	// Live collaboration over MQTT (docs/MQTT.md): Yjs relay and audio rooms.
	CollabEnabled      bool   `env:"COLLAB_ENABLED" default:"true" desc:"serve live co-editing (the Yjs relay on the dg/f/{id}/yjs/* MQTT topics)"`
	CollabCompactAfter int    `env:"COLLAB_COMPACT_AFTER" default:"50" desc:"stored Yjs updates after which a client is asked to send a compacted snapshot"`
	ICEServers         string `env:"ICE_SERVERS" desc:"JSON array of WebRTC ICE servers for audio rooms, e.g. [{\"urls\":\"stun:host:3478\"},{\"urls\":\"turn:host:3478\",\"username\":\"u\",\"credential\":\"p\"}]; empty = a public STUN server"`
	RTCMaxPeers        int    `env:"RTC_MAX_PEERS" default:"6" desc:"audio room size (WebRTC mesh); clamped to 2-6"`
	AudioMaxPeers      int    `env:"AUDIO_MAX_PARTICIPANTS" default:"0" desc:"overrides RTC_MAX_PEERS when set; clamped to 2-6"`

	// MQTT broker (EMQX) of the diagram realtime channels.
	MQTTURL            string `env:"MQTT_URL" default:"tcp://localhost:1883" desc:"MQTT broker the API connects to (tcp://, mqtt://, tls:// or ws://); empty turns diagram realtime off"`
	MQTTUsername       string `env:"MQTT_USERNAME" default:"api" desc:"the API's own broker login (a broker superuser)"`
	MQTTPassword       string `env:"MQTT_PASSWORD,secret" desc:"password of MQTT_USERNAME (>= 32 chars in production; empty in dev uses a dev value)"`
	MQTTInternalSecret string `env:"MQTT_INTERNAL_SECRET,secret" desc:"bearer secret the broker sends to /api/internal/mqtt/* (>= 32 chars in production; empty in dev uses a dev value)"`
	EMQXAPIURL         string `env:"EMQX_API_URL" desc:"EMQX management API base URL (e.g. http://emqx:18083); with EMQX_API_KEY, revoked clients are disconnected; optional"`
	EMQXAPIKey         string `env:"EMQX_API_KEY" desc:"EMQX API key (optional)"`
	EMQXAPISecret      string `env:"EMQX_API_SECRET,secret" desc:"EMQX API secret (optional)"`
	MQTTPublicWSPath   string `env:"MQTT_PUBLIC_WS_PATH" default:"/mqtt" desc:"same-origin path browsers reach the broker's WebSocket listener on (the proxy in front of the site routes it); told to clients"`

	// Public API, webhooks, MCP and schema tools (/api/diagrams/v1, /mcp, /schema).
	WebhookAllowPrivate  bool `env:"WEBHOOK_ALLOW_PRIVATE" default:"false" desc:"allow diagram webhooks to call private, loopback and link-local addresses; never in production"`
	MCPEnabled           bool `env:"MCP_ENABLED" default:"true" desc:"serve the MCP server at /api/diagrams/mcp"`
	MCPRatePerMinute     int  `env:"MCP_RATE_LIMIT_PER_MINUTE" default:"120" desc:"MCP tool calls per access token (or user) per minute"`
	SchemaIntrospect     bool `env:"SCHEMA_INTROSPECT" default:"true" desc:"serve POST /api/diagrams/schema/introspect (read-only reverse-engineering of a live database)"`
	SchemaAllowPrivate   bool `env:"SCHEMA_ALLOW_PRIVATE" default:"false" desc:"let schema introspection connect to private, loopback and link-local databases; never in production"`
	DiagramMaxSDDMB      int  `env:"DIAGRAM_MAX_SDD_MB" default:"100" desc:"largest .sdd file imported, in MiB"`
	DiagramMaxSDDUnzipMB int  `env:"DIAGRAM_MAX_SDD_UNCOMPRESSED_MB" default:"300" desc:"largest .sdd file imported once unpacked, in MiB"`

	// ImportAllowPrivate lets story import fetch private addresses (tests only).
	ImportAllowPrivate bool `env:"IMPORT_ALLOW_PRIVATE" default:"false" desc:"allow story import from private and loopback addresses; never in production"`

	// RateLimitMultiplier scales every per-route limit; e2e suites raise it
	// so repeated runs don't hit 429. Production refuses anything but 1.
	RateLimitMultiplier int `env:"RATE_LIMIT_MULTIPLIER" default:"1" desc:"multiply all rate limits (dev only; production requires 1)"`

	// Social login. A provider is on only when both its id and secret are set.
	// Redirect URIs to register: PUBLIC_URL + /api/auth/oauth/google/callback and /github/callback.
	GoogleClientID     string `env:"GOOGLE_CLIENT_ID" desc:"Google OAuth client id"`
	GoogleClientSecret string `env:"GOOGLE_CLIENT_SECRET,secret" desc:"Google OAuth client secret"`
	GitHubClientID     string `env:"GITHUB_CLIENT_ID" desc:"GitHub OAuth app client id"`
	GitHubClientSecret string `env:"GITHUB_CLIENT_SECRET,secret" desc:"GitHub OAuth app client secret"`
	// Endpoints of the providers; change them only to point tests at a fake.
	GoogleIssuer   string `env:"GOOGLE_ISSUER" default:"https://accounts.google.com" desc:"Google OIDC issuer (tests only)"`
	GitHubAuthURL  string `env:"GITHUB_AUTH_URL" default:"https://github.com/login/oauth/authorize" desc:"GitHub authorize URL (tests only)"`
	GitHubTokenURL string `env:"GITHUB_TOKEN_URL" default:"https://github.com/login/oauth/access_token" desc:"GitHub token URL (tests only)"`
	GitHubAPIURL   string `env:"GITHUB_API_URL" default:"https://api.github.com" desc:"GitHub API base URL (tests only)"`

	// Telegram bot that links accounts and sends challenge notifications. It is
	// off without a token or with TELEGRAM_MAIN_MODE=off. (Separate from the
	// TELEGRAM_BOT_TOKEN of monitoring alerts.)
	TelegramBotToken      string `env:"TELEGRAM_MAIN_BOT_TOKEN,secret" desc:"token of the app's Telegram bot; empty disables it"`
	TelegramBotUsername   string `env:"TELEGRAM_MAIN_BOT_USERNAME" default:"iwillbegooglerbot" desc:"the bot's username, without @"`
	TelegramMode          string `env:"TELEGRAM_MAIN_MODE" default:"off" desc:"off, poll (the worker long-polls; one instance) or webhook (SITE_URL/api/telegram/webhook)"`
	TelegramWebhookSecret string `env:"TELEGRAM_MAIN_WEBHOOK_SECRET,secret" desc:"webhook mode: secret Telegram sends with each update (>= 32 chars in production; A-Z a-z 0-9 _ -)"`
	TelegramAPIURL        string `env:"TELEGRAM_MAIN_API_URL" desc:"Bot API base URL override (tests only)"`

	// Spector API console (/api/docs/), generated from this repo's source.
	DocsDir        string `env:"DOCS_DIR" default:"." desc:"source directory Spector scans"`
	DocsKey        string `env:"DOCS_KEY,secret" desc:"access key for the console; empty disables the console"`
	DocsProduction bool   `env:"DOCS_PRODUCTION" default:"true" desc:"hide source paths in the console"`
	PublicURL      string `env:"PUBLIC_URL" default:"http://localhost:8080" desc:"base URL the console calls"`
}

// Load reads .env (if present) and the process environment; the process
// environment wins. A key that is not set may come from a file named by
// KEY_FILE (Docker secrets, e.g. MFA_KEY_FILE=/run/secrets/mfa_key).
func Load() (Config, error) {
	files := newFileLookuper()
	cfg, err := oneenv.Parse[Config](oneenv.WithLookuper(files))
	if err = errors.Join(files.err(), err); err != nil {
		return Config{}, err
	}
	if err := cfg.Validate(); err != nil {
		return Config{}, err
	}
	return *cfg, nil
}

// Dev reports whether the app runs in development mode.
func (c Config) Dev() bool { return c.Env == "dev" }

// Validate fills development defaults in dev and refuses missing or
// well-known secrets everywhere else.
func (c *Config) Validate() error {
	if c.Env != "dev" && c.Env != "production" {
		return fmt.Errorf("config: APP_ENV must be dev or production, got %q", c.Env)
	}
	if _, err := c.TrustedProxyPrefixes(); err != nil {
		return err
	}
	if (c.TurnstileSiteKey == "") != (c.TurnstileSecret == "") {
		return errors.New("config: set both TURNSTILE_SITE_KEY and TURNSTILE_SECRET, or neither")
	}
	if c.RateLimitMultiplier < 0 {
		return fmt.Errorf("config: RATE_LIMIT_MULTIPLIER must not be negative, got %d", c.RateLimitMultiplier)
	}
	// Zero (a Config built without defaults) keeps Guard's own timeouts.
	if c.SessionIdleTimeout != 0 && c.SessionIdleTimeout < time.Minute {
		return fmt.Errorf("config: SESSION_IDLE_TIMEOUT must be at least 1m, got %s", c.SessionIdleTimeout)
	}
	if c.SessionAbsoluteTimeout != 0 && c.SessionAbsoluteTimeout < c.SessionIdleTimeout {
		return fmt.Errorf("config: SESSION_ABSOLUTE_TIMEOUT (%s) must not be shorter than SESSION_IDLE_TIMEOUT (%s)", c.SessionAbsoluteTimeout, c.SessionIdleTimeout)
	}
	if c.AccessTokenTTL != 0 && c.AccessTokenTTL < time.Minute {
		return fmt.Errorf("config: ACCESS_TOKEN_TTL must be at least 1m, got %s", c.AccessTokenTTL)
	}
	if c.AccessTokenTTL != 0 && c.SessionIdleTimeout != 0 && c.SessionIdleTimeout <= c.AccessTokenTTL {
		// the session is only touched on refresh: an idle window shorter than an access token would end it mid-use
		return fmt.Errorf("config: SESSION_IDLE_TIMEOUT (%s) must be longer than ACCESS_TOKEN_TTL (%s)", c.SessionIdleTimeout, c.AccessTokenTTL)
	}
	c.RateLimitMultiplier = max(c.RateLimitMultiplier, 1)
	if _, err := c.ICE(); err != nil {
		return err
	}
	switch c.TelegramMode {
	case "", "off", "poll":
	case "webhook":
		if c.TelegramBotToken != "" && (!webhookSecret.MatchString(c.TelegramWebhookSecret) || (!c.Dev() && len(c.TelegramWebhookSecret) < 32)) {
			return errors.New("config: TELEGRAM_MAIN_WEBHOOK_SECRET must be 32-256 characters of A-Z a-z 0-9 _ - for TELEGRAM_MAIN_MODE=webhook")
		}
	default:
		return fmt.Errorf("config: TELEGRAM_MAIN_MODE must be off, poll or webhook, got %q", c.TelegramMode)
	}
	if c.TelegramEnabled() && !botUsername.MatchString(c.TelegramBotUsername) {
		return errors.New("config: TELEGRAM_MAIN_BOT_USERNAME must be the bot's username without @")
	}
	if c.Dev() {
		if c.MFAKey == "" {
			c.MFAKey = DevMFAKey
		}
		if c.UnsubscribeKey == "" {
			c.UnsubscribeKey = DevUnsubscribeKey
		}
		if c.MQTTPassword == "" {
			c.MQTTPassword = DevMQTTPassword
		}
		if c.MQTTInternalSecret == "" {
			c.MQTTInternalSecret = DevMQTTSecret
		}
		if c.AccessTokenSecret == "" {
			c.AccessTokenSecret = DevAccessTokenSecret
		}
		return nil
	}
	var errs []error
	strong := func(name, v string) {
		if weakSecrets[v] || len(v) < 32 {
			errs = append(errs, fmt.Errorf("%s must be set to a random value of at least 32 characters", name))
		}
	}
	strong("MFA_KEY", c.MFAKey)
	strong("ACCESS_TOKEN_SECRET", c.AccessTokenSecret)
	if c.AccessTokenPreviousSecret != "" {
		strong("ACCESS_TOKEN_PREVIOUS_SECRET", c.AccessTokenPreviousSecret)
	}
	if c.MQTTURL != "" {
		strong("MQTT_PASSWORD", c.MQTTPassword)
		strong("MQTT_INTERNAL_SECRET", c.MQTTInternalSecret)
	}
	if c.UnsubscribeKey != "" {
		strong("UNSUBSCRIBE_KEY", c.UnsubscribeKey)
	}
	if c.MetricsToken != "" {
		strong("METRICS_TOKEN", c.MetricsToken)
	}
	if c.AdminPassword != "" && (weakSecrets[c.AdminPassword] || len(c.AdminPassword) < 12) {
		errs = append(errs, errors.New("ADMIN_PASSWORD is a known default or shorter than 12 characters"))
	}
	if c.RateLimitMultiplier > 1 {
		errs = append(errs, errors.New("RATE_LIMIT_MULTIPLIER must be 1"))
	}
	if weakSecrets[c.S3SecretKey] {
		errs = append(errs, errors.New("S3_SECRET_KEY is a known default"))
	}
	if weakSecrets[c.S3AccessKey] {
		errs = append(errs, errors.New("S3_ACCESS_KEY is a known default"))
	}
	if key, err := hex.DecodeString(c.AuditEmailKey); err != nil || len(key) < 32 {
		errs = append(errs, errors.New("AUDIT_EMAIL_KEY must be set to hex of at least 32 bytes (openssl rand -hex 32)"))
	}
	for name, on := range map[string]bool{
		"WEBHOOK_ALLOW_PRIVATE": c.WebhookAllowPrivate, "SCHEMA_ALLOW_PRIVATE": c.SchemaAllowPrivate, "IMPORT_ALLOW_PRIVATE": c.ImportAllowPrivate,
	} {
		if on {
			errs = append(errs, fmt.Errorf("%s must be false in production", name))
		}
	}
	if u, err := url.Parse(c.DatabaseURL); err == nil {
		if pw, _ := u.User.Password(); weakSecrets[pw] {
			errs = append(errs, errors.New("DATABASE_URL uses a known default password"))
		}
	}
	// The defaults point at a developer machine: links in email, RSS, the
	// sitemap and OAuth redirects would all be wrong.
	for name, v := range map[string]string{"SITE_URL": c.SiteURL, "PUBLIC_URL": c.PublicURL} {
		if localURL(v) {
			errs = append(errs, fmt.Errorf("%s must be the public address, not %s", name, v))
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("config (APP_ENV=production; use APP_ENV=dev locally): %w", errors.Join(errs...))
	}
	return nil
}

var (
	webhookSecret = regexp.MustCompile(`^[A-Za-z0-9_-]{1,256}$`)
	botUsername   = regexp.MustCompile(`^[A-Za-z0-9_]{3,32}$`)
)

// TelegramEnabled reports whether the app's Telegram bot is on.
func (c Config) TelegramEnabled() bool {
	return c.TelegramBotToken != "" && (c.TelegramMode == "poll" || c.TelegramMode == "webhook")
}

// MeshMaxPeers is the most people a WebRTC mesh audio room can hold.
const MeshMaxPeers = 6

// AudioPeers is the audio room size: AUDIO_MAX_PARTICIPANTS, else
// RTC_MAX_PEERS, clamped to 2..MeshMaxPeers.
func (c Config) AudioPeers() int {
	n := c.RTCMaxPeers
	if c.AudioMaxPeers > 0 {
		n = c.AudioMaxPeers
	}
	return min(max(n, 2), MeshMaxPeers)
}

// ICEServer is one STUN or TURN server handed to browsers.
type ICEServer struct {
	URLs       []string `json:"urls"`
	Username   string   `json:"username,omitempty"`
	Credential string   `json:"credential,omitempty"`
}

// DefaultICE is used when ICE_SERVERS is empty.
var DefaultICE = []ICEServer{{URLs: []string{"stun:stun.l.google.com:19302"}}}

// ICE parses ICE_SERVERS (a JSON array whose "urls" is a string or a list of
// stun:, stuns:, turn: or turns: URLs).
func (c Config) ICE() ([]ICEServer, error) {
	if strings.TrimSpace(c.ICEServers) == "" {
		return DefaultICE, nil
	}
	var raw []struct {
		URLs       json.RawMessage `json:"urls"`
		Username   string          `json:"username"`
		Credential string          `json:"credential"`
	}
	if err := json.Unmarshal([]byte(c.ICEServers), &raw); err != nil {
		return nil, fmt.Errorf("config: ICE_SERVERS: expected a JSON array of {urls, username?, credential?}: %w", err)
	}
	out := make([]ICEServer, 0, len(raw))
	for _, s := range raw {
		var urls []string
		if json.Unmarshal(s.URLs, &urls) != nil {
			var one string
			if err := json.Unmarshal(s.URLs, &one); err != nil {
				return nil, errors.New("config: ICE_SERVERS: urls must be a string or a list of strings")
			}
			urls = []string{one}
		}
		if len(urls) == 0 {
			return nil, errors.New("config: ICE_SERVERS: urls must not be empty")
		}
		for _, u := range urls {
			if !iceURL.MatchString(u) {
				return nil, fmt.Errorf("config: ICE_SERVERS: %q is not a stun:, stuns:, turn: or turns: URL", u)
			}
		}
		out = append(out, ICEServer{URLs: urls, Username: s.Username, Credential: s.Credential})
	}
	return out, nil
}

var iceURL = regexp.MustCompile(`(?i)^(stun|stuns|turn|turns):\S+$`)

// TrustedProxyPrefixes parses TRUSTED_PROXIES.
func (c Config) TrustedProxyPrefixes() ([]netip.Prefix, error) {
	var out []netip.Prefix
	for _, s := range splitList(c.TrustedProxies) {
		p, err := netip.ParsePrefix(s)
		if err != nil {
			return nil, fmt.Errorf("config: TRUSTED_PROXIES: %w", err)
		}
		out = append(out, p)
	}
	return out, nil
}

// AllowedOrigins is CORS_ORIGINS, or the client site (and, in dev only, the
// local admin panel).
func (c Config) AllowedOrigins() []string {
	if o := splitList(c.CORSOrigins); len(o) > 0 {
		return o
	}
	site := strings.TrimRight(c.SiteURL, "/")
	if c.Dev() {
		// local admin panel: the old dev port, the docker stack (:3100) and the Vite dev server (:5174)
		return []string{site, "http://localhost:8082", "http://localhost:3100", "http://localhost:5174"}
	}
	return []string{site}
}

// localURL reports whether raw points at this machine.
func localURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	switch strings.ToLower(u.Hostname()) {
	case "localhost", "127.0.0.1", "::1":
		return true
	}
	return false
}

func splitList(s string) []string {
	var out []string
	for _, v := range strings.Split(s, ",") {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}

// GoogleEnabled and GitHubEnabled tell which social logins are configured.
func (c Config) GoogleEnabled() bool { return c.GoogleClientID != "" && c.GoogleClientSecret != "" }
func (c Config) GitHubEnabled() bool { return c.GitHubClientID != "" && c.GitHubClientSecret != "" }
