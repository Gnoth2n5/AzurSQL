package services

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"azursql/internal/oracle"
)

type OracleSessionRow struct {
	SID             int64  `json:"sid"`
	Serial          int64  `json:"serial"`
	Username        string `json:"username"`
	OSUser          string `json:"osUser"`
	Machine         string `json:"machine"`
	Program         string `json:"program"`
	Status          string `json:"status"`
	Event           string `json:"event"`
	WaitClass       string `json:"waitClass"`
	SecondsInWait   int64  `json:"secondsInWait"`
	BlockingSession *int64 `json:"blockingSession"`
	SQLID           string `json:"sqlId"`
	SQLText         string `json:"sqlText"`
	LogonTime       string `json:"logonTime"`
}

type OracleLockRow struct {
	SID         int64  `json:"sid"`
	Serial      int64  `json:"serial"`
	Username    string `json:"username"`
	ObjectOwner string `json:"objectOwner"`
	ObjectName  string `json:"objectName"`
	ObjectType  string `json:"objectType"`
	LockedMode  string `json:"lockedMode"`
	OSUser      string `json:"osUser"`
	Machine     string `json:"machine"`
}

type MonitorSessionsResponse struct {
	Sessions          []OracleSessionRow `json:"sessions"`
	PermissionDenied  bool               `json:"permissionDenied"`
	PermissionMessage string             `json:"permissionMessage"`
}

type MonitorLocksResponse struct {
	Locks             []OracleLockRow `json:"locks"`
	PermissionDenied  bool            `json:"permissionDenied"`
	PermissionMessage string          `json:"permissionMessage"`
}

// MonitorService inspects V$SESSION, V$SQLAREA, and V$LOCKED_OBJECT cleanly,
// degrading gracefully with a readable permission notice when accounts lack V$ privileges.
type MonitorService struct {
	sessions *oracle.SessionManager
}

func NewMonitorService(sessions *oracle.SessionManager) *MonitorService {
	return &MonitorService{sessions: sessions}
}

func isVPrivilegeError(err error) bool {
	if err == nil {
		return false
	}
	up := strings.ToUpper(err.Error())
	return strings.Contains(up, "ORA-00942") || strings.Contains(up, "ORA-01031")
}

func (m *MonitorService) ListSessions(
	ctx context.Context,
	tabID, userFilter, machineFilter, statusFilter string,
) (MonitorSessionsResponse, error) {
	if tabID == "" {
		return MonitorSessionsResponse{}, errors.New("tabId is required")
	}
	sess, err := m.sessions.GetSession(tabID)
	if err != nil {
		return MonitorSessionsResponse{}, err
	}

	userUp := strings.ToUpper(strings.TrimSpace(userFilter))
	machUp := strings.ToUpper(strings.TrimSpace(machineFilter))
	statUp := strings.ToUpper(strings.TrimSpace(statusFilter))

	var sb strings.Builder
	sb.WriteString(`
		SELECT s.sid, s.serial#, s.username, s.osuser, s.machine, s.program,
		       s.status, s.event, s.wait_class, NVL(s.seconds_in_wait, 0),
		       s.blocking_session, s.sql_id, q.sql_text,
		       TO_CHAR(s.logon_time, 'YYYY-MM-DD HH24:MI:SS')
		  FROM v$session s
		  LEFT JOIN v$sqlarea q ON q.sql_id = s.sql_id
		 WHERE s.type = 'USER'`)
	args := make([]any, 0, 3)
	idx := 1
	if userUp != "" {
		sb.WriteString(fmt.Sprintf(` AND UPPER(NVL(s.username, '')) LIKE :%d`, idx))
		args = append(args, "%"+userUp+"%")
		idx++
	}
	if machUp != "" {
		sb.WriteString(fmt.Sprintf(` AND UPPER(NVL(s.machine, '')) LIKE :%d`, idx))
		args = append(args, "%"+machUp+"%")
		idx++
	}
	if statUp != "" && statUp != "ALL" {
		sb.WriteString(fmt.Sprintf(` AND UPPER(s.status) = :%d`, idx))
		args = append(args, statUp)
		idx++
	}
	sb.WriteString(` ORDER BY CASE WHEN s.status = 'ACTIVE' THEN 0 ELSE 1 END, s.seconds_in_wait DESC, s.sid ASC`)

	rows, err := sess.QueryContext(ctx, sb.String(), args...)
	if err != nil {
		if isVPrivilegeError(err) {
			return MonitorSessionsResponse{
				Sessions:          []OracleSessionRow{},
				PermissionDenied:  true,
				PermissionMessage: "Account lacks SELECT privilege on V$SESSION / V$SQLAREA (ORA-00942 / ORA-01031). Ask your DBA for SELECT_CATALOG_ROLE or SELECT ANY DICTIONARY.",
			}, nil
		}
		m.sessions.HandleError(tabID, err)
		return MonitorSessionsResponse{}, err
	}
	defer rows.Close()

	out := make([]OracleSessionRow, 0, 64)
	for rows.Next() {
		var sid, serial, secWait sql.NullInt64
		var blocking sql.NullInt64
		var username, osUser, machine, program, status, event, waitClass, sqlID, sqlText, logonTime sql.NullString
		if scanErr := rows.Scan(
			&sid, &serial, &username, &osUser, &machine, &program,
			&status, &event, &waitClass, &secWait,
			&blocking, &sqlID, &sqlText, &logonTime,
		); scanErr != nil {
			return MonitorSessionsResponse{}, scanErr
		}
		var blkPtr *int64
		if blocking.Valid {
			v := blocking.Int64
			blkPtr = &v
		}
		out = append(out, OracleSessionRow{
			SID:             sid.Int64,
			Serial:          serial.Int64,
			Username:        username.String,
			OSUser:          osUser.String,
			Machine:         machine.String,
			Program:         program.String,
			Status:          status.String,
			Event:           event.String,
			WaitClass:       waitClass.String,
			SecondsInWait:   secWait.Int64,
			BlockingSession: blkPtr,
			SQLID:           sqlID.String,
			SQLText:         sqlText.String,
			LogonTime:       logonTime.String,
		})
	}
	return MonitorSessionsResponse{Sessions: out}, rows.Err()
}

