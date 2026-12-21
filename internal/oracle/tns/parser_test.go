package tns

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseSingleAndMultiAliasAndAddressList(t *testing.T) {
	input := `
# Production comment = ignored
WVN_LMS_QAS =
        (DESCRIPTION =
        (ADDRESS = (PROTOCOL = TCP)(HOST = 10.69.221.43)(PORT = 1532))
         (CONNECT_DATA =
          (SERVER = DEDICATED)
          (SERVICE_NAME = VNP1Q02)
    )
)

LEGACY_A, LEGACY_B = (DESCRIPTION=(ADDRESS_LIST=(ADDRESS=(PROTOCOL=TCP)(HOST=10.0.0.1)(PORT=1521))(ADDRESS=(PROTOCOL=TCP)(HOST=10.0.0.2)(PORT=1522)))(CONNECT_DATA=(SID=ORCL11))) # trailing comment
`
	entries, err := Parse(input)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	if len(entries) != 3 {
		t.Fatalf("expected 3 entries, got %d: %+v", len(entries), entries)
	}

	e0 := entries[0]
	if e0.Alias != "WVN_LMS_QAS" || e0.Host != "10.69.221.43" || e0.Port != "1532" || e0.ServiceName != "VNP1Q02" {
		t.Fatalf("unexpected entry[0]: %+v", e0)
	}

	e1, e2 := entries[1], entries[2]
	if e1.Alias != "LEGACY_A" || e2.Alias != "LEGACY_B" {
		t.Fatalf("multi-alias mismatch: %q, %q", e1.Alias, e2.Alias)
	}
	if e1.SID != "ORCL11" || len(e1.Addresses) != 2 {
		t.Fatalf("unexpected multi-address SID entry: %+v", e1)
	}
}

func TestParseMalformedParens(t *testing.T) {
	bad := "BAD_ALIAS = (DESCRIPTION=(ADDRESS=(PROTOCOL=TCP))"
	if _, err := Parse(bad); err == nil {
		t.Fatalf("expected error for unbalanced parentheses")
	}
}

func TestDiscoverFiles(t *testing.T) {
	dir1 := t.TempDir()
	dir2 := t.TempDir()
	p1 := filepath.Join(dir1, "tnsnames.ora")
	p2 := filepath.Join(dir2, "tnsnames.ora")
	if err := os.WriteFile(p1, []byte("A=(DESCRIPTION=(CONNECT_DATA=(SID=X)))"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p2, []byte("B=(DESCRIPTION=(CONNECT_DATA=(SID=Y)))"), 0o600); err != nil {
		t.Fatal(err)
	}

	found := DiscoverFiles(dir1, dir2, dir1)
	if len(found) < 2 {
		t.Fatalf("expected at least 2 deduplicated files, got %v", found)
	}
	if found[0] != p1 || found[1] != p2 {
		t.Fatalf("unexpected discovery order/dedup: %v", found)
	}
}

func TestDiscoverFilesFromPATHAndOracleHome(t *testing.T) {
	oraBinDir := filepath.Join(t.TempDir(), "instantclient", "bin")
	netAdmin := filepath.Join(filepath.Dir(oraBinDir), "network", "admin")
	if err := os.MkdirAll(oraBinDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(netAdmin, 0o755); err != nil {
		t.Fatal(err)
	}
	oraFile := filepath.Join(netAdmin, "tnsnames.ora")
	if err := os.WriteFile(oraFile, []byte("FROM_PATH=(DESCRIPTION=(CONNECT_DATA=(SID=P)))"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", oraBinDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("TNS_ADMIN", "")
	t.Setenv("ORACLE_HOME", "")

	found := DiscoverFiles("", "", "")
	has := false
	for _, f := range found {
		if f == oraFile {
			has = true
			break
		}
	}
	if !has {
		t.Fatalf("expected %s to be auto-discovered via PATH bin/../network/admin, got %v", oraFile, found)
	}
}

func TestDiscoverFilesFastPathAndUNCSkip(t *testing.T) {
	if !isNetworkPath(`\\server\share\oracle`) || !isNetworkPath(`//server/share/oracle`) {
		t.Fatalf("expected UNC/network paths to be detected")
	}
	if isNetworkPath(`C:\oracle\network\admin`) || isNetworkPath(`/opt/oracle`) {
		t.Fatalf("local paths must not be treated as network paths")
	}

	tier1Dir := t.TempDir()
	tier1File := filepath.Join(tier1Dir, "tnsnames.ora")
	if err := os.WriteFile(tier1File, []byte("T1=(DESCRIPTION=(CONNECT_DATA=(SID=T1)))"), 0o600); err != nil {
		t.Fatal(err)
	}
	tier2Dir := t.TempDir()
	tier2File := filepath.Join(tier2Dir, "tnsnames.ora")
	if err := os.WriteFile(tier2File, []byte("T2=(DESCRIPTION=(CONNECT_DATA=(SID=T2)))"), 0o600); err != nil {
		t.Fatal(err)
	}

	t.Setenv("TNS_ADMIN", "")
	t.Setenv("ORACLE_HOME", "")
	t.Setenv("PATH", `\\nonexistent-host\share\oracle`+string(os.PathListSeparator)+tier2Dir)

	// Tier 1 hit must short-circuit and not scan PATH.
	found := DiscoverFiles(tier1File, "", "")
	if len(found) != 1 || found[0] != tier1File {
		t.Fatalf("expected early return with only %s, got %v", tier1File, found)
	}

	// Without Tier 1 hit, Tier 2 skips UNC path and still finds local tier2Dir.
	found2 := DiscoverFiles("", "", "")
	if len(found2) != 1 || found2[0] != tier2File {
		t.Fatalf("expected UNC skip and local PATH hit %s, got %v", tier2File, found2)
	}
}
