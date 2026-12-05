package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const maxQuestionBytes = 12000

type llmClient struct {
	http *http.Client
}

func (c *llmClient) ask(ctx context.Context, cfg settings, question string) (string, error) {
	question = strings.TrimSpace(question)
	if question == "" || len(question) > maxQuestionBytes {
		return "", errors.New("请输入不超过 12000 字节的问题")
	}
	if cfg.BaseURL == "" || cfg.Model == "" {
		return "", errors.New("请先在设置中填写模型地址和名称")
	}
	messages := make([]map[string]string, 0, 2)
	if cfg.SystemPrompt != "" {
		messages = append(messages, map[string]string{"role": "system", "content": cfg.SystemPrompt})
	}
	messages = append(messages, map[string]string{"role": "user", "content": question})
	raw, err := json.Marshal(map[string]any{"model": cfg.Model, "messages": messages, "stream": false})
	if err != nil {
		return "", fmt.Errorf("构造模型请求: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.BaseURL+"/chat/completions", bytes.NewReader(raw))
	if err != nil {
		return "", fmt.Errorf("构造模型请求: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	if cfg.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+cfg.APIKey)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("无法连接模型服务，请检查地址和网络: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("模型服务返回 HTTP %d，请检查配置", resp.StatusCode)
	}
	raw, err = io.ReadAll(io.LimitReader(resp.Body, 1<<20+1))
	if err != nil {
		return "", fmt.Errorf("读取模型响应: %w", err)
	}
	if len(raw) > 1<<20 {
		return "", errors.New("模型响应过大")
	}
	var result struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(raw, &result); err != nil {
		return "", errors.New("模型响应格式无效")
	}
	if len(result.Choices) == 0 || strings.TrimSpace(result.Choices[0].Message.Content) == "" {
		return "", errors.New("模型没有返回回答")
	}
	return strings.TrimSpace(result.Choices[0].Message.Content), nil
}
