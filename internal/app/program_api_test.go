package app

import (
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"unicode/utf16"

	"azursql/internal/config"
)

func TestSaveTextFile(t *testing.T) {
	api := NewProgramAPI(config.Paths{}, nil, nil, nil, nil)
	dir := t.TempDir()
	target := filepath.Join(dir, "sample.sql")

	got, err := api.SaveTextFile(target, "ignored.sql", "SELECT 1 FROM DUAL;\n", false)
	if err != nil {
		t.Fatalf("SaveTextFile returned error: %v", err)
	}
	if got != target {
		t.Fatalf("got path %q, want %q", got, target)
	}
	raw, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("read saved file: %v", err)
	}
	if string(raw) != "SELECT 1 FROM DUAL;\n" {
		t.Fatalf("unexpected file content: %q", string(raw))
	}

	missingParent := filepath.Join(dir, "no-such-dir", "out.sql")
	if _, err := api.SaveTextFile(missingParent, "out.sql", "SELECT 1;", false); err == nil {
		t.Fatalf("expected error for missing parent directory")
	}
}

func TestOpenFileByPathRouting(t *testing.T) {
	api := NewProgramAPI(config.Paths{}, nil, nil, nil, nil)
	dir := t.TempDir()

	cases := []struct {
		name     string
		content  string
		wantKind string
	}{
		{"query.sql", "SELECT * FROM DUAL;", "sql"},
		{"check.tst", "BEGIN NULL; END;", "test"},
		{"pkg_demo.pck", "CREATE OR REPLACE PACKAGE pkg_demo AS END pkg_demo;", "program"},
	}

	for _, tc := range cases {
		p := filepath.Join(dir, tc.name)
		if err := os.WriteFile(p, []byte(tc.content), 0o644); err != nil {
			t.Fatalf("write %s: %v", tc.name, err)
		}
		res, err := api.OpenFileByPath(p)
		if err != nil {
			t.Fatalf("OpenFileByPath(%s) error: %v", tc.name, err)
		}
		if res.Kind != tc.wantKind {
			t.Fatalf("OpenFileByPath(%s) kind=%q, want %q", tc.name, res.Kind, tc.wantKind)
		}
		if res.FilePath != p || res.Name != tc.name {
			t.Fatalf("OpenFileByPath(%s) metadata mismatch: %+v", tc.name, res)
		}
		if tc.wantKind == "program" && res.Program == nil {
			t.Fatalf("OpenFileByPath(%s) expected Program payload", tc.name)
		}
	}
}

func TestSanitizeDefaultFilename(t *testing.T) {
	cases := []struct {
		name        string
		fallbackExt string
		want        string
	}{
		{"", ".sql", "untitled.sql"},
		{"  ... ", ".sql", "untitled.sql"},
		{"a<b>c:d\"e/f\\g|h?i*j", ".sql", "a_b_c_d_e_f_g_h_i_j.sql"},
		{"my_script.tst", ".sql", "my_script.tst"},
		{"my_script", "tst", "my_script.tst"},
		{"bad\x01name", ".sql", "bad_name.sql"},
	}
	for _, tc := range cases {
		got := sanitizeDefaultFilename(tc.name, tc.fallbackExt)
		if got != tc.want {
			t.Fatalf("sanitizeDefaultFilename(%q, %q) = %q, want %q", tc.name, tc.fallbackExt, got, tc.want)
		}
	}
}

func TestSaveDialogDir(t *testing.T) {
	api := NewProgramAPI(config.Paths{}, nil, nil, nil, nil)
	dir := t.TempDir()
	existing := filepath.Join(dir, "existing.sql")
	if got := api.saveDialogDir(existing); got != dir {
		t.Fatalf("saveDialogDir(%q) = %q, want %q", existing, got, dir)
	}
	missing := filepath.Join(dir, "gone", "x.sql")
	if got := api.saveDialogDir(missing); got != "" {
		t.Fatalf("saveDialogDir(%q) = %q, want empty fallback", missing, got)
	}
}

func encodeUTF16(s string, le bool) []byte {
	u16 := utf16.Encode([]rune(s))
	var bom [2]byte
	if le {
		bom = [2]byte{0xFF, 0xFE}
	} else {
		bom = [2]byte{0xFE, 0xFF}
	}
	out := make([]byte, 2+len(u16)*2)
	copy(out, bom[:])
	for i, code := range u16 {
		if le {
			binary.LittleEndian.PutUint16(out[2+i*2:], code)
		} else {
			binary.BigEndian.PutUint16(out[2+i*2:], code)
		}
	}
	return out
}

func TestOpenFileByPathBOMDecoding(t *testing.T) {
	api := NewProgramAPI(config.Paths{}, nil, nil, nil, nil)
	dir := t.TempDir()
	want := "SELECT 'héllo' FROM DUAL;\n"

	cases := []struct {
		name string
		raw  []byte
	}{
		{"utf8_bom.sql", append([]byte{0xEF, 0xBB, 0xBF}, []byte(want)...)},
		{"utf16_le.sql", encodeUTF16(want, true)},
		{"utf16_be.sql", encodeUTF16(want, false)},
	}
	for _, tc := range cases {
		p := filepath.Join(dir, tc.name)
		if err := os.WriteFile(p, tc.raw, 0o644); err != nil {
			t.Fatalf("write %s: %v", tc.name, err)
		}
		res, err := api.OpenFileByPath(p)
		if err != nil {
			t.Fatalf("OpenFileByPath(%s) error: %v", tc.name, err)
		}
		if res.Text != want {
			t.Fatalf("OpenFileByPath(%s) text=%q, want %q", tc.name, res.Text, want)
		}
	}
}

func TestStartupFilesQueue(t *testing.T) {
	api := NewProgramAPI(config.Paths{}, nil, nil, nil, nil)
	api.SetStartupFiles([]string{"  ", `D:\scripts\a.sql`, `D:\scripts\b.sql`})

	first := api.TakeStartupFiles()
	if len(first) != 2 || first[0] != `D:\scripts\a.sql` || first[1] != `D:\scripts\b.sql` {
		t.Fatalf("unexpected first TakeStartupFiles: %#v", first)
	}
	second := api.TakeStartupFiles()
	if second == nil || len(second) != 0 {
		t.Fatalf("expected non-nil empty second TakeStartupFiles, got %#v", second)
	}
	b, err := json.Marshal(second)
	if err != nil || string(b) != "[]" {
		t.Fatalf("expected JSON \"[]\" for empty TakeStartupFiles, got %q (err=%v)", string(b), err)
	}
}
