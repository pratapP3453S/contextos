package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/pratapP3453S/contextos/internal/config"
)

func TestGeminiNonStreamAndStream(t *testing.T) {
	var gotKey string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotKey = r.Header.Get("x-goog-api-key")
		if strings.Contains(r.URL.Path, "streamGenerateContent") {
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprint(w, "data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"Hello \"}]}}]}\n\n")
			fmt.Fprint(w, "data: {\"candidates\":[{\"content\":{\"parts\":[{\"text\":\"world\"}]}}],\"usageMetadata\":{\"promptTokenCount\":5,\"candidatesTokenCount\":2}}\n\n")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"candidates":[{"content":{"parts":[{"text":"Hi there"}]}}],"usageMetadata":{"promptTokenCount":3,"candidatesTokenCount":2}}`)
	}))
	defer srv.Close()

	g := NewGemini("secret-key", "gemini-2.5-flash")
	g.BaseURL = srv.URL
	resp, err := g.Generate(context.Background(), Request{Messages: []ChatMessage{{Role: "user", Content: "hi"}}, Temperature: 0.2})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Content != "Hi there" || resp.InTokens != 3 || resp.OutTokens != 2 {
		t.Fatalf("resp = %+v", resp)
	}
	if gotKey != "secret-key" {
		t.Fatalf("header key = %q", gotKey)
	}

	var streamed strings.Builder
	resp2, err := g.Generate(context.Background(), Request{Messages: []ChatMessage{{Role: "user", Content: "hi"}}, OnChunk: func(c string) { streamed.WriteString(c) }})
	if err != nil {
		t.Fatal(err)
	}
	if resp2.Content != "Hello world" || streamed.String() != "Hello world" {
		t.Fatalf("stream resp=%+v streamed=%q", resp2, streamed.String())
	}
}

func TestGeminiErrorDoesNotLeakKey(t *testing.T) {
	key := "super-secret-key-123"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		fmt.Fprintf(w, "bad key %s", key)
	}))
	defer srv.Close()
	g := NewGemini(key, "m")
	g.BaseURL = srv.URL
	_, err := g.Generate(context.Background(), Request{Messages: []ChatMessage{{Role: "user", Content: "hi"}}})
	if err == nil {
		t.Fatal("expected error")
	}
	if strings.Contains(err.Error(), key) {
		t.Fatalf("error leaked key: %v", err)
	}
}

func TestAnthropicNonStreamAndStream(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-api-key") != "ak" || r.Header.Get("anthropic-version") == "" {
			w.WriteHeader(400)
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["stream"] == true {
			fmt.Fprint(w, "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"usage\":{\"input_tokens\":7}}}\n\n")
			fmt.Fprint(w, "event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":\"Claude \"}}\n\n")
			fmt.Fprint(w, "event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"delta\":{\"type\":\"text_delta\",\"text\":\"says hi\"}}\n\n")
			fmt.Fprint(w, "event: message_delta\ndata: {\"type\":\"message_delta\",\"usage\":{\"output_tokens\":3}}\n\n")
			return
		}
		fmt.Fprint(w, `{"content":[{"type":"text","text":"Hello from Claude"}],"usage":{"input_tokens":6,"output_tokens":4}}`)
	}))
	defer srv.Close()

	a := NewAnthropic("ak", "claude")
	a.BaseURL = srv.URL
	resp, err := a.Generate(context.Background(), Request{Messages: []ChatMessage{{Role: "user", Content: "hi"}}})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Content != "Hello from Claude" || resp.InTokens != 6 || resp.OutTokens != 4 {
		t.Fatalf("resp = %+v", resp)
	}
	var streamed strings.Builder
	resp2, err := a.Generate(context.Background(), Request{Messages: []ChatMessage{{Role: "user", Content: "hi"}}, OnChunk: func(c string) { streamed.WriteString(c) }})
	if err != nil {
		t.Fatal(err)
	}
	if resp2.Content != "Claude says hi" || resp2.InTokens != 7 || resp2.OutTokens != 3 {
		t.Fatalf("stream resp = %+v", resp2)
	}
}

func TestOpenAINonStreamAndStream(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer ok" {
			w.WriteHeader(401)
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["stream"] == true {
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"Open\"}}]}\n\n")
			fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"AI\"}}],\"usage\":{\"prompt_tokens\":4,\"completion_tokens\":2}}\n\n")
			fmt.Fprint(w, "data: [DONE]\n\n")
			return
		}
		fmt.Fprint(w, `{"choices":[{"message":{"content":"Hello from OpenAI"}}],"usage":{"prompt_tokens":5,"completion_tokens":3}}`)
	}))
	defer srv.Close()

	o := NewOpenAI("ok", "gpt-4o-mini")
	o.BaseURL = srv.URL
	resp, err := o.Generate(context.Background(), Request{Messages: []ChatMessage{{Role: "user", Content: "hi"}}})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Content != "Hello from OpenAI" || resp.InTokens != 5 || resp.OutTokens != 3 {
		t.Fatalf("resp = %+v", resp)
	}
	var streamed strings.Builder
	resp2, err := o.Generate(context.Background(), Request{Messages: []ChatMessage{{Role: "user", Content: "hi"}}, OnChunk: func(c string) { streamed.WriteString(c) }})
	if err != nil {
		t.Fatal(err)
	}
	if resp2.Content != "OpenAI" || streamed.String() != "OpenAI" {
		t.Fatalf("stream resp = %+v", resp2)
	}
}

func TestMockProviderStreaming(t *testing.T) {
	m := NewMockProvider()
	m.ResponseText = "one two three four"
	var chunks []string
	resp, err := m.Generate(context.Background(), Request{
		Messages: []ChatMessage{{Role: "user", Content: "hi"}},
		OnChunk:  func(c string) { chunks = append(chunks, c) },
	})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Content != "one two three four" {
		t.Fatalf("content = %q", resp.Content)
	}
	if len(chunks) < 2 {
		t.Fatalf("expected multiple chunks, got %v", chunks)
	}
	if strings.Join(chunks, "") != "one two three four" {
		t.Fatalf("chunks joined = %q", strings.Join(chunks, ""))
	}
}

func TestNewProviderMissingKey(t *testing.T) {
	t.Setenv("GEMINI_API_KEY", "")
	cfg := config.Default()
	cfg.Provider = "gemini"
	if _, err := NewProvider(cfg); err == nil || !strings.Contains(err.Error(), "GEMINI_API_KEY") {
		t.Fatalf("expected missing key error, got %v", err)
	}
	cfg.Provider = "mock"
	p, err := NewProvider(cfg)
	if err != nil || p.Name() != "mock" {
		t.Fatalf("mock provider: %v", err)
	}
}

func TestMultimodalPayloads(t *testing.T) {
	img := Attachment{Name: "shot.png", MIMEType: "image/png", Data: []byte("pngbytes")}
	pdf := Attachment{Name: "spec.pdf", MIMEType: "application/pdf", Data: []byte("pdfbytes")}

	// Gemini gets both image and PDF inlineData.
	var gemBody string
	gs := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var buf strings.Builder
		var m map[string]any
		_ = json.NewDecoder(r.Body).Decode(&m)
		b, _ := json.Marshal(m)
		buf.Write(b)
		gemBody = buf.String()
		fmt.Fprint(w, `{"candidates":[{"content":{"parts":[{"text":"ok"}]}}]}`)
	}))
	defer gs.Close()
	g := NewGemini("k", "gemini-2.5-flash")
	g.BaseURL = gs.URL
	if _, err := g.Generate(context.Background(), Request{Messages: []ChatMessage{{Role: "user", Content: "see"}}, Attachments: []Attachment{img, pdf}}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(gemBody, "inlineData") || !strings.Contains(gemBody, "image/png") || !strings.Contains(gemBody, "application/pdf") {
		t.Fatalf("gemini body missing inlineData: %s", gemBody)
	}

	// Anthropic gets base64 image block.
	var antBody string
	as := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var m map[string]any
		_ = json.NewDecoder(r.Body).Decode(&m)
		b, _ := json.Marshal(m)
		antBody = string(b)
		fmt.Fprint(w, `{"content":[{"type":"text","text":"ok"}]}`)
	}))
	defer as.Close()
	a := NewAnthropic("k", "claude")
	a.BaseURL = as.URL
	if _, err := a.Generate(context.Background(), Request{Messages: []ChatMessage{{Role: "user", Content: "see"}}, Attachments: []Attachment{img}}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(antBody, "base64") || !strings.Contains(antBody, "media_type") {
		t.Fatalf("anthropic body missing image block: %s", antBody)
	}

	// OpenAI gets image_url data URI.
	var oaiBody string
	osrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var m map[string]any
		_ = json.NewDecoder(r.Body).Decode(&m)
		b, _ := json.Marshal(m)
		oaiBody = string(b)
		fmt.Fprint(w, `{"choices":[{"message":{"content":"ok"}}]}`)
	}))
	defer osrv.Close()
	o := NewOpenAI("k", "gpt-4o-mini")
	o.BaseURL = osrv.URL
	if _, err := o.Generate(context.Background(), Request{Messages: []ChatMessage{{Role: "user", Content: "see"}}, Attachments: []Attachment{img}}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(oaiBody, "image_url") || !strings.Contains(oaiBody, "data:image/png;base64,") {
		t.Fatalf("openai body missing image_url: %s", oaiBody)
	}
}
