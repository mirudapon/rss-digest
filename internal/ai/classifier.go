package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"

	"github.com/anthropics/anthropic-sdk-go"
	"github.com/anthropics/anthropic-sdk-go/option"

	"rss-digest/internal/store"
)

const (
	batchSize = 10
	model     = "claude-sonnet-4-6-20250514"
)

const systemPrompt = `You are an RSS article classifier and summarizer.
For each article provided, return a JSON object with:
- "id": the article ID (integer, must match the input)
- "category": one of: tech, security, ai, general, science, business
- "summary": 2 concise sentences summarizing the article, in the same language as the article
- "importance": integer 1-5 (1=low interest, 5=breaking/critical news)

Return ONLY a valid JSON array. No markdown fences, no extra text.
Example: [{"id":1,"category":"tech","summary":"...","importance":3}]`

type Classifier struct {
	client anthropic.Client
}

type classifyResult struct {
	ID         int64  `json:"id"`
	Category   string `json:"category"`
	Summary    string `json:"summary"`
	Importance int    `json:"importance"`
}

func NewClassifier(apiKey string) *Classifier {
	client := anthropic.NewClient(option.WithAPIKey(apiKey))
	return &Classifier{client: client}
}

func (c *Classifier) Classify(ctx context.Context, articles []store.Article) ([]store.AIResult, error) {
	if len(articles) == 0 {
		return nil, nil
	}

	var allResults []store.AIResult

	// Process in batches
	for i := 0; i < len(articles); i += batchSize {
		end := i + batchSize
		if end > len(articles) {
			end = len(articles)
		}
		batch := articles[i:end]

		slog.Info("classifying batch", "batch_start", i, "batch_size", len(batch))

		results, err := c.classifyBatch(ctx, batch)
		if err != nil {
			slog.Warn("batch classification failed, falling back to one-by-one", "error", err)
			results = c.classifyOneByOne(ctx, batch)
		}

		allResults = append(allResults, results...)
	}

	return allResults, nil
}

func (c *Classifier) classifyBatch(ctx context.Context, articles []store.Article) ([]store.AIResult, error) {
	// Build input
	type inputArticle struct {
		ID       int64  `json:"id"`
		Title    string `json:"title"`
		Content  string `json:"content"`
		Source   string `json:"source"`
		SourceCat string `json:"source_category"`
	}

	input := make([]inputArticle, len(articles))
	for i, a := range articles {
		input[i] = inputArticle{
			ID:        a.ID,
			Title:     a.Title,
			Content:   truncate(a.Content, 1500),
			Source:    a.SourceName,
			SourceCat: a.SourceCategory,
		}
	}

	inputJSON, err := json.Marshal(input)
	if err != nil {
		return nil, fmt.Errorf("marshal input: %w", err)
	}

	userMsg := fmt.Sprintf("Classify these %d articles:\n%s", len(articles), string(inputJSON))

	resp, err := c.client.Messages.New(ctx, anthropic.MessageNewParams{
		Model:     model,
		MaxTokens: 4096,
		System: []anthropic.TextBlockParam{
			{Text: systemPrompt},
		},
		Messages: []anthropic.MessageParam{
			anthropic.NewUserMessage(anthropic.NewTextBlock(userMsg)),
		},
	})
	if err != nil {
		return nil, fmt.Errorf("claude API call: %w", err)
	}

	// Extract text from response
	var responseText string
	for _, block := range resp.Content {
		if block.Type == "text" {
			responseText += block.Text
		}
	}

	return parseResponse(responseText, articles)
}

func (c *Classifier) classifyOneByOne(ctx context.Context, articles []store.Article) []store.AIResult {
	var results []store.AIResult
	for _, a := range articles {
		userMsg := fmt.Sprintf(`Classify this article:
[{"id":%d,"title":"%s","content":"%s","source":"%s","source_category":"%s"}]`,
			a.ID, escapeJSON(a.Title), escapeJSON(truncate(a.Content, 1500)),
			escapeJSON(a.SourceName), escapeJSON(a.SourceCategory))

		resp, err := c.client.Messages.New(ctx, anthropic.MessageNewParams{
			Model:     model,
			MaxTokens: 1024,
			System: []anthropic.TextBlockParam{
				{Text: systemPrompt},
			},
			Messages: []anthropic.MessageParam{
				anthropic.NewUserMessage(anthropic.NewTextBlock(userMsg)),
			},
		})
		if err != nil {
			slog.Warn("single article classification failed", "article_id", a.ID, "error", err)
			continue
		}

		var responseText string
		for _, block := range resp.Content {
			if block.Type == "text" {
				responseText += block.Text
			}
		}

		parsed, err := parseResponse(responseText, []store.Article{a})
		if err != nil {
			slog.Warn("parse single response failed", "article_id", a.ID, "error", err)
			continue
		}
		results = append(results, parsed...)
	}
	return results
}

func parseResponse(text string, articles []store.Article) ([]store.AIResult, error) {
	// Clean potential markdown fences
	text = strings.TrimSpace(text)
	text = strings.TrimPrefix(text, "```json")
	text = strings.TrimPrefix(text, "```")
	text = strings.TrimSuffix(text, "```")
	text = strings.TrimSpace(text)

	var parsed []classifyResult
	if err := json.Unmarshal([]byte(text), &parsed); err != nil {
		return nil, fmt.Errorf("parse JSON response: %w (response: %.200s)", err, text)
	}

	// Build article ID set for validation
	idSet := make(map[int64]bool)
	for _, a := range articles {
		idSet[a.ID] = true
	}

	var results []store.AIResult
	for _, p := range parsed {
		if !idSet[p.ID] {
			slog.Warn("AI returned unknown article ID", "id", p.ID)
			continue
		}
		results = append(results, store.AIResult{
			ArticleID:  p.ID,
			Category:   normalizeCategory(p.Category),
			Summary:    p.Summary,
			Importance: clamp(p.Importance, 1, 5),
		})
	}

	return results, nil
}

func normalizeCategory(cat string) string {
	cat = strings.ToLower(strings.TrimSpace(cat))
	valid := map[string]bool{
		"tech": true, "security": true, "ai": true,
		"general": true, "science": true, "business": true,
	}
	if valid[cat] {
		return cat
	}
	return "general"
}

func clamp(v, min, max int) int {
	if v < min {
		return min
	}
	if v > max {
		return max
	}
	return v
}

func truncate(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen]
}

func escapeJSON(s string) string {
	b, _ := json.Marshal(s)
	// Remove surrounding quotes
	return string(b[1 : len(b)-1])
}
