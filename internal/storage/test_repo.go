package storage

import (
	"database/sql"
	"errors"
	"strings"
	"time"
)

// BindValueRecord persists recent Test Window bind values per script key.
type BindValueRecord struct {
	ScriptKey string `json:"scriptKey"`
	VarName   string `json:"varName"`
	VarType   string `json:"varType"`
	Direction string `json:"direction"`
	VarValue  string `json:"varValue"`
	IsNull    bool   `json:"isNull"`
	UpdatedAt string `json:"updatedAt"`
}

// PlanSnapshotRecord stores an Explain Plan snapshot for side-by-side comparison.
type PlanSnapshotRecord struct {
	ID        int64   `json:"id"`
	Name      string  `json:"name"`
	SQLText   string  `json:"sqlText"`
	TotalCost float64 `json:"totalCost"`
	PlanJSON  string  `json:"planJson"`
	RawText   string  `json:"rawText"`
	CreatedAt string  `json:"createdAt"`
}

// TestRepo manages Test Window bind persistence and Explain Plan snapshots.
type TestRepo struct {
	db *sql.DB
}

func NewTestRepo(db *sql.DB) *TestRepo {
	return &TestRepo{db: db}
}

func (r *TestRepo) SaveBindValues(scriptKey string, binds []BindValueRecord) error {
	key := strings.TrimSpace(scriptKey)
	if key == "" {
		key = "default"
	}
	tx, err := r.db.Begin()
	if err != nil {
		return err
	}
	now := time.Now().UTC().Format(time.RFC3339)
	stmt, err := tx.Prepare(`
		INSERT INTO bind_history (script_key, var_name, var_type, direction, var_value, is_null, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(script_key, var_name) DO UPDATE SET
			var_type   = excluded.var_type,
			direction  = excluded.direction,
			var_value  = excluded.var_value,
			is_null    = excluded.is_null,
			updated_at = excluded.updated_at
	`)
	if err != nil {
		_ = tx.Rollback()
		return err
	}
	defer stmt.Close()

	for _, b := range binds {
		name := strings.ToUpper(strings.TrimSpace(b.VarName))
		if name == "" {
			continue
		}
		isNull := 0
		if b.IsNull {
			isNull = 1
		}
		if _, err := stmt.Exec(key, name, b.VarType, b.Direction, b.VarValue, isNull, now); err != nil {
			_ = tx.Rollback()
			return err
		}
	}
	return tx.Commit()
}

func (r *TestRepo) LoadBindValues(scriptKey string) ([]BindValueRecord, error) {
	key := strings.TrimSpace(scriptKey)
	if key == "" {
		key = "default"
	}
	rows, err := r.db.Query(`
		SELECT script_key, var_name, var_type, direction, var_value, is_null, updated_at
		  FROM bind_history
		 WHERE script_key = ?
		 ORDER BY id ASC
	`, key)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]BindValueRecord, 0)
	for rows.Next() {
		var rec BindValueRecord
		var isNull int
		if err := rows.Scan(&rec.ScriptKey, &rec.VarName, &rec.VarType, &rec.Direction, &rec.VarValue, &isNull, &rec.UpdatedAt); err != nil {
			return nil, err
		}
		rec.IsNull = isNull != 0
		out = append(out, rec)
	}
	return out, rows.Err()
}

func (r *TestRepo) SavePlanSnapshot(rec PlanSnapshotRecord) (PlanSnapshotRecord, error) {
	rec.Name = strings.TrimSpace(rec.Name)
	if rec.Name == "" {
		rec.Name = "Snapshot " + time.Now().Format("15:04:05")
	}
	if strings.TrimSpace(rec.SQLText) == "" {
		return PlanSnapshotRecord{}, errors.New("sqlText is required")
	}
	now := time.Now().UTC().Format(time.RFC3339)
	res, err := r.db.Exec(`
		INSERT INTO plan_snapshots (name, sql_text, total_cost, plan_json, raw_text, created_at)
		VALUES (?, ?, ?, ?, ?, ?)
	`, rec.Name, rec.SQLText, rec.TotalCost, rec.PlanJSON, rec.RawText, now)
	if err != nil {
		return PlanSnapshotRecord{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return PlanSnapshotRecord{}, err
	}
	rec.ID = id
	rec.CreatedAt = now
	return rec, nil
}

func (r *TestRepo) ListPlanSnapshots(limit int) ([]PlanSnapshotRecord, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := r.db.Query(`
		SELECT id, name, sql_text, total_cost, plan_json, raw_text, created_at
		  FROM plan_snapshots
		 ORDER BY id DESC
		 LIMIT ?
	`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	out := make([]PlanSnapshotRecord, 0)
	for rows.Next() {
		var rec PlanSnapshotRecord
		if err := rows.Scan(&rec.ID, &rec.Name, &rec.SQLText, &rec.TotalCost, &rec.PlanJSON, &rec.RawText, &rec.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

func (r *TestRepo) DeletePlanSnapshot(id int64) error {
	_, err := r.db.Exec(`DELETE FROM plan_snapshots WHERE id = ?`, id)
	return err
}
