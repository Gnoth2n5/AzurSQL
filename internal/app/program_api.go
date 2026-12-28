package app

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf16"

	"azursql/internal/applog"
	"azursql/internal/config"
	"azursql/internal/oracle"
	"azursql/internal/services"
	"azursql/internal/storage"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

type LocalTextFile struct {
	FilePath string `json:"filePath"`
	Name     string `json:"name"`
	Content  string `json:"content"`
}

type OpenedFileResult struct {
	Kind     string                  `json:"kind"` // sql | program | test
	FilePath string                  `json:"filePath"`
	Name     string                  `json:"name"`
	Text     string                  `json:"text"`
	Program  *services.ProgramSource `json:"program,omitempty"`
}

// ProgramAPI exposes PL/SQL Program Editor, ALL_ERRORS compiler, Invalid Objects batch tool,
// cross-environment Diff loading, local .pck/.prc/.fnc file I/O, and Code Assistant metadata.
type ProgramAPI struct {
	ctx          context.Context
	paths        config.Paths
	repo         *storage.ConnectionRepo
	driver       oracle.Driver
	program      *services.ProgramService
	metadata     *services.MetadataService
	mu           sync.Mutex
	startupFiles []string
}

func NewProgramAPI(
	paths config.Paths,
	repo *storage.ConnectionRepo,
	driver oracle.Driver,
	program *services.ProgramService,
	metadata *services.MetadataService,
) *ProgramAPI {
	return &ProgramAPI{
		paths:    paths,
		repo:     repo,
		driver:   driver,
		program:  program,
		metadata: metadata,
	}
}

func (a *ProgramAPI) SetContext(ctx context.Context) {
	a.ctx = ctx
}

// SetStartupFiles stores validated file paths passed via CLI arguments on launch.
func (a *ProgramAPI) SetStartupFiles(paths []string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.startupFiles = nil
	for _, p := range paths {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			a.startupFiles = append(a.startupFiles, trimmed)
		}
	}
}

// TakeStartupFiles atomically returns and clears queued CLI startup file paths.
func (a *ProgramAPI) TakeStartupFiles() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if len(a.startupFiles) == 0 {
		return []string{}
	}
	out := a.startupFiles
	a.startupFiles = nil
	return out
}

func decodeTextFileBytes(raw []byte) string {
	// UTF-8 BOM
	if len(raw) >= 3 && bytes.Equal(raw[:3], []byte{0xEF, 0xBB, 0xBF}) {
		return string(raw[3:])
	}
	// UTF-16 LE BOM
	if len(raw) >= 2 && raw[0] == 0xFF && raw[1] == 0xFE {
		data := raw[2:]
		n := len(data) / 2
		u16 := make([]uint16, n)
		for i := 0; i < n; i++ {
			u16[i] = binary.LittleEndian.Uint16(data[i*2:])
		}
		return strings.TrimPrefix(string(utf16.Decode(u16)), "\uFEFF")
	}
	// UTF-16 BE BOM
	if len(raw) >= 2 && raw[0] == 0xFE && raw[1] == 0xFF {
		data := raw[2:]
		n := len(data) / 2
		u16 := make([]uint16, n)
		for i := 0; i < n; i++ {
			u16[i] = binary.BigEndian.Uint16(data[i*2:])
		}
		return strings.TrimPrefix(string(utf16.Decode(u16)), "\uFEFF")
	}
	return string(raw)
}

func (a *ProgramAPI) bgCtx() context.Context {
	if a.ctx != nil {
		return a.ctx
	}
	return context.Background()
}

func (a *ProgramAPI) LoadProgramSource(tabID, owner, objectType, objectName string) (services.ProgramSource, error) {
	res, err := a.program.LoadProgramSource(a.bgCtx(), tabID, owner, objectType, objectName)
	if err != nil {
		applog.Error("PROGRAM", "LoadProgramSource failed tab=%s obj=%s.%s (%s) err=%v", tabID, owner, objectName, objectType, err)
	}
	return res, err
}