func (m *MonitorService) ListLocks(ctx context.Context, tabID string) (MonitorLocksResponse, error) {
	if tabID == "" {
		return MonitorLocksResponse{}, errors.New("tabId is required")
	}
	sess, err := m.sessions.GetSession(tabID)
	if err != nil {
		return MonitorLocksResponse{}, err
	}

	rows, err := sess.QueryContext(ctx, `
		SELECT s.sid, s.serial#, s.username, o.owner, o.object_name, o.object_type,
		       l.locked_mode, s.osuser, s.machine
		  FROM v$locked_object l
		  JOIN all_objects o ON o.object_id = l.object_id
		  JOIN v$session s ON s.sid = l.session_id
		 ORDER BY s.sid, o.object_name
	`)
	if err != nil {
		if isVPrivilegeError(err) {
			return MonitorLocksResponse{
				Locks:             []OracleLockRow{},
				PermissionDenied:  true,
				PermissionMessage: "Account lacks SELECT privilege on V$LOCKED_OBJECT / V$SESSION (ORA-00942 / ORA-01031).",
			}, nil
		}
		m.sessions.HandleError(tabID, err)
		return MonitorLocksResponse{}, err
	}
	defer rows.Close()

	out := make([]OracleLockRow, 0)
	for rows.Next() {
		var sid, serial, modeNum sql.NullInt64
		var username, owner, objName, objType, osUser, machine sql.NullString
		if scanErr := rows.Scan(&sid, &serial, &username, &owner, &objName, &objType, &modeNum, &osUser, &machine); scanErr != nil {
			return MonitorLocksResponse{}, scanErr
		}
		out = append(out, OracleLockRow{
			SID:         sid.Int64,
			Serial:      serial.Int64,
			Username:    username.String,
			ObjectOwner: owner.String,
			ObjectName:  objName.String,
			ObjectType:  objType.String,
			LockedMode:  decodeLockMode(modeNum.Int64),
			OSUser:      osUser.String,
			Machine:     machine.String,
		})
	}
	return MonitorLocksResponse{Locks: out}, rows.Err()
}

func decodeLockMode(mode int64) string {
	switch mode {
	case 0:
		return "None (0)"
	case 1:
		return "Null (1)"
	case 2:
		return "Row-S (2)"
	case 3:
		return "Row-X (3)"
	case 4:
		return "Share (4)"
	case 5:
		return "S/Row-X (5)"
	case 6:
		return "Exclusive (6)"
	default:
		return fmt.Sprintf("Mode (%d)", mode)
	}
}

func (m *MonitorService) KillSession(ctx context.Context, tabID string, sid, serial int64, immediate bool) error {
	if sid <= 0 || serial < 0 {
		return errors.New("valid sid and serial# are required")
	}
	sess, err := m.sessions.GetSession(tabID)
	if err != nil {
		return err
	}
	stmt := fmt.Sprintf("ALTER SYSTEM KILL SESSION '%d,%d'", sid, serial)
	if immediate {
		stmt += " IMMEDIATE"
	}
	if _, err := sess.ExecContext(ctx, stmt); err != nil {
		m.sessions.HandleError(tabID, err)
		return err
	}
	return nil
}
