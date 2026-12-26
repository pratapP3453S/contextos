package llm

import (
	"errors"
	"fmt"
	"strings"

	"github.com/pratapP3453S/contextos/internal/config"
)

// NewProviderFromProfile builds an llm.Provider from a saved provider profile.
func NewProviderFromProfile(p config.ProviderProfile, secret string) (Provider, error) {
	switch strings.ToLower(p.Provider) {
	case "gemini":
		if secret == "" {
			return nil, errors.New("GEMINI_API_KEY is not set")
		}
		return NewGemini(secret, p.Model), nil
	case "anthropic":
		if secret == "" {
			return nil, errors.New("ANTHROPIC_API_KEY is not set")
		}
		return NewAnthropic(secret, p.Model), nil
	case "openai":
		if secret == "" {
			return nil, errors.New("OPENAI_API_KEY is not set")
		}
		return NewOpenAI(secret, p.Model), nil
	case "openrouter":
		if secret == "" {
			return nil, errors.New("OPENROUTER_API_KEY is not set")
		}
		return NewOpenRouter(secret, p.Model), nil
	case "groq":
		if secret == "" {
			return nil, errors.New("GROQ_API_KEY is not set")
		}
		return NewGroq(secret, p.Model), nil
	case "mock":
		return NewMockProvider(), nil
	default:
		return nil, fmt.Errorf("unknown provider %q", p.Provider)
	}
}