func (a *ProgramAPI) CompileProgram(tabID string, req services.CompileRequest) (services.CompileResult, error) {
	res, err := a.program.CompileProgram(a.bgCtx(), tabID, req)
	if err != nil {
		applog.Error("PROGRAM", "CompileProgram failed tab=%s obj=%s.%s err=%v", tabID, req.Owner, req.ObjectName, err)
	}
	return res, err
}

func (a *ProgramAPI) ListInvalidObjects(tabID, ownerScope string) ([]services.InvalidObject, error) {
	return a.program.ListInvalidObjects(a.bgCtx(), tabID, ownerScope)
}

func (a *ProgramAPI) CompileInvalidObjects(tabID string, items []services.InvalidObject) ([]services.InvalidCompileOutcome, error) {
	return a.program.CompileInvalidObjects(a.bgCtx(), tabID, items)
}

func (a *ProgramAPI) CancelInvalidCompile(tabID string) {
	a.program.CancelInvalidCompile(tabID)
}

func (a *ProgramAPI) defaultSqlDirectory() string {
	if a.repo == nil {
		return ""
	}
	st, err := a.repo.GetSettings()
	if err != nil {
		return ""
	}
	dir := strings.TrimSpace(st.DefaultSqlDir)
	if dir == "" {
		return ""
	}
	if info, statErr := os.Stat(dir); statErr == nil && info.IsDir() {
		return dir
	}
	return ""
}

func (a *ProgramAPI) saveDialogDir(existingPath string) string {
	p := strings.TrimSpace(existingPath)
	if p != "" {
		dir := filepath.Dir(p)
		if info, statErr := os.Stat(dir); statErr == nil && info.IsDir() {
			return dir
		}
	}
	return a.defaultSqlDirectory()
}

func sanitizeDefaultFilename(name, fallbackExt string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(name) {
		switch r {
		case '<', '>', ':', '"', '/', '\\', '|', '?', '*':
			b.WriteByte('_')
		default:
			if r < 0x20 {
				b.WriteByte('_')
			} else {
				b.WriteRune(r)
			}
		}
	}
	clean := strings.TrimRight(b.String(), ". ")
	if clean == "" {
		clean = "untitled"
	}
	ext := strings.TrimSpace(fallbackExt)
	if ext != "" && !strings.HasPrefix(ext, ".") {
		ext = "." + ext
	}
	if ext != "" && filepath.Ext(clean) == "" {
		clean += ext
	}
	return clean
}

// OpenFile opens a native file dialog for SQL, PL/SQL program, and Test scripts and routes via OpenFileByPath.
func (a *ProgramAPI) OpenFile() (OpenedFileResult, error) {
	if a.ctx == nil {
		return OpenedFileResult{}, fmt.Errorf("wails context unavailable")
	}
	path, err := runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{
		Title:            "Open SQL / PL/SQL File",
		DefaultDirectory: a.defaultSqlDirectory(),
		Filters: []runtime.FileFilter{
			{DisplayName: "SQL & PL/SQL Files (*.sql, *.pck, *.spc, *.bdy, *.prc, *.fnc, *.trg, *.vw, *.tst)", Pattern: "*.sql;*.pck;*.spc;*.bdy;*.prc;*.fnc;*.trg;*.vw;*.tst"},
			{DisplayName: "All Files (*.*)", Pattern: "*.*"},
		},
	})
	if err != nil {
		return OpenedFileResult{}, err
	}
	if strings.TrimSpace(path) == "" {
		return OpenedFileResult{}, nil
	}
	return a.OpenFileByPath(path)
}

