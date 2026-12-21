package storage

import (
	"database/sql"
	"errors"
	"strings"
	"time"
)

// MetadataRepo caches Oracle schema catalog JSON snapshots in local SQLite for instant Code Assistant startup.
type MetadataRepo struct {
	db *sql.DB
}

func NewMetadataRepo(db *sql.DB) *MetadataRepo {
	return &MetadataRepo{db: db}
}

func (r *MetadataRepo) Get(cacheKey string) (payload string, updatedAt string, ok bool, err error) {
	if r == nil || r.db == nil {
		return "", "", false, nil
	}
	err = r.db.QueryRow(
		`SELECT payload, updated_at FROM schema_metadata_cache WHERE cache_key = ?`,
		cacheKey,
	).Scan(&payload, &updatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", false, nil
	}
	if err != nil {
		return "", "", false, err
	}
	return payload, updatedAt, true, nil
}

func (r *MetadataRepo) Put(cacheKey, payload string) error {
	if r == nil || r.db == nil {
		return nil
	}
	now := time.Now().UTC().Format(time.RFC3339)
	_, err := r.db.Exec(
		`INSERT INTO schema_metadata_cache(cache_key, payload, updated_at)
		 VALUES(?, ?, ?)
		 ON CONFLICT(cache_key) DO UPDATE SET
		   payload = excluded.payload,
		   updated_at = excluded.updated_at`,
		cacheKey, payload, now,
	)
	return err
}

func (r *MetadataRepo) Delete(cacheKey string) error {
	if r == nil || r.db == nil {
		return nil
	}
	_, err := r.db.Exec(`DELETE FROM schema_metadata_cache WHERE cache_key = ?`, cacheKey)
	return err
}

func (r *MetadataRepo) DeletePrefix(prefix string) error {
	if r == nil || r.db == nil {
		return nil
	}
	p := strings.TrimSpace(prefix)
	if p == "" {
		return nil
	}
	_, err := r.db.Exec(`DELETE FROM schema_metadata_cache WHERE substr(cache_key, 1, length(?)) = ?`, p, p)
	return err
}

func (r *MetadataRepo) DeletePrefixSuffix(prefix, suffix string) error {
	if r == nil || r.db == nil {
		return nil
	}
	p := strings.TrimSpace(prefix)
	s := strings.TrimSpace(suffix)
	if p == "" || s == "" {
		return nil
	}
	_, err := r.db.Exec(
		`DELETE FROM schema_metadata_cache WHERE substr(cache_key, 1, length(?)) = ? AND substr(cache_key, -length(?)) = ?`,
		p, p, s, s,
	)
	return err
}
