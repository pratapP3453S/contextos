package llm

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Anthropic calls the Anthropic Messages API.
type Anthropic struct {
	APIKey  string
	Model   string
	BaseURL string
	Client  *http.Client
}

// NewAnthropic returns an Anthropic provider with default base URL.
func NewAnthropic(apiKey, model string) *Anthropic {
	if model == "" {
		model = "claude-sonnet-4-20250514"
	}
	return &Anthropic{APIKey: apiKey, Model: model, BaseURL: "https://api.anthropic.com", Client: newHTTPClient()}
}

// Name returns "anthropic".
func (a *Anthropic) Name() string { return "anthropic" }

type anthropicRequest struct {
	Model       string `json:"model"`
	System      string `json:"system,omitempty"`
	Messages    []any  `json:"messages"`
	MaxTokens   int    `json:"max_tokens"`
	Temperature float64 `json:"temperature"`
	Stream      bool   `json:"stream,omitempty"`
}

type anthropicRichMessage struct {
	Role    string `json:"role"`
	Content []any  `json:"content"`
}

type anthropicResponse struct {
	Content []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	} `json:"content"`
	Usage struct {
		InputTokens  int `json:"input_tokens"`
		OutputTokens int `json:"output_tokens"`
	} `json:"usage"`
}

// Generate calls the Messages API, streaming when OnChunk is set.
func (a *Anthropic) Generate(ctx context.Context, req Request) (Response, error) {
	start := time.Now()
	model := req.Model
	if model == "" {
		model = a.Model
	}
	system, msgs := normalizeMessages(req)
	maxTokens := req.MaxTokens
	if maxTokens == 0 {
		maxTokens = 4096
	}
	streaming := req.OnChunk != nil
	wireMsgs := make([]any, 0, len(msgs))
	for i, m := range msgs {
		if i == len(msgs)-1 && m.Role == "user" && hasImageAttachment(req.Attachments) {
			blocks := make([]any, 0, 1+len(req.Attachments))
			for _, a := range req.Attachments {
				if len(a.Data) > 0 && strings.HasPrefix(a.MIMEType, "image/") {
					blocks = append(blocks, map[string]any{
						"type": "image",
						"source": map[string]string{
							"type":       "base64",
							"media_type": a.MIMEType,
							"data":       base64.StdEncoding.EncodeToString(a.Data),
						},
					})
				}
			}
			blocks = append(blocks, map[string]string{"type": "text", "text": m.Content})
			wireMsgs = append(wireMsgs, anthropicRichMessage{Role: m.Role, Content: blocks})
			continue
		}
		wireMsgs = append(wireMsgs, m)
	}
	body := anthropicRequest{
		Model:       model,
		System:      system,
		Messages:    wireMsgs,
		MaxTokens:   maxTokens,
		Temperature: req.Temperature,
		Stream:      streaming,
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return Response{}, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, a.BaseURL+"/v1/messages", bytes.NewReader(payload))
	if err != nil {
		return Response{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("x-api-key", a.APIKey)
	httpReq.Header.Set("anthropic-version", "2023-06-01")

	client := a.Client
	if client == nil {
		client = newHTTPClient()
	}
	resp, err := client.Do(httpReq)
	if err != nil {
		return Response{}, sanitizeKeyError(err, a.APIKey)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return Response{}, fmt.Errorf("anthropic API error (status %d): %s", resp.StatusCode, redactKey(strings.TrimSpace(string(msg)), a.APIKey))
	}

	out := Response{Model: model}
	if !streaming {
		var ar anthropicResponse
		if err := json.NewDecoder(resp.Body).Decode(&ar); err != nil {
			return Response{}, fmt.Errorf("anthropic decode error: %w", err)
		}
		var sb strings.Builder
		for _, c := range ar.Content {
			sb.WriteString(c.Text)
		}
		out.Content = sb.String()
		out.InTokens = ar.Usage.InputTokens
		out.OutTokens = ar.Usage.OutputTokens
		out.LatencyMs = time.Since(start).Milliseconds()
		return out, nil
	}

	var sb strings.Builder
	err = readSSE(resp.Body, func(data string) error {
		var ev struct {
			Type    string `json:"type"`
			Message struct {
				Usage struct {
					InputTokens int `json:"input_tokens"`
				} `json:"usage"`
			} `json:"message"`
			Delta struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"delta"`
			Usage struct {
				OutputTokens int `json:"output_tokens"`
			} `json:"usage"`
		}
		if err := json.Unmarshal([]byte(data), &ev); err != nil {
			return nil
		}
		switch ev.Type {
		case "message_start":
			out.InTokens = ev.Message.Usage.InputTokens
		case "content_block_delta":
			if ev.Delta.Text != "" {
				sb.WriteString(ev.Delta.Text)
				req.OnChunk(ev.Delta.Text)
			}
		case "message_delta":
			if ev.Usage.OutputTokens > 0 {
				out.OutTokens = ev.Usage.OutputTokens
			}
		}
		return nil
	})
	if err != nil {
		return Response{}, err
	}
	out.Content = sb.String()
	if out.OutTokens == 0 {
		out.OutTokens = estimateTokens(out.Content)
	}
	out.LatencyMs = time.Since(start).Milliseconds()
	return out, nil
}
