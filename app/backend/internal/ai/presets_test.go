package ai

import "testing"

func TestPresets(t *testing.T) {
	all := Presets()
	if len(all) != 15 {
		t.Fatalf("got %d presets, want 13 vendors + 2 custom", len(all))
	}
	seen := map[string]bool{}
	for _, p := range all {
		if seen[p.ID] {
			t.Errorf("duplicate preset id %q", p.ID)
		}
		seen[p.ID] = true
		if p.Name == "" {
			t.Errorf("preset %q has no name", p.ID)
		}
		switch p.Protocol {
		case ProtocolOpenAI, ProtocolAnthropic:
		default:
			t.Errorf("preset %q has unknown protocol %q", p.ID, p.Protocol)
		}
		if p.ID == "custom-openai" || p.ID == "custom-anthropic" {
			if p.BaseURL != "" {
				t.Errorf("custom preset %q must leave the address to the user", p.ID)
			}
			continue
		}
		if got, err := normalizeBaseURL(p.BaseURL); err != nil || got != p.BaseURL {
			t.Errorf("preset %q address %q: got %q, %v", p.ID, p.BaseURL, got, err)
		}
	}
	for _, id := range []string{
		"deepseek", "dashscope", "volcengine", "zhipu", "minimax", "kimi", "siliconflow",
		"openrouter", "openai", "gemini", "anthropic", "ollama", "lmstudio", "custom-openai", "custom-anthropic",
	} {
		if !seen[id] {
			t.Errorf("preset %q missing", id)
		}
	}
	all[0].Name = "changed"
	if Presets()[0].Name == "changed" {
		t.Error("Presets must hand out a copy, not the table")
	}
}
