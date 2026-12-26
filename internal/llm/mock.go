package llm

import (
	"context"
	"strings"
)

// MockProvider is an offline deterministic provider for tests.
type MockProvider struct {
	// ResponseText overrides the canned reply when non-empty.
	ResponseText string
	// Chunks is the number of simulated streaming chunks (default 3).
	Chunks int
}

// NewMockProvider returns a mock provider with default settings.
func NewMockProvider() *MockProvider {
	return &MockProvider{Chunks: 3}
}

// Name returns "mock".
func (m *MockProvider) Name() string { return "mock" }

// Generate returns a deterministic reply, simulating streaming if OnChunk is set.
func (m *MockProvider) Generate(ctx context.Context, req Request) (Response, error) {
	text := m.ResponseText
	if text == "" {
		last := ""
		if len(req.Messages) > 0 {
			last = req.Messages[len(req.Messages)-1].Content
		}
		text = "mock response for: " + last
	}
	if req.OnChunk != nil {
		chunks := m.Chunks
		if chunks <= 0 {
			chunks = 3
		}
		words := strings.Fields(text)
		if len(words) == 0 {
			req.OnChunk(text)
		} else {
			size := (len(words) + chunks - 1) / chunks
			for i := 0; i < len(words); i += size {
				end := i + size
				if end > len(words) {
					end = len(words)
				}
				part := strings.Join(words[i:end], " ")
				if end < len(words) {
					part += " "
				}
				req.OnChunk(part)
			}
		}
	}
	return Response{
		Content:   text,
		InTokens:  estimateTokens(req.System + " " + joinMessages(req.Messages)),
		OutTokens: estimateTokens(text),
		Model:     "mock",
		LatencyMs: 1,
	}, nil
}

func joinMessages(msgs []ChatMessage) string {
	var sb strings.Builder
	for _, m := range msgs {
		sb.WriteString(m.Content)
		sb.WriteString("\n")
	}
	return sb.String()
}
