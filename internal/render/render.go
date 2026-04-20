package render

import (
	"embed"
	"fmt"
	"html/template"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"time"

	"rss-digest/internal/store"
)

//go:embed templates/*.tmpl
var templateFS embed.FS

var categoryNames = map[string]string{
	"tech":     "科技 Tech",
	"ai":       "人工智慧 AI",
	"security": "資訊安全 Security",
	"science":  "科學 Science",
	"business": "商業 Business",
	"general":  "綜合 General",
}

var categoryOrder = []string{"ai", "tech", "security", "science", "business", "general"}

type PageData struct {
	Date        string
	TotalCount  int
	SourceCount int
	Categories  []CategoryGroup
}

type CategoryGroup struct {
	Name        string
	DisplayName string
	Articles    []ArticleView
}

type ArticleView struct {
	Title              string
	Link               string
	SourceName         string
	AISummary          string
	AIImportance       int
	PublishedFormatted string
}

func GenerateDigest(outputDir string, date time.Time, articles []store.Article) error {
	if len(articles) == 0 {
		slog.Info("no articles to render, skipping")
		return nil
	}

	// Ensure output directory exists
	if err := os.MkdirAll(outputDir, 0755); err != nil {
		return fmt.Errorf("create output dir: %w", err)
	}

	// Group by category
	grouped := make(map[string][]ArticleView)
	sources := make(map[string]bool)

	for _, a := range articles {
		cat := a.AICategory
		if cat == "" {
			cat = a.SourceCategory
		}
		if cat == "" {
			cat = "general"
		}
		sources[a.SourceName] = true
		grouped[cat] = append(grouped[cat], ArticleView{
			Title:              a.Title,
			Link:               a.Link,
			SourceName:         a.SourceName,
			AISummary:          a.AISummary,
			AIImportance:       a.AIImportance,
			PublishedFormatted: a.Published.Format("15:04"),
		})
	}

	// Sort articles within each category by importance DESC
	for cat := range grouped {
		sort.Slice(grouped[cat], func(i, j int) bool {
			return grouped[cat][i].AIImportance > grouped[cat][j].AIImportance
		})
	}

	// Build ordered categories
	var categories []CategoryGroup
	for _, cat := range categoryOrder {
		if arts, ok := grouped[cat]; ok {
			displayName := categoryNames[cat]
			if displayName == "" {
				displayName = cat
			}
			categories = append(categories, CategoryGroup{
				Name:        cat,
				DisplayName: displayName,
				Articles:    arts,
			})
		}
	}

	data := PageData{
		Date:        date.Format("2006-01-02"),
		TotalCount:  len(articles),
		SourceCount: len(sources),
		Categories:  categories,
	}

	// Parse and execute template
	tmpl, err := template.ParseFS(templateFS, "templates/digest.html.tmpl")
	if err != nil {
		return fmt.Errorf("parse template: %w", err)
	}

	outPath := filepath.Join(outputDir, date.Format("2006-01-02")+".html")
	f, err := os.Create(outPath)
	if err != nil {
		return fmt.Errorf("create output file: %w", err)
	}
	defer f.Close()

	if err := tmpl.Execute(f, data); err != nil {
		return fmt.Errorf("execute template: %w", err)
	}

	slog.Info("digest generated", "path", outPath, "articles", len(articles))
	return nil
}
