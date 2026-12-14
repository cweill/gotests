package main

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

func Test_valOrGetenv(t *testing.T) {
	const (
		testEnvVarKey = "GOTESTS_TEST_KEY"
		testEnvVarVal = "testify"
	)

	if err := os.Setenv(testEnvVarKey, testEnvVarVal); err != nil {
		t.Fatalf("setting environment variable: %v", err)
	}

	defer func(t *testing.T) {
		if err := os.Unsetenv(testEnvVarKey); err != nil {
			t.Fatalf("unsetting environment variable: %v", err)
		}
	}(t)

	type args struct {
		val string
		key string
	}
	tests := []struct {
		name string
		args args
		want string
	}{
		{
			name: "both val and key are empty",
			args: args{
				val: "",
				key: "",
			},
			want: "",
		},
		{
			name: "val=my_template, key=GOTESTS_TEST_KEY",
			args: args{
				val: "my_template",
				key: testEnvVarKey,
			},
			want: "my_template",
		},
		{
			name: "val is empty, key=GOTESTS_TEST_KEY",
			args: args{
				val: "",
				key: testEnvVarKey,
			},
			want: testEnvVarVal,
		},
		{
			name: "val is empty, key contains unset key",
			args: args{
				val: "",
				key: "GOTESTS_TEST_KEY_X",
			},
			want: "",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := valOrGetenv(tt.args.val, tt.args.key); got != tt.want {
				t.Errorf("valOrGetenv() = %v, want %v", got, tt.want)
			}
		})
	}
}

func Test_printVersion(t *testing.T) {
	// Capture stdout
	oldStdout := os.Stdout
	r, w, _ := os.Pipe()
	os.Stdout = w

	printVersion()

	w.Close()
	os.Stdout = oldStdout

	var buf bytes.Buffer
	buf.ReadFrom(r)
	output := buf.String()

	// Check that output contains expected strings
	if !strings.Contains(output, "gotests") {
		t.Errorf("printVersion() output should contain 'gotests', got: %s", output)
	}

	if !strings.Contains(output, "Go version:") {
		t.Errorf("printVersion() output should contain 'Go version:', got: %s", output)
	}
}

func Test_resolveAIFlags(t *testing.T) {
	const (
		ollamaModel    = "qwen2.5-coder:0.5b"
		ollamaEndpoint = "http://localhost:11434"
	)
	tests := []struct {
		name         string
		provider     string
		model        string
		endpoint     string
		set          map[string]bool
		wantModel    string
		wantEndpoint string
		wantErr      bool
	}{
		{
			name:         "ollama keeps its defaults",
			provider:     "ollama",
			model:        ollamaModel,
			endpoint:     ollamaEndpoint,
			wantModel:    ollamaModel,
			wantEndpoint: ollamaEndpoint,
		},
		{
			name:     "ollama requires a model",
			provider: "ollama",
			endpoint: ollamaEndpoint,
			set:      map[string]bool{"ai-model": true},
			wantErr:  true,
		},
		{
			name:         "litellm replaces the Ollama defaults",
			provider:     "litellm",
			model:        ollamaModel,
			endpoint:     ollamaEndpoint,
			wantModel:    "",
			wantEndpoint: "http://localhost:4000",
		},
		{
			name:         "litellm keeps explicit flags",
			provider:     "litellm",
			model:        "gpt-4.1-mini",
			endpoint:     "https://llm.internal.example.com",
			set:          map[string]bool{"ai-model": true, "ai-endpoint": true},
			wantModel:    "gpt-4.1-mini",
			wantEndpoint: "https://llm.internal.example.com",
		},
		{
			name:     "unknown provider",
			provider: "openai",
			model:    ollamaModel,
			endpoint: ollamaEndpoint,
			wantErr:  true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotModel, gotEndpoint, err := resolveAIFlags(tt.provider, tt.model, tt.endpoint, tt.set)
			if (err != nil) != tt.wantErr {
				t.Fatalf("resolveAIFlags() error = %v, wantErr %v", err, tt.wantErr)
			}
			if gotModel != tt.wantModel || gotEndpoint != tt.wantEndpoint {
				t.Errorf("resolveAIFlags() = (%q, %q), want (%q, %q)", gotModel, gotEndpoint, tt.wantModel, tt.wantEndpoint)
			}
		})
	}
}
