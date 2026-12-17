package services

import (
	"context"
	"path/filepath"
	"testing"

	"azursql/internal/oracle"
	"azursql/internal/storage"
)

func TestPlanServiceExplainAndFullTableScanWarning(t *testing.T) {
	dir := t.TempDir()
	db, err := storage.Open(filepath.Join(dir, "plan.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	trepo := storage.NewTestRepo(db)

	mgr := oracle.NewSessionManager(g04OracleDriver{}, oracle.NoopEmitter{})
	defer mgr.Stop()
	if _, err := mgr.ConnectTab(context.Background(), "p1", 1, "DEV", "DEV", oracle.ConnConfig{Username: "APP", Host: "H", ServiceName: "S"}); err != nil {
		t.Fatal(err)
	}

	ps := NewPlanService(mgr, trepo)
	res, err := ps.Explain(context.Background(), "p1", "SELECT * FROM orders WHERE status = 'OPEN';")
	if err != nil {
		t.Fatalf("Explain: %v", err)
	}
	if len(res.Nodes) != 2 || res.TotalCost != 150 || len(res.Warnings) != 1 {
		t.Fatalf("unexpected explain result: %+v", res)
	}
	if !res.Nodes[1].FullTableScan || res.Nodes[1].WarningLevel != "high" {
		t.Fatalf("expected high-severity full table scan warning on node 1, got %+v", res.Nodes[1])
	}

	snap, err := ps.SaveSnapshot("Initial Query", "", res)
	if err != nil || snap.ID == 0 {
		t.Fatalf("SaveSnapshot: %v", err)
	}
	snaps, err := ps.ListSnapshots(10)
	if err != nil || len(snaps) != 1 || snaps[0].TotalCost != 150 {
		t.Fatalf("ListSnapshots: %+v err=%v", snaps, err)
	}
	if err := ps.DeleteSnapshot(snap.ID); err != nil {
		t.Fatalf("DeleteSnapshot: %v", err)
	}
}
