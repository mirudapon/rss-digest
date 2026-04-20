package store

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"time"

	_ "modernc.org/sqlite"

	"rss-digest/internal/fetcher"
)

type Article struct {
	ID             int64
	GUIDHash       string
	Title          string
	Link           string
	Published      time.Time
	Content        string
	SourceName     string
	SourceCategory string
	FetchedAt      time.Time
	AISummary      string
	AICategory     string
	AIImportance   int
	Processed      bool
}

type AIResult struct {
	ArticleID  int64
	Category   string
	Summary    string
	Importance int
}

type Store struct {
	db *sql.DB
}

func New(dbPath string) (*Store, error) {
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, fmt.Errorf("open db: %w", err)
	}

	// Enable WAL mode for better concurrent read performance
	if _, err := db.Exec("PRAGMA journal_mode=WAL"); err != nil {
		db.Close()
		return nil, fmt.Errorf("set WAL mode: %w", err)
	}

	if _, err := db.Exec(createTableSQL); err != nil {
		db.Close()
		return nil, fmt.Errorf("run migrations: %w", err)
	}

	return &Store{db: db}, nil
}

func (s *Store) Close() error {
	return s.db.Close()
}

// InsertArticles inserts feed items, skipping duplicates. Returns count of new items.
func (s *Store) InsertArticles(ctx context.Context, items []fetcher.FeedItem) (int, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback()

	stmt, err := tx.PrepareContext(ctx, `
		INSERT OR IGNORE INTO articles (guid_hash, title, link, published, content, source_name, source_cat)
		VALUES (?, ?, ?, ?, ?, ?, ?)
	`)
	if err != nil {
		return 0, fmt.Errorf("prepare insert: %w", err)
	}
	defer stmt.Close()

	newCount := 0
	for _, item := range items {
		res, err := stmt.ExecContext(ctx, item.GUIDHash, item.Title, item.Link,
			item.Published, item.Content, item.SourceName, item.SourceCategory)
		if err != nil {
			slog.Warn("insert failed", "title", item.Title, "error", err)
			continue
		}
		rows, _ := res.RowsAffected()
		if rows > 0 {
			newCount++
		}
	}

	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit: %w", err)
	}

	slog.Info("inserted articles", "new", newCount, "total_attempted", len(items))
	return newCount, nil
}

// UnprocessedArticles returns articles that haven't been classified by AI yet.
func (s *Store) UnprocessedArticles(ctx context.Context) ([]Article, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, guid_hash, title, link, published, content, source_name, source_cat, fetched_at
		FROM articles WHERE processed = 0
		ORDER BY published DESC
	`)
	if err != nil {
		return nil, fmt.Errorf("query unprocessed: %w", err)
	}
	defer rows.Close()

	return scanArticles(rows)
}

// MarkProcessed updates articles with AI results and marks them as processed.
func (s *Store) MarkProcessed(ctx context.Context, results []AIResult) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback()

	stmt, err := tx.PrepareContext(ctx, `
		UPDATE articles SET ai_summary = ?, ai_category = ?, ai_importance = ?, processed = 1
		WHERE id = ?
	`)
	if err != nil {
		return fmt.Errorf("prepare update: %w", err)
	}
	defer stmt.Close()

	for _, r := range results {
		if _, err := stmt.ExecContext(ctx, r.Summary, r.Category, r.Importance, r.ArticleID); err != nil {
			slog.Warn("mark processed failed", "article_id", r.ArticleID, "error", err)
		}
	}

	return tx.Commit()
}

// ArticlesByDate returns all processed articles for a given date.
func (s *Store) ArticlesByDate(ctx context.Context, date time.Time) ([]Article, error) {
	dayStart := time.Date(date.Year(), date.Month(), date.Day(), 0, 0, 0, 0, date.Location())
	dayEnd := dayStart.Add(24 * time.Hour)

	rows, err := s.db.QueryContext(ctx, `
		SELECT id, guid_hash, title, link, published, content, source_name, source_cat,
		       fetched_at, ai_summary, ai_category, ai_importance
		FROM articles
		WHERE processed = 1 AND fetched_at >= ? AND fetched_at < ?
		ORDER BY ai_category, ai_importance DESC
	`, dayStart, dayEnd)
	if err != nil {
		return nil, fmt.Errorf("query by date: %w", err)
	}
	defer rows.Close()

	return scanFullArticles(rows)
}

func scanArticles(rows *sql.Rows) ([]Article, error) {
	var articles []Article
	for rows.Next() {
		var a Article
		if err := rows.Scan(&a.ID, &a.GUIDHash, &a.Title, &a.Link,
			&a.Published, &a.Content, &a.SourceName, &a.SourceCategory, &a.FetchedAt); err != nil {
			return nil, fmt.Errorf("scan: %w", err)
		}
		articles = append(articles, a)
	}
	return articles, rows.Err()
}

func scanFullArticles(rows *sql.Rows) ([]Article, error) {
	var articles []Article
	for rows.Next() {
		var a Article
		if err := rows.Scan(&a.ID, &a.GUIDHash, &a.Title, &a.Link,
			&a.Published, &a.Content, &a.SourceName, &a.SourceCategory,
			&a.FetchedAt, &a.AISummary, &a.AICategory, &a.AIImportance); err != nil {
			return nil, fmt.Errorf("scan: %w", err)
		}
		a.Processed = true
		articles = append(articles, a)
	}
	return articles, rows.Err()
}
