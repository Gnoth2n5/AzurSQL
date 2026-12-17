package oracle

import (
	"context"
	"database/sql"
	"strings"
)

// ConnConfig defines the driver-agnostic Oracle connection parameters.
type ConnConfig struct {
	ConnType       string // tns | direct
	TNSDescriptor  string
	TNSAlias       string
	Host           string
	Port           int
	ServiceName    string
	SID            string
	Username       string
	Password       string
	ConnectAs      string // NORMAL | SYSDBA | SYSOPER
	TimeoutSeconds int
}

// RawSession represents a single physical Oracle database connection pinned to one session.
type RawSession interface {
	Ping(ctx context.Context) error
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	BeginTx(ctx context.Context) error
	Commit() error
	Rollback() error
	InTx() bool
	SessionID(ctx context.Context) (string, error)
	Close() error
}

// Driver abstracts the underlying Oracle driver (default go-ora/v2).
type Driver interface {
	Open(ctx context.Context, cfg ConnConfig) (RawSession, error)
}

// EventEmitter decouples backend state notifications from the Wails UI runtime.
type EventEmitter interface {
	Emit(eventName string, data ...any)
}

// NoopEmitter is a safe default emitter for CLI tools and unit tests.
type NoopEmitter struct{}

func (NoopEmitter) Emit(string, ...any) {}

// IsDisconnectError reports whether an error indicates a dropped or broken Oracle session
// that must be handled gracefully (mark disconnected + prompt reconnect) without crashing.
func IsDisconnectError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToUpper(err.Error())
	markers := []string{
		"ORA-03113", // end-of-file on communication channel
		"ORA-03114", // not connected to ORACLE
		"ORA-03135", // connection lost contact
		"ORA-01012", // not logged on
		"ORA-02396", // exceeded maximum idle time
		"ORA-12571", // TNS:packet writer failure
		"ORA-12170", // TNS:Connect timeout occurred
		"EOF",
		"BROKEN PIPE",
		"CONNECTION RESET",
		"CLOSED NETWORK CONNECTION",
		"DRIVER: BAD CONNECTION",
	}
	for _, m := range markers {
		if strings.Contains(msg, m) {
			return true
		}
	}
	return false
}
