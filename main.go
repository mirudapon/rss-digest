package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"time"

	"rss-digest/internal/ai"
	"rss-digest/internal/config"
	"rss-digest/internal/fetcher"
	"rss-digest/internal/render"
	"rss-digest/internal/store"
)

func main() {
	configPath := flag.String("config", "config.yaml", "path to config file")
	outputDir := flag.String("output-dir", "", "override output directory")
	dryRun := flag.Bool("dry-run", false, "fetch feeds only, skip AI and render")
	verbose := flag.Bool("verbose", false, "enable debug logging")
	flag.Parse()

	level := slog.LevelInfo
	if *verbose {
		level = slog.LevelDebug
	}
	logger := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level}))
	slog.SetDefault(logger)

	cfg, err := config.Load(*configPath)
	if err != nil {
		slog.Error("failed to load config", "error", err)
		os.Exit(1)
	}

	if *outputDir != "" {
		cfg.OutputDir = *outputDir
	}

	slog.Info("config loaded", "feeds", len(cfg.Feeds), "output_dir", cfg.OutputDir)

	if *dryRun {
		fmt.Println("[dry-run] would process", len(cfg.Feeds), "feeds")
		for _, f := range cfg.Feeds {
			fmt.Printf("  - %s (%s) [%s]\n", f.Name, f.Category, f.URL)
		}
		return
	}

	ctx := context.Background()

	// 1. Open database
	db, err := store.New(cfg.DBPath)
	if err != nil {
		slog.Error("failed to open database", "error", err)
		os.Exit(1)
	}
	defer db.Close()

	// 2. Fetch all RSS feeds
	slog.Info("fetching RSS feeds...")
	items := fetcher.FetchAll(ctx, cfg.Feeds)
	if len(items) == 0 {
		slog.Info("no items fetched, exiting")
		return
	}

	// 3. Insert into DB (dedup via UNIQUE constraint)
	newCount, err := db.InsertArticles(ctx, items)
	if err != nil {
		slog.Error("failed to insert articles", "error", err)
		os.Exit(1)
	}

	if newCount == 0 {
		slog.Info("no new articles found, checking for unprocessed...")
	}

	// 4. Get unprocessed articles for AI classification
	unprocessed, err := db.UnprocessedArticles(ctx)
	if err != nil {
		slog.Error("failed to get unprocessed articles", "error", err)
		os.Exit(1)
	}

	if len(unprocessed) == 0 {
		slog.Info("no unprocessed articles, skipping AI classification")
	} else {
		// 5. AI classification
		apiKey := os.Getenv("ANTHROPIC_API_KEY")
		if apiKey == "" {
			slog.Error("ANTHROPIC_API_KEY environment variable is required")
			os.Exit(1)
		}

		classifier := ai.NewClassifier(apiKey)
		slog.Info("classifying articles with AI...", "count", len(unprocessed))

		results, err := classifier.Classify(ctx, unprocessed)
		if err != nil {
			slog.Error("AI classification failed", "error", err)
			os.Exit(1)
		}

		// 6. Save AI results
		if err := db.MarkProcessed(ctx, results); err != nil {
			slog.Error("failed to save AI results", "error", err)
			os.Exit(1)
		}
		slog.Info("AI classification complete", "classified", len(results))
	}

	// 7. Generate HTML digest for today
	today := time.Now()
	articles, err := db.ArticlesByDate(ctx, today)
	if err != nil {
		slog.Error("failed to get articles for today", "error", err)
		os.Exit(1)
	}

	if err := render.GenerateDigest(cfg.OutputDir, today, articles); err != nil {
		slog.Error("failed to generate digest", "error", err)
		os.Exit(1)
	}

	slog.Info("done!", "new_articles", newCount, "total_today", len(articles))
}
