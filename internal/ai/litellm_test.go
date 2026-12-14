package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/cweill/gotests/internal/models"
)

const addTestCode = "```go\n" + `package testdata

import "testing"

func TestAdd(t *testing.T) {
	type args struct {
		a int
		b int
	}
	tests := []struct {
		name string
		args args
		want int
	}{
		{
			name: "positive_numbers",
			args: args{a: 2, b: 3},
			want: 5,
		},
		{
			name: "negative_numbers",
			args: args{a: -2, b: -3},
			want: -5,
		},
	}
}` + "\n```"

// fakeProxy is a minimal LiteLLM proxy: /v1/models and /v1/chat/completions.
type fakeProxy struct {
	models     []string
	key        string // required bearer key, if set
	replies    []string
	chatStatus int
	requests   []map[string]interface{}
	authSeen   []string
}

func (f *fakeProxy) handler(t *testing.T) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		f.authSeen = append(f.authSeen, r.Header.Get("Authorization"))
		if f.key != "" && r.Header.Get("Authorization") != "Bearer "+f.key {
			w.WriteHeader(http.StatusUnauthorized)
			w.Write([]byte(`{"error":{"message":"Authentication Error, Invalid API key provided."}}`))
			return
		}
		switch r.URL.Path {
		case "/v1/models":
			data := []map[string]string{}
			for _, m := range f.models {
				data = append(data, map[string]string{"id": m})
			}
			json.NewEncoder(w).Encode(map[string]interface{}{"data": data})
		case "/v1/chat/completions":
			var body map[string]interface{}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Errorf("decode request: %v", err)
			}
			f.requests = append(f.requests, body)
			if f.chatStatus != 0 && f.chatStatus != http.StatusOK {
				w.WriteHeader(f.chatStatus)
				w.Write([]byte(`{"error":{"message":"litellm.BadRequestError: model overloaded"}}`))
				return
			}
			reply := f.replies[0]
			if len(f.replies) > 1 {
				f.replies = f.replies[1:]
			}
			json.NewEncoder(w).Encode(map[string]interface{}{
				"choices": []map[string]interface{}{{"message": map[string]string{"role": "assistant", "content": reply}}},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}
}

func newTestLiteLLM(t *testing.T, endpoint, model, key string) *LiteLLMProvider {
	t.Helper()
	p, err := NewLiteLLMProvider(&Config{
		Provider:       "litellm",
		Endpoint:       endpoint,
		Model:          model,
		APIKey:         key,
		MinCases:       2,
		MaxCases:       5,
		MaxRetries:     3,
		RequestTimeout: 10,
		HealthTimeout:  2,
	})
	if err != nil {
		t.Fatalf("NewLiteLLMProvider() error = %v", err)
	}
	return p
}

func addFunction() *models.Function {
	return &models.Function{
		Name: "Add",
		Parameters: []*models.Field{
			{Name: "a", Type: &models.Expression{Value: "int"}},
			{Name: "b", Type: &models.Expression{Value: "int"}},
		},
		Results: []*models.Field{
			{Type: &models.Expression{Value: "int"}},
		},
	}
}

func TestNewProvider(t *testing.T) {
	tests := []struct {
		provider string
		wantName string
		wantErr  bool
	}{
		{provider: "", wantName: "ollama"},
		{provider: "ollama", wantName: "ollama"},
		{provider: "litellm", wantName: "litellm"},
		{provider: "openai", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.provider, func(t *testing.T) {
			cfg := DefaultConfig()
			cfg.Provider = tt.provider
			got, err := NewProvider(cfg)
			if (err != nil) != tt.wantErr {
				t.Fatalf("NewProvider() error = %v, wantErr %v", err, tt.wantErr)
			}
			if tt.wantErr {
				if got != nil {
					t.Errorf("NewProvider() = %#v, want a nil interface on error", got)
				}
				return
			}
			if got.Name() != tt.wantName {
				t.Errorf("Name() = %q, want %q", got.Name(), tt.wantName)
			}
		})
	}
}

func TestNewLiteLLMProvider_Endpoint(t *testing.T) {
	for _, endpoint := range []string{"http://localhost:4000", "http://localhost:4000/", "http://localhost:4000/v1", "http://localhost:4000/v1/"} {
		p := newTestLiteLLM(t, endpoint, "m", "")
		if p.endpoint != "http://localhost:4000" {
			t.Errorf("endpoint %q normalized to %q", endpoint, p.endpoint)
		}
	}
	if _, err := NewLiteLLMProvider(&Config{Endpoint: "file:///etc/passwd"}); err == nil {
		t.Error("NewLiteLLMProvider() accepted a file:// endpoint")
	}
}

