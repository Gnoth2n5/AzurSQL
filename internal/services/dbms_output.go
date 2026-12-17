package services

import (
	"context"

	"azursql/internal/oracle"

	go_ora "github.com/sijms/go-ora/v2"
)

// EnableDBMSOutput turns on session-level DBMS_OUTPUT buffering with unlimited size.
func EnableDBMSOutput(ctx context.Context, sess oracle.RawSession) error {
	_, err := sess.ExecContext(ctx, `BEGIN DBMS_OUTPUT.ENABLE(NULL); END;`)
	return err
}

// DrainDBMSOutput reads all pending lines from Oracle's DBMS_OUTPUT buffer on sess.
func DrainDBMSOutput(ctx context.Context, sess oracle.RawSession, maxLines int) ([]string, error) {
	if maxLines <= 0 {
		maxLines = 50000
	}
	lines := make([]string, 0)
	for len(lines) < maxLines {
		var line string
		var status int64
		if _, err := sess.ExecContext(
			ctx,
			`BEGIN DBMS_OUTPUT.GET_LINE(:1, :2); END;`,
			go_ora.Out{Dest: &line, Size: 32767},
			go_ora.Out{Dest: &status},
		); err != nil {
			return lines, err
		}
		if status != 0 {
			break
		}
		lines = append(lines, line)
	}
	return lines, nil
}
