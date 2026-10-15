package ai

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProviders(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got = append(got, r.URL.Path+" "+string(body))
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasPrefix(r.URL.Path, "/v1/messages"):
			// The SDK sends the key as x-api-key or as a bearer token,
			// depending on the API version.
			if r.Header.Get("X-Api-Key") != "ak" && r.Header.Get("Authorization") != "Bearer ak" {
				w.WriteHeader(401)
				return
			}
			json.NewEncoder(w).Encode(map[string]any{"id": "msg_1", "type": "message", "role": "assistant", "model": "claude-opus-5-5",
				"stop_reason": "end_turn", "content": []map[string]any{{"type": "text", "text": "A code dataset."}},
				"usage": map[string]int{"input_tokens": 1, "output_tokens": 1}})
		case r.URL.Path == "/openai":
			json.NewEncoder(w).Encode(map[string]any{"choices": []map[string]any{{"message": map[string]string{"content": "Openai text."}}}})
		default:
			json.NewEncoder(w).Encode(map[string]any{"candidates": []map[string]any{{"content": map[string]any{"parts": []map[string]string{{"text": "Gemini text."}}}}}})
		}
	}))
	defer srv.Close()
	AnthropicBaseURL, OpenAIURL, GeminiURL = srv.URL, srv.URL+"/openai", srv.URL+"/gemini/%s"
	t.Setenv("ANTHROPIC_API_KEY", "ak")
	t.Setenv("OPENAI_API_KEY", "ok")
	t.Setenv("GEMINI_API_KEY", "gk")
	sum := map[string]any{"total_files": 3}
	for p, want := range map[string]string{"anthropic": "A code dataset.", "openai": "Openai text.", "gemini": "Gemini text."} {
		text, err := Describe(p, "", sum)
		if err != nil || text != want {
			t.Errorf("%s: %q %v", p, text, err)
		}
	}
	for _, g := range got {
		if !strings.Contains(g, "total_files") {
			t.Errorf("summary not sent: %s", g)
		}
	}
	if _, err := Describe("other", "", sum); err == nil {
		t.Error("unknown provider accepted")
	}
}

func TestLoadDotEnv(t *testing.T) {
	p := filepath.Join(t.TempDir(), ".env")
	os.WriteFile(p, []byte("# keys\nexport OPENAI_API_KEY=\"abc\"\nSOMETHING_ELSE=1\nGEMINI_API_KEY=\n"), 0o644)
	t.Setenv("OPENAI_API_KEY", "")
	os.Unsetenv("OPENAI_API_KEY")
	os.Unsetenv("SOMETHING_ELSE")
	if err := LoadDotEnv(p); err != nil {
		t.Fatal(err)
	}
	if os.Getenv("OPENAI_API_KEY") != "abc" || os.Getenv("SOMETHING_ELSE") != "" {
		t.Errorf("got %q %q", os.Getenv("OPENAI_API_KEY"), os.Getenv("SOMETHING_ELSE"))
	}
}
