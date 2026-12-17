package storage

import (
	"database/sql"
	"errors"
	"strings"
)

type BrowserFavorite struct {
	ID         int64  `json:"id"`
	ProfileID  int64  `json:"profileId"`
	Owner      string `json:"owner"`
	ObjectType string `json:"objectType"`
	ObjectName string `json:"objectName"`
}

type BrowserFilter struct {
	ID          int64  `json:"id"`
	Name        string `json:"name"`
	OwnerScope  string `json:"ownerScope"`  // MY | ALL | explicit schema
	NamePattern string `json:"namePattern"` // LIKE pattern or substring
	WhereClause string `json:"whereClause"`
}

// BrowserRepo persists user Object Browser favorites and custom filters in SQLite.
type BrowserRepo struct {
	db *sql.DB
}

func NewBrowserRepo(db *sql.DB) *BrowserRepo {
	return &BrowserRepo{db: db}
}

func (r *BrowserRepo) ListFavorites(profileID int64) ([]BrowserFavorite, error) {
	rows, err := r.db.Query(`
		SELECT id, profile_id, owner, object_type, object_name
		  FROM browser_favorites
		 WHERE profile_id = ? OR profile_id = 0
		 ORDER BY object_type ASC, owner ASC, object_name ASC`, profileID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]BrowserFavorite, 0)
	for rows.Next() {
		var f BrowserFavorite
		if err := rows.Scan(&f.ID, &f.ProfileID, &f.Owner, &f.ObjectType, &f.ObjectName); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

func (r *BrowserRepo) AddFavorite(fav BrowserFavorite) (BrowserFavorite, error) {
	fav.Owner = strings.ToUpper(strings.TrimSpace(fav.Owner))
	fav.ObjectType = strings.ToUpper(strings.TrimSpace(fav.ObjectType))
	fav.ObjectName = strings.ToUpper(strings.TrimSpace(fav.ObjectName))
	if fav.ObjectType == "" || fav.ObjectName == "" {
		return fav, errors.New("objectType and objectName are required")
	}

	_, err := r.db.Exec(`
		INSERT INTO browser_favorites(profile_id, owner, object_type, object_name)
		VALUES(?, ?, ?, ?)
		ON CONFLICT(profile_id, owner, object_type, object_name) DO NOTHING`,
		fav.ProfileID, fav.Owner, fav.ObjectType, fav.ObjectName)
	if err != nil {
		return fav, err
	}
	err = r.db.QueryRow(`
		SELECT id FROM browser_favorites
		 WHERE profile_id = ? AND owner = ? AND object_type = ? AND object_name = ?`,
		fav.ProfileID, fav.Owner, fav.ObjectType, fav.ObjectName).Scan(&fav.ID)
	return fav, err
}

func (r *BrowserRepo) RemoveFavorite(profileID int64, owner, objectType, objectName string) error {
	_, err := r.db.Exec(`
		DELETE FROM browser_favorites
		 WHERE profile_id = ? AND owner = ? AND object_type = ? AND object_name = ?`,
		profileID,
		strings.ToUpper(strings.TrimSpace(owner)),
		strings.ToUpper(strings.TrimSpace(objectType)),
		strings.ToUpper(strings.TrimSpace(objectName)),
	)
	return err
}

func (r *BrowserRepo) ListFilters() ([]BrowserFilter, error) {
	rows, err := r.db.Query(`SELECT id, name, owner_scope, name_pattern, where_clause FROM browser_filters ORDER BY name COLLATE NOCASE ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]BrowserFilter, 0)
	for rows.Next() {
		var f BrowserFilter
		if err := rows.Scan(&f.ID, &f.Name, &f.OwnerScope, &f.NamePattern, &f.WhereClause); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

func (r *BrowserRepo) SaveFilter(f BrowserFilter) (BrowserFilter, error) {
	f.Name = strings.TrimSpace(f.Name)
	if f.Name == "" {
		return f, errors.New("filter name is required")
	}
	if strings.TrimSpace(f.OwnerScope) == "" {
		f.OwnerScope = "MY"
	}
	if f.ID == 0 {
		res, err := r.db.Exec(`INSERT INTO browser_filters(name, owner_scope, name_pattern, where_clause) VALUES(?, ?, ?, ?)`,
			f.Name, f.OwnerScope, f.NamePattern, f.WhereClause)
		if err != nil {
			return f, err
		}
		id, err := res.LastInsertId()
		if err != nil {
			return f, err
		}
		f.ID = id
		return f, nil
	}
	_, err := r.db.Exec(`UPDATE browser_filters SET name = ?, owner_scope = ?, name_pattern = ?, where_clause = ? WHERE id = ?`,
		f.Name, f.OwnerScope, f.NamePattern, f.WhereClause, f.ID)
	return f, err
}

func (r *BrowserRepo) DeleteFilter(id int64) error {
	_, err := r.db.Exec(`DELETE FROM browser_filters WHERE id = ?`, id)
	return err
}
