package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"
)

/*
The cache holds every fetched PR and a record of which merge days have been
fetched in full, per repository. A later run over the same or a wider range
only fetches the days it has not seen.

The current UTC day is never marked as covered: more PRs can still merge on
it. Reviews added after an older PR was fetched are not picked up until
-refresh.

cacheVersion is stored in the database. Bump it when the fetched fields
change, and the cache is rebuilt instead of serving PRs that lack them.
*/
const (
	cacheVersion = 1
	cacheDir     = "repo-inspector"
	cacheFile    = "cache.db"
)

const cacheSchema = `
CREATE TABLE prs (
	repo       TEXT NOT NULL,
	number     INTEGER NOT NULL,
	merged_day TEXT NOT NULL,
	data       TEXT NOT NULL,
	PRIMARY KEY (repo, number)
);
CREATE INDEX prs_by_day ON prs (repo, merged_day);
CREATE TABLE coverage (
	repo TEXT NOT NULL,
	day  TEXT NOT NULL,
	PRIMARY KEY (repo, day)
);`

type Cache struct {
	db *sql.DB
}

func defaultCachePath() (string, error) {
	dir, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("failed to find the user cache directory: %w", err)
	}
	return filepath.Join(dir, cacheDir, cacheFile), nil
}

func OpenCache(path string) (*Cache, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, fmt.Errorf("failed to create cache directory: %w", err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("failed to open cache %s: %w", path, err)
	}
	c := &Cache{db}
	if err := c.migrate(); err != nil {
		db.Close()
		return nil, fmt.Errorf("failed to prepare cache %s: %w", path, err)
	}
	return c, nil
}

func (c *Cache) Close() error { return c.db.Close() }

func (c *Cache) migrate() error {
	var version int
	if err := c.db.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	if version == cacheVersion {
		return nil
	}
	reset := "DROP TABLE IF EXISTS prs; DROP TABLE IF EXISTS coverage;" + cacheSchema +
		fmt.Sprintf("; PRAGMA user_version = %d", cacheVersion)
	_, err := c.db.Exec(reset)
	return err
}

func days(since, until time.Time) []time.Time {
	var out []time.Time
	for d := since; !d.After(until); d = d.Add(day) {
		out = append(out, d)
	}
	return out
}

func (c *Cache) covered(repo string, since, until time.Time) (map[string]bool, error) {
	rows, err := c.db.Query("SELECT day FROM coverage WHERE repo = ? AND day BETWEEN ? AND ?",
		repo, since.Format(dayFormat), until.Format(dayFormat))
	if err != nil {
		return nil, fmt.Errorf("failed to read cache coverage: %w", err)
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var d string
		if err := rows.Scan(&d); err != nil {
			return nil, fmt.Errorf("failed to read cache coverage: %w", err)
		}
		out[d] = true
	}
	return out, rows.Err()
}

// Missing returns the runs of consecutive days in the range that have not
// been fetched in full.
func (c *Cache) Missing(repo string, since, until time.Time) ([]window, error) {
	have, err := c.covered(repo, since, until)
	if err != nil {
		return nil, err
	}
	var out []window
	open := false
	for _, d := range days(since, until) {
		if have[d.Format(dayFormat)] {
			open = false
			continue
		}
		if open {
			out[len(out)-1].end = d
			continue
		}
		out = append(out, window{d, d})
		open = true
	}
	return out, nil
}

// Store saves the PRs of one fetched window and marks its finished days as
// covered, in one transaction so coverage never claims PRs that are absent.
func (c *Cache) Store(repo string, w window, prs []PR, now time.Time) error {
	tx, err := c.db.Begin()
	if err != nil {
		return fmt.Errorf("failed to begin cache write: %w", err)
	}
	defer tx.Rollback()
	for _, pr := range prs {
		data, err := json.Marshal(pr)
		if err != nil {
			return fmt.Errorf("failed to encode PR %d: %w", pr.Number, err)
		}
		_, err = tx.Exec("INSERT OR REPLACE INTO prs (repo, number, merged_day, data) VALUES (?, ?, ?, ?)",
			repo, pr.Number, pr.MergedAt.UTC().Format(dayFormat), string(data))
		if err != nil {
			return fmt.Errorf("failed to cache PR %d: %w", pr.Number, err)
		}
	}
	today := now.UTC().Truncate(day)
	for _, d := range days(w.start, w.end) {
		if !d.Before(today) {
			break
		}
		if _, err := tx.Exec("INSERT OR IGNORE INTO coverage (repo, day) VALUES (?, ?)", repo, d.Format(dayFormat)); err != nil {
			return fmt.Errorf("failed to record cache coverage: %w", err)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("failed to commit cache write: %w", err)
	}
	return nil
}

// Forget drops coverage for the range, so the next sync fetches it again.
// The PRs stay and are overwritten as they are refetched.
func (c *Cache) Forget(repo string, since, until time.Time) error {
	_, err := c.db.Exec("DELETE FROM coverage WHERE repo = ? AND day BETWEEN ? AND ?",
		repo, since.Format(dayFormat), until.Format(dayFormat))
	if err != nil {
		return fmt.Errorf("failed to clear cache coverage: %w", err)
	}
	return nil
}

func (c *Cache) Load(repo string, since, until time.Time) ([]PR, error) {
	rows, err := c.db.Query("SELECT data FROM prs WHERE repo = ? AND merged_day BETWEEN ? AND ? ORDER BY number",
		repo, since.Format(dayFormat), until.Format(dayFormat))
	if err != nil {
		return nil, fmt.Errorf("failed to read cached PRs: %w", err)
	}
	defer rows.Close()
	var prs []PR
	for rows.Next() {
		var data string
		var pr PR
		if err := rows.Scan(&data); err != nil {
			return nil, fmt.Errorf("failed to read cached PRs: %w", err)
		}
		if err := json.Unmarshal([]byte(data), &pr); err != nil {
			return nil, fmt.Errorf("failed to decode cached PR: %w", err)
		}
		prs = append(prs, pr)
	}
	return prs, rows.Err()
}

func dayCount(ws []window) int {
	n := 0
	for _, w := range ws {
		n += len(days(w.start, w.end))
	}
	return n
}

// Sync fetches whatever part of the range the cache lacks, then returns every
// PR merged in the range.
func Sync(c *Client, cache *Cache, repo string, since, until time.Time, refresh bool) ([]PR, error) {
	if refresh {
		if err := cache.Forget(repo, since, until); err != nil {
			return nil, err
		}
	}
	missing, err := cache.Missing(repo, since, until)
	if err != nil {
		return nil, err
	}
	total := len(days(since, until))
	logf("%s: %d of %d days already cached", repo, total-dayCount(missing), total)
	store := func(w window, prs []PR) error { return cache.Store(repo, w, prs, time.Now()) }
	for _, w := range missing {
		logf("%s: fetching PRs merged from %s", repo, w)
		if err := c.FetchMerged(repo, w.start, w.end, store); err != nil {
			return nil, err
		}
	}
	return cache.Load(repo, since, until)
}
