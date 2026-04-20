package store

const createTableSQL = `
CREATE TABLE IF NOT EXISTS articles (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    guid_hash     TEXT    NOT NULL UNIQUE,
    title         TEXT    NOT NULL,
    link          TEXT    NOT NULL,
    published     DATETIME,
    content       TEXT,
    source_name   TEXT,
    source_cat    TEXT,
    fetched_at    DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP,
    ai_summary    TEXT    DEFAULT '',
    ai_category   TEXT    DEFAULT '',
    ai_importance INTEGER DEFAULT 0,
    processed     BOOLEAN NOT NULL DEFAULT 0
);

CREATE INDEX IF NOT EXISTS idx_articles_fetched   ON articles(fetched_at);
CREATE INDEX IF NOT EXISTS idx_articles_processed ON articles(processed);
CREATE INDEX IF NOT EXISTS idx_articles_category  ON articles(ai_category);
`
