package main

import (
	"context"
	"database/sql"
	"errors"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"azursql/internal/oracle"
	"azursql/internal/oracle/tns"

	go_ora "github.com/sijms/go-ora/v2"
)

func parseCredsFile(path string) (string, string, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", "", err
	}
	raw := strings.TrimSpace(string(b))
	if raw == "" {
		return "", "", errors.New("empty creds file")
	}
	if strings.Contains(raw, "\n") {
		lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
		u := strings.TrimSpace(lines[0])
		p := strings.TrimSpace(lines[1])
		return u, p, nil
	}
	for _, sep := range []string{"/", ":"} {
		if idx := strings.Index(raw, sep); idx > 0 {
			return strings.TrimSpace(raw[:idx]), strings.TrimSpace(raw[idx+1:]), nil
		}
	}
	return "", "", errors.New("unsupported creds file format (expected user/pass, user:pass, or 2 lines)")
}

func runCheck(name string, fn func() (string, error)) bool {
	t0 := time.Now()
	detail, err := fn()
	dur := time.Since(t0).Round(time.Millisecond)
	if err != nil {
		fmt.Printf("[FAIL] %-22s (%s): %v\n", name, dur, err)
		return false
	}
	fmt.Printf("[PASS] %-22s (%s): %s\n", name, dur, detail)
	return true
}

