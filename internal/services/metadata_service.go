package services

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"azursql/internal/applog"
	"azursql/internal/oracle"
	"azursql/internal/storage"
)

type SchemaObjectHint struct {
	Owner string `json:"owner"`
	Name  string `json:"name"`
	Type  string `json:"type"` // TABLE | VIEW | SYNONYM | PACKAGE | PROCEDURE | FUNCTION | SEQUENCE
}

type ColumnHint struct {
	Owner       string `json:"owner,omitempty"`
	TableName   string `json:"tableName,omitempty"`
	Name        string `json:"name"`
	DataType    string `json:"dataType"`
	Nullable    bool   `json:"nullable"`
	IsPK        bool   `json:"isPk"`
	DataDefault string `json:"dataDefault,omitempty"`
	Comments    string `json:"comments,omitempty"`
}

type PackageMemberHint struct {
	PackageName string `json:"packageName"`
	MemberName  string `json:"memberName"`
	Kind        string `json:"kind"`      // PROCEDURE | FUNCTION
	Signature   string `json:"signature"` // e.g. "(P_ID IN NUMBER, P_OUT OUT VARCHAR2) RETURN NUMBER"
}

type SchemaCatalogSummary struct {
	ProfileKey  string `json:"profileKey"`
	ObjectCount int    `json:"objectCount"`
	UpdatedAt   string `json:"updatedAt"`
}

type metadataObjectCachePayload struct {
	Objects   []SchemaObjectHint `json:"objects"`
	UpdatedAt string             `json:"updatedAt"`
}

// MetadataService maintains a lightweight async/cached catalog of Oracle tables, views,
// synonyms, columns, and package member signatures for Monaco Code Assistant.
type MetadataService struct {
	sessions    *oracle.SessionManager
	repo        *storage.MetadataRepo
	useDBAViews atomic.Bool

	mu           sync.RWMutex
	objects      map[string][]SchemaObjectHint  // profileKey -> objects
	ownerObjects map[string][]SchemaObjectHint  // profileKey:OWNER -> objects
	dbLinks      map[string][]SchemaObjectHint  // profileKey -> database links
	updated      map[string]string              // profileKey -> RFC3339 timestamp
	columns      map[string][]ColumnHint        // profileKey:OWNER.TABLE -> cols
	members      map[string][]PackageMemberHint // profileKey:OWNER.PKG -> members
	refreshing   map[string]bool                // tabID -> in-flight refresh guard
}

func NewMetadataService(sessions *oracle.SessionManager, repo *storage.MetadataRepo) *MetadataService {
	return &MetadataService{
		sessions:     sessions,
		repo:         repo,
		objects:      make(map[string][]SchemaObjectHint),
		ownerObjects: make(map[string][]SchemaObjectHint),
		dbLinks:      make(map[string][]SchemaObjectHint),
		updated:      make(map[string]string),
		columns:      make(map[string][]ColumnHint),
		members:      make(map[string][]PackageMemberHint),
		refreshing:   make(map[string]bool),
	}
}

func (m *MetadataService) SetUseDBAViews(enabled bool) {
	m.useDBAViews.Store(enabled)
}

func (m *MetadataService) queryWithDBAFallback(
	ctx context.Context,
	sess oracle.RawSession,
	dbaSQL string,
	allSQL string,
	args ...any,
) (*sql.Rows, error) {
	if m.useDBAViews.Load() {
		rows, err := sess.QueryContext(ctx, dbaSQL, args...)
		if err == nil {
			return rows, nil
		}
		if !strings.Contains(strings.ToUpper(err.Error()), "ORA-00942") {
			return nil, err
		}
	}
	return sess.QueryContext(ctx, allSQL, args...)
}

const (
	metadataObjectTypesSQL = "'TABLE', 'VIEW', 'MATERIALIZED VIEW', 'SYNONYM', 'PACKAGE', 'PROCEDURE', 'FUNCTION', 'SEQUENCE'"
	metadataSystemOwnersSQL = "'PUBLIC','SYS','SYSTEM','XDB','MDSYS','CTXSYS','WMSYS','ORDSYS','ORDDATA','OUTLN','DBSNMP','AUDSYS','APPQOSSYS','OJVMSYS','GSMADMIN_INTERNAL','DBSFWUSER','REMOTE_SCHEDULER_AGENT','SYS$UMF','SYSBACKUP','SYSDG','SYSKM','SYSRAC','ANONYMOUS','APEX_PUBLIC_USER','FLOWS_FILES','DIP','ORACLE_OCM','ORDPLUGINS','SI_INFORMTN_SCHEMA','XS$NULL','LBACSYS','DVSYS','DVF','OLAPSYS'"
	metadataObjectsCacheSuffix = ":objects2"
	metadataDBLinksCacheSuffix = ":dblinks"
)

