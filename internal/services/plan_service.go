package services

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"
	"time"

	"azursql/internal/oracle"
	"azursql/internal/sqlparse"
	"azursql/internal/storage"
)

type PlanNode struct {
	ID               int     `json:"id"`
	ParentID         int     `json:"parentId"`
	Depth            int     `json:"depth"`
	Operation        string  `json:"operation"`
	Options          string  `json:"options"`
	ObjectOwner      string  `json:"objectOwner"`
	ObjectName       string  `json:"objectName"`
	Cost             float64 `json:"cost"`
	Cardinality      float64 `json:"cardinality"`
	Bytes            float64 `json:"bytes"`
	CPUCost          float64 `json:"cpuCost"`
	IOCost           float64 `json:"ioCost"`
	AccessPredicates string  `json:"accessPredicates"`
	FilterPredicates string  `json:"filterPredicates"`
	FullTableScan    bool    `json:"fullTableScan"`
	WarningLevel     string  `json:"warningLevel"` // "" | "warn" | "high"
}

type ExplainPlanResult struct {
	StatementID  string     `json:"statementId"`
	SQL          string     `json:"sql"`
	Nodes        []PlanNode `json:"nodes"`
	RawText      string     `json:"rawText"`
	TotalCost    float64    `json:"totalCost"`
	Warnings     []string   `json:"warnings"`
	UsedFallback bool       `json:"usedFallback"`
	ElapsedMs    int64      `json:"elapsedMs"`
}

// PlanService runs Oracle EXPLAIN PLAN (F5), reads PLAN_TABLE (with DBMS_XPLAN.DISPLAY fallback),
// flags high-cost TABLE ACCESS FULL nodes, and manages Explain Plan comparison snapshots in SQLite.
type PlanService struct {
	sessions *oracle.SessionManager
	repo     *storage.TestRepo
	seq      atomic.Int64
}

func NewPlanService(sessions *oracle.SessionManager, repo *storage.TestRepo) *PlanService {
	return &PlanService{sessions: sessions, repo: repo}
}

func (p *PlanService) Explain(ctx context.Context, tabID, sqlText string) (ExplainPlanResult, error) {
	if tabID == "" {
		return ExplainPlanResult{}, errors.New("tabId is required")
	}
	trimmed := strings.TrimSpace(sqlText)
	if trimmed == "" {
		return ExplainPlanResult{}, errors.New("SQL statement is required for Explain Plan")
	}

	// Pick first statement safely if user selected a file containing semicolons
	if stmts := sqlparse.Split(trimmed); len(stmts) > 0 {
		trimmed = stmts[0].Trimmed
	}
	trimmed = sqlparse.PrepareDDLForExec(trimmed, "SELECT")
	if trimmed == "" {
		return ExplainPlanResult{}, errors.New("no explainable SQL statement found")
	}

	sess, err := p.sessions.GetSession(tabID)
	if err != nil {
		return ExplainPlanResult{}, err
	}

	t0 := time.Now()
	stmtID := fmt.Sprintf("AZ_%d_%d", time.Now().Unix()%100000, p.seq.Add(1))
	explainSQL := fmt.Sprintf("EXPLAIN PLAN SET STATEMENT_ID = '%s' FOR %s", stmtID, trimmed)
	if _, err := sess.ExecContext(ctx, explainSQL); err != nil {
		p.sessions.HandleError(tabID, err)
		return ExplainPlanResult{}, err
	}

	defer func() {
		_, _ = sess.ExecContext(context.Background(), `DELETE FROM PLAN_TABLE WHERE statement_id = :1`, stmtID)
	}()

	res := ExplainPlanResult{
		StatementID: stmtID,
		SQL:         trimmed,
		Nodes:       make([]PlanNode, 0),
		Warnings:    make([]string, 0),
	}

	// Always try DBMS_XPLAN.DISPLAY for human-readable formatted output as well
	if xRows, xErr := sess.QueryContext(ctx, `SELECT plan_table_output FROM TABLE(DBMS_XPLAN.DISPLAY(NULL, :1, 'TYPICAL'))`, stmtID); xErr == nil {
		lines := make([]string, 0, 32)
		for xRows.Next() {
			var ln sql.NullString
			if err := xRows.Scan(&ln); err == nil {
				lines = append(lines, ln.String)
			}
		}
		_ = xRows.Close()
		res.RawText = strings.Join(lines, "\n")
	}

	// Query structured PLAN_TABLE (Oracle '' == NULL so use sql.NullString cleanly)
	pRows, pErr := sess.QueryContext(ctx, `
		SELECT id, parent_id, depth,
		       operation, options,
		       object_owner, object_name,
		       cost, cardinality, bytes,
		       cpu_cost, io_cost,
		       access_predicates, filter_predicates
		  FROM PLAN_TABLE
		 WHERE statement_id = :1
		 ORDER BY id ASC
	`, stmtID)
	if pErr != nil {
		res.UsedFallback = true
		if res.RawText == "" {
			p.sessions.HandleError(tabID, pErr)
			return ExplainPlanResult{}, fmt.Errorf("read PLAN_TABLE failed: %w", pErr)
		}
		res.ElapsedMs = time.Since(t0).Milliseconds()
		return res, nil
	}
	defer pRows.Close()

	for pRows.Next() {
		var id, parentID, depth sql.NullInt64
		var op, opts, objOwner, objName, accPred, fltPred sql.NullString
		var cost, card, bytes, cpuCost, ioCost sql.NullFloat64
		if err := pRows.Scan(
			&id, &parentID, &depth,
			&op, &opts,
			&objOwner, &objName,
			&cost, &card, &bytes,
			&cpuCost, &ioCost,
			&accPred, &fltPred,
		); err != nil {
			return ExplainPlanResult{}, err
		}
		pid := int(parentID.Int64)
		if !parentID.Valid {
			pid = -1
		}
		n := PlanNode{
			ID:               int(id.Int64),
			ParentID:         pid,
			Depth:            int(depth.Int64),
			Operation:        op.String,
			Options:          opts.String,
			ObjectOwner:      objOwner.String,
			ObjectName:       objName.String,
			Cost:             cost.Float64,
			Cardinality:      card.Float64,
			Bytes:            bytes.Float64,
			CPUCost:          cpuCost.Float64,
			IOCost:           ioCost.Float64,
			AccessPredicates: accPred.String,
			FilterPredicates: fltPred.String,
		}
		classifyPlanNode(&n)
		if n.FullTableScan {
			target := n.ObjectName
			if n.ObjectOwner != "" {
				target = n.ObjectOwner + "." + target
			}
			res.Warnings = append(res.Warnings, fmt.Sprintf("ID %d: TABLE ACCESS FULL on %s (Cost=%.0f, Rows=%.0f)", n.ID, target, n.Cost, n.Cardinality))
		}
		if n.ID == 0 || n.Cost > res.TotalCost {
			res.TotalCost = n.Cost
		}
		res.Nodes = append(res.Nodes, n)
	}
	if err := pRows.Err(); err != nil {
		return ExplainPlanResult{}, err
	}

	computeMissingDepths(res.Nodes)
	res.ElapsedMs = time.Since(t0).Milliseconds()
	return res, nil
}

