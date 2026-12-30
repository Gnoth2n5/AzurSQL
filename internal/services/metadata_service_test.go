package services

import (
	"context"
	"database/sql"
	"strings"
	"sync"
	"testing"

	"azursql/internal/oracle"
)

func TestMetadataService_DBLinksAndRemoteColumns(t *testing.T) {
	oraDB, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer oraDB.Close()

	if _, err := oraDB.Exec(`
		CREATE TABLE fake_user_links (owner TEXT, db_link TEXT);
		CREATE TABLE fake_all_links (owner TEXT, db_link TEXT);
		CREATE TABLE fake_local_cols (col_id INT, owner TEXT, tbl TEXT, col_name TEXT, data_type TEXT, is_nullable INT, is_pk INT, comments TEXT, data_default TEXT);
		CREATE TABLE fake_remote_cols (col_id INT, owner TEXT, tbl TEXT, col_name TEXT, data_type TEXT, is_nullable INT, is_pk INT, comments TEXT, data_default TEXT);
		INSERT INTO fake_user_links VALUES ('LMS7V8', 'WVN_PRD.WORLD');
		INSERT INTO fake_all_links VALUES ('PUBLIC', 'WVN_PRD.WORLD');
		INSERT INTO fake_all_links VALUES ('PUBLIC', 'WMS_QAS');
		INSERT INTO fake_local_cols VALUES (1, 'TIBCOEAI', 'TMPPS021_N', 'LOCAL_ID', 'NUMBER', 0, 1, '', '');
		INSERT INTO fake_remote_cols VALUES (1, 'TIBCOEAI', 'TMPPS021_N', 'REMOTE_PINO', 'NUMBER', 0, 1, '', '');
		INSERT INTO fake_remote_cols VALUES (2, 'TIBCOEAI', 'TMPPS021_N', 'REMOTE_NCMP', 'VARCHAR2(10)', 1, 0, '', '');
	`); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var queries []string
	sess := &programMockSession{
		sqliteDB: oraDB,
		queryFn: func(query string, args ...any) (*sql.Rows, error) {
			mu.Lock()
			queries = append(queries, query)
			mu.Unlock()
			q := strings.ToLower(query)
			switch {
			case strings.Contains(q, "from user_db_links"):
				return oraDB.Query(`SELECT owner, db_link FROM fake_user_links ORDER BY db_link ASC`)
			case strings.Contains(q, "from all_db_links"), strings.Contains(q, "from dba_db_links"):
				return oraDB.Query(`SELECT owner, db_link FROM fake_all_links ORDER BY owner ASC, db_link ASC`)
			case strings.Contains(q, "@wvn_prd.world"):
				return oraDB.Query(`SELECT col_id, owner, tbl, col_name, data_type, is_nullable, is_pk, comments, data_default FROM fake_remote_cols ORDER BY col_id ASC`)
			case strings.Contains(q, "all_tab_columns"):
				return oraDB.Query(`SELECT col_id, owner, tbl, col_name, data_type, is_nullable, is_pk, comments, data_default FROM fake_local_cols ORDER BY col_id ASC`)
			case strings.Contains(q, "from user_objects"):
				return oraDB.Query(`SELECT 'LMS7V8', 'ORDERS', 'TABLE'`)
			default:
				return oraDB.Query(`SELECT 'X' WHERE 1=0`)
			}
		},
	}

	mgr := oracle.NewSessionManager(&singleMockDriver{sess: sess}, oracle.NoopEmitter{})
	ctx := context.Background()
	if _, err := mgr.ConnectTab(ctx, "tab-1", 1, "DEV", "DEV", oracle.ConnConfig{Username: "LMS7V8", Host: "H", ServiceName: "S"}); err != nil {
		t.Fatal(err)
	}
	defer mgr.Stop()

	ms := NewMetadataService(mgr, nil)

	// 1. Normal object search must NOT include DATABASE LINK entries.
	regular, err := ms.GetSchemaObjects(ctx, "tab-1", "p1", "", 50)
	if err != nil {
		t.Fatalf("GetSchemaObjects('') failed: %v", err)
	}
	for _, it := range regular {
		if it.Type == "DATABASE LINK" {
			t.Fatalf("regular GetSchemaObjects leaked db link: %+v", it)
		}
	}

	// 2. "@" returns all DB links deduplicated with user's private link preferred over PUBLIC.
	allLinks, err := ms.GetSchemaObjects(ctx, "tab-1", "p1", "@", 50)
	if err != nil {
		t.Fatalf("GetSchemaObjects('@') failed: %v", err)
	}
	if len(allLinks) != 2 {
		t.Fatalf("expected 2 deduplicated db links, got %+v", allLinks)
	}
	if allLinks[0].Name != "WVN_PRD.WORLD" || allLinks[0].Owner != "LMS7V8" || allLinks[0].Type != "DATABASE LINK" {
		t.Fatalf("expected private WVN_PRD.WORLD first, got %+v", allLinks[0])
	}
	if allLinks[1].Name != "WMS_QAS" || allLinks[1].Owner != "PUBLIC" {
		t.Fatalf("expected PUBLIC WMS_QAS second, got %+v", allLinks[1])
	}

	// 3. Dotted DB link prefix "@WVN_PRD.W" must NOT fall into owner-dot lookup.
	dotted, err := ms.GetSchemaObjects(ctx, "tab-1", "p1", "@WVN_PRD.W", 50)
	if err != nil {
		t.Fatalf("GetSchemaObjects('@WVN_PRD.W') failed: %v", err)
	}
	if len(dotted) != 1 || dotted[0].Name != "WVN_PRD.WORLD" {
		t.Fatalf("expected [WVN_PRD.WORLD], got %+v", dotted)
	}

	// 4. Remote and local column caches must stay isolated.
	localCols, err := ms.GetTableColumns(ctx, "tab-1", "p1", "TIBCOEAI", "TMPPS021_N")
	if err != nil {
		t.Fatalf("local GetTableColumns failed: %v", err)
	}
	if len(localCols) != 1 || localCols[0].Name != "LOCAL_ID" {
		t.Fatalf("unexpected local cols: %+v", localCols)
	}

	remoteCols, err := ms.GetTableColumns(ctx, "tab-1", "p1", "TIBCOEAI", "TMPPS021_N@WVN_PRD.WORLD")
	if err != nil {
		t.Fatalf("remote GetTableColumns failed: %v", err)
	}
	if len(remoteCols) != 2 || remoteCols[0].Name != "REMOTE_PINO" || remoteCols[1].Name != "REMOTE_NCMP" {
		t.Fatalf("unexpected remote cols: %+v", remoteCols)
	}

	mu.Lock()
	sawRemoteQuery := false
	for _, q := range queries {
		if strings.Contains(strings.ToLower(q), "@wvn_prd.world") {
			sawRemoteQuery = true
			break
		}
	}
	mu.Unlock()
	if !sawRemoteQuery {
		t.Fatalf("expected query against @WVN_PRD.WORLD")
	}
}
