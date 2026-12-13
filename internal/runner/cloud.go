package runner

import (
	"net/http"
	"time"
)

// CloudConfig describes one OpenAI-compatible cloud model. The API key lives
// only in memory for the duration of a request and is never written to disk.
type CloudConfig struct {
	Provider       string  `json:"provider"`
	BaseURL        string  `json:"base_url"`
	APIKey         string  `json:"api_key,omitempty"`
	Model          string  `json:"model"`
	InputUSDPer1M  float64 `json:"input_usd_per_1m"`
	OutputUSDPer1M float64 `json:"output_usd_per_1m"`
	INRPerUSD      float64 `json:"inr_per_usd"`
}

// CloudPreset is a pre-filled provider/model with editable list prices.
type CloudPreset struct {
	ID             string  `json:"id"`
	Provider       string  `json:"provider"`
	Label          string  `json:"label"`
	BaseURL        string  `json:"base_url"`
	Model          string  `json:"model"`
	InputUSDPer1M  float64 `json:"input_usd_per_1m"`
	OutputUSDPer1M float64 `json:"output_usd_per_1m"`
	KeyHint        string  `json:"key_hint"`
}

// Presets: prices are editable defaults (USD per 1M tokens) - always confirm
// against the provider's current pricing page before publishing numbers.
var Presets = []CloudPreset{
	{ID: "openai-gpt-4o", Provider: "OpenAI", Label: "OpenAI · gpt-4o", BaseURL: "https://api.openai.com/v1", Model: "gpt-4o", InputUSDPer1M: 2.50, OutputUSDPer1M: 10.00, KeyHint: "sk-..."},
	{ID: "openai-gpt-4o-mini", Provider: "OpenAI", Label: "OpenAI · gpt-4o-mini", BaseURL: "https://api.openai.com/v1", Model: "gpt-4o-mini", InputUSDPer1M: 0.15, OutputUSDPer1M: 0.60, KeyHint: "sk-..."},
	{ID: "openrouter-claude-sonnet-4", Provider: "OpenRouter", Label: "OpenRouter · anthropic/claude-sonnet-4", BaseURL: "https://openrouter.ai/api/v1", Model: "anthropic/claude-sonnet-4", InputUSDPer1M: 3.00, OutputUSDPer1M: 15.00, KeyHint: "sk-or-..."},
	{ID: "openrouter-gemini-2.5-pro", Provider: "OpenRouter", Label: "OpenRouter · google/gemini-2.5-pro", BaseURL: "https://openrouter.ai/api/v1", Model: "google/gemini-2.5-pro", InputUSDPer1M: 1.25, OutputUSDPer1M: 10.00, KeyHint: "sk-or-..."},
	{ID: "openrouter-gpt-4o", Provider: "OpenRouter", Label: "OpenRouter · openai/gpt-4o", BaseURL: "https://openrouter.ai/api/v1", Model: "openai/gpt-4o", InputUSDPer1M: 2.50, OutputUSDPer1M: 10.00, KeyHint: "sk-or-..."},
	{ID: "gemini-openai-compat", Provider: "Google Gemini", Label: "Google Gemini (OpenAI-compatible) · gemini-2.5-flash", BaseURL: "https://generativelanguage.googleapis.com/v1beta/openai", Model: "gemini-2.5-flash", InputUSDPer1M: 0.30, OutputUSDPer1M: 2.50, KeyHint: "AIza..."},
	{ID: "anthropic-openai-compat", Provider: "Anthropic", Label: "Anthropic (OpenAI SDK compatibility) · claude-sonnet-4", BaseURL: "https://api.anthropic.com/v1", Model: "claude-sonnet-4-20250514", InputUSDPer1M: 3.00, OutputUSDPer1M: 15.00, KeyHint: "sk-ant-..."},
	{ID: "custom", Provider: "Custom", Label: "Custom OpenAI-compatible endpoint", BaseURL: "http://localhost:8000/v1", Model: "my-model", InputUSDPer1M: 0, OutputUSDPer1M: 0, KeyHint: "optional"},
}

// CostINR converts token usage into rupees.
func CostINR(c CloudConfig, promptTok, complTok int) float64 {
	rate := c.INRPerUSD
	if rate <= 0 {
		rate = 86
	}
	usd := float64(promptTok)/1e6*c.InputUSDPer1M + float64(complTok)/1e6*c.OutputUSDPer1M
	return usd * rate
}

// NewCloudClient returns an HTTP client suitable for cloud APIs.
func NewCloudClient() *http.Client { return &http.Client{Timeout: 5 * time.Minute} }
