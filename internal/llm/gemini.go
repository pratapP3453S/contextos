package llm

import (
	"bufio"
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

// Gemini calls the Google Gemini REST API.
type Gemini struct {
	APIKey  string
	Model   string
	BaseURL string
	Client  *http.Client
}

// NewGemini returns a Gemini provider with the default base URL.
func NewGemini(apiKey, model string) *Gemini {
	if model == "" {
		model = "gemini-2.5-flash"
	}
	return &Gemini{APIKey: apiKey, Model: model, BaseURL: "https://generativelanguage.googleapis.com", Client: newHTTPClient()}
}

// Name returns "gemini".
func (g *Gemini) Name() string { return "gemini" }

type geminiRequest struct {
	SystemInstruction *geminiContent `json:"systemInstruction,omitempty"`
	Contents          []geminiContent `json:"contents"`
	GenerationConfig  geminiConfig    `json:"generationConfig"`
}

type geminiContent struct {
	Role  string       `json:"role,omitempty"`
	Parts []geminiPart `json:"parts"`
}

type geminiInlineData struct {
	MIMEType string `json:"mimeType"`
	Data     string `json:"data"`
}

type geminiPart struct {
	Text       string            `json:"text,omitempty"`
	InlineData *geminiInlineData `json:"inlineData,omitempty"`
}

type geminiConfig struct {
	MaxOutputTokens int     `json:"maxOutputTokens,omitempty"`
	Temperature     float64 `json:"temperature"`
}

type geminiResponse struct {
	Candidates []struct {
		Content struct {
			Parts []geminiPart `json:"parts"`
		} `json:"content"`
	} `json:"candidates"`
	UsageMetadata struct {
		PromptTokenCount     int `json:"promptTokenCount"`
		CandidatesTokenCount int `json:"candidatesTokenCount"`
	} `json:"usageMetadata"`
}

// Generate calls generateContent or streamGenerateContent.
func (g *Gemini) Generate(ctx context.Context, req Request) (Response, error) {
	start := time.Now()
	model := req.Model
	if model == "" {
		model = g.Model
	}
	system, msgs := normalizeMessages(req)
	body := geminiRequest{GenerationConfig: geminiConfig{MaxOutputTokens: req.MaxTokens, Temperature: req.Temperature}}
	if system != "" {
		body.SystemInstruction = &geminiContent{Parts: []geminiPart{{Text: system}}}
	}
	for i, m := range msgs {
		role := "user"
		if m.Role == "assistant" {
			role = "model"
		}
		parts := []geminiPart{{Text: m.Content}}
		if i == len(msgs)-1 && role == "user" {
			for _, a := range req.Attachments {
				if len(a.Data) == 0 || a.MIMEType == "" {
					continue
				}
				if strings.HasPrefix(a.MIMEType, "image/") || a.MIMEType == "application/pdf" {
					parts = append(parts, geminiPart{InlineData: &geminiInlineData{
						MIMEType: a.MIMEType,
						Data:     base64.StdEncoding.EncodeToString(a.Data),
					}})
				}
			}
		}
		body.Contents = append(body.Contents, geminiContent{Role: role, Parts: parts})
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return Response{}, err
	}

	streaming := req.OnChunk != nil
	url := fmt.Sprintf("%s/v1beta/models/%s:generateContent", g.BaseURL, model)
	if streaming {
		url = fmt.Sprintf("%s/v1beta/models/%s:streamGenerateContent?alt=sse", g.BaseURL, model)
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return Response{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("x-goog-api-key", g.APIKey)

	client := g.Client
	if client == nil {
		client = newHTTPClient()
	}
	resp, err := client.Do(httpReq)
	if err != nil {
		return Response{}, sanitizeKeyError(err, g.APIKey)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return Response{}, fmt.Errorf("gemini API error (status %d): %s", resp.StatusCode, redactKey(strings.TrimSpace(string(msg)), g.APIKey))
	}

	out := Response{Model: model}
	if !streaming {
		var gr geminiResponse
		if err := json.NewDecoder(resp.Body).Decode(&gr); err != nil {
			return Response{}, fmt.Errorf("gemini decode error: %w", err)
		}
		var sb strings.Builder
		if len(gr.Candidates) > 0 {
			for _, p := range gr.Candidates[0].Content.Parts {
				sb.WriteString(p.Text)
			}
		}
		out.Content = sb.String()
		out.InTokens = gr.UsageMetadata.PromptTokenCount
		out.OutTokens = gr.UsageMetadata.CandidatesTokenCount
		out.LatencyMs = time.Since(start).Milliseconds()
		return out, nil
	}

	var sb strings.Builder
	err = readSSE(resp.Body, func(data string) error {
		var chunk geminiResponse
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			return nil
		}
		if len(chunk.Candidates) > 0 {
			for _, p := range chunk.Candidates[0].Content.Parts {
				if p.Text != "" {
					sb.WriteString(p.Text)
					req.OnChunk(p.Text)
				}
			}
		}
		if chunk.UsageMetadata.PromptTokenCount > 0 {
			out.InTokens = chunk.UsageMetadata.PromptTokenCount
		}
		if chunk.UsageMetadata.CandidatesTokenCount > 0 {
			out.OutTokens = chunk.UsageMetadata.CandidatesTokenCount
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

// readSSE reads Server-Sent-Events data lines and calls fn for each.
func readSSE(r io.Reader, fn func(data string) error) error {
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "" || data == "[DONE]" {
			continue
		}
		if err := fn(data); err != nil {
			return err
		}
	}
	return sc.Err()
}

func sanitizeKeyError(err error, key string) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("request failed: %s", redactKey(err.Error(), key))
}

func redactKey(msg, key string) string {
	if key != "" {
		msg = strings.ReplaceAll(msg, key, "[redacted]")
	}
	return msg
}
