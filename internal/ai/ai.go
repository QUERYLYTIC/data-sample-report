// Package ai writes a short description of a dataset with the owner's own AI
// key. Only names and counts are sent, never file contents. It runs only when
// the owner opts in.
package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
)

// Providers and their default models. The owner can pick another model.
var Defaults = map[string]string{
	"anthropic": "claude-opus-5-5",
	"openai":    "gpt-5-mini",
	"gemini":    "gemini-flash-latest",
}

// KeyNames are the environment variables each provider's key is read from.
var KeyNames = map[string][]string{
	"anthropic": {"ANTHROPIC_API_KEY"},
	"openai":    {"OPENAI_API_KEY"},
	"gemini":    {"GEMINI_API_KEY", "GOOGLE_API_KEY"},
}

// Endpoints, changeable in tests.
var (
	AnthropicBaseURL = ""
	OpenAIURL        = "https://api.openai.com/v1/chat/completions"
	GeminiURL        = "https://generativelanguage.googleapis.com/v1beta/models/%s:generateContent"
)

const instructions = `You describe datasets for people who may license them for AI training.
Below is a JSON summary of one dataset: names and counts only, made by a tool that read the data on the owner's computer.
Write 3 to 5 plain sentences: what kinds of data it holds, how much of each, the main languages, formats or file kinds, and anything a buyer would notice (for example tests, git history, or how much was left out of the sample and why).
Use only facts from the summary. Do not guess what the project is for beyond what the names show. No headings, no lists, no marketing words. Plain text only.`

// Key returns the provider's key from the environment, or "".
func Key(provider string) string {
	for _, k := range KeyNames[provider] {
		if v := strings.TrimSpace(os.Getenv(k)); v != "" {
			return v
		}
	}
	return ""
}

// Describe asks the provider for a description of summary.
func Describe(provider, model string, summary any) (string, error) {
	if _, ok := Defaults[provider]; !ok {
		return "", fmt.Errorf("unknown AI provider %q (use anthropic, openai or gemini)", provider)
	}
	if model == "" {
		model = Defaults[provider]
	}
	data, err := json.MarshalIndent(summary, "", " ")
	if err != nil {
		return "", err
	}
	prompt := instructions + "\n\n" + string(data)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	var text string
	switch provider {
	case "anthropic":
		text, err = anthropicDescribe(ctx, model, prompt)
	case "openai":
		text, err = openaiDescribe(ctx, model, prompt)
	case "gemini":
		text, err = geminiDescribe(ctx, model, prompt)
	}
	if err != nil {
		return "", err
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return "", errors.New("the AI returned no text")
	}
	return text, nil
}

func anthropicDescribe(ctx context.Context, model, prompt string) (string, error) {
	opts := []option.RequestOption{option.WithRequestTimeout(2 * time.Minute)}
	if k := Key("anthropic"); k != "" {
		opts = append(opts, option.WithAPIKey(k))
	}
	if AnthropicBaseURL != "" {
		opts = append(opts, option.WithBaseURL(AnthropicBaseURL))
	}
	client := anthropic.NewClient(opts...)
	resp, err := client.Beta.Messages.New(ctx, anthropic.BetaMessageNewParams{
		Model:     model,
		MaxTokens: 16000,
		// A short summary needs little reasoning.
		OutputConfig: anthropic.BetaOutputConfigParam{Effort: anthropic.BetaOutputConfigEffortLow},
		// If a safety check declines the request, let the API retry it on a
		// fallback model instead of failing.
		Betas:     []anthropic.AnthropicBeta{anthropic.AnthropicBetaServerSideFallback2026_07_01},
		Fallbacks: anthropic.BetaFallbacksParamOfDefault(),
		Messages: []anthropic.BetaMessageParam{
			anthropic.NewBetaUserMessage(anthropic.NewBetaTextBlock(prompt)),
		},
	})
	if err != nil {
		var apiErr *anthropic.Error
		if errors.As(err, &apiErr) {
			return "", fmt.Errorf("Anthropic API error %d", apiErr.StatusCode)
		}
		return "", err
	}
	if resp.StopReason == anthropic.BetaStopReasonRefusal {
		return "", errors.New("the model declined to write a description")
	}
	var b strings.Builder
	for _, block := range resp.Content {
		if t, ok := block.AsAny().(anthropic.BetaTextBlock); ok {
			b.WriteString(t.Text)
		}
	}
	return b.String(), nil
}

func postJSON(ctx context.Context, url string, headers map[string]string, body any, out any) error {
	data, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("API answered %s", resp.Status)
	}
	return json.Unmarshal(raw, out)
}

func openaiDescribe(ctx context.Context, model, prompt string) (string, error) {
	key := Key("openai")
	if key == "" {
		return "", errors.New("no OPENAI_API_KEY found")
	}
	var r struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	err := postJSON(ctx, OpenAIURL, map[string]string{"Authorization": "Bearer " + key}, map[string]any{
		"model":    model,
		"messages": []map[string]string{{"role": "user", "content": prompt}},
	}, &r)
	if err != nil {
		return "", err
	}
	if len(r.Choices) == 0 {
		return "", errors.New("no answer")
	}
	return r.Choices[0].Message.Content, nil
}

func geminiDescribe(ctx context.Context, model, prompt string) (string, error) {
	key := Key("gemini")
	if key == "" {
		return "", errors.New("no GEMINI_API_KEY found")
	}
	var r struct {
		Candidates []struct {
			Content struct {
				Parts []struct {
					Text string `json:"text"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}
	err := postJSON(ctx, fmt.Sprintf(GeminiURL, url.PathEscape(model)), map[string]string{"x-goog-api-key": key}, map[string]any{
		"contents": []map[string]any{{"parts": []map[string]string{{"text": prompt}}}},
	}, &r)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	for _, c := range r.Candidates {
		for _, p := range c.Content.Parts {
			b.WriteString(p.Text)
		}
		break
	}
	return b.String(), nil
}

// LoadDotEnv reads KEY=VALUE lines from path into the environment, without
// overwriting variables that are already set. Only AI and GitHub key names
// are read; anything else in the file is ignored.
func LoadDotEnv(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	allowed := map[string]bool{"GITHUB_TOKEN": true, "GH_TOKEN": true}
	for _, names := range KeyNames {
		for _, n := range names {
			allowed[n] = true
		}
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "export "))
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		v = strings.Trim(strings.TrimSpace(v), `"'`)
		if allowed[k] && os.Getenv(k) == "" && v != "" {
			os.Setenv(k, v)
		}
	}
	return nil
}
