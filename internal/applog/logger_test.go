package applog

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestLoggerDailyFileAndFormat(t *testing.T) {
	dir := t.TempDir()
	l, err := New(dir)
	if err != nil {
		t.Fatalf("New failed: %v", err)
	}
	defer l.Close()

	l.WriteEntry("info", "db", "Connected line1\nline2")
	expected := filepath.Join(dir, fmt.Sprintf("azursql-%s.txt", time.Now().Format("2006-01-02")))
	if l.CurrentFilePath() != expected {
		t.Fatalf("CurrentFilePath = %q, want %q", l.CurrentFilePath(), expected)
	}

	raw, err := os.ReadFile(expected)
	if err != nil {
		t.Fatalf("ReadFile failed: %v", err)
	}
	txt := string(raw)
	if !strings.Contains(txt, "[INFO] [DB] Connected line1 | line2") {
		t.Fatalf("unexpected log content: %q", txt)
	}
}

func TestSanitizeRedactsSecrets(t *testing.T) {
	in := "connect oracle://scott:mySecret99@10.0.0.5:1521/orcl failed password=topSecretValue pwd:abc"
	got := Sanitize(in)
	if strings.Contains(got, "mySecret99") || strings.Contains(got, "topSecretValue") || strings.Contains(got, "pwd:abc") {
		t.Fatalf("Sanitize leaked credentials: %q", got)
	}
	if !strings.Contains(got, "oracle://scott:***@10.0.0.5:1521/orcl") {
		t.Fatalf("expected masked DSN user: %q", got)
	}
	if !strings.Contains(got, "password=***") || !strings.Contains(got, "pwd:***") {
		t.Fatalf("expected masked KV secrets: %q", got)
	}
}

func TestLoggerSizeRotationAndPruning(t *testing.T) {
	dir := t.TempDir()
	// Pre-create 4 older log files
	for i := 1; i <= 4; i++ {
		p := filepath.Join(dir, fmt.Sprintf("azursql-2025-01-0%d.txt", i))
		if err := os.WriteFile(p, []byte("old"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	l, err := New(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()

	l.mu.Lock()
	l.maxBytes = 240
	l.maxFiles = 3
	l.pruneOldFilesLocked()
	l.mu.Unlock()

	for i := 0; i < 5; i++ {
		l.WriteEntry("ERROR", "QUERY", fmt.Sprintf("query failed iteration=%d payload=abcdefghijklmnopqrstuvwxyz0123456789", i))
		time.Sleep(2 * time.Millisecond)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var count int
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "azursql-") && strings.HasSuffix(e.Name(), ".txt") {
			count++
		}
	}
	if count > 3 {
		t.Fatalf("expected at most 3 retained log files, got %d", count)
	}
	if info, err := os.Stat(l.CurrentFilePath()); err != nil || info.Size() >= 240 {
		t.Fatalf("expected active log size < 240 after rotation, err=%v size=%d", err, info.Size())
	}
}

func TestLoggerConcurrentWritesRace(t *testing.T) {
	dir := t.TempDir()
	if _, err := Init(dir); err != nil {
		t.Fatal(err)
	}
	defer Close()

	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; i < 20; i++ {
				Info("RACE", "goroutine=%d seq=%d", id, i)
				LogClient("error", "window", fmt.Sprintf("ui err %d-%d", id, i), "stack line")
			}
		}(g)
	}
	wg.Wait()

	p := CurrentFilePath()
	if p == "" {
		t.Fatal("expected non-empty CurrentFilePath")
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	if len(lines) != 320 {
		t.Fatalf("expected 320 log lines, got %d", len(lines))
	}
}
