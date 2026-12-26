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

// OpenAI calls the OpenAI Chat Completions API (and compatible endpoints like OpenRouter and Groq).
type OpenAI struct {
	APIKey       string
	Model        string
	BaseURL      string
	ProviderName string
	Client       *http.Client
}

// NewOpenAI returns an OpenAI provider with default base URL.
func NewOpenAI(apiKey, model string) *OpenAI {
	if model == "" {
		model = "gpt-4o-mini"
	}
	return &OpenAI{APIKey: apiKey, Model: model, BaseURL: "https://api.openai.com", ProviderName: "openai", Client: newHTTPClient()}
}

// NewOpenRouter returns an OpenRouter provider (supports free-tier router "openrouter/free").
func NewOpenRouter(apiKey, model string) *OpenAI {
	if model == "" {
		model = "openrouter/free"
	}
	return &OpenAI{APIKey: apiKey, Model: model, BaseURL: "https://openrouter.ai/api", ProviderName: "openrouter", Client: newHTTPClient()}
}

// NewGroq returns a Groq provider (fast OpenAI-compatible free tier).
func NewGroq(apiKey, model string) *OpenAI {
	if model == "" {
		model = "llama-3.3-70b-versatile"
	}
	return &OpenAI{APIKey: apiKey, Model: model, BaseURL: "https://api.groq.com/openai", ProviderName: "groq", Client: newHTTPClient()}
}

// Name returns the configured provider name (defaults to "openai").
func (o *OpenAI) Name() string {
	if o.ProviderName != "" {
		return o.ProviderName
	}
	return "openai"
}

type openAIRequest struct {
	Model       string  `json:"model"`
	Messages    []any   `json:"messages"`
	MaxTokens   int     `json:"max_tokens,omitempty"`
	Temperature float64 `json:"temperature"`
	Stream      bool    `json:"stream,omitempty"`
}

type openAIResponse struct {
	Choices []struct {
		Message      ChatMessage `json:"message"`
		Delta        ChatMessage `json:"delta"`
		FinishReason string      `json:"finish_reason"`
	} `json:"choices"`
	Usage struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
	} `json:"usage"`
}

// Generate calls chat/completions, streaming when OnChunk is set.
func (o *OpenAI) Generate(ctx context.Context, req Request) (Response, error) {
	start := time.Now()
	model := req.Model
	if model == "" {
		model = o.Model
	}
	system, msgs := normalizeMessages(req)
	var all []any
	if system != "" {
		all = append(all, ChatMessage{Role: "system", Content: system})
	}
	for i, m := range msgs {
		if i == len(msgs)-1 && m.Role == "user" && hasImageAttachment(req.Attachments) {
			parts := []any{map[string]string{"type": "text", "text": m.Content}}
			for _, a := range req.Attachments {
				if len(a.Data) > 0 && strings.HasPrefix(a.MIMEType, "image/") {
					dataURI := "data:" + a.MIMEType + ";base64," + base64.StdEncoding.EncodeToString(a.Data)
					parts = append(parts, map[string]any{
						"type":      "image_url",
						"image_url": map[string]string{"url": dataURI},
					})
				}
			}
			all = append(all, map[string]any{"role": m.Role, "content": parts})
			continue
		}
		all = append(all, m)
	}
	streaming := req.OnChunk != nil
	body := openAIRequest{
		Model:       model,
		Messages:    all,
		MaxTokens:   req.MaxTokens,
		Temperature: req.Temperature,
		Stream:      streaming,
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return Response{}, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, o.BaseURL+"/v1/chat/completions", bytes.NewReader(payload))
	if err != nil {
		return Response{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+o.APIKey)

	client := o.Client
	if client == nil {
		client = newHTTPClient()
	}
	resp, err := client.Do(httpReq)
	if err != nil {
		return Response{}, sanitizeKeyError(err, o.APIKey)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return Response{}, fmt.Errorf("%s API error (status %d): %s", o.Name(), resp.StatusCode, redactKey(strings.TrimSpace(string(msg)), o.APIKey))
	}

	out := Response{Model: model}
	if !streaming {
		var or openAIResponse
		if err := json.NewDecoder(resp.Body).Decode(&or); err != nil {
			return Response{}, fmt.Errorf("%s decode error: %w", o.Name(), err)
		}
		if len(or.Choices) > 0 {
			out.Content = or.Choices[0].Message.Content
		}
		out.InTokens = or.Usage.PromptTokens
		out.OutTokens = or.Usage.CompletionTokens
		out.LatencyMs = time.Since(start).Milliseconds()
		return out, nil
	}

	var sb strings.Builder
	err = readSSE(resp.Body, func(data string) error {
		var chunk openAIResponse
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			return nil
		}
		if len(chunk.Choices) > 0 && chunk.Choices[0].Delta.Content != "" {
			sb.WriteString(chunk.Choices[0].Delta.Content)
			req.OnChunk(chunk.Choices[0].Delta.Content)
		}
		if chunk.Usage.PromptTokens > 0 {
			out.InTokens = chunk.Usage.PromptTokens
		}
		if chunk.Usage.CompletionTokens > 0 {
			out.OutTokens = chunk.Usage.CompletionTokens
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
