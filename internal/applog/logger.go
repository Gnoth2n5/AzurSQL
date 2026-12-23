package applog

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime/debug"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	defaultMaxFileBytes = 10 * 1024 * 1024 // 10 MB
	defaultMaxFiles     = 14
	maxLineChars        = 4000
)

var (
	reOracleDSNPass = regexp.MustCompile(`(?i)(oracle://[^:/@\s]+:)([^@\s]+)(@)`)
	reKVSecret      = regexp.MustCompile(`(?i)((?:password|passwd|pwd|secret)\s*[:=]\s*)([^\s,;'"&]+)`)
	globalLogger    atomic.Pointer[Logger]
)

// Logger writes rotated, sanitized diagnostic lines to daily .txt files.
type Logger struct {
	mu       sync.Mutex
	dir      string
	curDate  string
	curPath  string
	file     *os.File
	size     int64
	maxBytes int64
	maxFiles int
}

// New creates a file logger writing azursql-YYYY-MM-DD.txt under dir.
func New(dir string) (*Logger, error) {
	if strings.TrimSpace(dir) == "" {
		return nil, fmt.Errorf("log dir is required")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	l := &Logger{
		dir:      dir,
		maxBytes: defaultMaxFileBytes,
		maxFiles: defaultMaxFiles,
	}
	if err := l.ensureFileLocked(time.Now()); err != nil {
		return nil, err
	}
	l.pruneOldFilesLocked()
	return l, nil
}

// Init initializes the process-wide diagnostic logger.
func Init(dir string) (*Logger, error) {
	l, err := New(dir)
	if err != nil {
		return nil, err
	}
	if prev := globalLogger.Swap(l); prev != nil {
		_ = prev.Close()
	}
	return l, nil
}

// Close closes the global logger if initialized.
func Close() {
	if l := globalLogger.Swap(nil); l != nil {
		_ = l.Close()
	}
}

// CurrentFilePath returns the active log file path or empty string.
func CurrentFilePath() string {
	if l := globalLogger.Load(); l != nil {
		return l.CurrentFilePath()
	}
	return ""
}

// LogDir returns the configured log directory or empty string.
func LogDir() string {
	if l := globalLogger.Load(); l != nil {
		return l.Dir()
	}
	return ""
}

// Info logs an informational entry to the global logger if initialized.
func Info(category, format string, args ...any) {
	if l := globalLogger.Load(); l != nil {
		l.WriteEntry("INFO", category, fmt.Sprintf(format, args...))
	}
}

// Warn logs a warning entry to the global logger if initialized.
func Warn(category, format string, args ...any) {
	if l := globalLogger.Load(); l != nil {
		l.WriteEntry("WARN", category, fmt.Sprintf(format, args...))
	}
}

// Error logs an error entry to the global logger if initialized.
func Error(category, format string, args ...any) {
	if l := globalLogger.Load(); l != nil {
		l.WriteEntry("ERROR", category, fmt.Sprintf(format, args...))
	}
}

// LogClient records a frontend event/error forwarded from WebView2.
func LogClient(level, source, message, detail string) {
	l := globalLogger.Load()
	if l == nil {
		return
	}
	lvl := strings.ToUpper(strings.TrimSpace(level))
	switch lvl {
	case "INFO", "WARN", "ERROR", "FATAL":
	default:
		lvl = "ERROR"
	}
	src := strings.ToUpper(strings.TrimSpace(source))
	if src == "" {
		src = "CLIENT"
	}
	body := strings.TrimSpace(message)
	if d := strings.TrimSpace(detail); d != "" {
		if body != "" {
			body += " | " + d
		} else {
			body = d
		}
	}
	if body == "" {
		return
	}
	l.WriteEntry(lvl, "UI:"+src, body)
}

// LogPanic records a recovered panic and stack trace to the global logger.
func LogPanic(source string, r any) {
	if r == nil {
		return
	}
	if l := globalLogger.Load(); l != nil {
		cat := "PANIC"
		if s := strings.TrimSpace(source); s != "" {
			cat = "PANIC:" + strings.ToUpper(s)
		}
		l.WriteEntry("FATAL", cat, fmt.Sprintf("%v | stack=%s", r, string(debug.Stack())))
	}
}

// Sanitize removes credentials, collapses line breaks to keep 1 entry per line, and caps line length.
func Sanitize(s string) string {
	s = reOracleDSNPass.ReplaceAllString(s, "${1}***${3}")
	s = reKVSecret.ReplaceAllString(s, "${1}***")
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	s = strings.ReplaceAll(s, "\n", " | ")
	s = strings.TrimSpace(s)
	if len(s) > maxLineChars {
		s = s[:maxLineChars] + "...(truncated)"
	}
	return s
}

// TruncateSQL normalizes SQL whitespace and truncates for concise log lines.
func TruncateSQL(sqlText string, maxLen int) string {
	if maxLen <= 0 {
		maxLen = 240
	}
	cleaned := strings.Join(strings.Fields(sqlText), " ")
	if len(cleaned) > maxLen {
		return cleaned[:maxLen] + "..."
	}
	return cleaned
}

func (l *Logger) ensureFileLocked(now time.Time) error {
	dateStr := now.Format("2006-01-02")
	if l.file != nil && l.curDate == dateStr && l.size < l.maxBytes {
		return nil
	}
	if l.file != nil {
		_ = l.file.Sync()
		_ = l.file.Close()
		l.file = nil
		// Size-based rotation within the same day
		if l.curDate == dateStr && l.size >= l.maxBytes {
			rotated := filepath.Join(l.dir, fmt.Sprintf("azursql-%s.%s.txt", dateStr, now.Format("150405.000")))
			_ = os.Rename(l.curPath, rotated)
		}
	}

	target := filepath.Join(l.dir, fmt.Sprintf("azursql-%s.txt", dateStr))
	f, err := os.OpenFile(target, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	var sz int64
	if info, err := f.Stat(); err == nil {
		sz = info.Size()
	}
	l.curDate = dateStr
	l.curPath = target
	l.file = f
	l.size = sz
	l.pruneOldFilesLocked()
	return nil
}

func (l *Logger) pruneOldFilesLocked() {
	if l.maxFiles <= 0 {
		return
	}
	entries, err := os.ReadDir(l.dir)
	if err != nil {
		return
	}
	var logNames []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if strings.HasPrefix(name, "azursql-") && strings.HasSuffix(name, ".txt") {
			logNames = append(logNames, name)
		}
	}
	if len(logNames) <= l.maxFiles {
		return
	}
	slices.Sort(logNames)
	excess := len(logNames) - l.maxFiles
	for i := 0; i < excess; i++ {
		if logNames[i] == filepath.Base(l.curPath) {
			continue
		}
		_ = os.Remove(filepath.Join(l.dir, logNames[i]))
	}
}

// WriteEntry writes a formatted, sanitized single-line entry and flushes immediately.
func (l *Logger) WriteEntry(level, category, msg string) {
	now := time.Now()
	lvl := strings.ToUpper(strings.TrimSpace(level))
	if lvl == "" {
		lvl = "INFO"
	}
	cat := strings.ToUpper(strings.TrimSpace(category))
	if cat == "" {
		cat = "APP"
	}
	clean := Sanitize(msg)
	line := fmt.Sprintf("%s [%s] [%s] %s\n", now.Format("2006-01-02 15:04:05.000"), lvl, cat, clean)

	l.mu.Lock()
	defer l.mu.Unlock()
	if err := l.ensureFileLocked(now); err != nil {
		return
	}
	n, err := l.file.WriteString(line)
	if err == nil {
		l.size += int64(n)
		_ = l.file.Sync()
	}
}

// Write implements io.Writer for Go standard library log mirroring.
func (l *Logger) Write(p []byte) (int, error) {
	msg := strings.TrimSpace(string(p))
	if msg != "" {
		l.WriteEntry("INFO", "STDLOG", msg)
	}
	return len(p), nil
}

func (l *Logger) CurrentFilePath() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.curPath
}

func (l *Logger) Dir() string {
	return l.dir
}

func (l *Logger) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file == nil {
		return nil
	}
	_ = l.file.Sync()
	err := l.file.Close()
	l.file = nil
	return err
}
