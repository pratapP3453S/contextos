package llm

// ModelOption is one entry in a provider's model dropdown.
type ModelOption struct {
	ID    string
	Label string
}

// ProviderCatalog holds default model and options for a provider.
type ProviderCatalog struct {
	Default  string
	Options  []ModelOption
}

// Catalog returns the model catalog for a provider.
func Catalog(provider string) ProviderCatalog {
	switch provider {
	case "gemini":
		return ProviderCatalog{
			Default: "gemini-2.5-flash",
			Options: []ModelOption{
				{ID: "gemini-2.5-flash", Label: "gemini-2.5-flash"},
				{ID: "gemini-2.5-pro", Label: "gemini-2.5-pro"},
				{ID: "custom", Label: "Custom model..."},
			},
		}
	case "anthropic":
		return ProviderCatalog{
			Default: "claude-sonnet-4-5",
			Options: []ModelOption{
				{ID: "claude-sonnet-4-5", Label: "claude-sonnet-4-5"},
				{ID: "claude-opus-4", Label: "claude-opus-4"},
				{ID: "claude-haiku-3-5", Label: "claude-haiku-3-5"},
				{ID: "custom", Label: "Custom model..."},
			},
		}
	case "openai":
		return ProviderCatalog{
			Default: "gpt-4o-mini",
			Options: []ModelOption{
				{ID: "gpt-4o-mini", Label: "gpt-4o-mini"},
				{ID: "gpt-4o", Label: "gpt-4o"},
				{ID: "o3-mini", Label: "o3-mini"},
				{ID: "custom", Label: "Custom model..."},
			},
		}
	case "openrouter":
		return ProviderCatalog{
			Default: "openrouter/free",
			Options: []ModelOption{
				{ID: "openrouter/free", Label: "openrouter/free (free tier)"},
				{ID: "custom", Label: "Custom model..."},
			},
		}
	case "groq":
		return ProviderCatalog{
			Default: "llama-3.3-70b-versatile",
			Options: []ModelOption{
				{ID: "llama-3.3-70b-versatile", Label: "llama-3.3-70b-versatile (free tier)"},
				{ID: "llama-3.1-8b-instant", Label: "llama-3.1-8b-instant (fast)"},
				{ID: "custom", Label: "Custom model..."},
			},
		}
	default:
		return ProviderCatalog{Default: "", Options: []ModelOption{{ID: "custom", Label: "Custom model..."}}}
	}
}

// DefaultModel returns the default model for a provider.
func DefaultModel(provider string) string {
	return Catalog(provider).Default
}