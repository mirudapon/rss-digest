package fetcher

import (
	"context"
	"crypto/sha256"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/mmcdole/gofeed"
	"golang.org/x/sync/errgroup"

	"rss-digest/internal/config"
)

const (
	maxContentLen = 2000
	maxConcurrent = 5
	fetchTimeout  = 30 * time.Second
)

type FeedItem struct {
	GUIDHash       string
	Title          string
	Link           string
	Published      time.Time
	Content        string
	SourceName     string
	SourceCategory string
}

func FetchAll(ctx context.Context, feeds []config.Feed) []FeedItem {
	var (
		mu       sync.Mutex
		allItems []FeedItem
	)

	g, ctx := errgroup.WithContext(ctx)
	g.SetLimit(maxConcurrent)

	for _, feed := range feeds {
		f := feed
		g.Go(func() error {
			items, err := fetchOne(ctx, f)
			if err != nil {
				slog.Warn("failed to fetch feed", "name", f.Name, "url", f.URL, "error", err)
				return nil // don't abort other feeds
			}
			slog.Info("fetched feed", "name", f.Name, "items", len(items))
			mu.Lock()
			allItems = append(allItems, items...)
			mu.Unlock()
			return nil
		})
	}

	_ = g.Wait()
	slog.Info("fetch complete", "total_items", len(allItems))
	return allItems
}

func fetchOne(ctx context.Context, feed config.Feed) ([]FeedItem, error) {
	ctx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()

	parser := gofeed.NewParser()
	parsed, err := parser.ParseURLWithContext(feed.URL, ctx)
	if err != nil {
		return nil, fmt.Errorf("parse feed: %w", err)
	}

	items := make([]FeedItem, 0, len(parsed.Items))
	for _, item := range parsed.Items {
		fi := FeedItem{
			Title:          item.Title,
			Link:           item.Link,
			SourceName:     feed.Name,
			SourceCategory: feed.Category,
		}

		// GUID hash for deduplication
		id := item.Link
		if item.GUID != "" {
			id = item.GUID
		}
		fi.GUIDHash = hash(id)

		// Published time
		if item.PublishedParsed != nil {
			fi.Published = *item.PublishedParsed
		} else if item.UpdatedParsed != nil {
			fi.Published = *item.UpdatedParsed
		} else {
			fi.Published = time.Now()
		}

		// Content: prefer content over description, truncate
		content := item.Content
		if content == "" {
			content = item.Description
		}
		fi.Content = truncate(stripHTML(content), maxContentLen)

		items = append(items, fi)
	}

	return items, nil
}

func hash(s string) string {
	h := sha256.Sum256([]byte(s))
	return fmt.Sprintf("%x", h)
}

func truncate(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen] + "..."
}

// stripHTML removes HTML tags (simple approach, no dependency needed).
func stripHTML(s string) string {
	var b strings.Builder
	inTag := false
	for _, r := range s {
		switch {
		case r == '<':
			inTag = true
		case r == '>':
			inTag = false
		case !inTag:
			b.WriteRune(r)
		}
	}
	return strings.TrimSpace(b.String())
}
