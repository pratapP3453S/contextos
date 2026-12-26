package llm

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/pratapP3453S/contextos/internal/config"
)

// ChatMessage is one chat message.
type ChatMessage struct {
	Role    string `json:"role"` // system | user | assistant
	Content string `json:"content"`
}

// StreamFunc receives text chunks while streaming.
type StreamFunc func(chunk string)

// Attachment carries binary multimodal data (images, or PDF on Gemini).
type Attachment struct {
	Name     string
	MIMEType string
	Data     []byte
}

// Request is a provider-agnostic generation request.
type Request struct {
	Model       string
	System      string
	Messages    []ChatMessage
	Attachments []Attachment // optional; attached to the final user message
	MaxTokens   int
	Temperature float64
	OnChunk     StreamFunc // optional; if nil, non-streaming response
}

// Response is a provider-agnostic generation result.
type Response struct {
	Content   string
	InTokens  int
	OutTokens int
	Model     string
	LatencyMs int64
}

// Provider generates text from an LLM.
type Provider interface {
	Name() string
	Generate(ctx context.Context, req Request) (Response, error)
}

func newHTTPClient() *http.Client {
	return &http.Client{Timeout: 90 * time.Second}
}

// NewProvider builds a provider from config. Secrets come only from env vars.
func NewProvider(cfg config.Config) (Provider, error) {
	switch strings.ToLower(cfg.Provider) {
	case "gemini":
		key := os.Getenv("GEMINI_API_KEY")
		if key == "" {
			return nil, errors.New("GEMINI_API_KEY is not set; export it or run 'cos setup'")
		}
		return NewGemini(key, cfg.Model), nil
	case "anthropic":
		key := os.Getenv("ANTHROPIC_API_KEY")
		if key == "" {
			return nil, errors.New("ANTHROPIC_API_KEY is not set; export it or run 'cos setup'")
		}
		return NewAnthropic(key, cfg.Model), nil
	case "openai":
		key := os.Getenv("OPENAI_API_KEY")
		if key == "" {
			return nil, errors.New("OPENAI_API_KEY is not set; export it or run 'cos setup'")
		}
		return NewOpenAI(key, cfg.Model), nil
	case "openrouter":
		key := os.Getenv("OPENROUTER_API_KEY")
		if key == "" {
			return nil, errors.New("OPENROUTER_API_KEY is not set; get a free key at https://openrouter.ai/keys")
		}
		return NewOpenRouter(key, cfg.Model), nil
	case "groq":
		key := os.Getenv("GROQ_API_KEY")
		if key == "" {
			return nil, errors.New("GROQ_API_KEY is not set; get a free key at https://console.groq.com/keys")
		}
		return NewGroq(key, cfg.Model), nil
	case "mock":
		return NewMockProvider(), nil
	default:
		return nil, fmt.Errorf("unknown provider %q (use gemini, anthropic, openai, openrouter, groq, or mock)", cfg.Provider)
	}
}

// estimateTokens is a rough offline estimate used when streaming usage is absent.
func estimateTokens(s string) int { return (len(s) + 3) / 4 }

func hasImageAttachment(atts []Attachment) bool {
	for _, a := range atts {
		if len(a.Data) > 0 && strings.HasPrefix(a.MIMEType, "image/") {
			return true
		}
	}
	return false
}

// normalizeMessages moves system messages from Messages into the system text.
func normalizeMessages(req Request) (system string, msgs []ChatMessage) {
	system = req.System
	for _, m := range req.Messages {
		if strings.EqualFold(m.Role, "system") {
			if system != "" {
				system += "\n\n"
			}
			system += m.Content
			continue
		}
		role := m.Role
		if role != "assistant" {
			role = "user"
		}
		msgs = append(msgs, ChatMessage{Role: role, Content: m.Content})
	}
	return system, msgs
}
