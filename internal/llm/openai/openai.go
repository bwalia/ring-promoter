// Package openai implements llm.Provider against any OpenAI-compatible Chat
// Completions endpoint (POST {base}/chat/completions): OpenAI itself, Azure
// OpenAI behind a compatible gateway, Groq, Mistral, Together, OpenRouter,
// vLLM, LM Studio, llama.cpp server and similar. It lets each AI checkpoint
// agent run on a different vendor's model.
package openai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/example/ring-promoter/internal/llm"
)

// Client talks to one OpenAI-compatible endpoint. It implements llm.Provider.
type Client struct {
	name    string
	baseURL string
	model   string
	apiKey  string
	http    *http.Client
}

// New returns a provider. baseURL includes the version path, e.g.
// "https://api.openai.com/v1". name labels it in logs and verdicts.
func New(name, baseURL, model, apiKey string) *Client {
	if name == "" {
		name = "openai"
	}
	if baseURL == "" {
		baseURL = "https://api.openai.com/v1"
	}
	return &Client{name: name, baseURL: strings.TrimRight(baseURL, "/"), model: model, apiKey: apiKey,
		http: &http.Client{Timeout: 3 * time.Minute}}
}

// Name implements llm.Provider.
func (c *Client) Name() string { return c.name }

type msg struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type chatReq struct {
	Model          string          `json:"model"`
	Messages       []msg           `json:"messages"`
	Temperature    float64         `json:"temperature"`
	MaxTokens      int             `json:"max_tokens,omitempty"`
	ResponseFormat *responseFormat `json:"response_format,omitempty"`
}

type responseFormat struct {
	Type string `json:"type"`
}

type chatResp struct {
	Choices []struct {
		Message msg `json:"message"`
	} `json:"choices"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

// Complete implements llm.Provider.
func (c *Client) Complete(ctx context.Context, req llm.Request) (llm.Response, error) {
	body := chatReq{Model: c.model, Temperature: req.Temperature, MaxTokens: req.MaxTokens}
	if req.System != "" {
		body.Messages = append(body.Messages, msg{Role: "system", Content: req.System})
	}
	for _, m := range req.Messages {
		body.Messages = append(body.Messages, msg{Role: m.Role, Content: m.Content})
	}
	if len(req.Format) > 0 {
		body.ResponseFormat = &responseFormat{Type: "json_object"}
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return llm.Response{}, err
	}
	hr, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/chat/completions", bytes.NewReader(raw))
	if err != nil {
		return llm.Response{}, err
	}
	hr.Header.Set("Content-Type", "application/json")
	if c.apiKey != "" {
		hr.Header.Set("Authorization", "Bearer "+c.apiKey)
	}
	res, err := c.http.Do(hr)
	if err != nil {
		return llm.Response{}, fmt.Errorf("%w: %s: %v", llm.ErrUnavailable, c.name, err)
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	var out chatResp
	_ = json.Unmarshal(data, &out)
	if res.StatusCode >= 500 || res.StatusCode == http.StatusTooManyRequests {
		return llm.Response{}, fmt.Errorf("%w: %s: HTTP %d", llm.ErrUnavailable, c.name, res.StatusCode)
	}
	if res.StatusCode >= 300 {
		m := fmt.Sprintf("HTTP %d", res.StatusCode)
		if out.Error != nil && out.Error.Message != "" {
			m += ": " + out.Error.Message
		}
		return llm.Response{}, fmt.Errorf("%s: %s", c.name, m)
	}
	if len(out.Choices) == 0 || strings.TrimSpace(out.Choices[0].Message.Content) == "" {
		return llm.Response{}, fmt.Errorf("%s: empty answer", c.name)
	}
	return llm.Response{Text: strings.TrimSpace(out.Choices[0].Message.Content)}, nil
}
