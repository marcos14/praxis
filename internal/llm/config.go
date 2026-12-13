// Package llm is the client of an OpenAI compatible chat completions API (OpenRouter), with tool
// calling, structured output and streaming, written with the standard library only
// (docs/COORDENADOR-ATIVO.md 3.1).
//
// One request is a Request; Client.Complete sends it and waits for the whole answer, Client.Stream
// sends it over server-sent events and hands each piece of text to a function as it arrives. Both
// return the same Response: the assistant message (text or tool calls), the finish reason, the model
// and the provider that answered, and the usage with its cost.
//
// Tools and an output schema never go together in a request that may call tools. Measured with the
// model of the owner: with both, after the result of a tool the model called the same tool again with
// the same arguments, 5 times of 5. So Complete and Stream refuse, before any network call, a Request
// with an output schema and tools unless its tool choice is "none". A caller that needs a structured
// answer after using tools runs two phases:
//
//  1. the tool phase: Tools, no Output; each answer with tool calls is followed by the results
//     (messages with role "tool") and a new request with the same tools;
//  2. one final request with Output and ToolChoice "none" (the tools may stay listed, which keeps the
//     cached prefix of the prompt) or with no tools at all.
//
// Every request carries the routing of the provider: require_parameters (only providers that accept
// every parameter sent), data_collection "deny" and, unless switched off, zdr (zero data retention).
// The fallback models go in the "models" array: OpenRouter routes to the next one by itself.
//
// A temporary failure (rate limit, provider down, timeout of the request, empty answer) is tried
// once more inside the client; the rest comes back at once as an *Error, whose Reason is the cause in
// plain Portuguese for the screen. The API key never appears in an error, a log line or a returned
// text: every message built from a response or from the transport is scrubbed of it.
package llm

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"strings"
	"time"
)

// DefaultBaseURL is the API of OpenRouter.
const DefaultBaseURL = "https://openrouter.ai/api/v1"

// Defaults of the configuration.
const (
	// DefaultMaxTokens is the ceiling of the answer of a request that sets none. A reasoning model
	// counts its reasoning in it: too small a ceiling ends the answer by "length" with no text.
	DefaultMaxTokens = 8192
	// DefaultTimeout is the time of one HTTP request, the stream included.
	DefaultTimeout = 2 * time.Minute
	// DefaultRetryWait is the wait before the second attempt when the server gives no Retry-After;
	// DefaultMaxRetryAfter caps a Retry-After.
	DefaultRetryWait     = 2 * time.Second
	DefaultMaxRetryAfter = 20 * time.Second
)

// Reasoning efforts accepted (empty: the default of the model, nothing is sent).
var Efforts = []string{"", "low", "medium", "high"}

// Config is the connection to the model. The API key is a secret: String, GoString and LogValue
// leave it out, and it is never marshalled.
type Config struct {
	APIKey string `json:"-"`
	// BaseURL is the root of the API, without the trailing slash (DefaultBaseURL when empty).
	BaseURL string
	Model   string
	// Fallbacks are tried by OpenRouter, in order, when Model fails (the "models" array).
	Fallbacks []string
	// ReasoningEffort: "", "low", "medium" or "high".
	ReasoningEffort string
	// ZDR restricts the routing to endpoints with zero data retention (provider.zdr).
	ZDR bool
	// Providers, when listed, are the only providers the routing may use (provider.only).
	Providers []string
	// IgnoreProviders are providers the routing never uses (provider.ignore): one that corrupts text,
	// which the controller cannot tell in free text, is excluded by the operator. A slug in Providers
	// too is ignored (normalize takes it out of Providers).
	IgnoreProviders []string
	// MaxTokens is the ceiling of the answer of a request that sets none (DefaultMaxTokens when 0).
	MaxTokens int
	// Timeout is the time of one HTTP request (DefaultTimeout when 0).
	Timeout time.Duration
	// RetryWait and MaxRetryAfter: see DefaultRetryWait (zero: the defaults; tests shorten them).
	RetryWait     time.Duration
	MaxRetryAfter time.Duration
}