func normProfileKey(k string) string {
	k = strings.TrimSpace(k)
	if k == "" {
		return "default"
	}
	return k
}

func (m *MetadataService) RefreshSchemaMetadata(ctx context.Context, tabID, profileKey string) (SchemaCatalogSummary, error) {
	if tabID == "" {
		return SchemaCatalogSummary{}, errors.New("tabId is required")
	}
	sess, err := m.sessions.GetSession(tabID)
	if err != nil {
		return SchemaCatalogSummary{}, err
	}
	pk := normProfileKey(profileKey)

	m.mu.Lock()
	if m.refreshing[tabID] {
		count := len(m.objects[pk])
		updatedAt := m.updated[pk]
		m.mu.Unlock()
		return SchemaCatalogSummary{
			ProfileKey:  pk,
			ObjectCount: count,
			UpdatedAt:   updatedAt,
		}, nil
	}
	m.refreshing[tabID] = true
	m.mu.Unlock()
	defer func() {
		m.mu.Lock()
		delete(m.refreshing, tabID)
		m.mu.Unlock()
	}()

	items := make([]SchemaObjectHint, 0, 512)
	seen := make(map[string]bool, 512)

	// 1. Always load all objects owned by current schema first.
	userRows, err := sess.QueryContext(ctx, `
		SELECT USER AS owner, object_name, object_type
		  FROM user_objects
		 WHERE object_type IN (`+metadataObjectTypesSQL+`)
		   AND object_name NOT LIKE 'BIN$%'
		 ORDER BY object_name ASC`)
	if err != nil {
		m.sessions.HandleError(tabID, err)
		return SchemaCatalogSummary{}, err
	}
	for userRows.Next() {
		var h SchemaObjectHint
		if scanErr := userRows.Scan(&h.Owner, &h.Name, &h.Type); scanErr != nil {
			_ = userRows.Close()
			return SchemaCatalogSummary{}, scanErr
		}
		key := h.Owner + "." + h.Name + ":" + h.Type
		if !seen[key] {
			seen[key] = true
			items = append(items, h)
		}
	}
	_ = userRows.Close()

	// 2. Load accessible schema names so typing e.g. "FROM tibco" suggests TIBCOEAI.
	if schemaRows, schemaErr := m.queryWithDBAFallback(ctx, sess,
		`SELECT username FROM dba_users WHERE username NOT IN (`+metadataSystemOwnersSQL+`) ORDER BY username ASC`,
		`SELECT username FROM all_users WHERE username NOT IN (`+metadataSystemOwnersSQL+`) ORDER BY username ASC`,
	); schemaErr == nil {
		for schemaRows.Next() {
			var u string
			if scanErr := schemaRows.Scan(&u); scanErr != nil {
				break
			}
			u = strings.TrimSpace(u)
			if u == "" {
				continue
			}
			key := u + "." + u + ":SCHEMA"
			if !seen[key] {
				seen[key] = true
				items = append(items, SchemaObjectHint{Owner: u, Name: u, Type: "SCHEMA"})
			}
		}
		_ = schemaRows.Close()
	}

	// 3. Load accessible objects from non-system schemas (bounded to keep refresh crisp).
	dbaOtherSQL := `
		SELECT owner, object_name, object_type
		  FROM (
		    SELECT owner, object_name, object_type
		      FROM dba_objects
		     WHERE object_type IN (` + metadataObjectTypesSQL + `)
		       AND owner NOT IN (` + metadataSystemOwnersSQL + `)
		       AND owner <> USER
		       AND object_name NOT LIKE 'BIN$%'
		     ORDER BY owner ASC, object_name ASC
		  )
		 WHERE ROWNUM <= 2500`
	allOtherSQL := `
		SELECT owner, object_name, object_type
		  FROM (
		    SELECT owner, object_name, object_type
		      FROM all_objects
		     WHERE object_type IN (` + metadataObjectTypesSQL + `)
		       AND owner NOT IN (` + metadataSystemOwnersSQL + `)
		       AND owner <> USER
		       AND object_name NOT LIKE 'BIN$%'
		     ORDER BY owner ASC, object_name ASC
		  )
		 WHERE ROWNUM <= 2500`
	if allRows, allErr := m.queryWithDBAFallback(ctx, sess, dbaOtherSQL, allOtherSQL); allErr == nil {
		for allRows.Next() {
			var h SchemaObjectHint
			if scanErr := allRows.Scan(&h.Owner, &h.Name, &h.Type); scanErr != nil {
				break
			}
			key := h.Owner + "." + h.Name + ":" + h.Type
			if !seen[key] {
				seen[key] = true
				items = append(items, h)
			}
		}
		_ = allRows.Close()
	}

	links := m.loadDBLinksFromSession(ctx, sess)

	now := time.Now().UTC().Format(time.RFC3339)

	m.mu.Lock()
	m.objects[pk] = items
	m.dbLinks[pk] = links
	m.updated[pk] = now
	// Clear per-owner, per-table, and per-package subcaches for this profile so refreshed schema takes effect.
	subPrefix := pk + ":"
	for k := range m.ownerObjects {
		if strings.HasPrefix(k, subPrefix) {
			delete(m.ownerObjects, k)
		}
	}
	for k := range m.columns {
		if strings.HasPrefix(k, subPrefix) {
			delete(m.columns, k)
		}
	}
	for k := range m.members {
		if strings.HasPrefix(k, subPrefix) {
			delete(m.members, k)
		}
	}
	m.mu.Unlock()

	if m.repo != nil {
		_ = m.repo.DeletePrefix(subPrefix)
		_ = m.repo.DeletePrefix("cols2:" + subPrefix)
		_ = m.repo.DeletePrefix("cols3:" + subPrefix)
		_ = m.repo.DeletePrefix("cols4:" + subPrefix)
		_ = m.repo.DeletePrefix("pkg:" + subPrefix)
		if raw, merr := json.Marshal(metadataObjectCachePayload{Objects: items, UpdatedAt: now}); merr == nil {
			_ = m.repo.Put(pk+metadataObjectsCacheSuffix, string(raw))
		}
		if len(links) > 0 {
			if raw, merr := json.Marshal(links); merr == nil {
				_ = m.repo.Put(pk+metadataDBLinksCacheSuffix, string(raw))
			}
		} else {
			_ = m.repo.Delete(pk + metadataDBLinksCacheSuffix)
		}
	}

	return SchemaCatalogSummary{
		ProfileKey:  pk,
		ObjectCount: len(items),
		UpdatedAt:   now,
	}, nil
}

