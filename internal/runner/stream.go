package runner

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// ChatMessage is an OpenAI-style message.
type ChatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

// ChatRequest is the subset of the OpenAI chat API we use.
type ChatRequest struct {
	Model       string
	Messages    []ChatMessage
	MaxTokens   int
	Temperature float64
	Seed        int
	Extra       map[string]any
}

// GenResult captures output text and timing metrics for one request.
type GenResult struct {
	Text             string  `json:"text"`
	Reasoning        string  `json:"reasoning,omitempty"`
	PromptTokens     int     `json:"prompt_tokens"`
	CompletionTokens int     `json:"completion_tokens"`
	TTFTms           float64 `json:"ttft_ms"`
	TotalMs          float64 `json:"total_ms"`
	TokPerSec        float64 `json:"tok_per_sec"`
	PromptTokPerSec  float64 `json:"prompt_tok_per_sec"`
	DraftN           int     `json:"draft_n"`
	DraftAccepted    int     `json:"draft_accepted"`
	FinishReason     string  `json:"finish_reason"`
	MetricsSource    string  `json:"metrics_source"` // "llama.cpp timings" | "client clock"
}

type chunk struct {
	Choices []struct {
		Delta struct {
			Content          string `json:"content"`
			ReasoningContent string `json:"reasoning_content"`
			Reasoning        string `json:"reasoning"`
		} `json:"delta"`
		Message *struct {
			Content          string `json:"content"`
			ReasoningContent string `json:"reasoning_content"`
		} `json:"message"`
		FinishReason *string `json:"finish_reason"`
	} `json:"choices"`
	Usage *struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
	} `json:"usage"`
	Timings *struct {
		PromptN            int     `json:"prompt_n"`
		PromptMs           float64 `json:"prompt_ms"`
		PromptPerSecond    float64 `json:"prompt_per_second"`
		PredictedN         int     `json:"predicted_n"`
		PredictedMs        float64 `json:"predicted_ms"`
		PredictedPerSecond float64 `json:"predicted_per_second"`
		DraftN             int     `json:"draft_n"`
		DraftNAccepted     int     `json:"draft_n_accepted"`
	} `json:"timings"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// ChatStream sends a streaming chat completion and measures TTFT, tok/s and
// (for llama.cpp) speculative draft acceptance. onDelta receives text pieces
// with kind "content" or "reasoning".
func ChatStream(ctx context.Context, client *http.Client, baseURL, apiKey string, headers map[string]string, req ChatRequest, onDelta func(kind, text string)) (GenResult, error) {
	var res GenResult
	body := map[string]any{
		"model":          req.Model,
		"messages":       req.Messages,
		"stream":         true,
		"stream_options": map[string]any{"include_usage": true},
		"temperature":    req.Temperature,
	}
	if req.MaxTokens > 0 {
		body["max_tokens"] = req.MaxTokens
	}
	if req.Seed != 0 {
		body["seed"] = req.Seed
	}
	for k, v := range req.Extra {
		body[k] = v
	}
	b, _ := json.Marshal(body)
	url := strings.TrimRight(baseURL, "/") + "/chat/completions"
	hreq, err := http.NewRequestWithContext(ctx, "POST", url, bytes.NewReader(b))
	if err != nil {
		return res, err
	}
	hreq.Header.Set("Content-Type", "application/json")
	hreq.Header.Set("Accept", "text/event-stream")
	if apiKey != "" {
		hreq.Header.Set("Authorization", "Bearer "+apiKey)
	}
	for k, v := range headers {
		hreq.Header.Set(k, v)
	}
	t0 := time.Now()
	resp, err := client.Do(hreq)
	if err != nil {
		return res, err
	}
	defer resp.Body.Close()
	if resp.StatusCode/100 != 2 {
		eb, _ := io.ReadAll(io.LimitReader(resp.Body, 2000))
		return res, fmt.Errorf("HTTP %d from %s: %s", resp.StatusCode, url, strings.TrimSpace(string(eb)))
	}
	var text, reasoning strings.Builder
	firstTok := time.Time{}
	deltas := 0
	var serverTPS, promptTPS float64
	handle := func(c chunk) {
		if c.Error != nil && c.Error.Message != "" {
			err = fmt.Errorf("stream error: %s", c.Error.Message)
		}
		for _, ch := range c.Choices {
			piece, rpiece := ch.Delta.Content, ch.Delta.ReasoningContent+ch.Delta.Reasoning
			if ch.Message != nil {
				piece += ch.Message.Content
				rpiece += ch.Message.ReasoningContent
			}
			if (piece != "" || rpiece != "") && firstTok.IsZero() {
				firstTok = time.Now()
			}
			if rpiece != "" {
				reasoning.WriteString(rpiece)
				deltas++
				if onDelta != nil {
					onDelta("reasoning", rpiece)
				}
			}
			if piece != "" {
				text.WriteString(piece)
				deltas++
				if onDelta != nil {
					onDelta("content", piece)
				}
			}
			if ch.FinishReason != nil && *ch.FinishReason != "" {
				res.FinishReason = *ch.FinishReason
			}
		}
		if c.Usage != nil {
			res.PromptTokens = c.Usage.PromptTokens
			res.CompletionTokens = c.Usage.CompletionTokens
		}
		if c.Timings != nil {
			if c.Timings.PredictedPerSecond > 0 {
				serverTPS = c.Timings.PredictedPerSecond
			}
			promptTPS = c.Timings.PromptPerSecond
			res.DraftN = c.Timings.DraftN
			res.DraftAccepted = c.Timings.DraftNAccepted
			if res.CompletionTokens == 0 {
				res.CompletionTokens = c.Timings.PredictedN
			}
			if res.PromptTokens == 0 {
				res.PromptTokens = c.Timings.PromptN
			}
		}
	}
	if strings.Contains(resp.Header.Get("Content-Type"), "application/json") {
		// Endpoint ignored stream=true: parse a single JSON response.
		var c chunk
		if derr := json.NewDecoder(resp.Body).Decode(&c); derr != nil {
			return res, derr
		}
		handle(c)
	} else {
		sc := bufio.NewScanner(resp.Body)
		sc.Buffer(make([]byte, 256*1024), 8*1024*1024)
		for sc.Scan() {
			line := strings.TrimSpace(sc.Text())
			if !strings.HasPrefix(line, "data:") {
				continue
			}
			data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
			if data == "[DONE]" {
				break
			}
			var c chunk
			if json.Unmarshal([]byte(data), &c) == nil {
				handle(c)
			}
		}
		if serr := sc.Err(); serr != nil && ctx.Err() == nil {
			err = serr
		}
	}
	end := time.Now()
	res.Text = text.String()
	res.Reasoning = reasoning.String()
	res.TotalMs = float64(end.Sub(t0).Microseconds()) / 1000
	if !firstTok.IsZero() {
		res.TTFTms = float64(firstTok.Sub(t0).Microseconds()) / 1000
	}
	if res.CompletionTokens == 0 {
		res.CompletionTokens = deltas // approximation when usage is not reported
	}
	res.PromptTokPerSec = promptTPS
	if serverTPS > 0 {
		res.TokPerSec = serverTPS
		res.MetricsSource = "llama.cpp timings"
	} else {
		gen := (res.TotalMs - res.TTFTms) / 1000
		if gen > 0 && res.CompletionTokens > 1 {
			res.TokPerSec = float64(res.CompletionTokens-1) / gen
		}
		res.MetricsSource = "client clock"
	}
	if ctx.Err() != nil && err == nil {
		err = ctx.Err()
	}
	return res, err
}
