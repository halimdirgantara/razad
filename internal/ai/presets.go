package ai

// Preset is one AI provider the panel offers, with everything filled in so the
// user only pastes an API key and picks a model.
type Preset struct {
	ID      string   `json:"id"`
	Label   string   `json:"label"`
	Kind    string   `json:"kind"` // openai or anthropic wire format
	BaseURL string   `json:"base_url"`
	Models  []string `json:"models"`
	KeyURL  string   `json:"key_url"`
	Note    string   `json:"note"`
	Keyless bool     `json:"keyless"`
	Custom  bool     `json:"custom"`
}

// Presets is the provider catalogue. Base URLs are the vendor defaults; a
// custom preset lets the user point at a proxy or a local server.
func Presets() []Preset {
	return []Preset{
		{
			ID:      "openai",
			Label:   "OpenAI",
			Kind:    "openai",
			BaseURL: "https://api.openai.com/v1",
			Models:  []string{"gpt-4.1-mini", "gpt-4.1", "o4-mini"},
			KeyURL:  "https://platform.openai.com/api-keys",
			Note:    "One key, every model. gpt-4.1-mini is the cheapest option that still calls tools reliably.",
		},
		{
			ID:      "anthropic",
			Label:   "Anthropic",
			Kind:    "anthropic",
			BaseURL: "https://api.anthropic.com",
			Models:  []string{"claude-sonnet-4-5", "claude-haiku-4-5"},
			KeyURL:  "https://console.anthropic.com/settings/keys",
			Note:    "Good at multi-step work. Sonnet 4.5 is the balanced choice; Haiku is cheaper.",
		},
		{
			ID:      "gemini",
			Label:   "Google Gemini",
			Kind:    "openai",
			BaseURL: "https://generativelanguage.googleapis.com/v1beta/openai",
			Models:  []string{"gemini-2.5-flash", "gemini-2.5-pro"},
			KeyURL:  "https://aistudio.google.com/apikey",
			Note:    "Uses Google's OpenAI-compatible endpoint, so the key works without extra setup.",
		},
		{
			ID:      "deepseek",
			Label:   "DeepSeek",
			Kind:    "openai",
			BaseURL: "https://api.deepseek.com/v1",
			Models:  []string{"deepseek-chat", "deepseek-reasoner"},
			KeyURL:  "https://platform.deepseek.com/api_keys",
			Note:    "Cheap and capable. deepseek-chat is the everyday model.",
		},
		{
			ID:      "openrouter",
			Label:   "OpenRouter",
			Kind:    "openai",
			BaseURL: "https://openrouter.ai/api/v1",
			Models:  []string{"openai/gpt-4.1-mini", "anthropic/claude-sonnet-4.5", "google/gemini-2.5-flash"},
			KeyURL:  "https://openrouter.ai/keys",
			Note:    "One key for many vendors; the model name carries the vendor prefix.",
		},
		{
			ID:      "groq",
			Label:   "Groq",
			Kind:    "openai",
			BaseURL: "https://api.groq.com/openai/v1",
			Models:  []string{"llama-3.3-70b-versatile", "llama-3.1-8b-instant"},
			KeyURL:  "https://console.groq.com/keys",
			Note:    "Very fast inference; good for short panel questions.",
		},
		{
			ID:      "mistral",
			Label:   "Mistral",
			Kind:    "openai",
			BaseURL: "https://api.mistral.ai/v1",
			Models:  []string{"mistral-large-latest", "mistral-small-latest"},
			KeyURL:  "https://console.mistral.ai/api-keys/",
			Note:    "European provider with an OpenAI-compatible API.",
		},
		{
			ID:      "ollama",
			Label:   "Ollama (local)",
			Kind:    "openai",
			BaseURL: "http://127.0.0.1:11434/v1",
			Models:  []string{"llama3.2", "qwen2.5-coder", "mistral"},
			KeyURL:  "https://ollama.com/download",
			Note:    "Runs on your own machine; no API key needed. Start Ollama before using it.",
			Keyless: true,
		},
		{
			ID:      "custom",
			Label:   "Custom endpoint",
			Kind:    "openai",
			BaseURL: "",
			Models:  nil,
			KeyURL:  "",
			Note:    "Any OpenAI-compatible server: a proxy, LM Studio, vLLM, or your own gateway. Paste the base URL including /v1.",
			Custom:  true,
		},
	}
}

// PresetOf finds a preset by id.
func PresetOf(id string) (Preset, bool) {
	for _, p := range Presets() {
		if p.ID == id {
			return p, true
		}
	}
	return Preset{}, false
}