func (m *MetadataService) loadDBLinksFromSession(ctx context.Context, sess oracle.RawSession) []SchemaObjectHint {
	links := make([]SchemaObjectHint, 0, 16)
	seen := make(map[string]bool, 16)
	addRows := func(rows *sql.Rows) {
		if rows == nil {
			return
		}
		defer rows.Close()
		for rows.Next() {
			var owner, name string
			if err := rows.Scan(&owner, &name); err != nil {
				break
			}
			owner = strings.TrimSpace(owner)
			name = strings.TrimSpace(name)
			if name == "" {
				continue
			}
			key := strings.ToUpper(name)
			if !seen[key] {
				seen[key] = true
				links = append(links, SchemaObjectHint{Owner: owner, Name: name, Type: "DATABASE LINK"})
			}
		}
	}

	if userRows, err := sess.QueryContext(ctx, `SELECT USER AS owner, db_link FROM user_db_links ORDER BY db_link ASC`); err == nil {
		addRows(userRows)
	}
	if allRows, err := m.queryWithDBAFallback(ctx, sess,
		`SELECT owner, db_link FROM dba_db_links ORDER BY owner ASC, db_link ASC`,
		`SELECT owner, db_link FROM all_db_links ORDER BY owner ASC, db_link ASC`,
	); err == nil {
		addRows(allRows)
	}
	return links
}

func (m *MetadataService) getDBLinks(ctx context.Context, tabID, pk string) ([]SchemaObjectHint, error) {
	m.mu.RLock()
	if cached, ok := m.dbLinks[pk]; ok {
		m.mu.RUnlock()
		return cached, nil
	}
	m.mu.RUnlock()

	if m.repo != nil {
		if raw, _, found, err := m.repo.Get(pk + metadataDBLinksCacheSuffix); err == nil && found {
			var cached []SchemaObjectHint
			if json.Unmarshal([]byte(raw), &cached) == nil {
				m.mu.Lock()
				m.dbLinks[pk] = cached
				m.mu.Unlock()
				return cached, nil
			}
		}
	}

	if tabID == "" {
		return nil, nil
	}
	sess, err := m.sessions.GetSession(tabID)
	if err != nil {
		return nil, err
	}

	links := m.loadDBLinksFromSession(ctx, sess)
	m.mu.Lock()
	m.dbLinks[pk] = links
	m.mu.Unlock()

	if len(links) > 0 && m.repo != nil {
		if raw, merr := json.Marshal(links); merr == nil {
			_ = m.repo.Put(pk+metadataDBLinksCacheSuffix, string(raw))
		}
	}
	return links, nil
}

