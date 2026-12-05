package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type tokenTransport struct {
	token string
}

func (t tokenTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	copy := req.Clone(req.Context())
	copy.Header = req.Header.Clone()
	copy.Header.Set("Authorization", "Bearer "+t.token)
	return http.DefaultTransport.RoundTrip(copy)
}

func TestSettingsPersistenceAndSecrets(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	s, err := openStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if s.adminToken == s.mcpToken {
		t.Fatal("management and MCP tokens must differ")
	}
	key := "example-test-key"
	if err := s.update(settingsUpdate{BaseURL: "https://example.test/v1/", Model: "test-model", APIKey: &key}); err != nil {
		t.Fatal(err)
	}
	if err := s.update(settingsUpdate{BaseURL: "https://example.test/v1", Model: "new-model"}); err != nil {
		t.Fatal(err)
	}
	reloaded, err := openStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.get().APIKey != key || reloaded.get().Model != "new-model" || reloaded.adminToken != s.adminToken {
		t.Fatal("saved settings or token were not restored")
	}
	for _, file := range []string{"settings.json", "admin-token", "mcp-token"} {
		info, err := os.Stat(filepath.Join(dir, file))
		if err != nil || info.Mode().Perm() != 0600 {
			t.Fatalf("%s permissions: info=%v err=%v", file, info, err)
		}
	}
	if err := s.update(settingsUpdate{BaseURL: "https://user:pass@example.test/v1", Model: "model"}); err == nil {
		t.Fatal("URL containing credentials was accepted")
	}
	if s.get().Model != "new-model" {
		t.Fatal("invalid update changed settings")
	}
	empty := ""
	if err := s.update(settingsUpdate{BaseURL: "https://example.test/v1", Model: "new-model", APIKey: &empty}); err != nil {
		t.Fatal(err)
	}
	if s.get().APIKey != "" {
		t.Fatal("API key was not removed")
	}
}

func TestMCPAndWebQuestionAnswering(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer example-test-key" {
			t.Errorf("unexpected model request: %s %s", r.Method, r.URL.Path)
		}
		var body struct {
			Model    string `json:"model"`
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		if body.Model != "test-model" || len(body.Messages) != 2 || body.Messages[0].Role != "system" || body.Messages[1].Content != "你好" {
			t.Errorf("unexpected model request: %+v", body)
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"choices":[{"message":{"content":"你好，世界。"}}]}`)
	}))
	defer upstream.Close()
	s, err := openStore(filepath.Join(t.TempDir(), "data"))
	if err != nil {
		t.Fatal(err)
	}
	key := "example-test-key"
	if err := s.update(settingsUpdate{BaseURL: upstream.URL + "/v1", Model: "test-model", APIKey: &key, SystemPrompt: "请简短回答"}); err != nil {
		t.Fatal(err)
	}
	a, err := newApp(s)
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(a.handler())
	defer server.Close()

	request := func(method, path, token string, body []byte) *http.Response {
		t.Helper()
		req, err := http.NewRequest(method, server.URL+path, bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}
	resp := request("GET", "/api/settings", s.mcpToken, nil)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("MCP token accessed settings: %d", resp.StatusCode)
	}
	resp.Body.Close()
	resp = request("GET", "/api/settings", s.adminToken, nil)
	raw, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil || resp.StatusCode != http.StatusOK || bytes.Contains(raw, []byte(key)) || !bytes.Contains(raw, []byte(`"has_api_key":true`)) {
		t.Fatalf("settings disclosure or error: %d %s %v", resp.StatusCode, raw, err)
	}
	resp = request("POST", "/api/chat", s.adminToken, []byte(`{"question":"你好"}`))
	raw, err = io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil || resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), "你好，世界。") {
		t.Fatalf("web chat: %d %s %v", resp.StatusCode, raw, err)
	}

	ctx := context.Background()
	client := mcp.NewClient(&mcp.Implementation{Name: "audio-wake-test", Version: "1"}, nil)
	session, err := client.Connect(ctx, &mcp.StreamableClientTransport{
		Endpoint: server.URL + "/mcp", HTTPClient: &http.Client{Transport: tokenTransport{token: s.mcpToken}},
		DisableStandaloneSSE: true,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	tools, err := session.ListTools(ctx, nil)
	if err != nil || len(tools.Tools) != 1 || tools.Tools[0].Name != "ask_llm" || !tools.Tools[0].Annotations.ReadOnlyHint {
		t.Fatalf("MCP tools = %+v, %v", tools, err)
	}
	result, err := session.CallTool(ctx, &mcp.CallToolParams{Name: "ask_llm", Arguments: map[string]any{"question": "你好"}})
	if err != nil || result.IsError || len(result.Content) != 1 {
		t.Fatalf("MCP response = %+v, %v", result, err)
	}
	text, ok := result.Content[0].(*mcp.TextContent)
	if !ok || text.Text != "你好，世界。" {
		t.Fatalf("MCP text = %+v", result.Content)
	}
	result, err = session.CallTool(ctx, &mcp.CallToolParams{Name: "ask_llm", Arguments: map[string]any{"question": ""}})
	if err != nil || !result.IsError {
		t.Fatalf("empty question = %+v, %v", result, err)
	}
}

func TestProviderFailureDoesNotExposeResponse(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "example-test-key must not leak", http.StatusUnauthorized)
	}))
	defer upstream.Close()
	c := &llmClient{http: upstream.Client()}
	_, err := c.ask(context.Background(), settings{BaseURL: upstream.URL, Model: "test", APIKey: "example-test-key"}, "你好")
	if err == nil || strings.Contains(err.Error(), "example-test-key") {
		t.Fatalf("unsafe provider failure: %v", err)
	}
}

func TestSettingsValidationAndSaveFailure(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "data")
	s, err := openStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	a, err := newApp(s)
	if err != nil {
		t.Fatal(err)
	}
	request := func(body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPut, "http://localhost/api/settings", strings.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+s.adminToken)
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		a.handler().ServeHTTP(w, r)
		return w
	}
	invalid := request(`{"base_url":"not-a-url","model":"test"}`)
	if invalid.Code != http.StatusBadRequest || !strings.Contains(invalid.Body.String(), "invalid_settings") {
		t.Fatalf("invalid settings: %d %s", invalid.Code, invalid.Body.String())
	}
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	failed := request(`{"base_url":"https://example.test/v1","model":"test"}`)
	if failed.Code != http.StatusInternalServerError || !strings.Contains(failed.Body.String(), "save_failed") {
		t.Fatalf("save failure: %d %s", failed.Code, failed.Body.String())
	}
}
