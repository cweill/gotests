package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/cweill/gotests/internal/models"
)

// DefaultLiteLLMEndpoint is where a LiteLLM proxy listens by default.
const DefaultLiteLLMEndpoint = "http://localhost:4000"

// LiteLLMProvider generates test cases through a LiteLLM proxy, which serves
// OpenAI, Anthropic, Gemini, Bedrock, Azure, Ollama and other models behind
// one OpenAI-compatible API. The model is a model name configured on the proxy.
type LiteLLMProvider struct {
	endpoint       string
	model          string
	apiKey         string
	minCases       int
	maxCases       int
	maxRetries     int
	requestTimeout time.Duration
	healthTimeout  time.Duration
	client         *http.Client
}

// NewLiteLLMProvider creates a LiteLLM provider with the given config. The
// endpoint may include a trailing /v1. The API key is optional (proxies without
// auth); when set it is sent as a bearer token.
func NewLiteLLMProvider(cfg *Config) (*LiteLLMProvider, error) {
	if cfg == nil {
		cfg = DefaultConfig()
		cfg.Provider = "litellm"
		cfg.Endpoint = DefaultLiteLLMEndpoint
	}
	endpoint := strings.TrimSuffix(strings.TrimRight(cfg.Endpoint, "/"), "/v1")
	if err := validateEndpointURL(endpoint); err != nil {
		return nil, fmt.Errorf("invalid endpoint: %w", err)
	}

	return &LiteLLMProvider{
		endpoint:       endpoint,
		model:          cfg.Model,
		apiKey:         cfg.APIKey,
		minCases:       cfg.MinCases,
		maxCases:       cfg.MaxCases,
		maxRetries:     cfg.MaxRetries,
		requestTimeout: time.Duration(cfg.RequestTimeout) * time.Second,
		healthTimeout:  time.Duration(cfg.HealthTimeout) * time.Second,
		client: &http.Client{
			Timeout: time.Duration(cfg.RequestTimeout) * time.Second,
		},
	}, nil
}

// Name returns the provider name.
func (l *LiteLLMProvider) Name() string {
	return "litellm"
}

// IsAvailable checks that the proxy answers and accepts the API key.
func (l *LiteLLMProvider) IsAvailable() bool {
	ctx, cancel := context.WithTimeout(context.Background(), l.healthTimeout)
	defer cancel()
	_, err := l.listModels(ctx)
	return err == nil
}

// CheckModel verifies that the proxy serves the configured model, so a typo or
// a key without access fails once up front with the names that can be used,
// instead of on every function.
func (l *LiteLLMProvider) CheckModel(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, l.healthTimeout)
	defer cancel()

	served, err := l.listModels(ctx)
	if err != nil {
		return fmt.Errorf("LiteLLM proxy at %s is not available: %w", l.endpoint, err)
	}
	if l.model == "" {
		return fmt.Errorf("no model set for the LiteLLM proxy at %s; use -ai-model with one of: %s", l.endpoint, strings.Join(served, ", "))
	}
	for _, id := range served {
		// Wildcard routes such as "openai/*" serve every model under the prefix.
		if id == l.model || (strings.HasSuffix(id, "/*") && strings.HasPrefix(l.model, strings.TrimSuffix(id, "*"))) {
			return nil
		}
	}
	return fmt.Errorf("model %q is not served by the LiteLLM proxy at %s; available models: %s", l.model, l.endpoint, strings.Join(served, ", "))
}

// listModels returns the model names the proxy serves for this key.
func (l *LiteLLMProvider) listModels(ctx context.Context) ([]string, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", l.endpoint+"/v1/models", nil)
	if err != nil {
		return nil, err
	}
	l.setAuth(req)

	resp, err := l.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, MaxResponseSize))
	if err != nil {
		return nil, fmt.Errorf("read models: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET /v1/models returned %d: %s", resp.StatusCode, errorMessage(body))
	}

	var result struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &result); err != nil {
		return nil, fmt.Errorf("decode models: %w", err)
	}
	ids := make([]string, 0, len(result.Data))
	for _, m := range result.Data {
		ids = append(ids, m.ID)
	}
	sort.Strings(ids)
	return ids, nil
}

// GenerateTestCases generates test cases through the LiteLLM proxy, retrying with
// the validation error as feedback like the Ollama provider.
func (l *LiteLLMProvider) GenerateTestCases(ctx context.Context, fn *models.Function) ([]TestCase, error) {
	scaffold := buildTestScaffold(fn)
	prompt := buildGoPrompt(fn, scaffold, l.minCases, l.maxCases, "")

	var lastErr error
	for attempt := 0; attempt < l.maxRetries; attempt++ {
		if err := ctx.Err(); err != nil {
			return nil, fmt.Errorf("context cancelled: %w", err)
		}

		if attempt > 0 && lastErr != nil {
			prompt = buildGoPrompt(fn, scaffold, l.minCases, l.maxCases, lastErr.Error())
		}

		cases, err := l.generateGo(ctx, prompt)
		if err != nil {
			lastErr = err
			continue
		}

		if err := validateTestCases(cases, fn); err != nil {
			lastErr = err
			continue
		}

		return cases, nil
	}

	return nil, fmt.Errorf("failed after %d attempts: %w", l.maxRetries, lastErr)
}

// generateGo sends the prompt to /v1/chat/completions and parses the Go code reply.
func (l *LiteLLMProvider) generateGo(ctx context.Context, prompt string) ([]TestCase, error) {
	reqBody := map[string]interface{}{
		"model":       l.model,
		"messages":    []map[string]string{{"role": "user", "content": prompt}},
		"temperature": 0.0, // Deterministic generation for test cases
		"seed":        42,  // Fixed seed where the upstream supports it
		// Upstreams that reject temperature or seed (e.g. reasoning models,
		// Anthropic) get them dropped by LiteLLM instead of failing the request.
		"drop_params": true,
	}

	body, err := json.Marshal(reqBody)
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, "POST", l.endpoint+"/v1/chat/completions", bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	l.setAuth(req)

	resp, err := l.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()

	respBody, err := io.ReadAll(io.LimitReader(resp.Body, MaxResponseSize))
	if err != nil {
		return nil, fmt.Errorf("read response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("litellm returned %d: %s", resp.StatusCode, errorMessage(respBody))
	}

	var result struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(respBody, &result); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}
	if len(result.Choices) == 0 || result.Choices[0].Message.Content == "" {
		return nil, fmt.Errorf("empty response from model %q", l.model)
	}
	content := result.Choices[0].Message.Content

	cases, err := parseGoTestCases(content, l.maxCases)
	if err != nil {
		return nil, fmt.Errorf("parse Go test cases: %w\n\nLLM Response:\n%s", err, content)
	}

	return cases, nil
}

func (l *LiteLLMProvider) setAuth(req *http.Request) {
	if l.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+l.apiKey)
	}
}

// errorMessage extracts the message of an OpenAI-style error body, falling back
// to the raw body.
func errorMessage(body []byte) string {
	var e struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &e) == nil && e.Error.Message != "" {
		return e.Error.Message
	}
	return strings.TrimSpace(string(body))
}
