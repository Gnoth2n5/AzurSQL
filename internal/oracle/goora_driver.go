package oracle

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"

	go_ora "github.com/sijms/go-ora/v2"
)

// GoOraDriver implements Driver using the pure-Go Oracle Thin driver (go-ora/v2).
type GoOraDriver struct{}

func NewGoOraDriver() *GoOraDriver {
	return &GoOraDriver{}
}

// BuildConnString builds the go-ora DSN from either a raw TNS descriptor block or Direct host/port/service/sid.
func BuildConnString(cfg ConnConfig) (string, error) {
	if strings.TrimSpace(cfg.Username) == "" {
		return "", errors.New("username is required")
	}

	opts := make(map[string]string)
	if cfg.TimeoutSeconds > 0 {
		// In go-ora/v2, "TIMEOUT" is socket read timeout (kills slow queries);
		// "CONNECTION TIMEOUT" applies only to dialing/connecting.
		opts["CONNECTION TIMEOUT"] = strconv.Itoa(cfg.TimeoutSeconds)
	}
	switch strings.ToUpper(strings.TrimSpace(cfg.ConnectAs)) {
	case "SYSDBA":
		opts["DBA PRIVILEGE"] = "SYSDBA"
	case "SYSOPER":
		opts["DBA PRIVILEGE"] = "SYSOPER"
	}

	if strings.ToLower(strings.TrimSpace(cfg.ConnType)) == "tns" && strings.TrimSpace(cfg.TNSDescriptor) != "" {
		return go_ora.BuildJDBC(cfg.Username, cfg.Password, strings.TrimSpace(cfg.TNSDescriptor), opts), nil
	}

	host := strings.TrimSpace(cfg.Host)
	if host == "" {
		return "", errors.New("host or TNS descriptor is required")
	}
	port := cfg.Port
	if port <= 0 {
		port = 1521
	}
	if strings.TrimSpace(cfg.SID) != "" && strings.TrimSpace(cfg.ServiceName) == "" {
		opts["SID"] = strings.TrimSpace(cfg.SID)
		return go_ora.BuildUrl(host, port, "", cfg.Username, cfg.Password, opts), nil
	}
	service := strings.TrimSpace(cfg.ServiceName)
	if service == "" {
		return "", errors.New("service name or SID is required")
	}
	return go_ora.BuildUrl(host, port, service, cfg.Username, cfg.Password, opts), nil
}

func (d *GoOraDriver) Open(ctx context.Context, cfg ConnConfig) (RawSession, error) {
	dsn, err := BuildConnString(cfg)
	if err != nil {
		return nil, err
	}

	db, err := sql.Open("oracle", dsn)
	if err != nil {
		return nil, fmt.Errorf("sql.Open oracle: %w", err)
	}
	// Pin exactly 1 physical connection per RawSession to preserve Oracle session state
	// (uncommitted tx, temporary tables, DBMS_OUTPUT buffer, package variables).
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)

	conn, err := db.Conn(ctx)
	if err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("oracle connect: %w", err)
	}
	if err := conn.PingContext(ctx); err != nil {
		_ = conn.Close()
		_ = db.Close()
		return nil, fmt.Errorf("oracle ping: %w", err)
	}

	return &goOraSession{db: db, conn: conn}, nil
}

type goOraSession struct {
	mu   sync.Mutex
	db   *sql.DB
	conn *sql.Conn
	tx   *sql.Tx
}

func (s *goOraSession) Ping(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.conn == nil {
		return errors.New("ORA-03114: session closed")
	}
	return s.conn.PingContext(ctx)
}

func (s *goOraSession) BeginTx(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.conn == nil {
		return errors.New("ORA-03114: session closed")
	}
	if s.tx != nil {
		return nil
	}
	tx, err := s.conn.BeginTx(context.Background(), nil)
	if err != nil {
		return err
	}
	s.tx = tx
	return nil
}

func (s *goOraSession) Commit() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.tx == nil {
		return nil
	}
	err := s.tx.Commit()
	s.tx = nil
	return err
}

func (s *goOraSession) Rollback() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.tx == nil {
		return nil
	}
	err := s.tx.Rollback()
	s.tx = nil
	return err
}

func (s *goOraSession) InTx() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.tx != nil
}

func (s *goOraSession) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	s.mu.Lock()
	tx := s.tx
	conn := s.conn
	s.mu.Unlock()

	if tx != nil {
		return tx.ExecContext(ctx, query, args...)
	}
	if conn == nil {
		return nil, errors.New("ORA-03114: session closed")
	}
	return conn.ExecContext(ctx, query, args...)
}

func (s *goOraSession) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	s.mu.Lock()
	tx := s.tx
	conn := s.conn
	s.mu.Unlock()

	if tx != nil {
		return tx.QueryContext(ctx, query, args...)
	}
	if conn == nil {
		return nil, errors.New("ORA-03114: session closed")
	}
	return conn.QueryContext(ctx, query, args...)
}

func (s *goOraSession) SessionID(ctx context.Context) (string, error) {
	rows, err := s.QueryContext(ctx, `SELECT SYS_CONTEXT('USERENV', 'SID') FROM DUAL`)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	if rows.Next() {
		var sid string
		if err := rows.Scan(&sid); err != nil {
			return "", err
		}
		return sid, nil
	}
	return "", rows.Err()
}

func (s *goOraSession) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.tx != nil {
		_ = s.tx.Rollback()
		s.tx = nil
	}
	var err1, err2 error
	if s.conn != nil {
		err1 = s.conn.Close()
		s.conn = nil
	}
	if s.db != nil {
		err2 = s.db.Close()
		s.db = nil
	}
	if err1 != nil {
		return err1
	}
	return err2
}