// Environment variables. Each one is read with the PRAXIS_ prefix and, when that is empty, without
// it (OPENROUTER_API_KEY, ...), so a .env written for other tools works too.
const (
	EnvAPIKey          = "PRAXIS_OPENROUTER_API_KEY"
	EnvModel           = "PRAXIS_OPENROUTER_MODEL"
	EnvFallbacks       = "PRAXIS_OPENROUTER_FALLBACK_MODELS"
	EnvBaseURL         = "PRAXIS_OPENROUTER_BASE_URL"
	EnvEffort          = "PRAXIS_OPENROUTER_REASONING_EFFORT"
	EnvZDR             = "PRAXIS_OPENROUTER_ZDR"
	EnvProviders       = "PRAXIS_OPENROUTER_PROVIDERS"
	EnvIgnoreProviders = "PRAXIS_OPENROUTER_IGNORE_PROVIDERS"
)

// EnvNames are the variables FromEnv reads, under both names.
func EnvNames() []string {
	out := []string{}
	for _, n := range []string{EnvAPIKey, EnvModel, EnvFallbacks, EnvBaseURL, EnvEffort, EnvZDR, EnvProviders, EnvIgnoreProviders} {
		out = append(out, n, strings.TrimPrefix(n, "PRAXIS_"))
	}
	return out
}

// KeyEnvNames are the variables that hold the key, under both names: the controller removes them
// from its environment once read, so no child process inherits them.
func KeyEnvNames() []string {
	return []string{EnvAPIKey, strings.TrimPrefix(EnvAPIKey, "PRAXIS_")}
}

// FromEnv reads the configuration from the environment. Without a key it returns ok false and no
// error: the controller runs as before, with no model. The errors name the variable and never repeat
// a value.
func FromEnv(getenv func(string) string) (Config, bool, error) {
	get := func(name string) string {
		if v := strings.TrimSpace(getenv(name)); v != "" {
			return v
		}
		return strings.TrimSpace(getenv(strings.TrimPrefix(name, "PRAXIS_")))
	}
	c := Config{APIKey: get(EnvAPIKey), Model: get(EnvModel), BaseURL: get(EnvBaseURL), ReasoningEffort: strings.ToLower(get(EnvEffort)), ZDR: true}
	if c.APIKey == "" {
		return Config{}, false, nil
	}
	if c.Model == "" {
		return Config{}, false, fmt.Errorf("%s (ou %s) é obrigatória quando %s está definida: diga qual modelo da OpenRouter usar, por exemplo z-ai/glm-5.3", EnvModel, strings.TrimPrefix(EnvModel, "PRAXIS_"), EnvAPIKey)
	}
	c.Fallbacks = list(get(EnvFallbacks))
	c.Providers = list(get(EnvProviders))
	c.IgnoreProviders = list(get(EnvIgnoreProviders))
	switch strings.ToLower(get(EnvZDR)) {
	case "", "1", "true", "on", "sim", "yes":
	case "0", "false", "off", "nao", "não", "no":
		c.ZDR = false
	default:
		return Config{}, false, fmt.Errorf("%s deve ser ligado (1, true, on, sim) ou desligado (0, false, off, não); vazio liga", EnvZDR)
	}
	if err := c.normalize(); err != nil {
		return Config{}, false, err
	}
	return c, true, nil
}

