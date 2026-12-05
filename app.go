package main

import (
	"context"
	"crypto/subtle"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

//go:embed all:web/dist
var webFiles embed.FS

type app struct {
	store  *store
	llm    *llmClient
	mcp    *mcp.Server
	static http.Handler
}

func newApp(st *store) (*app, error) {
	static, err := fs.Sub(webFiles, "web/dist")
	if err != nil {
		return nil, fmt.Errorf("加载界面: %w", err)
	}
	a := &app{store: st, llm: &llmClient{http: &http.Client{}}, static: http.FileServer(http.FS(static))}
	a.mcp = mcp.NewServer(&mcp.Implementation{Name: "mcp-llm-qa", Version: version},
		&mcp.ServerOptions{Instructions: "使用 ask_llm 回答常识、解释和开放性问题。不要使用它操作设备或声称已经执行操作。"})
	a.mcp.AddTool(&mcp.Tool{
		Name: "ask_llm", Title: "大模型问答",
		Description: "使用已配置的大模型回答用户的开放性问题、常识问题和解释请求。请将用户完整问题放入 question；不会控制设备。问题会发送至配置的模型服务。",
		InputSchema: map[string]any{
			"type": "object", "properties": map[string]any{
				"question": map[string]any{"type": "string", "description": "用户的完整问题"},
			}, "required": []string{"question"}, "additionalProperties": false,
		},
		Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
	}, a.askTool)
	return a, nil
}

func (a *app) askTool(ctx context.Context, req *mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	var input struct {
		Question string `json:"question"`
	}
	if err := decodeJSON(strings.NewReader(string(req.Params.Arguments)), &input); err != nil {
		return toolError("问题参数无效"), nil
	}
	if strings.TrimSpace(input.Question) == "" || len(input.Question) > maxQuestionBytes {
		return toolError("请输入不超过 12000 字节的问题"), nil
	}
	answer, err := a.llm.ask(ctx, a.store.get(), input.Question)
	if err != nil {
		slog.Warn("模型问答失败", "error", err)
		return toolError("模型服务不可用，请检查设置或稍后重试"), nil
	}
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: answer}}}, nil
}

func toolError(message string) *mcp.CallToolResult {
	return &mcp.CallToolResult{IsError: true, Content: []mcp.Content{&mcp.TextContent{Text: message}}}
}

func (a *app) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})
	mux.Handle("GET /api/settings", a.requireToken(a.store.adminToken, http.HandlerFunc(a.getSettings)))
	mux.Handle("PUT /api/settings", a.requireToken(a.store.adminToken, http.HandlerFunc(a.putSettings)))
	mux.Handle("POST /api/chat", a.requireToken(a.store.adminToken, http.HandlerFunc(a.chat)))
	mcpHandler := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return a.mcp },
		&mcp.StreamableHTTPOptions{SessionTimeout: 30 * time.Minute, DisableLocalhostProtection: true})
	mux.Handle("/mcp", a.requireToken(a.store.mcpToken, mcpHandler))
	mux.Handle("/", a.static)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; base-uri 'none'; frame-ancestors 'none'; form-action 'self'")
		if strings.HasPrefix(r.URL.Path, "/api/") {
			w.Header().Set("Cache-Control", "no-store")
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead && strings.HasPrefix(r.URL.Path, "/api/") {
			if origin := r.Header.Get("Origin"); origin != "" {
				u, err := url.Parse(origin)
				if err != nil || (u.Scheme != "http" && u.Scheme != "https") || !strings.EqualFold(u.Host, r.Host) {
					writeError(w, http.StatusForbidden, "forbidden_origin", "请求来源不被允许")
					return
				}
			}
		}
		mux.ServeHTTP(w, r)
	})
}

func (a *app) requireToken(token string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		const prefix = "Bearer "
		value := r.Header.Get("Authorization")
		if !strings.HasPrefix(value, prefix) || subtle.ConstantTimeCompare([]byte(strings.TrimPrefix(value, prefix)), []byte(token)) != 1 {
			w.Header().Set("WWW-Authenticate", "Bearer")
			writeError(w, http.StatusUnauthorized, "unauthorized", "令牌无效或已过期")
			return
		}
		if r.URL.Path == "/mcp" {
			_ = http.NewResponseController(w).SetWriteDeadline(time.Time{})
		}
		next.ServeHTTP(w, r)
	})
}

func (a *app) getSettings(w http.ResponseWriter, _ *http.Request) {
	cfg := a.store.get()
	writeJSON(w, http.StatusOK, map[string]any{
		"base_url": cfg.BaseURL, "model": cfg.Model, "has_api_key": cfg.APIKey != "", "system_prompt": cfg.SystemPrompt,
	})
}

func (a *app) putSettings(w http.ResponseWriter, r *http.Request) {
	var update settingsUpdate
	if err := readJSON(w, r, &update); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "设置格式无效")
		return
	}
	if err := a.store.update(update); err != nil {
		slog.Warn("保存设置失败", "error", err)
		if errors.Is(err, errInvalidSettings) {
			writeError(w, http.StatusBadRequest, "invalid_settings", "设置无效，请检查地址和模型")
		} else {
			writeError(w, http.StatusInternalServerError, "save_failed", "无法保存设置，请检查服务状态")
		}
		return
	}
	a.getSettings(w, r)
}

func (a *app) chat(w http.ResponseWriter, r *http.Request) {
	var input struct {
		Question string `json:"question"`
	}
	if err := readJSON(w, r, &input); err != nil || strings.TrimSpace(input.Question) == "" || len(input.Question) > maxQuestionBytes {
		writeError(w, http.StatusBadRequest, "invalid_question", "请输入不超过 12000 字节的问题")
		return
	}
	answer, err := a.llm.ask(r.Context(), a.store.get(), input.Question)
	if err != nil {
		slog.Warn("模型问答失败", "error", err)
		writeError(w, http.StatusBadGateway, "model_unavailable", "模型服务不可用，请检查设置或稍后重试")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"answer": answer})
}

func readJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		return errors.New("expected JSON")
	}
	return decodeJSON(http.MaxBytesReader(w, r.Body, 64<<10), dst)
}

func decodeJSON(r io.Reader, dst any) error {
	decoder := json.NewDecoder(r)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dst); err != nil {
		return err
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return errors.New("unexpected trailing data")
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, data any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(map[string]any{"data": data}); err != nil {
		slog.Warn("写入响应失败", "error", err)
	}
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(map[string]any{"error": map[string]string{"code": code, "message": message}}); err != nil {
		slog.Warn("写入错误响应失败", "error", err)
	}
}
