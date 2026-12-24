package domain

import (
	"context"
	"errors"
	"regexp"
)

// APIAccount contains no credential. An empty EnvVar selects the system keyring.
type APIAccount struct {
	// LocalAgents holds space-separated collector IDs for navigation only.
	LocalAgents                                     string
	ID, Provider, Name, ProjectID, EnvVar, Endpoint string
	Enabled                                         bool
}

const (
	ProviderBailian      = "bailian"
	ProviderCopilot      = "copilot"
	ProviderCursor       = "cursor"
	ProviderDevin        = "devin"
	ProviderGLM          = "glm"
	ProviderZAI          = "zai"
	ProviderMiniMaxCN    = "minimax-cn"
	ProviderMiniMax      = "minimax"
	ProviderKimi         = "kimi"
	ProviderKimiIntl     = "kimi-intl"
	ProviderOpenCodeGo   = "opencode-go"
	ProviderOpenCodeZen  = "opencode-zen"
	ProviderCommandCode  = "commandcode"
	ProviderAnthropic    = "anthropic"
	ProviderMoonshot     = "moonshot"
	ProviderMoonshotIntl = "moonshot-intl"
	ProviderCustom       = "custom"
	ProviderOpenAI       = "openai"
	ProviderDeepSeek     = "deepseek"
	ProviderOpenRouter   = "openrouter"
)

type APIBalance struct {
	Currency                      string
	TotalMicros                   int64
	GrantedMicros, ToppedUpMicros *int64
}

type APIModelUsage struct {
	Model                                             string
	InputTokens, OutputTokens, CachedTokens, Requests int64
}

// APIDay is a UTC billing day. Only the provider's reported spend belongs here.
type APIDay struct {
	StartMS    int64
	Currency   string
	CostMicros *int64
	Models     []APIModelUsage
}

// APIWindow represents a provider-reported quota. Counts and percentages
// are kept separate when the provider does not expose an absolute cap.
type APIWindow struct {
	Label, Unit                          string
	Used, Limit, Remaining, RemainingPct *float64
	ResetMS                              int64
}

type APIReport struct {
	EnvTag                                   string `json:"-"`
	Plan                                     string
	Windows                                  []APIWindow
	AtMS                                     int64
	Balances                                 []APIBalance
	KeyLimitMicros, KeyRemainingMicros       *int64
	DailyMicros, WeeklyMicros, MonthlyMicros *int64
	Days                                     []APIDay
}

type AccountStore interface {
	ListAccounts(context.Context) ([]APIAccount, error)
	SaveAccount(context.Context, APIAccount) error
	ResetAccount(context.Context, APIAccount) error
	DeleteAccount(context.Context, string) error
	SaveReport(ctx context.Context, id string, report APIReport) error
	ReadReport(ctx context.Context, id string, sinceMS int64) (APIReport, error)
}

// AccountView is an immutable account snapshot shared across live frames.
type AccountView struct {
	APIAccount
	Report APIReport
	Busy   bool
	Error  error
}

var (
	ErrAccountChanged     = errors.New("credential_changed")
	ErrAccountAuth        = errors.New("auth")
	ErrAccountForbidden   = errors.New("forbidden")
	ErrAccountRateLimit   = errors.New("rate_limit")
	ErrAccountNetwork     = errors.New("network")
	ErrAccountResponse    = errors.New("response")
	ErrAccountEnvironment = errors.New("environment")
	ErrAccountSecret      = errors.New("secret")
	ErrAccountInvalid     = errors.New("invalid")
	ErrAccountBusy        = errors.New("busy")
	ErrAccountStorage     = errors.New("storage")
	ErrAccountPaused      = errors.New("paused")
)

type AccountManager interface {
	Add(ctx context.Context, account APIAccount, key string) error
	Test(ctx context.Context, account APIAccount, key string) error
	Update(ctx context.Context, account APIAccount, key string) error
	SetEnabled(ctx context.Context, id string, enabled bool) error
	Refresh(ctx context.Context, id string) error
	Delete(ctx context.Context, id string) error
}

var (
	envName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,127}$`)
	// GitHub and Command Code keys can themselves be valid variable names.
	keyPattern = regexp.MustCompile(`(^|[^A-Za-z0-9])(gh[pousr]_|github_pat_|user_|sk[-_]|csk-|apk_|dsk-)[A-Za-z0-9._-]{16,}`)
)

func LooksLikeKey(value string) bool { return keyPattern.MatchString(value) }
func ValidEnvName(value string) bool { return envName.MatchString(value) && !LooksLikeKey(value) }