func TestLiteLLMProvider_CheckModel(t *testing.T) {
	tests := []struct {
		name    string
		model   string
		key     string
		wantErr string
	}{
		{name: "served_model", model: "gpt-4.1-mini", key: "sk-test"},
		{name: "wildcard_route", model: "anthropic/claude-haiku-4-5", key: "sk-test"},
		{name: "unknown_model_lists_served", model: "gpt-4.1-mni", key: "sk-test", wantErr: "available models: anthropic/*, gemini-2.5-flash, gpt-4.1-mini"},
		{name: "no_model_lists_served", model: "", key: "sk-test", wantErr: "use -ai-model with one of: anthropic/*"},
		{name: "wrong_key", model: "gpt-4.1-mini", key: "sk-wrong", wantErr: "Invalid API key provided"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			proxy := &fakeProxy{models: []string{"gpt-4.1-mini", "gemini-2.5-flash", "anthropic/*"}, key: "sk-test"}
			server := httptest.NewServer(proxy.handler(t))
			defer server.Close()

			p := newTestLiteLLM(t, server.URL, tt.model, tt.key)
			err := p.CheckModel(context.Background())
			if tt.wantErr == "" {
				if err != nil {
					t.Fatalf("CheckModel() error = %v", err)
				}
				if !p.IsAvailable() {
					t.Error("IsAvailable() = false for a reachable proxy")
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Errorf("CheckModel() error = %v, want it to contain %q", err, tt.wantErr)
			}
		})
	}
}

func TestLiteLLMProvider_IsAvailable_Unreachable(t *testing.T) {
	p := newTestLiteLLM(t, "http://127.0.0.1:1", "m", "")
	if p.IsAvailable() {
		t.Error("IsAvailable() = true for an unreachable proxy")
	}
}

func TestLiteLLMProvider_GenerateTestCases(t *testing.T) {
	proxy := &fakeProxy{models: []string{"gpt-4.1-mini"}, key: "sk-test", replies: []string{addTestCode}}
	server := httptest.NewServer(proxy.handler(t))
	defer server.Close()

	p := newTestLiteLLM(t, server.URL+"/v1", "gpt-4.1-mini", "sk-test")
	cases, err := p.GenerateTestCases(context.Background(), addFunction())
	if err != nil {
		t.Fatalf("GenerateTestCases() error = %v", err)
	}
	if len(cases) != 2 || cases[0].Name != "positive_numbers" || cases[0].Args["a"] != "2" || cases[1].Want["want"] != "-5" {
		t.Errorf("GenerateTestCases() = %+v", cases)
	}

	req := proxy.requests[0]
	if req["model"] != "gpt-4.1-mini" || req["drop_params"] != true || req["temperature"] != 0.0 {
		t.Errorf("request = %v, want model, temperature 0 and drop_params", req)
	}
	msgs := req["messages"].([]interface{})
	if msg := msgs[0].(map[string]interface{}); msg["role"] != "user" || !strings.Contains(msg["content"].(string), "Add") {
		t.Errorf("messages = %v, want the Go prompt as a user message", msgs)
	}
	for _, auth := range proxy.authSeen {
		if auth != "Bearer sk-test" {
			t.Errorf("Authorization = %q, want the API key as a bearer token", auth)
		}
	}
}

func TestLiteLLMProvider_GenerateTestCases_RetriesWithFeedback(t *testing.T) {
	proxy := &fakeProxy{models: []string{"m"}, replies: []string{"not go code {{{", addTestCode}}
	server := httptest.NewServer(proxy.handler(t))
	defer server.Close()

	p := newTestLiteLLM(t, server.URL, "m", "")
	if _, err := p.GenerateTestCases(context.Background(), addFunction()); err != nil {
		t.Fatalf("GenerateTestCases() error = %v", err)
	}
	if len(proxy.requests) != 2 {
		t.Fatalf("got %d requests, want 2 (one retry)", len(proxy.requests))
	}
	if proxy.authSeen[0] != "" {
		t.Errorf("Authorization = %q, want none without an API key", proxy.authSeen[0])
	}
}

func TestLiteLLMProvider_GenerateTestCases_Errors(t *testing.T) {
	proxy := &fakeProxy{models: []string{"m"}, chatStatus: http.StatusBadRequest}
	server := httptest.NewServer(proxy.handler(t))
	defer server.Close()

	p := newTestLiteLLM(t, server.URL, "m", "")
	_, err := p.GenerateTestCases(context.Background(), addFunction())
	if err == nil || !strings.Contains(err.Error(), "litellm returned 400: litellm.BadRequestError: model overloaded") {
		t.Errorf("GenerateTestCases() error = %v, want the proxy's error message", err)
	}
	if len(proxy.requests) != 3 {
		t.Errorf("got %d requests, want MaxRetries (3)", len(proxy.requests))
	}
}