// list splits a comma list, without blanks and repetitions.
func list(s string) []string {
	out := []string{}
	for _, x := range strings.Split(s, ",") {
		if x = strings.TrimSpace(x); x != "" && !contains(out, x) {
			out = append(out, x)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// containsFold is contains ignoring the case (the slugs of the providers).
func containsFold(list []string, s string) bool {
	for _, x := range list {
		if strings.EqualFold(x, s) {
			return true
		}
	}
	return false
}

// normalize checks the configuration and fills the defaults.
func (c *Config) normalize() error {
	if c.APIKey == "" {
		return fmt.Errorf("%s está vazia", EnvAPIKey)
	}
	if strings.ContainsAny(c.APIKey, " \t\r\n") {
		return fmt.Errorf("%s tem espaço ou quebra de linha no meio", EnvAPIKey)
	}
	if c.Model == "" {
		return fmt.Errorf("%s está vazia", EnvModel)
	}
	if c.BaseURL == "" {
		c.BaseURL = DefaultBaseURL
	}
	c.BaseURL = strings.TrimRight(c.BaseURL, "/")
	u, err := url.Parse(c.BaseURL)
	// The value is not repeated: an address may carry a secret in it.
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return fmt.Errorf("%s deve ser um endereço como %s, sem usuário, senha ou parâmetros", EnvBaseURL, DefaultBaseURL)
	}
	switch {
	case u.Scheme == "https":
	case u.Scheme == "http" && loopback(u.Hostname()):
	default:
		return fmt.Errorf("%s deve usar https (http só vale para localhost, 127.0.0.1 ou [::1])", EnvBaseURL)
	}
	if !contains(Efforts, c.ReasoningEffort) {
		return fmt.Errorf("%s deve ser low, medium ou high (vazio: o padrão do modelo)", EnvEffort)
	}
	// A provider in both lists is ignored: it leaves the allow list. An allow list left empty that way
	// would mean any provider, the opposite of what was asked.
	if len(c.Providers) > 0 && len(c.IgnoreProviders) > 0 {
		only := []string{}
		for _, p := range c.Providers {
			if !containsFold(c.IgnoreProviders, p) {
				only = append(only, p)
			}
		}
		if len(only) == 0 {
			return fmt.Errorf("todos os provedores de %s estão também em %s: nenhum provedor sobraria", EnvProviders, EnvIgnoreProviders)
		}
		c.Providers = only
	}
	fallbacks := []string{}
	for _, m := range c.Fallbacks {
		if m != c.Model && !contains(fallbacks, m) {
			fallbacks = append(fallbacks, m)
		}
	}
	c.Fallbacks = nil
	if len(fallbacks) > 0 {
		c.Fallbacks = fallbacks
	}
	if c.MaxTokens < 0 {
		return errors.New("o limite de tokens da resposta não pode ser negativo")
	}
	if c.MaxTokens == 0 {
		c.MaxTokens = DefaultMaxTokens
	}
	if c.Timeout <= 0 {
		c.Timeout = DefaultTimeout
	}
	if c.RetryWait <= 0 {
		c.RetryWait = DefaultRetryWait
	}
	if c.MaxRetryAfter <= 0 {
		c.MaxRetryAfter = DefaultMaxRetryAfter
	}
	return nil
}

func loopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback() && (ip.Equal(net.IPv4(127, 0, 0, 1)) || ip.Equal(net.IPv6loopback))
}

// Host is the host of the API (openrouter.ai), for the screen.
func (c Config) Host() string {
	if u, err := url.Parse(c.BaseURL); err == nil && u.Host != "" {
		return u.Host
	}
	return c.BaseURL
}

// Models are the model and its fallbacks, in order.
func (c Config) Models() []string {
	return append([]string{c.Model}, c.Fallbacks...)
}

// String describes the configuration without the key.
func (c Config) String() string {
	return fmt.Sprintf("llm.Config{BaseURL:%s Model:%s Fallbacks:%v ReasoningEffort:%q ZDR:%t Providers:%v IgnoreProviders:%v MaxTokens:%d Timeout:%s}",
		c.BaseURL, c.Model, c.Fallbacks, c.ReasoningEffort, c.ZDR, c.Providers, c.IgnoreProviders, c.MaxTokens, c.Timeout)
}

// GoString is String: %#v never prints the key either.
func (c Config) GoString() string { return c.String() }

// LogValue keeps the key out of slog.
func (c Config) LogValue() slog.Value {
	return slog.GroupValue(slog.String("base_url", c.BaseURL), slog.String("model", c.Model), slog.Any("fallbacks", c.Fallbacks),
		slog.String("reasoning_effort", c.ReasoningEffort), slog.Bool("zdr", c.ZDR), slog.Any("providers", c.Providers), slog.Any("ignore_providers", c.IgnoreProviders))
}