// OpenFileByPath loads a local .sql, .tst, or PL/SQL program file by path (used by OpenFile, Recent Files & Drag-and-Drop).
func (a *ProgramAPI) OpenFileByPath(filePath string) (OpenedFileResult, error) {
	p := strings.TrimSpace(filePath)
	if p == "" {
		return OpenedFileResult{}, fmt.Errorf("filePath is required")
	}
	info, err := os.Stat(p)
	if err != nil {
		return OpenedFileResult{}, err
	}
	if info.Size() > 20*1024*1024 {
		return OpenedFileResult{}, fmt.Errorf("file too large (%d MB > 20 MB limit)", info.Size()/(1024*1024))
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		return OpenedFileResult{}, err
	}
	content := decodeTextFileBytes(raw)
	ext := strings.ToLower(filepath.Ext(p))
	switch ext {
	case ".pck", ".spc", ".bdy", ".prc", ".fnc", ".trg", ".vw":
		ps := services.ParseProgramFile(p, content)
		return OpenedFileResult{
			Kind:     "program",
			FilePath: p,
			Name:     filepath.Base(p),
			Program:  &ps,
		}, nil
	case ".tst":
		return OpenedFileResult{
			Kind:     "test",
			FilePath: p,
			Name:     filepath.Base(p),
			Text:     content,
		}, nil
	default:
		return OpenedFileResult{
			Kind:     "sql",
			FilePath: p,
			Name:     filepath.Base(p),
			Text:     content,
		}, nil
	}
}

func (a *ProgramAPI) OpenTextFile() (LocalTextFile, error) {
	if a.ctx == nil {
		return LocalTextFile{}, fmt.Errorf("wails context unavailable")
	}
	path, err := runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{
		Title:            "Open File for Compare",
		DefaultDirectory: a.defaultSqlDirectory(),
		Filters: []runtime.FileFilter{
			{DisplayName: "SQL & PL/SQL Files (*.pck, *.spc, *.bdy, *.prc, *.fnc, *.trg, *.vw, *.sql, *.txt)", Pattern: "*.pck;*.spc;*.bdy;*.prc;*.fnc;*.trg;*.vw;*.sql;*.txt"},
			{DisplayName: "All Files (*.*)", Pattern: "*.*"},
		},
	})
	if err != nil {
		return LocalTextFile{}, err
	}
	if strings.TrimSpace(path) == "" {
		return LocalTextFile{}, nil
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return LocalTextFile{}, err
	}
	return LocalTextFile{
		FilePath: path,
		Name:     filepath.Base(path),
		Content:  decodeTextFileBytes(raw),
	}, nil
}

func (a *ProgramAPI) SaveProgramFile(src services.ProgramSource, saveAs bool) (string, error) {
	target := strings.TrimSpace(src.FilePath)
	if saveAs || target == "" {
		if a.ctx == nil {
			return "", fmt.Errorf("wails context unavailable")
		}
		defExt := defaultProgramExtension(src.ObjectType, src.HasBody)
		defName := strings.TrimSpace(src.ObjectName)
		if defName == "" {
			defName = "program"
		}
		chosen, err := runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{
			Title:            "Save PL/SQL Program",
			DefaultDirectory: a.saveDialogDir(src.FilePath),
			DefaultFilename:  sanitizeDefaultFilename(defName, defExt),
			Filters: []runtime.FileFilter{
				{DisplayName: "PL/SQL Program (*.pck, *.spc, *.bdy, *.prc, *.fnc, *.trg, *.vw, *.sql)", Pattern: "*.pck;*.spc;*.bdy;*.prc;*.fnc;*.trg;*.vw;*.sql"},
				{DisplayName: "All Files (*.*)", Pattern: "*.*"},
			},
		})
		if err != nil {
			return "", err
		}
		if strings.TrimSpace(chosen) == "" {
			return "", nil
		}
		target = chosen
	}

	content := services.FormatProgramFile(src)
	if err := os.WriteFile(target, []byte(content), 0o644); err != nil {
		applog.Error("FILE", "SaveProgramFile failed path=%s err=%v", target, err)
		return "", err
	}
	return target, nil
}

