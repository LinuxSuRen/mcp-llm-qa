package main

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

type settings struct {
	BaseURL      string `json:"base_url"`
	Model        string `json:"model"`
	APIKey       string `json:"api_key"`
	SystemPrompt string `json:"system_prompt"`
}

type settingsUpdate struct {
	BaseURL      string  `json:"base_url"`
	Model        string  `json:"model"`
	APIKey       *string `json:"api_key,omitempty"`
	SystemPrompt string  `json:"system_prompt"`
}

var errInvalidSettings = errors.New("设置无效")

type store struct {
	mu         sync.RWMutex
	dir        string
	config     settings
	adminToken string
	mcpToken   string
}

func openStore(dir string) (*store, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, fmt.Errorf("创建数据目录: %w", err)
	}
	info, err := os.Stat(dir)
	if err != nil {
		return nil, fmt.Errorf("检查数据目录: %w", err)
	}
	if !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return nil, errors.New("数据目录必须仅对当前用户开放")
	}
	s := &store{dir: dir}
	if s.adminToken, err = loadToken(filepath.Join(dir, "admin-token")); err != nil {
		return nil, fmt.Errorf("准备管理令牌: %w", err)
	}
	if s.mcpToken, err = loadToken(filepath.Join(dir, "mcp-token")); err != nil {
		return nil, fmt.Errorf("准备 MCP 令牌: %w", err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "settings.json"))
	if errors.Is(err, os.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return nil, fmt.Errorf("读取设置: %w", err)
	}
	if err := json.Unmarshal(raw, &s.config); err != nil {
		return nil, fmt.Errorf("解析设置: %w", err)
	}
	if err := validateSettings(s.config); err != nil {
		return nil, fmt.Errorf("无效的已保存设置: %w", err)
	}
	return s, nil
}

func loadToken(path string) (string, error) {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err == nil {
		var raw [32]byte
		if _, err := rand.Read(raw[:]); err != nil {
			f.Close()
			os.Remove(path)
			return "", err
		}
		token := base64.RawURLEncoding.EncodeToString(raw[:])
		if _, err := f.WriteString(token + "\n"); err != nil {
			f.Close()
			os.Remove(path)
			return "", err
		}
		if err := f.Close(); err != nil {
			os.Remove(path)
			return "", err
		}
		return token, nil
	}
	if !errors.Is(err, os.ErrExist) {
		return "", err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return "", errors.New("令牌文件必须是仅所有者可访问的普通文件")
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	token := strings.TrimSpace(string(raw))
	if len(token) < 32 || strings.ContainsAny(token, " \t\r\n") {
		return "", errors.New("令牌文件内容无效")
	}
	return token, nil
}

func (s *store) get() settings {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.config
}

func (s *store) update(update settingsUpdate) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := settings{
		BaseURL: strings.TrimRight(strings.TrimSpace(update.BaseURL), "/"),
		Model:   strings.TrimSpace(update.Model), APIKey: s.config.APIKey,
		SystemPrompt: strings.TrimSpace(update.SystemPrompt),
	}
	if update.APIKey != nil {
		next.APIKey = strings.TrimSpace(*update.APIKey)
	}
	if err := validateSettings(next); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return fmt.Errorf("编码设置: %w", err)
	}
	tmp, err := os.CreateTemp(s.dir, ".settings-*")
	if err != nil {
		return fmt.Errorf("创建设置文件: %w", err)
	}
	defer os.Remove(tmp.Name())
	if _, err = tmp.Write(append(raw, '\n')); err != nil {
		tmp.Close()
		return fmt.Errorf("写入设置: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("保存设置: %w", err)
	}
	if err := os.Rename(tmp.Name(), filepath.Join(s.dir, "settings.json")); err != nil {
		return fmt.Errorf("替换设置文件: %w", err)
	}
	s.config = next
	return nil
}

func validateSettings(cfg settings) error {
	if cfg.BaseURL == "" && cfg.Model == "" && cfg.APIKey == "" && cfg.SystemPrompt == "" {
		return nil
	}
	u, err := url.Parse(cfg.BaseURL)
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return fmt.Errorf("%w: 请输入有效的 HTTP 或 HTTPS 模型基础地址", errInvalidSettings)
	}
	if cfg.Model == "" || len(cfg.Model) > 256 {
		return fmt.Errorf("%w: 请输入有效的模型名称", errInvalidSettings)
	}
	if len(cfg.APIKey) > 8192 || strings.ContainsAny(cfg.APIKey, "\r\n") || len(cfg.SystemPrompt) > 16000 {
		return fmt.Errorf("%w: 密钥或系统提示词无效或过长", errInvalidSettings)
	}
	return nil
}