func classifyPlanNode(n *PlanNode) {
	opUp := strings.ToUpper(n.Operation)
	optUp := strings.ToUpper(n.Options)
	if strings.Contains(opUp, "TABLE ACCESS") && strings.Contains(optUp, "FULL") {
		n.FullTableScan = true
		if n.Cost >= 100 || n.Cardinality >= 1000 {
			n.WarningLevel = "high"
		} else {
			n.WarningLevel = "warn"
		}
	}
}

func computeMissingDepths(nodes []PlanNode) {
	depthByID := make(map[int]int, len(nodes))
	for i := range nodes {
		if nodes[i].ID == 0 {
			nodes[i].Depth = 0
			depthByID[0] = 0
			continue
		}
		if nodes[i].Depth == 0 {
			if pd, ok := depthByID[nodes[i].ParentID]; ok {
				nodes[i].Depth = pd + 1
			}
		}
		depthByID[nodes[i].ID] = nodes[i].Depth
	}
}

func (p *PlanService) SaveSnapshot(name, sqlText string, plan ExplainPlanResult) (storage.PlanSnapshotRecord, error) {
	if p.repo == nil {
		return storage.PlanSnapshotRecord{}, errors.New("storage repository unavailable")
	}
	rawJSON, err := json.Marshal(plan.Nodes)
	if err != nil {
		return storage.PlanSnapshotRecord{}, err
	}
	if strings.TrimSpace(sqlText) == "" {
		sqlText = plan.SQL
	}
	return p.repo.SavePlanSnapshot(storage.PlanSnapshotRecord{
		Name:      name,
		SQLText:   sqlText,
		TotalCost: plan.TotalCost,
		PlanJSON:  string(rawJSON),
		RawText:   plan.RawText,
	})
}

func (p *PlanService) ListSnapshots(limit int) ([]storage.PlanSnapshotRecord, error) {
	if p.repo == nil {
		return nil, nil
	}
	return p.repo.ListPlanSnapshots(limit)
}

func (p *PlanService) DeleteSnapshot(id int64) error {
	if p.repo == nil {
		return nil
	}
	return p.repo.DeletePlanSnapshot(id)
}