func (m *MetadataService) getOwnerObjects(ctx context.Context, tabID, pk, owner string) ([]SchemaObjectHint, error) {
	own := strings.ToUpper(strings.TrimSpace(owner))
	if own == "" {
		return nil, nil
	}
	memKey := pk + ":" + own
	sqlKey := pk + ":owner:" + own

	m.mu.RLock()
	if cached, ok := m.ownerObjects[memKey]; ok {
		m.mu.RUnlock()
		return cached, nil
	}
	m.mu.RUnlock()

	if m.repo != nil {
		if raw, _, found, err := m.repo.Get(sqlKey); err == nil && found {
			var cached []SchemaObjectHint
			if json.Unmarshal([]byte(raw), &cached) == nil {
				m.mu.Lock()
				m.ownerObjects[memKey] = cached
				m.mu.Unlock()
				return cached, nil
			}
		}
	}

	if tabID == "" {
		return nil, nil
	}
	sess, err := m.sessions.GetSession(tabID)
	if err != nil {
		return nil, err
	}

	dbaSQL := `
		SELECT owner, object_name, object_type
		  FROM dba_objects
		 WHERE owner = :1
		   AND object_type IN (` + metadataObjectTypesSQL + `)
		   AND object_name NOT LIKE 'BIN$%'
		 ORDER BY object_name ASC`
	allSQL := `
		SELECT owner, object_name, object_type
		  FROM all_objects
		 WHERE owner = :1
		   AND object_type IN (` + metadataObjectTypesSQL + `)
		   AND object_name NOT LIKE 'BIN$%'
		 ORDER BY object_name ASC`

	rows, err := m.queryWithDBAFallback(ctx, sess, dbaSQL, allSQL, own)
	if err != nil {
		m.sessions.HandleError(tabID, err)
		return nil, err
	}
	defer rows.Close()

	items := make([]SchemaObjectHint, 0, 128)
	seen := make(map[string]bool, 128)
	for rows.Next() {
		var h SchemaObjectHint
		if scanErr := rows.Scan(&h.Owner, &h.Name, &h.Type); scanErr != nil {
			return nil, scanErr
		}
		key := h.Name + ":" + h.Type
		if !seen[key] {
			seen[key] = true
			items = append(items, h)
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	m.mu.Lock()
	m.ownerObjects[memKey] = items
	m.mu.Unlock()

	if len(items) > 0 && m.repo != nil {
		if raw, merr := json.Marshal(items); merr == nil {
			_ = m.repo.Put(sqlKey, string(raw))
		}
	}
	return items, nil
}

func filterSchemaObjectsPrefixFirst(items []SchemaObjectHint, sub string, limit int, matchOwner bool) []SchemaObjectHint {
	if limit <= 0 {
		limit = 200
	}
	out := make([]SchemaObjectHint, 0, min(limit, len(items)))
	if sub == "" {
		for _, it := range items {
			out = append(out, it)
			if len(out) >= limit {
				break
			}
		}
		return out
	}

	// Pass 1: prefix matches (e.g. "ERP" -> "ERPPGIRESPONSE" before "MY_ERP_LOG")
	for _, it := range items {
		if strings.HasPrefix(strings.ToUpper(it.Name), sub) {
			out = append(out, it)
			if len(out) >= limit {
				return out
			}
		}
	}
	// Pass 2: substring matches
	for _, it := range items {
		nameUp := strings.ToUpper(it.Name)
		if strings.HasPrefix(nameUp, sub) {
			continue
		}
		if strings.Contains(nameUp, sub) || (matchOwner && strings.Contains(strings.ToUpper(it.Owner+"."+it.Name), sub)) {
			out = append(out, it)
			if len(out) >= limit {
				return out
			}
		}
	}
	return out
}

func (m *MetadataService) GetSchemaObjects(ctx context.Context, tabID, profileKey, prefix string, limit int) ([]SchemaObjectHint, error) {
	pk := normProfileKey(profileKey)
	if limit <= 0 {
		limit = 200
	}
	filt := strings.ToUpper(strings.TrimSpace(prefix))

	// DB link lookup (e.g. "@" or "@WVN_PRD.W") must run before owner-dot lookup so dotted links resolve cleanly.
	if strings.HasPrefix(filt, "@") {
		sub := strings.TrimSpace(filt[1:])
		links, err := m.getDBLinks(ctx, tabID, pk)
		if err != nil {
			return nil, err
		}
		return filterSchemaObjectsPrefixFirst(links, sub, limit, false), nil
	}

	// Owner-qualified lookup (e.g. "TIBCOEAI." or "TIBCOEAI.ERP") loads that schema's objects on-demand.
	if dotIdx := strings.IndexByte(filt, '.'); dotIdx > 0 {
		own := strings.TrimSpace(filt[:dotIdx])
		sub := strings.TrimSpace(filt[dotIdx+1:])
		ownerItems, err := m.getOwnerObjects(ctx, tabID, pk, own)
		if err != nil {
			return nil, err
		}
		return filterSchemaObjectsPrefixFirst(ownerItems, sub, limit, false), nil
	}

	m.mu.RLock()
	cached, ok := m.objects[pk]
	m.mu.RUnlock()

	if !ok && m.repo != nil {
		if raw, _, found, err := m.repo.Get(pk + metadataObjectsCacheSuffix); err == nil && found {
			var p metadataObjectCachePayload
			if json.Unmarshal([]byte(raw), &p) == nil && len(p.Objects) > 0 {
				m.mu.Lock()
				m.objects[pk] = p.Objects
				m.updated[pk] = p.UpdatedAt
				m.mu.Unlock()
				cached = p.Objects
				ok = true
			}
		}
	}

	if !ok && tabID != "" {
		if _, err := m.RefreshSchemaMetadata(ctx, tabID, pk); err == nil {
			m.mu.RLock()
			cached = m.objects[pk]
			m.mu.RUnlock()
		}
	}

	return filterSchemaObjectsPrefixFirst(cached, filt, limit, true), nil
}

// InvalidateColumnCache drops cached column metadata for a single table (when tableName is set)
// or all cached tables for the given profile (when tableName is empty).
func (m *MetadataService) InvalidateColumnCache(profileKey, owner, tableName string) {
	pk := normProfileKey(profileKey)
	own := strings.ToUpper(strings.TrimSpace(owner))
	tbl := strings.ToUpper(strings.TrimSpace(tableName))
	subPrefix := pk + ":"

	m.mu.Lock()
	if tbl == "" {
		for k := range m.columns {
			if strings.HasPrefix(k, subPrefix) {
				delete(m.columns, k)
			}
		}
	} else {
		delete(m.columns, fmt.Sprintf("%s:%s.%s", pk, own, tbl))
		delete(m.columns, fmt.Sprintf("%s:.%s", pk, tbl))
		if own == "" {
			sfx := "." + tbl
			for k := range m.columns {
				if strings.HasPrefix(k, subPrefix) && strings.HasSuffix(k, sfx) {
					delete(m.columns, k)
				}
			}
		}
	}
	m.mu.Unlock()

	if m.repo == nil {
		return
	}
	if tbl == "" {
		_ = m.repo.DeletePrefix("cols4:" + subPrefix)
		return
	}
	_ = m.repo.Delete("cols4:" + fmt.Sprintf("%s:%s.%s", pk, own, tbl))
	_ = m.repo.Delete("cols4:" + fmt.Sprintf("%s:.%s", pk, tbl))
	if own == "" {
		_ = m.repo.DeletePrefixSuffix("cols4:"+subPrefix, "."+tbl)
	}
}

func (m *MetadataService) GetTableColumns(ctx context.Context, tabID, profileKey, owner, tableName string) ([]ColumnHint, error) {
	if tabID == "" {
		return nil, errors.New("tabId is required")
	}
	pk := normProfileKey(profileKey)
	own := strings.ToUpper(strings.TrimSpace(owner))
	rawTbl := strings.ToUpper(strings.TrimSpace(tableName))
	if rawTbl == "" {
		return nil, nil
	}
	tbl, dbLink := rawTbl, ""
	if atIdx := strings.IndexByte(rawTbl, '@'); atIdx > 0 {
		tbl = strings.TrimSpace(rawTbl[:atIdx])
		dbLink = strings.TrimSpace(rawTbl[atIdx+1:])
	}
	if tbl == "" {
		return nil, nil
	}

	cacheKey := fmt.Sprintf("%s:%s.%s", pk, own, rawTbl)
	m.mu.RLock()
	if cols, ok := m.columns[cacheKey]; ok {
		m.mu.RUnlock()
		return cols, nil
	}
	m.mu.RUnlock()

	if m.repo != nil {
		if raw, _, found, err := m.repo.Get("cols4:" + cacheKey); err == nil && found {
			var cols []ColumnHint
			if json.Unmarshal([]byte(raw), &cols) == nil && len(cols) > 0 {
				m.mu.Lock()
				m.columns[cacheKey] = cols
				m.mu.Unlock()
				return cols, nil
			}
		}
	}

	sess, err := m.sessions.GetSession(tabID)
	if err != nil {
		return nil, err
	}

	cols, err := m.queryTableColumnsForAssist(ctx, sess, own, tbl, dbLink)
	if err != nil {
		applog.Error("META", "GetTableColumns(%s.%s) failed: %v", own, rawTbl, err)
		m.sessions.HandleError(tabID, err)
		return nil, err
	}

	// If not found in CURRENT_SCHEMA when unqualified (local tables only), try USER explicitly.
	if len(cols) == 0 && dbLink == "" && own == "" {
		if curUser, uErr := queryCurrentUser(ctx, sess); uErr == nil && curUser != "" {
			if cUser, eUser := m.queryTableColumnsForAssist(ctx, sess, curUser, tbl, ""); eUser == nil && len(cUser) > 0 {
				cols = cUser
			}
		}
	}

	// Resolve local synonyms (both unqualified and owner-qualified, up to 3 hops, including DB links).
	if len(cols) == 0 && dbLink == "" {
		curOwner, curTable := own, tbl
		for hop := 0; hop < 3; hop++ {
			synOwner, synTable, synDBLink := m.resolveSynonymTarget(ctx, sess, curOwner, curTable)
			if synTable == "" {
				break
			}
			if synDBLink != "" {
				if cLink, errLink := m.queryTableColumnsForAssist(ctx, sess, synOwner, synTable, synDBLink); errLink == nil && len(cLink) > 0 {
					cols = cLink
				}
				break
			}
			if synOwner == curOwner && synTable == curTable {
				break
			}
			if c2, err2 := m.queryTableColumnsForAssist(ctx, sess, synOwner, synTable, ""); err2 == nil && len(c2) > 0 {
				cols = c2
				break
			}
			curOwner, curTable = synOwner, synTable
		}
	}

	if len(cols) == 0 {
		applog.Warn("META", "GetTableColumns(%s.%s) returned 0 columns (useDBA=%v)", own, tbl, m.useDBAViews.Load())
	} else {
		m.mu.Lock()
		m.columns[cacheKey] = cols
		m.mu.Unlock()

		if m.repo != nil {
			if raw, merr := json.Marshal(cols); merr == nil {
				_ = m.repo.Put("cols4:"+cacheKey, string(raw))
			}
		}
	}
	return cols, nil
}

func (m *MetadataService) GetPackageMembers(ctx context.Context, tabID, profileKey, owner, pkgName string) ([]PackageMemberHint, error) {
	if tabID == "" {
		return nil, errors.New("tabId is required")
	}
	pk := normProfileKey(profileKey)
	own := strings.ToUpper(strings.TrimSpace(owner))
	pkg := strings.ToUpper(strings.TrimSpace(pkgName))
	if pkg == "" {
		return nil, nil
	}

	cacheKey := fmt.Sprintf("%s:%s.%s", pk, own, pkg)
	m.mu.RLock()
	if mems, ok := m.members[cacheKey]; ok {
		m.mu.RUnlock()
		return mems, nil
	}
	m.mu.RUnlock()

	if m.repo != nil {
		if raw, _, found, err := m.repo.Get("pkg:" + cacheKey); err == nil && found {
			var mems []PackageMemberHint
			if json.Unmarshal([]byte(raw), &mems) == nil {
				m.mu.Lock()
				m.members[cacheKey] = mems
				m.mu.Unlock()
				return mems, nil
			}
		}
	}

	sess, err := m.sessions.GetSession(tabID)
	if err != nil {
		return nil, err
	}

	targetOwner := own
	targetPkg := pkg
	if targetOwner == "" {
		// Try current user first, else synonym
		u, uErr := queryCurrentUser(ctx, sess)
		if uErr == nil {
			targetOwner = u
		}
	}

	mems, err := queryPackageMembersForAssist(ctx, sess, targetOwner, targetPkg)
	if err != nil {
		m.sessions.HandleError(tabID, err)
		return nil, err
	}
	if len(mems) == 0 && own == "" {
		synOwner, synObj, _ := m.resolveSynonymTarget(ctx, sess, "", targetPkg)
		if synObj != "" {
			if m2, err2 := queryPackageMembersForAssist(ctx, sess, synOwner, synObj); err2 == nil {
				mems = m2
			}
		}
	}

	m.mu.Lock()
	m.members[cacheKey] = mems
	m.mu.Unlock()

	if len(mems) > 0 && m.repo != nil {
		if raw, merr := json.Marshal(mems); merr == nil {
			_ = m.repo.Put("pkg:"+cacheKey, string(raw))
		}
	}
	return mems, nil
}

var reSafeDBLink = regexp.MustCompile(`^[A-Za-z0-9_$#.]+$`)

func buildTableColumnsSQL(prefix, dbLink string, includeDefault bool) string {
	link := ""
	if dbLink != "" {
		link = "@" + dbLink
	}
	defExpr := "c.data_default"
	if !includeDefault {
		defExpr = "CAST(NULL AS VARCHAR2(1))"
	}
	return fmt.Sprintf(`
		SELECT c.column_id,
		       c.owner,
		       c.table_name,
		       c.column_name,
		       c.data_type ||
		       CASE
		         WHEN c.data_type IN ('VARCHAR2','NVARCHAR2','CHAR','NCHAR') THEN
		           CASE WHEN c.char_used = 'C' THEN '(' || c.char_length || ' CHAR)' ELSE '(' || c.char_length || ')' END
		         WHEN c.data_type = 'RAW' THEN '(' || c.data_length || ')'
		         WHEN c.data_type = 'NUMBER' AND c.data_precision IS NOT NULL THEN '(' || c.data_precision || CASE WHEN NVL(c.data_scale,0) > 0 THEN ',' || c.data_scale ELSE '' END || ')'
		         ELSE ''
		       END AS fmt_type,
		       CASE WHEN c.nullable = 'Y' THEN 1 ELSE 0 END AS is_nullable,
		       CASE WHEN EXISTS (
		         SELECT 1 FROM %s_constraints%s ac
		         JOIN %s_cons_columns%s acc ON ac.owner = acc.owner AND ac.constraint_name = acc.constraint_name
		         WHERE ac.owner = c.owner AND ac.table_name = c.table_name AND ac.constraint_type = 'P' AND acc.column_name = c.column_name
		       ) THEN 1 ELSE 0 END AS is_pk,
		       cm.comments,
		       %s AS data_default
		  FROM %s_tab_columns%s c
		  LEFT JOIN %s_col_comments%s cm ON cm.owner = c.owner AND cm.table_name = c.table_name AND cm.column_name = c.column_name
		 WHERE c.owner = NVL(:1, SYS_CONTEXT('USERENV', 'CURRENT_SCHEMA')) AND c.table_name = :2
		 ORDER BY c.column_id ASC`,
		prefix, link,
		prefix, link,
		defExpr,
		prefix, link,
		prefix, link,
	)
}

func (m *MetadataService) queryTableColumnsForAssist(ctx context.Context, sess oracle.RawSession, owner, tableName, dbLink string) ([]ColumnHint, error) {
	link := strings.TrimSpace(dbLink)
	if link != "" && !reSafeDBLink.MatchString(link) {
		return nil, fmt.Errorf("invalid db link name %q", dbLink)
	}
	ownerBind := sql.NullString{String: owner, Valid: owner != ""}

	execQuery := func(includeDefault bool) (*sql.Rows, error) {
		if link != "" {
			return sess.QueryContext(ctx, buildTableColumnsSQL("all", link, includeDefault), ownerBind, tableName)
		}
		return m.queryWithDBAFallback(
			ctx, sess,
			buildTableColumnsSQL("dba", "", includeDefault),
			buildTableColumnsSQL("all", "", includeDefault),
			ownerBind, tableName,
		)
	}

	rows, err := execQuery(true)
	if err != nil {
		// Retry without Oracle LONG data_default in case an older Oracle version/view or DB link rejects LONG scanning.
		applog.Error("META", "queryTableColumnsForAssist (%s.%s@%s) full query failed, retrying without data_default: %v", owner, tableName, link, err)
		rows, err = execQuery(false)
		if err != nil {
			return nil, err
		}
	}
	defer rows.Close()

	cols := make([]ColumnHint, 0, 16)
	for rows.Next() {
		var c ColumnHint
		var discardColID int
		var nulInt, pkInt int
		var defNull, cmtNull sql.NullString
		if err := rows.Scan(
			&discardColID,
			&c.Owner,
			&c.TableName,
			&c.Name,
			&c.DataType,
			&nulInt,
			&pkInt,
			&cmtNull,
			&defNull,
		); err != nil {
			return nil, err
		}
		c.Nullable = nulInt != 0
		c.IsPK = pkInt != 0
		if defNull.Valid {
			c.DataDefault = strings.TrimSpace(defNull.String)
		}
		if cmtNull.Valid {
			c.Comments = strings.TrimSpace(cmtNull.String)
		}
		cols = append(cols, c)
	}
	return cols, rows.Err()
}

func (m *MetadataService) resolveSynonymTarget(ctx context.Context, sess oracle.RawSession, owner, synName string) (targetOwner, targetName, dbLink string) {
	own := strings.ToUpper(strings.TrimSpace(owner))
	var dbaSQL, allSQL string
	var args []any
	if own != "" {
		dbaSQL = `SELECT table_owner, table_name, db_link FROM dba_synonyms WHERE synonym_name = :1 AND owner = :2`
		allSQL = `SELECT table_owner, table_name, db_link FROM all_synonyms WHERE synonym_name = :1 AND owner = :2`
		args = []any{synName, own}
	} else {
		const cond = `
			 WHERE synonym_name = :1
			   AND owner IN (SYS_CONTEXT('USERENV', 'CURRENT_SCHEMA'), USER, 'PUBLIC')
			 ORDER BY CASE
			   WHEN owner = SYS_CONTEXT('USERENV', 'CURRENT_SCHEMA') THEN 0
			   WHEN owner = USER THEN 1
			   ELSE 2
			 END`
		dbaSQL = `SELECT table_owner, table_name, db_link FROM dba_synonyms` + cond
		allSQL = `SELECT table_owner, table_name, db_link FROM all_synonyms` + cond
		args = []any{synName}
	}

	rows, err := m.queryWithDBAFallback(ctx, sess, dbaSQL, allSQL, args...)
	if err != nil {
		return "", "", ""
	}
	defer rows.Close()
	if rows.Next() {
		var o, t, l sql.NullString
		if rows.Scan(&o, &t, &l) == nil {
			return strings.ToUpper(strings.TrimSpace(o.String)),
				strings.ToUpper(strings.TrimSpace(t.String)),
				strings.TrimSpace(l.String)
		}
	}
	return "", "", ""
}

func queryPackageMembersForAssist(ctx context.Context, sess oracle.RawSession, owner, pkgName string) ([]PackageMemberHint, error) {
	rows, err := sess.QueryContext(ctx, `
		SELECT p.procedure_name,
		       NVL(a.overload, 0),
		       a.position,
		       a.argument_name,
		       a.in_out,
		       a.data_type
		  FROM all_procedures p
		  LEFT JOIN all_arguments a
		    ON a.owner = p.owner
		   AND a.package_name = p.object_name
		   AND a.object_name = p.procedure_name
		   AND NVL(a.data_level, 0) = 0
		 WHERE p.owner = :1
		   AND p.object_name = :2
		   AND p.procedure_name IS NOT NULL
		 ORDER BY p.procedure_name ASC, NVL(a.overload, 0) ASC, a.position ASC`, owner, pkgName)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	type memberAccum struct {
		name      string
		retType   string
		params    []string
	}
	order := make([]string, 0, 16)
	byKey := make(map[string]*memberAccum)

	for rows.Next() {
		var procName string
		var overload int
		var pos sql.NullInt64
		var argName, inOut, dataType sql.NullString
		if err := rows.Scan(&procName, &overload, &pos, &argName, &inOut, &dataType); err != nil {
			return nil, err
		}
		key := fmt.Sprintf("%s#%d", procName, overload)
		acc, ok := byKey[key]
		if !ok {
			acc = &memberAccum{name: procName}
			byKey[key] = acc
			order = append(order, key)
		}
		if !pos.Valid {
			continue
		}
		dt := strings.TrimSpace(dataType.String)
		if pos.Int64 == 0 && !argName.Valid {
			// Position 0 without argument_name is the FUNCTION return type.
			acc.retType = dt
			continue
		}
		an := strings.TrimSpace(argName.String)
		io := strings.TrimSpace(inOut.String)
		if an != "" {
			if io != "" && io != "IN" {
				acc.params = append(acc.params, fmt.Sprintf("%s %s %s", an, io, dt))
			} else {
				acc.params = append(acc.params, fmt.Sprintf("%s %s", an, dt))
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	out := make([]PackageMemberHint, 0, len(order))
	for _, k := range order {
		acc := byKey[k]
		kind := "PROCEDURE"
		sig := "(" + strings.Join(acc.params, ", ") + ")"
		if acc.retType != "" {
			kind = "FUNCTION"
			sig += " RETURN " + acc.retType
		}
		out = append(out, PackageMemberHint{
			PackageName: pkgName,
			MemberName:  acc.name,
			Kind:        kind,
			Signature:   sig,
		})
	}
	return out, nil
}