// SaveTextFile saves a SQL or Test window buffer to disk, prompting via SaveFileDialog when saveAs is true or filePath is empty.
func (a *ProgramAPI) SaveTextFile(filePath, defaultName, content string, saveAs bool) (string, error) {
	target := strings.TrimSpace(filePath)
	if saveAs || target == "" {
		if a.ctx == nil {
			return "", fmt.Errorf("wails context unavailable")
		}
		chosen, err := runtime.SaveFileDialog(a.ctx, runtime.SaveDialogOptions{
			Title:            "Save File",
			DefaultDirectory: a.saveDialogDir(target),
			DefaultFilename:  sanitizeDefaultFilename(defaultName, ".sql"),
			Filters: []runtime.FileFilter{
				{DisplayName: "SQL & Test Files (*.sql, *.tst, *.txt)", Pattern: "*.sql;*.tst;*.txt"},
				{DisplayName: "All Files (*.*)", Pattern: "*.*"},
			},
		})
		if err != nil {
			return "", err
		}
		if strings.TrimSpace(chosen) == "" {
			return "", nil
		}
		target = chosen
	}

	if err := os.WriteFile(target, []byte(content), 0o644); err != nil {
		applog.Error("FILE", "SaveTextFile failed path=%s err=%v", target, err)
		return "", err
	}
	return target, nil
}

func defaultProgramExtension(objType string, hasBody bool) string {
	switch strings.ToUpper(strings.TrimSpace(objType)) {
	case "PACKAGE", "TYPE":
		if hasBody {
			return ".pck"
		}
		return ".spc"
	case "PACKAGE BODY", "TYPE BODY":
		return ".bdy"
	case "PROCEDURE":
		return ".prc"
	case "FUNCTION":
		return ".fnc"
	case "TRIGGER":
		return ".trg"
	case "VIEW":
		return ".vw"
	default:
		return ".sql"
	}
}

// LoadObjectSourceFromProfile opens a short-lived read-only Oracle session against any saved
// connection profile (e.g. QAS or PRD) to fetch an object's source for Diff without touching active tabs.
func (a *ProgramAPI) LoadObjectSourceFromProfile(
	profileID int64,
	passwordOverride, owner, objectType, objectName, section string,
) (string, error) {
	if profileID <= 0 {
		return "", fmt.Errorf("valid profileId is required")
	}
	prof, err := a.repo.GetConnection(profileID)
	if err != nil {
		return "", err
	}
	cfg, _, err := resolveStoredConnConfig(a.paths, a.repo, prof, passwordOverride)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(a.bgCtx(), 20*time.Second)
	defer cancel()

	sess, err := a.driver.Open(ctx, cfg)
	if err != nil {
		return "", err
	}
	defer sess.Close()

	return a.program.LoadProgramFromSession(ctx, sess, owner, objectType, objectName, section)
}

func (a *ProgramAPI) RefreshSchemaMetadata(tabID, profileKey string) (services.SchemaCatalogSummary, error) {
	res, err := a.metadata.RefreshSchemaMetadata(a.bgCtx(), tabID, profileKey)
	if err != nil {
		applog.Error("META", "RefreshSchemaMetadata failed tab=%s profileKey=%s err=%v", tabID, profileKey, err)
	}
	return res, err
}

func (a *ProgramAPI) GetSchemaObjects(tabID, profileKey, prefix string, limit int) ([]services.SchemaObjectHint, error) {
	res, err := a.metadata.GetSchemaObjects(a.bgCtx(), tabID, profileKey, prefix, limit)
	if err != nil {
		applog.Error("META", "GetSchemaObjects failed tab=%s prefix=%q err=%v", tabID, prefix, err)
	}
	return res, err
}

func (a *ProgramAPI) GetTableColumns(tabID, profileKey, owner, tableName string) ([]services.ColumnHint, error) {
	return a.metadata.GetTableColumns(a.bgCtx(), tabID, profileKey, owner, tableName)
}

func (a *ProgramAPI) InvalidateColumnCache(profileKey, owner, tableName string) {
	a.metadata.InvalidateColumnCache(profileKey, owner, tableName)
}

func (a *ProgramAPI) GetPackageMembers(tabID, profileKey, owner, pkgName string) ([]services.PackageMemberHint, error) {
	return a.metadata.GetPackageMembers(a.bgCtx(), tabID, profileKey, owner, pkgName)
}