func main() {
	tnsPath := flag.String("tns", "tnsnames.ora", "Path to tnsnames.ora")
	alias := flag.String("alias", "", "TNS alias (defaults to first entry)")
	credsFile := flag.String("creds-file", "", "Credentials file (user/pass or user:pass or 2 lines)")
	user := flag.String("user", "", "Oracle username")
	pass := flag.String("pass", "", "Oracle password")
	timeout := flag.Duration("timeout", 15*time.Second, "Per-check timeout")
	flag.Parse()

	u, p := *user, *pass
	if *credsFile != "" {
		var err error
		u, p, err = parseCredsFile(*credsFile)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error reading creds-file: %v\n", err)
			os.Exit(2)
		}
	}
	if u == "" {
		fmt.Fprintln(os.Stderr, "Username is required (-user or -creds-file)")
		os.Exit(2)
	}

	entries, err := tns.ParseFile(*tnsPath)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error parsing %s: %v\n", *tnsPath, err)
		os.Exit(2)
	}
	if len(entries) == 0 {
		fmt.Fprintf(os.Stderr, "No TNS entries found in %s\n", *tnsPath)
		os.Exit(2)
	}

	selected := entries[0]
	if *alias != "" {
		found := false
		for _, e := range entries {
			if strings.EqualFold(e.Alias, *alias) {
				selected = e
				found = true
				break
			}
		}
		if !found {
			fmt.Fprintf(os.Stderr, "Alias %q not found in %s\n", *alias, *tnsPath)
			os.Exit(2)
		}
	}

	fmt.Printf("AzurSQL Oracle Smoke Test -> user=%s alias=%s host=%s:%s service=%s sid=%s\n",
		u, selected.Alias, selected.Host, selected.Port, selected.ServiceName, selected.SID)

	drv := oracle.NewGoOraDriver()
	ctx, cancel := context.WithTimeout(context.Background(), *timeout)
	defer cancel()

	var sess oracle.RawSession
	allOK := true

	allOK = runCheck("1. Connect & DUAL", func() (string, error) {
		var openErr error
		sess, openErr = drv.Open(ctx, oracle.ConnConfig{
			ConnType:       "tns",
			TNSDescriptor:  selected.RawDescriptor,
			TNSAlias:       selected.Alias,
			Username:       u,
			Password:       p,
			ConnectAs:      "NORMAL",
			TimeoutSeconds: int(timeout.Seconds()),
		})
		if openErr != nil {
			return "", openErr
		}
		rows, err := sess.QueryContext(ctx, `SELECT USER, SYS_CONTEXT('USERENV','DB_NAME'), SYS_CONTEXT('USERENV','SID'), TO_CHAR(SYSDATE,'YYYY-MM-DD HH24:MI:SS') FROM DUAL`)
		if err != nil {
			return "", err
		}
		defer rows.Close()
		if !rows.Next() {
			return "", errors.New("DUAL returned no rows")
		}
		var dbUser, dbName, sid, dt string
		if err := rows.Scan(&dbUser, &dbName, &sid, &dt); err != nil {
			return "", err
		}
		return fmt.Sprintf("user=%s db=%s sid=%s sysdate=%s", dbUser, dbName, sid, dt), nil
	}) && allOK

	if sess == nil {
		os.Exit(1)
	}
	defer sess.Close()

	allOK = runCheck("2. UTF-8 Vietnamese", func() (string, error) {
		rows, err := sess.QueryContext(ctx, `SELECT 'Tiếng Việt AzurSQL' FROM DUAL`)
		if err != nil {
			return "", err
		}
		defer rows.Close()
		if !rows.Next() {
			return "", errors.New("no row")
		}
		var s string
		if err := rows.Scan(&s); err != nil {
			return "", err
		}
		return s, nil
	}) && allOK

	allOK = runCheck("3. DBMS_OUTPUT", func() (string, error) {
		if _, err := sess.ExecContext(ctx, `BEGIN DBMS_OUTPUT.ENABLE(NULL); DBMS_OUTPUT.PUT_LINE('AZURSQL_DBMS_OK'); END;`); err != nil {
			return "", err
		}
		var line string
		var status int64
		if _, err := sess.ExecContext(ctx, `BEGIN DBMS_OUTPUT.GET_LINE(:1, :2); END;`,
			go_ora.Out{Dest: &line, Size: 32767}, go_ora.Out{Dest: &status}); err != nil {
			return "", err
		}
		if status != 0 || line != "AZURSQL_DBMS_OK" {
			return "", fmt.Errorf("unexpected dbms_output line=%q status=%d", line, status)
		}
		return fmt.Sprintf("line=%q status=%d", line, status), nil
	}) && allOK

	allOK = runCheck("4. SYS_REFCURSOR", func() (string, error) {
		var cur go_ora.RefCursor
		if _, err := sess.ExecContext(ctx, `BEGIN OPEN :1 FOR SELECT 101 AS ID, 'OK' AS VAL FROM DUAL; END;`,
			sql.Out{Dest: &cur}); err != nil {
			return "", err
		}
		defer cur.Close()
		rows, err := cur.Query()
		if err != nil {
			return "", err
		}
		defer rows.Close()
		var id int
		var val string
		if rows.Next_() {
			if err := rows.Scan(&id, &val); err != nil {
				return "", err
			}
		}
		if id != 101 || val != "OK" {
			return "", fmt.Errorf("unexpected cursor row id=%d val=%q", id, val)
		}
		return fmt.Sprintf("row=(%d, %s)", id, val), nil
	}) && allOK

	allOK = runCheck("5. ROWID", func() (string, error) {
		rows, err := sess.QueryContext(ctx, `SELECT ROWIDTOCHAR(ROWID) FROM DUAL`)
		if err != nil {
			return "", err
		}
		defer rows.Close()
		if !rows.Next() {
			return "", errors.New("no row")
		}
		var rid string
		if err := rows.Scan(&rid); err != nil {
			return "", err
		}
		return "rowid=" + rid, nil
	}) && allOK

	allOK = runCheck("6. Context Cancel", func() (string, error) {
		cctx, ccancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
		defer ccancel()
		var cnt int64
		rows, err := sess.QueryContext(cctx, `SELECT COUNT(*) FROM (SELECT LEVEL n FROM DUAL CONNECT BY LEVEL <= 25000000)`)
		if err == nil {
			defer rows.Close()
			if rows.Next() {
				err = rows.Scan(&cnt)
			}
			if err == nil {
				err = rows.Err()
			}
		}
		if err == nil {
			return "", errors.New("expected canceled context error")
		}
		return "canceled cleanly (" + err.Error() + ")", nil
	}) && allOK

	if !allOK {
		os.Exit(1)
	}
	fmt.Println("ALL 6 LIVE ORACLE CHECKS PASSED!")
}
