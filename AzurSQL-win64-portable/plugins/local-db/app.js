(function () {
  'use strict';

  var cfg = window.__AZUR_PLUGIN_CFG__ || {};
  var pluginId = cfg.pluginId || 'local-db';
  var token = cfg.token || '';
  var origin = window.location.origin;

  var TAG_PALETTE = ['#C93B3B', '#B86B00', '#11769C', '#5E8F22', '#6D4C9C', '#475569'];
  var CLOSE_SVG = '<svg viewBox="0 0 12 12" width="10" height="10" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round"><path d="M2.5 2.5l7 7M9.5 2.5l-7 7"/></svg>';
  var FILTER_SVG = '<svg viewBox="0 0 16 16" width="11" height="11" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linejoin="round"><path d="M2 3h12l-4.5 5.2v4.3l-3 1.5V8.2L2 3z"/></svg>';

  var state = {
    dbs: [],
    dbDir: '',
    defaultExportDir: '',
    activeDb: '',
    dbStats: { sizeBytes: 0, tableCount: 0, attachmentCount: 0 },
    tables: [],
    activeTable: '',
    columns: [],
    rows: [],
    total: 0,
    page: 1,
    pageSize: 2000,
    loadingMore: false,
    showDbId: localStorage.getItem('localdb:showDbId') === '1',
    vStart: -1,
    vEnd: -1,
    elapsedMs: 0,
    sortCol: '',
    sortDir: 'asc',
    search: '',
    colFilters: {},     // { [colName]: { op, value, values } }
    selectedRowIds: new Set(),
    selectedColName: '',
    activeCell: null,   // { rowId, colName }
    selection: null,    // { r1, c1, r2, c2 } indices into state.rows / state.columns
    editingCell: null,  // { rowId, colName }
    undoStack: [],
    redoStack: [],
    drawerRowId: null,
    drawerFocusCol: '',
    sqlMode: 'closed',  // 'closed' | 'docked' | 'floating'
    sqlLastQuery: '',
    sqlLastResult: null,
    sqlHistory: (function () {
      try {
        var h = JSON.parse(localStorage.getItem('localdb:sqlHistory') || '[]');
        return Array.isArray(h) ? h : [];
      } catch (e) { return []; }
    })(),
    pendingUpload: null, // { rowId, colName }
    lightbox: { open: false, ids: [], index: 0, zoomed: false, rowId: null, colName: '' },
    lastExportDir: localStorage.getItem('localdb:lastExportDir') || '',
    exportFilenamePattern: '{{table}}_{{timestamp}}'
  };

  var parentReqs = {};
  var parentReqSeq = 1;
  var drawerReaders = {};
  var drawerSaving = false;
  var drawerDirty = false;
  var lastPasteHandledAt = 0;
  var searchTimer = null;
  var MAX_UNDO = 60;
  var undoBusy = false;
  var rangeDrag = null; // { active: bool }
  var fillDrag = null;  // { src, dir, target }
  var cbInitialVal = '';
  var cbEditingRowId = null;
  var cbEditingColName = '';
  var measureCanvas = null;

  var $ = function (id) { return document.getElementById(id); };

  function apiUrl(path) {
    var sep = path.indexOf('?') >= 0 ? '&' : '?';
    return origin + path + sep + 'token=' + encodeURIComponent(token);
  }

  function attUrl(attId, thumb, download) {
    var p = '/api/localdb/dbs/' + encodeURIComponent(state.activeDb) + '/attachments/' + encodeURIComponent(attId);
    var qs = [];
    if (thumb) qs.push('thumb=1');
    if (download) qs.push('download=1');
    if (qs.length) p += '?' + qs.join('&');
    return apiUrl(p);
  }

  function pluginLog(level, msg, detail) {
    try {
      fetch(apiUrl('/api/log/' + encodeURIComponent(pluginId)), {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ level: level || 'INFO', message: String(msg || ''), detail: detail ? String(detail) : '' })
      }).catch(function () {});
    } catch (e) {}
  }

  window.addEventListener('error', function (ev) {
    pluginLog('ERROR', 'Unhandled local-db error', (ev.message || 'unknown') + ' @ ' + (ev.filename || '') + ':' + (ev.lineno || 0));
  });
  window.addEventListener('unhandledrejection', function (ev) {
    var r = ev && ev.reason ? (ev.reason.stack || ev.reason.message || String(ev.reason)) : 'unknown';
    pluginLog('ERROR', 'Unhandled local-db rejection', r);
  });

  window.addEventListener('message', function (ev) {
    var d = ev.data || {};
    if (d.type === 'azur:theme') {
      document.documentElement.setAttribute('data-ide-theme', d.mode === 'dark' || d.theme === 'night' ? 'night' : 'classic');
      if (d.vars && typeof d.vars === 'object') {
        var rs = document.documentElement.style;
        var map = {
          bgChrome: '--bg-chrome',
          bgSurface: '--bg-surface',
          bgSubtle: '--bg-subtle',
          bgHover: '--bg-hover',
          bgSelected: ['--bg-selected', '--accent-soft'],
          border: ['--border', '--border-strong'],
          text: '--text',
          muted: '--muted',
          accent: '--accent',
          accentHover: '--accent-hover',
          accentBtn: '--accent-btn',
          accentBtnHover: '--accent-btn-hover',
          accentLime: '--accent-lime',
          danger: '--danger',
          dangerBg: '--danger-bg',
          ok: '--ok'
        };
        Object.keys(map).forEach(function (k) {
          var v = d.vars[k];
          if (!v) return;
          var target = map[k];
          if (Array.isArray(target)) {
            target.forEach(function (cssVar) { rs.setProperty(cssVar, v); });
          } else {
            rs.setProperty(target, v);
          }
        });
      }
    } else if (d.type === 'azur:settings' && typeof d.exportFilenamePattern === 'string') {
      state.exportFilenamePattern = d.exportFilenamePattern.trim() || '{{table}}_{{timestamp}}';
    } else if (d.type === 'azur:localdb-open' && d.db) {
      if (state.sqlMode === 'docked') setSqlMode('closed');
      void loadDBs(String(d.db)).then(function () {
        if (d.table) return loadTables(String(d.table));
      });
    } else if (d.reqId && parentReqs[d.reqId]) {
      var pending = parentReqs[d.reqId];
      delete parentReqs[d.reqId];
      clearTimeout(pending.timer);
      pending.resolve(d);
    }
  });

  function requestParent(type, payload, timeoutMs, fallbackVal, transfer) {
    return new Promise(function (resolve) {
      var reqId = 'pr_' + (parentReqSeq++);
      var timer = setTimeout(function () {
        if (parentReqs[reqId]) {
          delete parentReqs[reqId];
          resolve(fallbackVal);
        }
      }, timeoutMs || 4000);
      parentReqs[reqId] = { resolve: resolve, timer: timer };
      var msg = Object.assign({ type: type, reqId: reqId }, payload || {});
      if (transfer && transfer.length > 0) {
        window.parent.postMessage(msg, '*', transfer);
      } else {
        window.parent.postMessage(msg, '*');
      }
    });
  }

  function isImageFileLike(file) {
    if (!file) return false;
    if (file.type && file.type.indexOf('image/') === 0) return true;
    return /\.(png|jpe?g|gif|webp|bmp)$/i.test(file.name || '');
  }

  function dataUrlToFile(dataUrl) {
    var m = /^data:(image\/[a-zA-Z0-9.+-]+);base64,(.+)$/.exec(dataUrl || '');
    if (!m) return null;
    try {
      var mime = m[1];
      var bin = atob(m[2]);
      var bytes = new Uint8Array(bin.length);
      for (var i = 0; i < bin.length; i++) bytes[i] = bin.charCodeAt(i);
      var ext = mime.split('/')[1] || 'png';
      if (ext === 'jpeg') ext = 'jpg';
      return new File([bytes], 'pasted_' + Date.now() + '.' + ext, { type: mime });
    } catch (e) {
      return null;
    }
  }

  function extractClipboardImages(cd) {
    var files = [];
    if (!cd) return files;
    var items = Array.from(cd.items || []);
    for (var i = 0; i < items.length; i++) {
      var it = items[i];
      if (it.kind === 'file') {
        var f = it.getAsFile && it.getAsFile();
        if (f && (isImageFileLike(f) || (it.type && it.type.indexOf('image/') === 0))) {
          files.push(f);
        }
      }
    }
    if (files.length === 0 && cd.files && cd.files.length > 0) {
      var rawFiles = Array.from(cd.files);
      for (var j = 0; j < rawFiles.length; j++) {
        if (isImageFileLike(rawFiles[j])) files.push(rawFiles[j]);
      }
    }
    if (files.length === 0 && typeof cd.getData === 'function') {
      var html = cd.getData('text/html') || '';
      var hm = /<img[^>]+src=["'](data:image\/[^"']+)["']/i.exec(html);
      if (hm) {
        var df = dataUrlToFile(hm[1]);
        if (df) files.push(df);
      }
    }
    return files;
  }

  async function readClipboardImageSafe() {
    if (navigator.clipboard && typeof navigator.clipboard.read === 'function') {
      try {
        var items = await navigator.clipboard.read();
        for (var i = 0; i < items.length; i++) {
          var imgType = (items[i].types || []).find(function (t) { return t.indexOf('image/') === 0; });
          if (imgType) {
            var blob = await items[i].getType(imgType);
            var ext = imgType.split('/')[1] || 'png';
            if (ext === 'jpeg') ext = 'jpg';
            return new File([blob], 'pasted_' + Date.now() + '.' + ext, { type: imgType });
          }
        }
        return null;
      } catch (e) {
        // Fall through to parent bridge when iframe permissions policy blocks Clipboard API
      }
    }
    if (window.parent && window.parent !== window) {
      var bridged = await requestParent('azur:read-clipboard-image', null, 4000, { ok: false, error: 'Parent clipboard read timed out' });
      if (bridged && bridged.ok && bridged.buffer) {
        var mime = bridged.mime || 'image/png';
        var bext = mime.split('/')[1] || 'png';
        if (bext === 'jpeg') bext = 'jpg';
        return new File([bridged.buffer], 'pasted_' + Date.now() + '.' + bext, { type: mime });
      }
      if (bridged && bridged.empty) return null;
      throw new Error((bridged && bridged.error) || 'Clipboard image read failed');
    }
    return null;
  }

  async function writeClipboardImageSafe(pngBlob) {
    if (navigator.clipboard && typeof navigator.clipboard.write === 'function' && typeof ClipboardItem === 'function') {
      try {
        await navigator.clipboard.write([new ClipboardItem({ 'image/png': pngBlob })]);
        return;
      } catch (e) {
        // Fall through to parent bridge
      }
    }
    if (window.parent && window.parent !== window) {
      var buf = await pngBlob.arrayBuffer();
      var bridged = await requestParent('azur:write-clipboard-image', { mime: 'image/png', buffer: buf }, 4000, { ok: false, error: 'Parent clipboard write timed out' }, [buf]);
      if (bridged && bridged.ok) return;
      throw new Error((bridged && bridged.error) || 'Copy image failed');
    }
    throw new Error('Clipboard image write API unavailable');
  }

  async function pasteImageFromClipboard(rowId, colName) {
    try {
      var file = await readClipboardImageSafe();
      if (!file) {
        toast('No image in clipboard (copy a screenshot/image or use + / Drag & Drop)', 'error', 3000);
        return;
      }
      await uploadImageToCell(rowId, colName, file);
    } catch (e) {
      toast('Paste image failed: ' + e.message, 'error', 3500);
    }
  }

  function resolveImagePasteTarget() {
    if (state.drawerRowId && state.drawerFocusCol) {
      var dfCol = state.columns.find(function (c) { return c.name === state.drawerFocusCol && c.type === 'image'; });
      if (dfCol) return { rowId: state.drawerRowId, colName: dfCol.name };
    }
    if (state.activeCell) {
      var acCol = state.columns.find(function (c) { return c.name === state.activeCell.colName; });
      if (acCol && acCol.type === 'image') {
        return { rowId: state.activeCell.rowId, colName: acCol.name };
      }
      var firstImgCol = state.columns.find(function (c) { return c.type === 'image'; });
      if (firstImgCol) return { rowId: state.activeCell.rowId, colName: firstImgCol.name };
    }
    if (state.drawerRowId) {
      var dImgCol = state.columns.find(function (c) { return c.type === 'image'; });
      if (dImgCol) return { rowId: state.drawerRowId, colName: dImgCol.name };
    }
    return null;
  }

  function wireImageDropZone(el, rowId, colName) {
    el.addEventListener('dragover', function (ev) {
      if (ev.dataTransfer && ev.dataTransfer.types && Array.from(ev.dataTransfer.types).indexOf('Files') >= 0) {
        ev.preventDefault();
        el.classList.add('img-drop-over');
      }
    });
    el.addEventListener('dragleave', function () {
      el.classList.remove('img-drop-over');
    });
    el.addEventListener('drop', async function (ev) {
      el.classList.remove('img-drop-over');
      if (!ev.dataTransfer || !ev.dataTransfer.files || ev.dataTransfer.files.length === 0) return;
      ev.preventDefault();
      var imgFiles = Array.from(ev.dataTransfer.files).filter(isImageFileLike);
      if (imgFiles.length === 0) {
        toast('Dropped file is not a supported image', 'error', 2600);
        return;
      }
      for (var i = 0; i < imgFiles.length; i++) {
        await uploadImageToCell(rowId, colName, imgFiles[i]);
      }
    });
  }

  async function copyTextSafe(text) {
    var str = text == null ? '' : String(text);
    var lastErr = null;
    if (navigator.clipboard && typeof navigator.clipboard.writeText === 'function') {
      try {
        await navigator.clipboard.writeText(str);
        return;
      } catch (e) {
        lastErr = e;
      }
    }
    try {
      var ta = document.createElement('textarea');
      ta.value = str;
      ta.setAttribute('readonly', '');
      ta.style.position = 'fixed';
      ta.style.left = '-9999px';
      ta.style.top = '0';
      ta.style.opacity = '0';
      var prevFocus = document.activeElement;
      document.body.appendChild(ta);
      ta.focus();
      ta.select();
      if (ta.setSelectionRange) ta.setSelectionRange(0, str.length);
      var ok = document.execCommand && document.execCommand('copy');
      ta.remove();
      if (prevFocus && typeof prevFocus.focus === 'function') prevFocus.focus();
      if (ok) return;
    } catch (e2) {
      if (!lastErr) lastErr = e2;
    }
    if (window.parent && window.parent !== window) {
      var bridged = await requestParent('azur:copy-text', { text: str }, 3000, { ok: false, error: 'Parent clipboard request timed out' });
      if (bridged && bridged.ok) return;
      throw new Error((bridged && bridged.error) || (lastErr ? lastErr.message : 'Clipboard copy failed'));
    }
    throw lastErr || new Error('Clipboard copy failed');
  }

  function browseDirectory(title) {
    return requestParent('azur:browse-dir', { title: title || 'Select Folder' }, 60000, { path: '' }).then(function (d) {
      return (d && d.path) || '';
    });
  }

  function toast(msg, kind, ms) {
    var host = $('toast-host');
    var el = document.createElement('div');
    el.className = 'ldb-toast' + (kind ? ' ' + kind : '');
    el.textContent = msg;
    host.appendChild(el);
    setTimeout(function () { el.remove(); }, ms || 3000);
  }

  async function apiJSON(path, opts) {
    opts = opts || {};
    var headers = Object.assign({ 'X-Azur-Token': token }, opts.headers || {});
    if (opts.body && !(opts.body instanceof FormData) && typeof opts.body !== 'string') {
      headers['Content-Type'] = 'application/json';
      opts.body = JSON.stringify(opts.body);
    }
    var resp = await fetch(origin + path, Object.assign({}, opts, { headers: headers }));
    var txt = await resp.text();
    var data = null;
    try { data = txt ? JSON.parse(txt) : null; } catch (e) {}
    if (!resp.ok) {
      throw new Error((data && data.error) || txt || ('HTTP ' + resp.status));
    }
    return data;
  }

  function formatBytes(n) {
    if (!n || n < 1024) return (n || 0) + ' B';
    if (n < 1024 * 1024) return (n / 1024).toFixed(1) + ' KB';
    return (n / (1024 * 1024)).toFixed(2) + ' MB';
  }

  function parseIDs(raw) {
    if (!raw) return [];
    if (Array.isArray(raw)) return raw;
    try {
      var arr = JSON.parse(String(raw));
      return Array.isArray(arr) ? arr.filter(Boolean) : [];
    } catch (e) {
      return [];
    }
  }

  function escHtml(s) {
    return String(s == null ? '' : s)
      .replace(/&/g, '&amp;')
      .replace(/</g, '&lt;')
      .replace(/>/g, '&gt;')
      .replace(/"/g, '&quot;');
  }

  function activeTableObj() {
    return state.tables.find(function (t) { return t.name === state.activeTable; }) || null;
  }

  // ===== Client-side Image Compression =====
  function loadImageFromFile(file) {
    return new Promise(function (resolve, reject) {
      var url = URL.createObjectURL(file);
      var img = new Image();
      img.onload = function () { URL.revokeObjectURL(url); resolve(img); };
      img.onerror = function () { URL.revokeObjectURL(url); reject(new Error('Failed to decode image')); };
      img.src = url;
    });
  }

  function canvasToBlob(canvas, type, quality) {
    return new Promise(function (resolve) {
      canvas.toBlob(function (b) { resolve(b); }, type, quality);
    });
  }

  async function compressImageFile(file) {
    var img = await loadImageFromFile(file);
    var origW = img.naturalWidth || img.width;
    var origH = img.naturalHeight || img.height;
    var maxFull = 1920;

    var fullBlob = file;
    var outW = origW;
    var outH = origH;
    var keepPng = file.type === 'image/png' && file.size < 180 * 1024 && origW <= maxFull && origH <= maxFull;
    if (!keepPng && file.type !== 'image/gif') {
      var scale = Math.min(1, maxFull / Math.max(origW, origH));
      outW = Math.max(1, Math.round(origW * scale));
      outH = Math.max(1, Math.round(origH * scale));
      var cFull = document.createElement('canvas');
      cFull.width = outW;
      cFull.height = outH;
      var ctxF = cFull.getContext('2d');
      ctxF.fillStyle = '#FFFFFF';
      ctxF.fillRect(0, 0, outW, outH);
      ctxF.drawImage(img, 0, 0, outW, outH);
      var jb = await canvasToBlob(cFull, 'image/jpeg', 0.85);
      if (jb && jb.size > 0) fullBlob = jb;
    }

    // 160x120 JPEG thumbnail
    var tScale = Math.min(160 / origW, 120 / origH, 1);
    var tw = Math.max(1, Math.round(origW * tScale));
    var th = Math.max(1, Math.round(origH * tScale));
    var cThumb = document.createElement('canvas');
    cThumb.width = tw;
    cThumb.height = th;
    var ctxT = cThumb.getContext('2d');
    ctxT.fillStyle = '#FFFFFF';
    ctxT.fillRect(0, 0, tw, th);
    ctxT.drawImage(img, 0, 0, tw, th);
    var thumbBlob = await canvasToBlob(cThumb, 'image/jpeg', 0.78);

    var fname = file.name || ('screenshot_' + Date.now() + (fullBlob.type === 'image/png' ? '.png' : '.jpg'));
    if (fullBlob.type === 'image/jpeg' && !/\.(jpe?g)$/i.test(fname)) {
      fname = fname.replace(/\.[^.]+$/, '') + '.jpg';
    }
    return { data: fullBlob, thumb: thumbBlob, filename: fname, width: outW, height: outH };
  }

  async function uploadImageToCell(rowId, colName, file) {
    if (!state.activeDb || !state.activeTable) return;
    try {
      toast('Compressing & saving image...', '', 1500);
      var packed = await compressImageFile(file);
      var fd = new FormData();
      fd.append('col', colName);
      fd.append('filename', packed.filename);
      fd.append('width', String(packed.width));
      fd.append('height', String(packed.height));
      fd.append('data', packed.data, packed.filename);
      if (packed.thumb) fd.append('thumb', packed.thumb, 'thumb.jpg');
      var res = await apiJSON(
        '/api/localdb/dbs/' + encodeURIComponent(state.activeDb) +
        '/tables/' + encodeURIComponent(state.activeTable) +
        '/rows/' + rowId + '/attachments',
        { method: 'POST', body: fd }
      );
      var row = state.rows.find(function (r) { return r._id === rowId; });
      if (row) row[colName] = JSON.stringify(res.ids || []);
      state.dbStats.attachmentCount = (state.dbStats.attachmentCount || 0) + 1;
      renderStats();
      renderGridBody(true);
      if (state.drawerRowId === rowId) renderDrawer();
      toast('Saved image (' + formatBytes(res.sizeBytes) + ')', 'success', 2000);
    } catch (e) {
      toast('Image upload failed: ' + e.message, 'error', 4000);
    }
  }

  // ===== Data Loading =====
  async function loadDBs(selectName) {
    try {
      var res = await apiJSON('/api/localdb/dbs');
      state.dbs = res.dbs || [];
      state.dbDir = res.dbDir || '';
      state.defaultExportDir = res.defaultExportDir || '';
      renderDBSelect();
      var wanted = selectName || localStorage.getItem('localdb:activeDb') || '';
      var exists = state.dbs.some(function (d) { return d.name === wanted; });
      if (exists) {
        state.activeDb = wanted;
      } else if (state.dbs.length > 0) {
        state.activeDb = state.dbs[0].name;
      } else {
        state.activeDb = '';
      }
      $('db-select').value = state.activeDb;
      if (state.activeDb) {
        localStorage.setItem('localdb:activeDb', state.activeDb);
        await loadTables();
      } else {
        state.tables = [];
        state.activeTable = '';
        state.columns = [];
        state.rows = [];
        renderStats();
        renderTableList();
        renderWorkspace();
      }
    } catch (e) {
      toast('Load workbooks failed: ' + e.message, 'error', 4000);
    }
  }

  async function loadTables(selectTable) {
    if (!state.activeDb) return;
    try {
      var res = await apiJSON('/api/localdb/dbs/' + encodeURIComponent(state.activeDb) + '/tables');
      state.tables = res.tables || [];
      state.dbStats = {
        sizeBytes: res.sizeBytes || 0,
        tableCount: res.tableCount || state.tables.length,
        attachmentCount: res.attachmentCount || 0
      };
      renderStats();
      var prevTable = state.activeTable;
      var wanted = selectTable || state.activeTable || '';
      var found = state.tables.some(function (t) { return t.name === wanted; });
      if (found) {
        state.activeTable = wanted;
      } else if (state.tables.length > 0) {
        state.activeTable = state.tables[0].name;
      } else {
        state.activeTable = '';
      }
      if (state.activeTable !== prevTable) {
        state.selectedColName = '';
        state.selection = null;
        state.activeCell = null;
        clearUndoHistory();
      }
      renderTableList();
      if (state.activeTable) {
        state.page = 1;
        state.selectedRowIds.clear();
        await queryRows();
      } else {
        state.columns = [];
        state.rows = [];
        state.total = 0;
        renderWorkspace();
      }
    } catch (e) {
      toast('Load tables failed: ' + e.message, 'error', 4000);
    }
  }

  function buildFilterArray() {
    var arr = [];
    Object.keys(state.colFilters).forEach(function (col) {
      var f = state.colFilters[col];
      if (!f) return;
      if (f.op === 'eq' && f.value !== '') arr.push({ col: col, op: 'eq', value: f.value });
      if (f.op === 'in' && Array.isArray(f.values) && f.values.length > 0) arr.push({ col: col, op: 'in', values: f.values });
      if (f.op === 'gte' && f.value !== '') arr.push({ col: col, op: 'gte', value: f.value });
      if (f.op === 'lte' && f.value !== '') arr.push({ col: col, op: 'lte', value: f.value });
      if (f.op === 'range') {
        if (f.from) arr.push({ col: col, op: 'gte', value: f.from });
        if (f.to) arr.push({ col: col, op: 'lte', value: f.to });
      }
      if (f.op === 'not_empty') arr.push({ col: col, op: 'not_empty' });
      if (f.op === 'empty') arr.push({ col: col, op: 'empty' });
    });
    return arr;
  }

  function currentQueryPayload() {
    return {
      search: state.search,
      filters: buildFilterArray(),
      sortCol: state.sortCol,
      sortDir: state.sortDir,
      page: state.page,
      pageSize: state.pageSize
    };
  }

  async function queryRows(append) {
    if (!state.activeDb || !state.activeTable) return;
    if (append) {
      if (state.loadingMore || state.rows.length >= state.total) return;
      state.loadingMore = true;
      state.page += 1;
    } else {
      state.page = 1;
      state.loadingMore = false;
    }
    try {
      var res = await apiJSON(
        '/api/localdb/dbs/' + encodeURIComponent(state.activeDb) +
        '/tables/' + encodeURIComponent(state.activeTable) + '/query',
        { method: 'POST', body: currentQueryPayload() }
      );
      state.columns = res.columns || [];
      var batch = res.rows || [];
      if (append) {
        state.rows = state.rows.concat(batch);
      } else {
        state.rows = batch;
        state.vStart = -1;
        state.vEnd = -1;
        var gw = $('grid-wrap');
        if (gw) gw.scrollTop = 0;
      }
      state.total = res.total || 0;
      state.elapsedMs = res.elapsedMs || 0;
      state.loadingMore = false;
      var tObj = activeTableObj();
      if (tObj && !state.search && buildFilterArray().length === 0) {
        tObj.rowCount = state.total;
        renderTableList();
      }
      if (append) {
        renderGridBody(true);
        renderPager();
      } else {
        renderWorkspace();
      }
    } catch (e) {
      state.loadingMore = false;
      if (append && state.page > 1) state.page -= 1;
      toast('Query failed: ' + e.message, 'error', 4000);
    }
  }

  async function loadAllRows() {
    var cap = 50000;
    while (state.rows.length < state.total && state.rows.length < cap) {
      var before = state.rows.length;
      await queryRows(true);
      if (state.rows.length <= before) break;
    }
    if (state.total > cap) {
      toast('Loaded first ' + cap.toLocaleString() + ' rows (use filters to narrow further)', '', 3500);
    }
  }

  // ===== Rendering =====
  function renderDBSelect() {
    var sel = $('db-select');
    sel.innerHTML = '';
    if (state.dbs.length === 0) {
      var opt = document.createElement('option');
      opt.value = '';
      opt.textContent = '(No workbooks)';
      sel.appendChild(opt);
      return;
    }
    state.dbs.forEach(function (d) {
      var opt = document.createElement('option');
      opt.value = d.name;
      opt.textContent = d.name + '.db';
      sel.appendChild(opt);
    });
  }

  function renderStats() {
    if (!state.activeDb) {
      $('db-stats').textContent = 'No workbook open';
      return;
    }
    $('db-stats').textContent =
      formatBytes(state.dbStats.sizeBytes) + ' · ' +
      state.dbStats.tableCount + ' sheet(s) · ' +
      state.dbStats.attachmentCount + ' img(s)';
  }

  function renderTableList() {
    var list = $('table-list');
    list.innerHTML = '';
    if (!state.activeDb) return;
    if (state.tables.length === 0) {
      var empty = document.createElement('div');
      empty.style.cssText = 'padding:10px 6px;color:var(--muted);font-size:11px;';
      empty.textContent = 'No sheets yet. Click + Sheet.';
      list.appendChild(empty);
      return;
    }
    state.tables.forEach(function (t) {
      var item = document.createElement('div');
      item.className = 'sb-tbl-item' + (t.name === state.activeTable ? ' active' : '');
      item.innerHTML =
        '<svg viewBox="0 0 16 16" width="13" height="13" fill="none" stroke="currentColor" stroke-width="1.4"><rect x="2" y="2.5" width="12" height="11" rx="1.2"/><path d="M2 6h12M6.5 6v7.5"/></svg>' +
        '<span class="sb-tbl-name" title="' + escHtml(t.displayName + ' (' + t.name + ')') + '">' + escHtml(t.displayName) + '</span>' +
        '<span class="sb-tbl-count mono">' + (t.rowCount || 0) + '</span>' +
        '<button class="sb-tbl-del" title="Delete sheet" aria-label="Delete sheet">' + CLOSE_SVG + '</button>';
      item.addEventListener('click', function (ev) {
        if (ev.target.closest('.sb-tbl-del')) return;
        if (state.activeTable === t.name) return;
        state.activeTable = t.name;
        state.selectedColName = '';
        state.selection = null;
        state.activeCell = null;
        clearUndoHistory();
        state.colFilters = {};
        state.search = '';
        $('search-input').value = '';
        state.sortCol = '';
        state.sortDir = 'asc';
        state.page = 1;
        state.vStart = -1;
        state.vEnd = -1;
        state.drawerRowId = null;
        $('detail-drawer').classList.add('hidden');
        state.selectedRowIds.clear();
        renderTableList();
        void queryRows();
      });
      item.querySelector('.sb-tbl-del').addEventListener('click', function (ev) {
        ev.stopPropagation();
        confirmModal('Delete Sheet', 'Delete sheet "' + t.displayName + '" and all its rows and images? This cannot be undone.', 'Delete', true, async function () {
          try {
            await apiJSON('/api/localdb/dbs/' + encodeURIComponent(state.activeDb) + '/tables/' + encodeURIComponent(t.name), { method: 'DELETE' });
            toast('Deleted sheet ' + t.displayName, 'success');
            if (state.activeTable === t.name) state.activeTable = '';
            await loadTables();
          } catch (e) {
            toast('Delete failed: ' + e.message, 'error');
          }
        });
      });
      list.appendChild(item);
    });
  }

  function renderWorkspace() {
    var hasTable = !!state.activeDb && !!state.activeTable;
    var sqlDocked = state.sqlMode === 'docked' && !!state.activeDb;
    document.querySelector('.ldb-grid-area').classList.toggle('hidden', sqlDocked);
    $('empty-state').classList.toggle('hidden', hasTable || sqlDocked);
    $('grid-wrap').classList.toggle('hidden', !hasTable || sqlDocked);
    $('filter-bar').classList.toggle('hidden', !hasTable || sqlDocked);
    $('cell-bar').classList.toggle('hidden', !hasTable || sqlDocked);
    $('pager').classList.toggle('hidden', !hasTable || sqlDocked);
    updateToolbarButtons();
    renderSqlSchemaBar();

    if (sqlDocked) return;

    if (!hasTable) {
      if (!state.activeDb) {
        $('empty-title').textContent = 'Local DB Sheets';
        $('empty-desc').textContent = 'Local SQLite sheets with image attachments and Excel import/export.';
        $('btn-empty-issues').textContent = 'New Workbook';
      } else {
        $('empty-title').textContent = state.activeDb + '.db has no sheets';
        $('empty-desc').textContent = 'Create a new sheet or import an Excel / CSV file.';
        $('btn-empty-issues').textContent = 'New Sheet';
      }
      return;
    }
    renderFilterBar();
    renderGridHead();
    renderGridBody(true);
    renderPager();
    if (state.drawerRowId != null) renderDrawer();
  }

  function updateToolbarButtons() {
    var hasDb = !!state.activeDb;
    var hasTbl = hasDb && !!state.activeTable;
    $('btn-rename-db').disabled = !hasDb;
    $('btn-compact-db').disabled = !hasDb;
    $('btn-delete-db').disabled = !hasDb;
    $('btn-new-table').disabled = !hasDb;
    $('btn-add-row').disabled = !hasTbl;
    $('btn-edit-row').disabled = !hasTbl || (state.activeCell == null && state.selectedRowIds.size === 0 && state.drawerRowId == null);
    $('btn-columns').disabled = !hasTbl;
    $('btn-import').disabled = !hasDb;
    $('btn-export').disabled = !hasTbl;
    $('btn-sql-toggle').disabled = !hasDb;
    var selCount = state.selectedRowIds.size;
    $('btn-del-rows').disabled = !hasTbl || selCount === 0;
    $('del-rows-label').textContent = selCount > 0 ? 'Delete (' + selCount + ')' : 'Delete';
    var undoBtn = $('btn-undo');
    var redoBtn = $('btn-redo');
    if (undoBtn) {
      undoBtn.disabled = !hasTbl || state.undoStack.length === 0 || undoBusy;
      var topUndo = state.undoStack.length > 0 ? state.undoStack[state.undoStack.length - 1] : null;
      undoBtn.title = topUndo ? 'Undo: ' + topUndo.label + ' (Ctrl+Z)' : 'Undo (Ctrl+Z)';
    }
    if (redoBtn) {
      redoBtn.disabled = !hasTbl || state.redoStack.length === 0 || undoBusy;
      var topRedo = state.redoStack.length > 0 ? state.redoStack[state.redoStack.length - 1] : null;
      redoBtn.title = topRedo ? 'Redo: ' + topRedo.label + ' (Ctrl+Y)' : 'Redo (Ctrl+Y)';
    }
  }

  function formatFilterChipLabel(col, f) {
    if (f.op === 'not_empty') return col.displayName + ': Has Image';
    if (f.op === 'empty') return col.displayName + ': Empty';
    if (f.op === 'range') {
      return col.displayName + ': ' + (f.from || '…') + ' – ' + (f.to || '…');
    }
    if (f.op === 'in' && Array.isArray(f.values)) {
      if (f.values.length === 1) return col.displayName + ': ' + (f.values[0] === '' ? '(Blank)' : f.values[0]);
      return col.displayName + ': ' + f.values.length + ' selected';
    }
    if (f.op === 'eq') return col.displayName + ': ' + (f.value === '' ? '(Blank)' : f.value);
    return col.displayName;
  }

  function renderFilterBar() {
    var host = $('active-filter-chips');
    host.innerHTML = '';
    var hasAny = !!state.search;
    Object.keys(state.colFilters).forEach(function (colName) {
      var f = state.colFilters[colName];
      if (!f) return;
      var col = state.columns.find(function (c) { return c.name === colName; });
      if (!col) return;
      hasAny = true;
      var chip = document.createElement('span');
      chip.className = 'filter-chip';
      chip.innerHTML = '<span>' + escHtml(formatFilterChipLabel(col, f)) + '</span>' +
        '<button class="filter-chip-x" title="Remove filter" aria-label="Remove filter">' + CLOSE_SVG + '</button>';
      chip.querySelector('.filter-chip-x').addEventListener('click', function () {
        delete state.colFilters[colName];
        state.page = 1;
        void queryRows();
      });
      host.appendChild(chip);
    });
    $('btn-clear-filters').classList.toggle('hidden', !hasAny);
  }

  function closeColFilterPop() {
    var pop = $('col-filter-pop');
    if (!pop) return;
    pop.classList.add('hidden');
    pop.innerHTML = '';
  }

  async function openColFilterPopup(col, anchorEl) {
    var pop = $('col-filter-pop');
    var rect = anchorEl.getBoundingClientRect();
    var vw = window.innerWidth;
    var vh = window.innerHeight;
    var left = Math.max(8, Math.min(vw - 264, rect.left - 180));
    var top = Math.max(8, Math.min(vh - 370, rect.bottom + 4));
    pop.style.left = left + 'px';
    pop.style.top = top + 'px';
    pop.classList.remove('hidden');

    var cur = state.colFilters[col.name] || null;
    pop.innerHTML =
      '<div class="cf-hdr"><span>Filter: ' + escHtml(col.displayName) + '</span>' +
      '<button class="ldb-icon-btn" id="cf-close" aria-label="Close">' + CLOSE_SVG + '</button></div>' +
      '<div class="cf-body" id="cf-body"></div>';
    pop.querySelector('#cf-close').addEventListener('click', closeColFilterPop);
    var body = pop.querySelector('#cf-body');

    if (col.type === 'image') {
      var imgBtns = document.createElement('div');
      imgBtns.className = 'cf-img-btns';
      [
        { label: 'All rows', op: '' },
        { label: 'Has image', op: 'not_empty' },
        { label: 'Empty (no image)', op: 'empty' }
      ].forEach(function (item) {
        var b = document.createElement('button');
        var active = (item.op === '' && !cur) || (cur && cur.op === item.op);
        b.className = 'ldb-btn' + (active ? ' active' : '');
        b.textContent = item.label;
        b.addEventListener('click', function () {
          if (!item.op) delete state.colFilters[col.name];
          else state.colFilters[col.name] = { op: item.op };
          closeColFilterPop();
          state.page = 1;
          void queryRows();
        });
        imgBtns.appendChild(b);
      });
      body.appendChild(imgBtns);
      return;
    }

    var fromIn = null;
    var toIn = null;
    if (col.type === 'date') {
      var dBox = document.createElement('div');
      dBox.className = 'cf-date-row';
      dBox.innerHTML = '<span>From</span><input id="cf-from" class="ldb-input mono" type="date" />' +
        '<span>To</span><input id="cf-to" class="ldb-input mono" type="date" />';
      fromIn = dBox.querySelector('#cf-from');
      toIn = dBox.querySelector('#cf-to');
      if (cur && cur.op === 'range') {
        fromIn.value = cur.from || '';
        toIn.value = cur.to || '';
      }
      body.appendChild(dBox);
    }

    var searchIn = document.createElement('input');
    searchIn.className = 'ldb-input';
    searchIn.placeholder = 'Search values...';
    body.appendChild(searchIn);

    var actRow = document.createElement('div');
    actRow.className = 'cf-actions-row';
    actRow.innerHTML = '<button class="cf-link-btn" id="cf-sel-all">Select All</button> · <button class="cf-link-btn" id="cf-sel-none">Clear</button>';
    body.appendChild(actRow);

    var listEl = document.createElement('div');
    listEl.className = 'cf-list';
    listEl.innerHTML = '<div class="cf-note" style="padding:6px;">Loading values...</div>';
    body.appendChild(listEl);

    var noteEl = document.createElement('div');
    noteEl.className = 'cf-note hidden';
    body.appendChild(noteEl);

    var ftr = document.createElement('div');
    ftr.className = 'cf-ftr';
    ftr.innerHTML = '<button class="ldb-mini-btn" id="cf-reset">Clear Filter</button><button class="ldb-btn primary compact" id="cf-apply">Apply</button>';
    pop.appendChild(ftr);

    var selectedSet = new Set();
    var hasInitialIn = cur && cur.op === 'in' && Array.isArray(cur.values);
    if (hasInitialIn) {
      cur.values.forEach(function (v) { selectedSet.add(v); });
    }
    var loadedItems = [];
    var reqSeq = 0;

    function renderItems() {
      listEl.innerHTML = '';
      if (loadedItems.length === 0) {
        listEl.innerHTML = '<div class="cf-note" style="padding:6px;">No matching values</div>';
        return;
      }
      loadedItems.forEach(function (it) {
        var lbl = document.createElement('label');
        lbl.className = 'cf-item';
        var cb = document.createElement('input');
        cb.type = 'checkbox';
        cb.checked = selectedSet.has(it.value);
        cb.addEventListener('change', function () {
          if (cb.checked) selectedSet.add(it.value);
          else selectedSet.delete(it.value);
        });
        var valSpan = document.createElement('span');
        valSpan.className = 'cf-val' + (it.value === '' ? ' blank' : '');
        valSpan.textContent = it.value === '' ? '(Blank)' : (col.type === 'checkbox' ? (it.value === '1' ? 'Yes' : 'No') : it.value);
        valSpan.title = valSpan.textContent;
        var cntSpan = document.createElement('span');
        cntSpan.className = 'cf-cnt mono';
        cntSpan.textContent = String(it.count);
        lbl.appendChild(cb);
        lbl.appendChild(valSpan);
        lbl.appendChild(cntSpan);
        listEl.appendChild(lbl);
      });
    }

    async function fetchDistinct(q) {
      var mySeq = ++reqSeq;
      try {
        var url = '/api/localdb/dbs/' + encodeURIComponent(state.activeDb) +
          '/tables/' + encodeURIComponent(state.activeTable) +
          '/distinct/' + encodeURIComponent(col.name) +
          (q ? '?q=' + encodeURIComponent(q) : '');
        var res = await apiJSON(url);
        if (mySeq !== reqSeq) return;
        loadedItems = res.items || [];
        if (!hasInitialIn && !q && selectedSet.size === 0 && !cur) {
          loadedItems.forEach(function (it) { selectedSet.add(it.value); });
        }
        renderItems();
        noteEl.classList.toggle('hidden', !res.hasMore);
        if (res.hasMore) noteEl.textContent = 'Showing top 300 values. Narrow with search.';
      } catch (e) {
        if (mySeq !== reqSeq) return;
        listEl.innerHTML = '<div class="cf-note" style="padding:6px;color:var(--danger);">' + escHtml(e.message) + '</div>';
      }
    }

    actRow.querySelector('#cf-sel-all').addEventListener('click', function () {
      loadedItems.forEach(function (it) { selectedSet.add(it.value); });
      renderItems();
    });
    actRow.querySelector('#cf-sel-none').addEventListener('click', function () {
      selectedSet.clear();
      renderItems();
    });
    var dt = null;
    searchIn.addEventListener('input', function () {
      clearTimeout(dt);
      dt = setTimeout(function () { void fetchDistinct(searchIn.value.trim()); }, 180);
    });
    ftr.querySelector('#cf-reset').addEventListener('click', function () {
      delete state.colFilters[col.name];
      closeColFilterPop();
      state.page = 1;
      void queryRows();
    });
    ftr.querySelector('#cf-apply').addEventListener('click', function () {
      if (col.type === 'date' && (fromIn.value || toIn.value)) {
        state.colFilters[col.name] = { op: 'range', from: fromIn.value, to: toIn.value };
      } else {
        var vals = Array.from(selectedSet);
        if (vals.length === 0 || (searchIn.value.trim() === '' && vals.length === loadedItems.length)) {
          delete state.colFilters[col.name];
        } else {
          state.colFilters[col.name] = { op: 'in', values: vals };
        }
      }
      closeColFilterPop();
      state.page = 1;
      void queryRows();
    });

    await fetchDistinct('');
    searchIn.focus();
  }

  function renderGridHead() {
    var thead = $('grid-head');
    thead.innerHTML = '';
    var tr = document.createElement('tr');

    var thChk = document.createElement('th');
    thChk.className = 'chk-col';
    var chkAll = document.createElement('input');
    chkAll.type = 'checkbox';
    chkAll.checked = state.rows.length > 0 && state.rows.every(function (r) { return state.selectedRowIds.has(r._id); });
    chkAll.addEventListener('change', function () {
      if (chkAll.checked) state.rows.forEach(function (r) { state.selectedRowIds.add(r._id); });
      else state.selectedRowIds.clear();
      updateToolbarButtons();
      renderGridBody(true);
    });
    thChk.appendChild(chkAll);
    tr.appendChild(thChk);

    var thIdx = document.createElement('th');
    thIdx.className = 'idx-col';
    thIdx.textContent = '#';
    thIdx.title = 'Row number (hover a row number to see DB _id)';
    tr.appendChild(thIdx);

    if (state.showDbId) {
      var thDbId = document.createElement('th');
      thDbId.className = 'dbid-col mono';
      thDbId.textContent = '_id' + (state.sortCol === '_id' ? (state.sortDir === 'asc' ? ' ▲' : ' ▼') : '');
      thDbId.title = 'Database primary key (_id). Click to sort.';
      thDbId.addEventListener('click', function () {
        if (state.sortCol === '_id') {
          if (state.sortDir === 'asc') state.sortDir = 'desc';
          else { state.sortCol = ''; state.sortDir = 'asc'; }
        } else {
          state.sortCol = '_id';
          state.sortDir = 'asc';
        }
        void queryRows(false);
      });
      tr.appendChild(thDbId);
    }

    var thAct = document.createElement('th');
    thAct.className = 'act-col';
    thAct.title = 'Open Row Detail';
    tr.appendChild(thAct);

    state.columns.forEach(function (col, colIdx) {
      var th = document.createElement('th');
      th.style.width = (col.width || 160) + 'px';
      th.setAttribute('data-col-name', col.name);
      if (state.selectedColName === col.name) th.classList.add('col-selected');
      var sortActive = state.sortCol === col.name;
      var sortGlyph = sortActive ? (state.sortDir === 'asc' ? '▲' : '▼') : '↕';
      var hasColFilter = !!state.colFilters[col.name];
      th.innerHTML =
        '<div class="th-inner">' +
        '<span class="th-title" title="' + escHtml(col.displayName + ' (' + col.name + ') — Click header to select column') + '">' + escHtml(col.displayName) + '</span>' +
        '<span class="th-type">' + escHtml(col.type === 'checkbox' ? 'chk' : col.type) + '</span>' +
        '<button class="th-sort-btn' + (sortActive ? ' active' : '') + '" title="Sort column" aria-label="Sort column">' + sortGlyph + '</button>' +
        '<button class="th-filter-btn' + (hasColFilter ? ' active' : '') + '" title="Filter column" aria-label="Filter column">' + FILTER_SVG + '</button>' +
        '</div>' +
        '<div class="col-resizer" title="Drag to resize column"></div>';
      th.querySelector('.th-sort-btn').addEventListener('click', function (ev) {
        ev.stopPropagation();
        if (state.sortCol === col.name) {
          if (state.sortDir === 'asc') state.sortDir = 'desc';
          else { state.sortCol = ''; state.sortDir = 'asc'; }
        } else {
          state.sortCol = col.name;
          state.sortDir = 'asc';
        }
        void queryRows(false);
      });
      th.querySelector('.th-filter-btn').addEventListener('click', function (ev) {
        ev.stopPropagation();
        void openColFilterPopup(col, ev.currentTarget);
      });
      th.addEventListener('click', function (ev) {
        if (ev.target.classList.contains('col-resizer') || ev.target.closest('.th-filter-btn') || ev.target.closest('.th-sort-btn')) return;
        selectGridColumn(col.name, true);
      });
      th.addEventListener('contextmenu', function (ev) {
        ev.preventDefault();
        openColumnContextMenu(ev.clientX, ev.clientY, col, colIdx, th.querySelector('.th-filter-btn'));
      });

      var resizer = th.querySelector('.col-resizer');
      resizer.title = 'Drag to resize • Double-click to auto-fit';
      resizer.addEventListener('mousedown', function (ev) {
        ev.preventDefault();
        ev.stopPropagation();
        var startX = ev.clientX;
        var startW = col.width || th.offsetWidth || 150;
        var onMove = function (me) {
          var nw = Math.max(60, Math.min(640, startW + (me.clientX - startX)));
          col.width = nw;
          th.style.width = nw + 'px';
        };
        var onUp = function () {
          document.removeEventListener('mousemove', onMove);
          document.removeEventListener('mouseup', onUp);
          void persistColumnMeta();
        };
        document.addEventListener('mousemove', onMove);
        document.addEventListener('mouseup', onUp);
      });
      resizer.addEventListener('dblclick', function (ev) {
        ev.preventDefault();
        ev.stopPropagation();
        autoFitColumnWidth(col, th);
      });
      tr.appendChild(th);
    });
    thead.appendChild(tr);
  }

  function getGridRowHeight() {
    return state.columns.some(function (c) { return c.type === 'image'; }) ? 42 : 30;
  }

  function renderGridBody(force) {
    var tbody = $('grid-body');
    var extraCols = state.showDbId ? 4 : 3;
    if (state.rows.length === 0) {
      state.vStart = -1;
      state.vEnd = -1;
      tbody.innerHTML = '';
      var trE = document.createElement('tr');
      var tdE = document.createElement('td');
      tdE.colSpan = state.columns.length + extraCols;
      tdE.style.cssText = 'text-align:center;color:var(--muted);padding:24px;';
      tdE.textContent = 'No rows match the current filter. Click "+ Add Row" to create one.';
      trE.appendChild(tdE);
      tbody.appendChild(trE);
      syncCellBar();
      renderSelectionStats();
      return;
    }

    var gw = $('grid-wrap');
    var rowH = getGridRowHeight();
    var viewH = gw.clientHeight || 600;
    var scrollTop = gw.scrollTop || 0;
    var overscan = 14;
    var start = Math.max(0, Math.floor(scrollTop / rowH) - overscan);
    var end = Math.min(state.rows.length, Math.ceil((scrollTop + viewH) / rowH) + overscan);
    if (!force && start === state.vStart && end === state.vEnd) {
      return;
    }
    state.vStart = start;
    state.vEnd = end;
    tbody.innerHTML = '';

    var topH = start * rowH;
    var botH = Math.max(0, (state.rows.length - end) * rowH);
    var spanCols = state.columns.length + extraCols;

    if (topH > 0) {
      var trTop = document.createElement('tr');
      trTop.className = 'v-spacer';
      var tdTop = document.createElement('td');
      tdTop.colSpan = spanCols;
      tdTop.style.height = topH + 'px';
      trTop.appendChild(tdTop);
      tbody.appendChild(trTop);
    }

    for (var rIdx = start; rIdx < end; rIdx++) {
      (function (row, idx) {
      var tr = document.createElement('tr');
      if (state.selectedRowIds.has(row._id)) tr.classList.add('selected');

      // Checkbox
      var tdChk = document.createElement('td');
      tdChk.className = 'chk-col';
      var chk = document.createElement('input');
      chk.type = 'checkbox';
      chk.checked = state.selectedRowIds.has(row._id);
      chk.addEventListener('change', function () {
        if (chk.checked) state.selectedRowIds.add(row._id);
        else state.selectedRowIds.delete(row._id);
        tr.classList.toggle('selected', chk.checked);
        renderSelectionStats();
        updateToolbarButtons();
      });
      tdChk.appendChild(chk);
      tr.appendChild(tdChk);

      // Row number (with real DB _id tooltip)
      var tdIdx = document.createElement('td');
      tdIdx.className = 'idx-col mono';
      tdIdx.textContent = String(idx + 1);
      tdIdx.title = 'DB _id = ' + row._id;
      tr.appendChild(tdIdx);

      // Optional DB _id column
      if (state.showDbId) {
        var tdDbId = document.createElement('td');
        tdDbId.className = 'dbid-col mono';
        tdDbId.textContent = String(row._id);
        tr.appendChild(tdDbId);
      }

      // Open detail button
      var tdAct = document.createElement('td');
      tdAct.className = 'act-col';
      var openBtn = document.createElement('button');
      openBtn.className = 'row-open-btn';
      openBtn.title = 'Open Row Detail & Images';
      openBtn.innerHTML = '<svg viewBox="0 0 16 16" width="12" height="12" fill="none" stroke="currentColor" stroke-width="1.5"><path d="M9.5 3H13v3.5M13 3L7.5 8.5M12 9.5V13H3V4h3.5"/></svg>';
      openBtn.addEventListener('click', function () { openDrawer(row._id); });
      tdAct.appendChild(openBtn);
      tr.appendChild(tdAct);

      // Data columns
      state.columns.forEach(function (col, colIdx) {
        var td = document.createElement('td');
        td.setAttribute('data-row-id', String(row._id));
        td.setAttribute('data-col-name', col.name);
        td.setAttribute('data-r', String(idx));
        td.setAttribute('data-c', String(colIdx));
        if (state.selectedColName === col.name) td.classList.add('col-selected');
        var val = row[col.name];

        td.addEventListener('mousedown', function (ev) {
          if (ev.button !== 0) return;
          if (ev.target.closest('.cell-editor, .fill-handle, input[type="checkbox"], .thumb-btn, .img-add-btn, .img-more-badge')) return;
          if (state.selectedColName) clearColSelectedDOM();
          state.drawerFocusCol = '';
          if (ev.shiftKey) {
            var anchor = getAnchorIndices();
            if (anchor) {
              setSelection(anchor.r, anchor.c, idx, colIdx, { noScroll: true });
            } else {
              setSelection(idx, colIdx, idx, colIdx, { noScroll: true });
            }
            ev.preventDefault();
            return;
          }
          setSelection(idx, colIdx, idx, colIdx, { noScroll: true });
          startRangeDrag();
        });
        td.addEventListener('contextmenu', function (ev) {
          ev.preventDefault();
          var curRange = getNormalizedRange();
          var inExistingRange = curRange &&
            (curRange.maxR > curRange.minR || curRange.maxC > curRange.minC) &&
            idx >= curRange.minR && idx <= curRange.maxR &&
            colIdx >= curRange.minC && colIdx <= curRange.maxC;
          if (!inExistingRange) {
            if (state.selectedColName) clearColSelectedDOM();
            setSelection(idx, colIdx, idx, colIdx, { noScroll: true, noFocus: true });
          }
          state.drawerFocusCol = '';
          openRowContextMenu(ev.clientX, ev.clientY, row, col);
        });

        if (col.type === 'image') {
          td.classList.add('img-td');
          wireImageDropZone(td, row._id, col.name);
          var ids = parseIDs(val);
          var wrap = document.createElement('div');
          wrap.className = 'img-cell';
          var maxShow = 2;
          ids.slice(0, maxShow).forEach(function (attId, i) {
            var tb = document.createElement('button');
            tb.className = 'thumb-btn';
            tb.title = 'Click to view full image';
            tb.innerHTML = '<img loading="lazy" alt="thumb" src="' + attUrl(attId, true, false) + '" />';
            tb.addEventListener('click', function (ev) {
              ev.stopPropagation();
              openLightbox(ids, i, row._id, col.name);
            });
            wrap.appendChild(tb);
          });
          if (ids.length > maxShow) {
            var badge = document.createElement('span');
            badge.className = 'img-more-badge mono';
            badge.textContent = '+' + (ids.length - maxShow);
            badge.addEventListener('click', function (ev) {
              ev.stopPropagation();
              openLightbox(ids, maxShow, row._id, col.name);
            });
            wrap.appendChild(badge);
          }
          var addImgBtn = document.createElement('button');
          addImgBtn.className = 'img-add-btn';
          addImgBtn.title = 'Add image (or press Ctrl+V with cell selected)';
          addImgBtn.innerHTML = '<svg viewBox="0 0 16 16" width="11" height="11" fill="none" stroke="currentColor" stroke-width="1.8"><path d="M8 3v10M3 8h10"/></svg>';
          addImgBtn.addEventListener('click', function (ev) {
            ev.stopPropagation();
            triggerImagePicker(row._id, col.name);
          });
          wrap.appendChild(addImgBtn);
          td.appendChild(wrap);
        } else if (col.type === 'checkbox') {
          td.style.textAlign = 'center';
          var cb = document.createElement('input');
          cb.type = 'checkbox';
          cb.checked = String(val) === '1' || val === true;
          cb.addEventListener('change', function () {
            void saveCell(row._id, col.name, cb.checked ? 1 : 0);
          });
          td.appendChild(cb);
        } else if (col.type === 'select') {
          var sVal = val == null ? '' : String(val);
          if (sVal) {
            var opt = (col.options || []).find(function (o) { return o.label === sVal; });
            var pill = document.createElement('span');
            pill.className = 'tag-pill';
            pill.textContent = sVal;
            if (opt && opt.color) {
              pill.style.color = opt.color;
              pill.style.backgroundColor = opt.color + '1A';
              pill.style.borderColor = opt.color + '66';
            }
            td.appendChild(pill);
          }
          td.addEventListener('dblclick', function () { startCellEdit(td, row, col); });
        } else if (col.type === 'number') {
          var spanN = document.createElement('span');
          spanN.className = 'cell-num mono';
          spanN.textContent = val == null ? '' : String(val);
          td.appendChild(spanN);
          td.addEventListener('dblclick', function () { startCellEdit(td, row, col); });
        } else {
          var rawText = val == null ? '' : String(val);
          if (col.type !== 'date' && rawText.indexOf('\n') >= 0) {
            var nlLines = rawText.replace(/\r/g, '').split('\n');
            var firstLine = nlLines.find(function (l) { return l.trim().length > 0; }) || nlLines[0] || '';
            var mlWrap = document.createElement('div');
            mlWrap.className = 'cell-ml-wrap';
            var mlText = document.createElement('span');
            mlText.className = 'cell-text-preview';
            mlText.textContent = firstLine;
            var mlBadge = document.createElement('span');
            mlBadge.className = 'cell-ml-badge mono';
            mlBadge.textContent = '+' + (nlLines.length - 1);
            mlWrap.appendChild(mlText);
            mlWrap.appendChild(mlBadge);
            td.title = rawText;
            td.appendChild(mlWrap);
          } else {
            var spanT = document.createElement('span');
            spanT.className = 'cell-text-preview' + (col.type === 'date' ? ' mono' : '');
            spanT.textContent = rawText;
            spanT.title = rawText;
            td.appendChild(spanT);
          }
          td.addEventListener('dblclick', function () { startCellEdit(td, row, col); });
        }
        tr.appendChild(td);
      });
      tr.addEventListener('contextmenu', function (ev) {
        if (ev.target.closest('td[data-col-name]')) return;
        ev.preventDefault();
        openRowContextMenu(ev.clientX, ev.clientY, row, null);
      });
      tbody.appendChild(tr);
      })(state.rows[rIdx], rIdx);
    }

    if (botH > 0) {
      var trBot = document.createElement('tr');
      trBot.className = 'v-spacer';
      var tdBot = document.createElement('td');
      tdBot.colSpan = spanCols;
      tdBot.style.height = botH + 'px';
      trBot.appendChild(tdBot);
      tbody.appendChild(trBot);
    }
    applySelectionDOM();
  }

  function autoFitColumnWidth(col, th) {
    if (!measureCanvas) measureCanvas = document.createElement('canvas');
    var ctx = measureCanvas.getContext('2d');
    var headerFont = '600 11.5px -apple-system, BlinkMacSystemFont, "Segoe UI", system-ui, sans-serif';
    ctx.font = headerFont;
    var bestW = ctx.measureText(col.displayName || col.name || '').width + 78;
    if (col.type === 'checkbox') {
      bestW = Math.max(bestW, 72);
    } else if (col.type === 'image') {
      var maxImgs = 1;
      var scanN = Math.min(state.rows.length, 300);
      for (var ii = 0; ii < scanN; ii++) {
        var n = parseIDs(state.rows[ii][col.name]).length;
        if (n > maxImgs) maxImgs = n;
      }
      var shown = Math.min(2, Math.max(1, maxImgs));
      bestW = Math.max(bestW, shown * 50 + 36 + (maxImgs > 2 ? 26 : 0));
    } else {
      ctx.font = (col.type === 'number' || col.type === 'date')
        ? '12px ui-monospace, SFMono-Regular, Menlo, Consolas, monospace'
        : '12px -apple-system, BlinkMacSystemFont, "Segoe UI", system-ui, sans-serif';
      var pad = col.type === 'select' ? 30 : 20;
      var limit = Math.min(state.rows.length, 300);
      for (var r = 0; r < limit; r++) {
        var v = state.rows[r][col.name];
        if (v == null || v === '') continue;
        var s = String(v);
        if (s.indexOf('\n') >= 0) {
          var lines = s.replace(/\r/g, '').split('\n');
          for (var l = 0; l < lines.length; l++) {
            var lw = ctx.measureText(lines[l]).width + pad + 26;
            if (lw > bestW) bestW = lw;
          }
        } else {
          var cw = ctx.measureText(s).width + pad;
          if (cw > bestW) bestW = cw;
        }
      }
    }
    var clamped = Math.max(70, Math.min(520, Math.ceil(bestW)));
    col.width = clamped;
    if (th) th.style.width = clamped + 'px';
    void persistColumnMeta();
    toast('Auto-fit "' + col.displayName + '" (' + clamped + 'px)', '', 1200);
  }

  function startCellEdit(td, row, col, initialChar) {
    if (col.type === 'image' || col.type === 'checkbox') return;
    if (td.querySelector('.cell-editor')) return;
    var rIdx = state.rows.findIndex(function (r) { return r._id === row._id; });
    var cIdx = state.columns.findIndex(function (c) { return c.name === col.name; });
    var oldVal = row[col.name] == null ? '' : String(row[col.name]);
    var isMulti = col.type !== 'select' && col.type !== 'date' && col.type !== 'number';
    var hasInit = initialChar != null;
    state.editingCell = { rowId: row._id, colName: col.name };
    var editor;
    if (col.type === 'select') {
      editor = document.createElement('select');
      editor.className = 'cell-editor';
      var blank = document.createElement('option');
      blank.value = '';
      blank.textContent = '(none)';
      editor.appendChild(blank);
      var matchedOpt = '';
      (col.options || []).forEach(function (o) {
        var opt = document.createElement('option');
        opt.value = o.label;
        opt.textContent = o.label;
        if (hasInit && !matchedOpt && o.label.toLowerCase().indexOf(initialChar.toLowerCase()) === 0) {
          matchedOpt = o.label;
        }
        editor.appendChild(opt);
      });
      editor.value = hasInit && matchedOpt ? matchedOpt : oldVal;
    } else if (isMulti) {
      editor = document.createElement('textarea');
      editor.className = 'cell-editor cell-editor-multi';
      editor.title = 'Enter: Save & move down • Shift+Enter / Alt+Enter: New line • Tab: Next cell • Esc: Cancel';
      editor.value = hasInit ? initialChar : oldVal;
      td.classList.add('cell-editing-multi');
      var gwRect = $('grid-wrap').getBoundingClientRect();
      var tdRect = td.getBoundingClientRect();
      if (gwRect.bottom - tdRect.top < 110) {
        editor.classList.add('open-up');
      }
    } else {
      editor = document.createElement('input');
      editor.className = 'cell-editor mono';
      editor.type = col.type === 'date' ? 'date' : 'number';
      if (col.type === 'number') editor.step = 'any';
      editor.value = (hasInit && col.type === 'number') ? initialChar : oldVal;
    }
    var done = false;
    var moveAfter = function (dir) {
      if (dir === 'none' || rIdx < 0 || cIdx < 0) return;
      if (dir === 'stay') {
        setSelection(rIdx, cIdx, rIdx, cIdx);
      } else if (dir === 'down') {
        var nr = Math.min(state.rows.length - 1, rIdx + 1);
        setSelection(nr, cIdx, nr, cIdx);
      } else if (dir === 'up') {
        var ur = Math.max(0, rIdx - 1);
        setSelection(ur, cIdx, ur, cIdx);
      } else if (dir === 'right') {
        var nc = cIdx + 1;
        var nrr = rIdx;
        if (nc >= state.columns.length) { nc = 0; nrr = Math.min(state.rows.length - 1, rIdx + 1); }
        setSelection(nrr, nc, nrr, nc);
      } else if (dir === 'left') {
        var lc = cIdx - 1;
        var lrr = rIdx;
        if (lc < 0) { lc = state.columns.length - 1; lrr = Math.max(0, rIdx - 1); }
        setSelection(lrr, lc, lrr, lc);
      }
    };
    var commit = async function (save, moveDir) {
      if (done) return;
      done = true;
      var nextVal = editor.value;
      state.editingCell = null;
      editor.remove();
      td.classList.remove('cell-editing-multi');
      if (save && nextVal !== oldVal) {
        await applyBulkCellChanges(
          { updates: [{ rowId: row._id, colName: col.name, value: coerceLocalVal(col, nextVal) }] },
          'Edit Cell',
          { focus: rIdx >= 0 && cIdx >= 0 ? { r: rIdx, c: cIdx } : null, noRefocus: moveDir === 'none' }
        );
      } else if (moveDir !== 'none') {
        renderGridBody(true);
      }
      moveAfter(moveDir || 'none');
    };
    editor.addEventListener('blur', function () { void commit(true, 'none'); });
    editor.addEventListener('keydown', function (ev) {
      if (ev.key === 'Escape') { ev.preventDefault(); ev.stopPropagation(); void commit(false, 'stay'); return; }
      if (ev.key === 'Tab') { ev.preventDefault(); ev.stopPropagation(); void commit(true, ev.shiftKey ? 'left' : 'right'); return; }
      if (isMulti) {
        if (ev.key === 'Enter' && ev.altKey) {
          ev.preventDefault();
          var s = editor.selectionStart || 0;
          var e = editor.selectionEnd || 0;
          editor.value = editor.value.slice(0, s) + '\n' + editor.value.slice(e);
          editor.setSelectionRange(s + 1, s + 1);
          return;
        }
        if (ev.key === 'Enter' && ev.shiftKey) {
          return; // allow native newline
        }
        if (ev.key === 'Enter') {
          ev.preventDefault();
          ev.stopPropagation();
          void commit(true, 'down');
        }
      } else if (ev.key === 'Enter') {
        ev.preventDefault();
        ev.stopPropagation();
        void commit(true, ev.shiftKey ? 'up' : 'down');
      }
    });
    td.appendChild(editor);
    editor.focus();
    if (isMulti) {
      editor.setSelectionRange(editor.value.length, editor.value.length);
    } else if (col.type === 'number' && hasInit) {
      try { editor.setSelectionRange(editor.value.length, editor.value.length); } catch (e) {}
    } else if (editor.select && col.type !== 'date' && col.type !== 'select') {
      editor.select();
    }
  }

  function coerceLocalVal(col, raw) {
    if (!col) return raw == null ? '' : String(raw);
    if (col.type === 'number') {
      if (raw == null) return null;
      var s = String(raw).trim();
      if (s === '') return null;
      var n = Number(s.replace(/,/g, ''));
      return isFinite(n) ? n : s;
    }
    if (col.type === 'checkbox') {
      if (raw === 1 || raw === true) return 1;
      var sv = String(raw == null ? '' : raw).trim().toLowerCase();
      return (sv === '1' || sv === 'true' || sv === 'yes') ? 1 : 0;
    }
    return raw == null ? '' : String(raw);
  }

  function valuesEqualForCol(col, a, b) {
    if (col && col.type === 'number') {
      var aEmpty = a == null || String(a).trim() === '';
      var bEmpty = b == null || String(b).trim() === '';
      if (aEmpty && bEmpty) return true;
      if (aEmpty || bEmpty) return false;
      return String(a) === String(b);
    }
    if (col && col.type === 'checkbox') {
      return coerceLocalVal(col, a) === coerceLocalVal(col, b);
    }
    return String(a == null ? '' : a) === String(b == null ? '' : b);
  }

  function clearUndoHistory() {
    state.undoStack = [];
    state.redoStack = [];
    updateToolbarButtons();
  }

  async function applyBulkCellChanges(spec, label, opts) {
    opts = opts || {};
    var rowMap = {};
    for (var i = 0; i < state.rows.length; i++) rowMap[state.rows[i]._id] = state.rows[i];
    var colMap = {};
    for (var ci = 0; ci < state.columns.length; ci++) colMap[state.columns[ci].name] = state.columns[ci];

    var beforeByRow = {};
    var afterByRow = {};
    var updateOrder = [];
    var rawUpdates = (spec && spec.updates) || [];
    for (var u = 0; u < rawUpdates.length; u++) {
      var it = rawUpdates[u];
      var row = rowMap[it.rowId];
      var col = colMap[it.colName];
      if (!row || !col || col.type === 'image') continue;
      var coerced = coerceLocalVal(col, it.value);
      var oldRaw = row[col.name];
      if (valuesEqualForCol(col, oldRaw, coerced)) continue;
      if (!afterByRow[it.rowId]) {
        beforeByRow[it.rowId] = {};
        afterByRow[it.rowId] = {};
        updateOrder.push(it.rowId);
      }
      beforeByRow[it.rowId][col.name] = oldRaw == null ? (col.type === 'number' ? null : (col.type === 'checkbox' ? 0 : '')) : oldRaw;
      afterByRow[it.rowId][col.name] = coerced;
    }

    var updatesBefore = updateOrder.map(function (id) { return { id: id, values: beforeByRow[id] }; });
    var updatesAfter = updateOrder.map(function (id) { return { id: id, values: afterByRow[id] }; });

    var rawInserts = (spec && spec.inserts) || [];
    var insertsAfter = [];
    for (var k = 0; k < rawInserts.length; k++) {
      var rec = rawInserts[k];
      var cleanRec = {};
      var hasAny = false;
      Object.keys(rec).forEach(function (cn) {
        var cDef = colMap[cn];
        if (!cDef || cDef.type === 'image') return;
        cleanRec[cn] = coerceLocalVal(cDef, rec[cn]);
        hasAny = true;
      });
      if (hasAny) insertsAfter.push(cleanRec);
    }

    if (updatesAfter.length === 0 && insertsAfter.length === 0) {
      return { changed: false, updated: 0, inserted: 0, insertedIds: [] };
    }

    try {
      var res = await apiJSON(
        '/api/localdb/dbs/' + encodeURIComponent(state.activeDb) +
        '/tables/' + encodeURIComponent(state.activeTable) + '/rows/bulk',
        { method: 'PATCH', body: { updates: updatesAfter, inserts: insertsAfter } }
      );
      var insertedIds = Array.isArray(res.insertedIds) ? res.insertedIds : [];
      state.undoStack.push({
        label: label || 'Edit',
        updatesBefore: updatesBefore,
        updatesAfter: updatesAfter,
        insertsAfter: insertsAfter,
        insertedIds: insertedIds,
        focus: opts.focus || getAnchorIndices()
      });
      if (state.undoStack.length > MAX_UNDO) state.undoStack.shift();
      state.redoStack = [];

      if (insertsAfter.length > 0) {
        await loadTables(state.activeTable);
      } else {
        updatesAfter.forEach(function (upd) {
          var rObj = rowMap[upd.id];
          if (!rObj) return;
          Object.keys(upd.values).forEach(function (cn) { rObj[cn] = upd.values[cn]; });
        });
        renderGridBody(true);
        if (state.drawerRowId != null && afterByRow[state.drawerRowId]) renderDrawer();
      }
      updateToolbarButtons();
      syncCellBar();
      renderSelectionStats();
      return { changed: true, updated: res.updated || 0, inserted: res.inserted || 0, insertedIds: insertedIds };
    } catch (e) {
      toast((label || 'Save') + ' failed: ' + e.message, 'error');
      renderGridBody(true);
      return { changed: false, error: e };
    }
  }

  async function saveCell(rowId, colName, value, label) {
    return applyBulkCellChanges({ updates: [{ rowId: rowId, colName: colName, value: value }] }, label || 'Edit Cell');
  }

  async function performUndo() {
    if (undoBusy || state.undoStack.length === 0 || !state.activeDb || !state.activeTable) return;
    undoBusy = true;
    updateToolbarButtons();
    var entry = state.undoStack.pop();
    try {
      await apiJSON(
        '/api/localdb/dbs/' + encodeURIComponent(state.activeDb) +
        '/tables/' + encodeURIComponent(state.activeTable) + '/rows/bulk',
        { method: 'PATCH', body: { updates: entry.updatesBefore, deletes: entry.insertedIds || [] } }
      );
      state.redoStack.push(entry);
      if (entry.insertedIds && entry.insertedIds.length > 0) {
        await loadTables(state.activeTable);
      } else {
        var rowMap = {};
        state.rows.forEach(function (r) { rowMap[r._id] = r; });
        entry.updatesBefore.forEach(function (upd) {
          var rObj = rowMap[upd.id];
          if (!rObj) return;
          Object.keys(upd.values).forEach(function (cn) { rObj[cn] = upd.values[cn]; });
        });
        renderGridBody(true);
        if (state.drawerRowId != null) renderDrawer();
      }
      if (entry.focus && entry.focus.r < state.rows.length && entry.focus.c < state.columns.length) {
        setSelection(entry.focus.r, entry.focus.c, entry.focus.r, entry.focus.c);
      }
      toast('Undo: ' + entry.label, '', 1400);
    } catch (e) {
      state.undoStack.push(entry);
      toast('Undo failed: ' + e.message, 'error');
    } finally {
      undoBusy = false;
      updateToolbarButtons();
    }
  }

  async function performRedo() {
    if (undoBusy || state.redoStack.length === 0 || !state.activeDb || !state.activeTable) return;
    undoBusy = true;
    updateToolbarButtons();
    var entry = state.redoStack.pop();
    try {
      var res = await apiJSON(
        '/api/localdb/dbs/' + encodeURIComponent(state.activeDb) +
        '/tables/' + encodeURIComponent(state.activeTable) + '/rows/bulk',
        { method: 'PATCH', body: { updates: entry.updatesAfter, inserts: entry.insertsAfter || [] } }
      );
      entry.insertedIds = Array.isArray(res.insertedIds) ? res.insertedIds : [];
      state.undoStack.push(entry);
      if (entry.insertsAfter && entry.insertsAfter.length > 0) {
        await loadTables(state.activeTable);
      } else {
        var rowMap = {};
        state.rows.forEach(function (r) { rowMap[r._id] = r; });
        entry.updatesAfter.forEach(function (upd) {
          var rObj = rowMap[upd.id];
          if (!rObj) return;
          Object.keys(upd.values).forEach(function (cn) { rObj[cn] = upd.values[cn]; });
        });
        renderGridBody(true);
        if (state.drawerRowId != null) renderDrawer();
      }
      if (entry.focus && entry.focus.r < state.rows.length && entry.focus.c < state.columns.length) {
        setSelection(entry.focus.r, entry.focus.c, entry.focus.r, entry.focus.c);
      }
      toast('Redo: ' + entry.label, '', 1400);
    } catch (e) {
      state.redoStack.push(entry);
      toast('Redo failed: ' + e.message, 'error');
    } finally {
      undoBusy = false;
      updateToolbarButtons();
    }
  }

  function renderPager() {
    var hasMore = state.rows.length < state.total;
    if (hasMore) {
      $('pager-info').textContent = state.rows.length.toLocaleString() + ' of ' + state.total.toLocaleString() + ' row(s) loaded (' + state.elapsedMs + ' ms)';
    } else {
      $('pager-info').textContent = state.total.toLocaleString() + ' row(s) loaded (' + state.elapsedMs + ' ms)';
    }
    $('btn-load-more').classList.toggle('hidden', !hasMore);
    $('btn-load-all').classList.toggle('hidden', !hasMore);
    $('btn-toggle-id').classList.toggle('active', state.showDbId);
  }

  // ===== Context Menu Helpers =====
  function closeCtxMenu() {
    var m = $('ctx-menu');
    if (m) { m.classList.add('hidden'); m.innerHTML = ''; }
  }

  function openCtxMenu(x, y, items) {
    var m = $('ctx-menu');
    m.innerHTML = '';
    items.forEach(function (it) {
      if (it.sep) {
        var sep = document.createElement('div');
        sep.className = 'ctx-sep';
        m.appendChild(sep);
        return;
      }
      var b = document.createElement('button');
      b.className = 'ctx-item' + (it.danger ? ' danger' : '');
      b.textContent = it.label;
      b.disabled = !!it.disabled;
      b.addEventListener('click', function () {
        closeCtxMenu();
        if (it.onClick) void it.onClick();
      });
      m.appendChild(b);
    });
    m.classList.remove('hidden');
    var mw = m.offsetWidth || 180;
    var mh = m.offsetHeight || 160;
    m.style.left = Math.max(6, Math.min(window.innerWidth - mw - 6, x)) + 'px';
    m.style.top = Math.max(6, Math.min(window.innerHeight - mh - 6, y)) + 'px';
  }

  function openInsertColumnModal(insertAt, labelTitle) {
    var wrap = document.createElement('div');
    wrap.style.cssText = 'display:flex;flex-direction:column;gap:10px;';
    wrap.innerHTML =
      '<div class="form-row"><label>Column Name</label><input id="ic-name" class="ldb-input" placeholder="e.g. Remarks" /></div>' +
      '<div class="form-row"><label>Type</label><select id="ic-type" class="ldb-select">' +
      '<option value="text">text</option><option value="number">number</option>' +
      '<option value="date">date</option><option value="select">select</option>' +
      '<option value="image">image</option><option value="checkbox">checkbox</option>' +
      '</select></div>';
    var inp = wrap.querySelector('#ic-name');
    var submit = async function () {
      var nm = inp.value.trim();
      var tp = wrap.querySelector('#ic-type').value;
      if (!nm) return toast('Enter a column name', 'error');
      try {
        await apiJSON(
          '/api/localdb/dbs/' + encodeURIComponent(state.activeDb) +
          '/tables/' + encodeURIComponent(state.activeTable) + '/columns',
          { method: 'POST', body: { displayName: nm, type: tp, insertAt: insertAt } }
        );
        closeModal();
        clearUndoHistory();
        toast('Inserted column ' + nm, 'success');
        await loadTables(state.activeTable);
      } catch (e) {
        toast('Insert column failed: ' + e.message, 'error');
      }
    };
    inp.addEventListener('keydown', function (ev) { if (ev.key === 'Enter') void submit(); });
    openModal(labelTitle, wrap, [
      { label: 'Cancel', onClick: closeModal },
      { label: 'Insert', className: 'primary', onClick: submit }
    ]);
    setTimeout(function () { inp.focus(); }, 20);
  }

  function clearColSelectedDOM() {
    state.selectedColName = '';
    var headSel = $('grid-head').querySelectorAll('th.col-selected');
    for (var i = 0; i < headSel.length; i++) headSel[i].classList.remove('col-selected');
    var bodySel = $('grid-body').querySelectorAll('td.col-selected');
    for (var j = 0; j < bodySel.length; j++) bodySel[j].classList.remove('col-selected');
  }

  function selectGridColumn(colName, toggle) {
    if (toggle && state.selectedColName === colName) {
      clearColSelectedDOM();
      state.selection = null;
      applySelectionDOM();
      return;
    }
    state.selectedColName = colName;
    state.selectedRowIds.clear();
    var chks = $('grid-body').querySelectorAll('tr.selected');
    for (var i = 0; i < chks.length; i++) {
      chks[i].classList.remove('selected');
      var cb = chks[i].querySelector('td.chk-col input[type="checkbox"]');
      if (cb) cb.checked = false;
    }
    var hdrChk = $('grid-head').querySelector('th.chk-col input[type="checkbox"]');
    if (hdrChk) hdrChk.checked = false;
    var colIdx = state.columns.findIndex(function (c) { return c.name === colName; });
    if (state.rows.length > 0 && colIdx >= 0) {
      state.activeCell = { rowId: state.rows[0]._id, colName: colName };
      state.selection = { r1: 0, c1: colIdx, r2: state.rows.length - 1, c2: colIdx };
    } else {
      state.selection = null;
    }
    state.drawerFocusCol = '';
    renderGridHead();
    renderGridBody(true);
    var gw = $('grid-wrap');
    if (gw && typeof gw.focus === 'function') gw.focus({ preventScroll: true });
    updateToolbarButtons();
  }

  function formatTSVCell(v) {
    if (v == null) return '';
    var s = String(v);
    if (s.indexOf('\t') >= 0 || s.indexOf('\n') >= 0 || s.indexOf('\r') >= 0 || s.indexOf('"') >= 0) {
      return '"' + s.replace(/"/g, '""') + '"';
    }
    return s;
  }

  function parseExcelTSV(text) {
    if (!text) return [];
    var rows = [];
    var row = [];
    var cell = '';
    var inQuotes = false;
    for (var i = 0; i < text.length; i++) {
      var ch = text[i];
      if (inQuotes) {
        if (ch === '"') {
          if (text[i + 1] === '"') {
            cell += '"';
            i++;
          } else {
            inQuotes = false;
          }
        } else {
          cell += ch;
        }
      } else {
        if (ch === '"' && cell.length === 0) {
          inQuotes = true;
        } else if (ch === '\t') {
          row.push(cell);
          cell = '';
        } else if (ch === '\r') {
          if (text[i + 1] === '\n') i++;
          row.push(cell);
          rows.push(row);
          row = [];
          cell = '';
        } else if (ch === '\n') {
          row.push(cell);
          rows.push(row);
          row = [];
          cell = '';
        } else {
          cell += ch;
        }
      }
    }
    if (cell.length > 0 || row.length > 0 || rows.length === 0) {
      row.push(cell);
      rows.push(row);
    }
    // Trim a single trailing empty row added by Excel copy
    if (rows.length > 1 && rows[rows.length - 1].length === 1 && rows[rows.length - 1][0] === '') {
      rows.pop();
    }
    return rows;
  }

  async function copyColumnValues(col) {
    var lines = state.rows.map(function (r) {
      var v = r[col.name];
      if (col.type === 'image') {
        var n = parseIDs(v).length;
        return n > 0 ? '[' + n + ' image(s)]' : '';
      }
      return formatTSVCell(v);
    });
    try {
      await copyTextSafe(lines.join('\n'));
      toast('Copied ' + lines.length + ' value(s) from "' + col.displayName + '"', 'success', 1800);
    } catch (e) {
      toast('Copy failed: ' + e.message, 'error');
    }
  }

  function openColumnContextMenu(x, y, col, colIdx, filterBtn) {
    openCtxMenu(x, y, [
      { label: 'Select Column', onClick: function () { selectGridColumn(col.name, false); } },
      { label: 'Copy Column', onClick: function () { void copyColumnValues(col); } },
      {
        label: 'Clear Column Values...',
        danger: true,
        disabled: col.type === 'image' || state.rows.length === 0,
        onClick: function () {
          confirmModal(
            'Clear Column Values',
            'Clear all ' + state.rows.length + ' loaded value(s) in column "' + col.displayName + '"?',
            'Clear',
            true,
            async function () {
              var clearVal = col.type === 'number' ? null : (col.type === 'checkbox' ? 0 : '');
              var updates = state.rows.map(function (r) {
                return { rowId: r._id, colName: col.name, value: clearVal };
              });
              var res = await applyBulkCellChanges({ updates: updates }, 'Clear Column');
              if (res && !res.error) {
                toast('Cleared ' + (res.updated || 0) + ' row(s)', 'success', 2000);
              }
            }
          );
        }
      },
      { sep: true },
      { label: 'Insert Column Left...', onClick: function () { openInsertColumnModal(colIdx, 'Insert Column Left of "' + col.displayName + '"'); } },
      { label: 'Insert Column Right...', onClick: function () { openInsertColumnModal(colIdx + 1, 'Insert Column Right of "' + col.displayName + '"'); } },
      { sep: true },
      { label: 'Filter Column...', onClick: function () { if (filterBtn) void openColFilterPopup(col, filterBtn); } },
      { label: 'Sort Ascending', onClick: function () { state.sortCol = col.name; state.sortDir = 'asc'; void queryRows(false); } },
      { label: 'Sort Descending', onClick: function () { state.sortCol = col.name; state.sortDir = 'desc'; void queryRows(false); } },
      { label: 'Reset Order (Natural)', disabled: !state.sortCol, onClick: function () { state.sortCol = ''; state.sortDir = 'asc'; void queryRows(false); } },
      { sep: true },
      {
        label: 'Delete Column',
        danger: true,
        disabled: state.columns.length <= 1,
        onClick: function () {
          confirmModal('Delete Column', 'Delete column "' + col.displayName + '" and all its data/images?', 'Delete', true, async function () {
            try {
              await apiJSON(
                '/api/localdb/dbs/' + encodeURIComponent(state.activeDb) +
                '/tables/' + encodeURIComponent(state.activeTable) +
                '/columns/' + encodeURIComponent(col.name),
                { method: 'DELETE' }
              );
              delete state.colFilters[col.name];
              if (state.selectedColName === col.name) state.selectedColName = '';
              clearUndoHistory();
              toast('Deleted column ' + col.displayName, 'success');
              await loadTables(state.activeTable);
            } catch (e) {
              toast('Delete column failed: ' + e.message, 'error');
            }
          });
        }
      }
    ]);
  }

  async function insertRowRelative(position, anchorId, duplicateFromId) {
    try {
      var res = await apiJSON(
        '/api/localdb/dbs/' + encodeURIComponent(state.activeDb) +
        '/tables/' + encodeURIComponent(state.activeTable) + '/rows',
        { method: 'POST', body: { position: position, anchorId: anchorId, duplicateFromId: duplicateFromId || 0 } }
      );
      await queryRows(false);
      if (res.id) {
        var col = state.columns[0];
        if (col) focusGridCell(res.id, col.name);
        toast(duplicateFromId ? 'Row duplicated' : 'Row inserted ' + position, 'success', 1500);
      }
    } catch (e) {
      toast('Insert row failed: ' + e.message, 'error');
    }
  }

  function openRowContextMenu(x, y, row, col) {
    var items = [];
    var rng = getNormalizedRange();
    var isMultiRange = rng && (rng.maxR > rng.minR || rng.maxC > rng.minC);
    if (isMultiRange) {
      items.push({ label: 'Copy Range (Ctrl+C)', onClick: function () { void copyActiveSelection(); } });
      items.push({ label: 'Cut Range (Ctrl+X)', onClick: function () { void cutActiveSelection(); } });
      items.push({ label: 'Clear Range (Delete)', onClick: function () { void clearActiveRange(); } });
      if (rng.maxR > rng.minR || rng.minR > 0) {
        items.push({ label: 'Fill Down (Ctrl+D)', onClick: function () { void fillDirection('down'); } });
      }
      if (rng.maxC > rng.minC || rng.minC > 0) {
        items.push({ label: 'Fill Right (Ctrl+R)', onClick: function () { void fillDirection('right'); } });
      }
      items.push({ sep: true });
    } else {
      if (col && col.type === 'image') {
        items.push({ label: 'Paste Image from Clipboard', onClick: function () { void pasteImageFromClipboard(row._id, col.name); } });
        items.push({ label: 'Add Image...', onClick: function () { triggerImagePicker(row._id, col.name); } });
        items.push({ sep: true });
      }
      if (col) {
        items.push({ label: 'Copy Cell (Ctrl+C)', onClick: function () { void copyActiveSelection(); } });
      }
    }
    items.push({ label: 'Edit Row / Detail', onClick: function () { openDrawer(row._id); } });
    items.push({ sep: true });
    items.push({ label: 'Insert Row Above', onClick: function () { void insertRowRelative('above', row._id, 0); } });
    items.push({ label: 'Insert Row Below', onClick: function () { void insertRowRelative('below', row._id, 0); } });
    items.push({ label: 'Duplicate Row', onClick: function () { void insertRowRelative('below', row._id, row._id); } });
    items.push({ sep: true });
    items.push({
      label: 'Delete Row',
      danger: true,
      onClick: function () {
        confirmModal('Delete Row', 'Delete row _id=' + row._id + ' and its attached images?', 'Delete', true, async function () {
          try {
            await apiJSON(
              '/api/localdb/dbs/' + encodeURIComponent(state.activeDb) +
              '/tables/' + encodeURIComponent(state.activeTable) + '/rows',
              { method: 'DELETE', body: { ids: [row._id] } }
            );
            state.selectedRowIds.delete(row._id);
            if (state.drawerRowId === row._id) { state.drawerRowId = null; $('detail-drawer').classList.add('hidden'); }
            await loadTables(state.activeTable);
          } catch (e) {
            toast('Delete row failed: ' + e.message, 'error');
          }
        });
      }
    });
    openCtxMenu(x, y, items);
  }

  // ===== Row Detail Drawer =====
  function setDrawerStatus(msg) {
    var el = $('drawer-status');
    if (el) el.textContent = msg || '';
  }

  async function flushDrawerChanges(showToast) {
    if (drawerSaving || state.drawerRowId == null) return true;
    var row = state.rows.find(function (r) { return r._id === state.drawerRowId; });
    if (!row) return true;
    var patch = {};
    var changed = false;
    Object.keys(drawerReaders).forEach(function (colName) {
      var col = state.columns.find(function (c) { return c.name === colName; });
      if (!col) return;
      var nextVal = drawerReaders[colName]();
      var curVal = row[colName];
      var eq = col.type === 'checkbox'
        ? (String(nextVal) === '1') === (String(curVal) === '1')
        : String(nextVal == null ? '' : nextVal) === String(curVal == null ? '' : curVal);
      if (!eq) {
        patch[colName] = nextVal;
        changed = true;
      }
    });
    if (!changed) {
      drawerDirty = false;
      if (showToast) toast('No changes to save', '', 1200);
      return true;
    }
    drawerSaving = true;
    setDrawerStatus('Saving...');
    try {
      var res = await apiJSON(
        '/api/localdb/dbs/' + encodeURIComponent(state.activeDb) +
        '/tables/' + encodeURIComponent(state.activeTable) +
        '/rows/' + row._id,
        { method: 'PATCH', body: { values: patch } }
      );
      var idx = state.rows.findIndex(function (r) { return r._id === row._id; });
      if (idx >= 0 && res.row) state.rows[idx] = res.row;
      drawerDirty = false;
      renderGridBody(true);
      setDrawerStatus('Saved');
      if (showToast) toast('Row saved', 'success', 1500);
      return true;
    } catch (e) {
      setDrawerStatus('Save failed');
      toast('Save failed: ' + e.message, 'error', 3500);
      return false;
    } finally {
      drawerSaving = false;
    }
  }

  async function closeDrawer() {
    if (state.drawerRowId != null) {
      await flushDrawerChanges(false);
    }
    state.drawerRowId = null;
    state.drawerFocusCol = '';
    drawerReaders = {};
    drawerDirty = false;
    setDrawerStatus('');
    $('detail-drawer').classList.add('hidden');
    updateToolbarButtons();
  }

  async function openDrawer(rowId) {
    if (state.drawerRowId != null && state.drawerRowId !== rowId) {
      await flushDrawerChanges(false);
    }
    state.drawerRowId = rowId;
    var imgCol = state.columns.find(function (c) { return c.type === 'image'; });
    state.drawerFocusCol = imgCol ? imgCol.name : '';
    drawerDirty = false;
    setDrawerStatus('');
    $('detail-drawer').classList.remove('hidden');
    renderDrawer();
    updateToolbarButtons();
  }

  function renderDrawer() {
    var row = state.rows.find(function (r) { return r._id === state.drawerRowId; });
    drawerReaders = {};
    if (!row) {
      $('detail-drawer').classList.add('hidden');
      state.drawerRowId = null;
      updateToolbarButtons();
      return;
    }
    var titleSuffix = '';
    for (var ci = 0; ci < state.columns.length; ci++) {
      var cDef = state.columns[ci];
      if (cDef.type === 'text' && row[cDef.name] != null && String(row[cDef.name]).trim() !== '') {
        var txtVal = String(row[cDef.name]).trim().split('\n')[0];
        titleSuffix = txtVal.length > 40 ? txtVal.slice(0, 40) + '...' : txtVal;
        break;
      }
    }
    $('drawer-title').textContent = 'Row #' + row._id + (titleSuffix ? ' · ' + titleSuffix : '');
    var body = $('drawer-body');
    body.innerHTML = '';

    state.columns.forEach(function (col) {
      var fld = document.createElement('div');
      fld.className = 'dr-field';
      var lbl = document.createElement('label');
      lbl.className = 'dr-label';
      lbl.textContent = col.displayName;
      fld.appendChild(lbl);

      if (col.type === 'image') {
        var zone = document.createElement('div');
        zone.className = 'dr-img-zone' + (state.drawerFocusCol === col.name ? ' focused' : '');
        zone.addEventListener('click', function () {
          state.drawerFocusCol = col.name;
          state.activeCell = { rowId: row._id, colName: col.name };
          body.querySelectorAll('.dr-img-zone').forEach(function (z) { z.classList.remove('focused'); });
          zone.classList.add('focused');
        });
        wireImageDropZone(zone, row._id, col.name);
        var ids = parseIDs(row[col.name]);
        var bar = document.createElement('div');
        bar.className = 'dr-img-bar';
        var infoSpan = document.createElement('span');
        infoSpan.textContent = ids.length + ' image(s) · Ctrl+V / Drop';
        var btnGrp = document.createElement('div');
        btnGrp.style.cssText = 'display:flex;gap:4px;align-items:center;';
        var pasteBtn = document.createElement('button');
        pasteBtn.className = 'ldb-mini-btn';
        pasteBtn.textContent = 'Paste';
        pasteBtn.title = 'Paste image from clipboard';
        pasteBtn.addEventListener('click', function (ev) {
          ev.stopPropagation();
          void pasteImageFromClipboard(row._id, col.name);
        });
        var addBtn = document.createElement('button');
        addBtn.className = 'ldb-mini-btn accent';
        addBtn.textContent = '+ Add Image';
        addBtn.addEventListener('click', function (ev) {
          ev.stopPropagation();
          triggerImagePicker(row._id, col.name);
        });
        btnGrp.appendChild(pasteBtn);
        btnGrp.appendChild(addBtn);
        bar.appendChild(infoSpan);
        bar.appendChild(btnGrp);
        zone.appendChild(bar);

        if (ids.length > 0) {
          var gal = document.createElement('div');
          gal.className = 'dr-gallery';
          ids.forEach(function (attId, idx) {
            var card = document.createElement('div');
            card.className = 'dr-thumb-card';
            card.innerHTML = '<img loading="lazy" alt="attachment" src="' + attUrl(attId, true, false) + '" /><button class="dr-thumb-del" title="Delete image" aria-label="Delete image">' + CLOSE_SVG + '</button>';
            card.addEventListener('click', function (ev) {
              if (ev.target.closest('.dr-thumb-del')) return;
              openLightbox(ids, idx, row._id, col.name);
            });
            card.querySelector('.dr-thumb-del').addEventListener('click', function (ev) {
              ev.stopPropagation();
              void deleteAttachment(attId, row._id, col.name);
            });
            gal.appendChild(card);
          });
          zone.appendChild(gal);
        }
        fld.appendChild(zone);
      } else if (col.type === 'select') {
        var sel = document.createElement('select');
        sel.className = 'ldb-select';
        var bOpt = document.createElement('option');
        bOpt.value = '';
        bOpt.textContent = '(none)';
        sel.appendChild(bOpt);
        (col.options || []).forEach(function (o) {
          var opt = document.createElement('option');
          opt.value = o.label;
          opt.textContent = o.label;
          sel.appendChild(opt);
        });
        sel.value = row[col.name] == null ? '' : String(row[col.name]);
        drawerReaders[col.name] = function () { return sel.value; };
        sel.addEventListener('change', function () { drawerDirty = true; void flushDrawerChanges(false); });
        fld.appendChild(sel);
      } else if (col.type === 'checkbox') {
        var cb = document.createElement('input');
        cb.type = 'checkbox';
        cb.checked = String(row[col.name]) === '1';
        drawerReaders[col.name] = function () { return cb.checked ? 1 : 0; };
        cb.addEventListener('change', function () { drawerDirty = true; void flushDrawerChanges(false); });
        fld.appendChild(cb);
      } else if (col.type === 'date' || col.type === 'number') {
        var inp = document.createElement('input');
        inp.className = 'ldb-input mono';
        inp.type = col.type === 'date' ? 'date' : 'number';
        if (col.type === 'number') inp.step = 'any';
        inp.value = row[col.name] == null ? '' : String(row[col.name]);
        drawerReaders[col.name] = function () { return col.type === 'number' && inp.value === '' ? null : inp.value; };
        inp.addEventListener('input', function () { drawerDirty = true; setDrawerStatus('Unsaved'); });
        inp.addEventListener('blur', function () { if (drawerDirty) void flushDrawerChanges(false); });
        fld.appendChild(inp);
      } else {
        var ta = document.createElement('textarea');
        ta.value = row[col.name] == null ? '' : String(row[col.name]);
        drawerReaders[col.name] = function () { return ta.value; };
        ta.addEventListener('input', function () { drawerDirty = true; setDrawerStatus('Unsaved'); });
        ta.addEventListener('blur', function () { if (drawerDirty) void flushDrawerChanges(false); });
        fld.appendChild(ta);
      }
      body.appendChild(fld);
    });
  }

  function triggerImagePicker(rowId, colName) {
    state.pendingUpload = { rowId: rowId, colName: colName };
    var inp = $('image-file-input');
    inp.value = '';
    inp.click();
  }

  async function deleteAttachment(attId, rowId, colName) {
    try {
      var res = await apiJSON('/api/localdb/dbs/' + encodeURIComponent(state.activeDb) + '/attachments/' + encodeURIComponent(attId), { method: 'DELETE' });
      var row = state.rows.find(function (r) { return r._id === rowId; });
      if (row) row[colName] = JSON.stringify(res.ids || []);
      state.dbStats.attachmentCount = Math.max(0, (state.dbStats.attachmentCount || 0) - 1);
      renderStats();
      renderGridBody(true);
      if (state.drawerRowId === rowId) renderDrawer();
      toast('Image deleted', 'success', 1800);
      return res.ids || [];
    } catch (e) {
      toast('Delete image failed: ' + e.message, 'error');
      return null;
    }
  }

  // ===== Lightbox =====
  function openLightbox(ids, index, rowId, colName) {
    if (!ids || ids.length === 0) return;
    state.lightbox = { open: true, ids: ids.slice(), index: index, zoomed: false, rowId: rowId, colName: colName };
    $('lightbox').classList.remove('hidden');
    renderLightbox();
  }

  function closeLightbox() {
    state.lightbox.open = false;
    $('lightbox').classList.add('hidden');
  }

  function renderLightbox() {
    var lb = state.lightbox;
    var attId = lb.ids[lb.index];
    if (!attId) { closeLightbox(); return; }
    var img = $('lb-img');
    img.src = attUrl(attId, false, false);
    img.classList.toggle('zoomed', lb.zoomed);
    $('lb-zoom').textContent = lb.zoomed ? 'Fit' : '100%';
    $('lb-caption').textContent = 'Image ' + (lb.index + 1) + ' / ' + lb.ids.length + ' · ' + attId;
    $('lb-prev').classList.toggle('hidden', lb.ids.length <= 1);
    $('lb-next').classList.toggle('hidden', lb.ids.length <= 1);
  }

  // ===== Modal Helpers =====
  function openModal(title, bodyEl, footerButtons, wide) {
    $('modal-title').textContent = title;
    $('modal-box').classList.toggle('wide', !!wide);
    var body = $('modal-body');
    body.innerHTML = '';
    body.appendChild(bodyEl);
    var footer = $('modal-footer');
    footer.innerHTML = '';
    (footerButtons || []).forEach(function (b) {
      var btn = document.createElement('button');
      btn.className = 'ldb-btn' + (b.className ? ' ' + b.className : '');
      btn.textContent = b.label;
      btn.addEventListener('click', function () { b.onClick(btn); });
      footer.appendChild(btn);
    });
    $('modal-backdrop').classList.remove('hidden');
  }

  function closeModal() {
    $('modal-backdrop').classList.add('hidden');
    $('modal-body').innerHTML = '';
    $('modal-footer').innerHTML = '';
  }

  function confirmModal(title, message, okLabel, isDanger, onConfirm) {
    var wrap = document.createElement('div');
    wrap.textContent = message;
    openModal(title, wrap, [
      { label: 'Cancel', onClick: closeModal },
      { label: okLabel || 'OK', className: isDanger ? 'danger' : 'primary', onClick: async function () { closeModal(); await onConfirm(); } }
    ]);
  }

  function promptModal(title, label, initial, onOk) {
    var wrap = document.createElement('div');
    wrap.className = 'form-row';
    wrap.innerHTML = '<label>' + escHtml(label) + '</label><input class="ldb-input" type="text" />';
    var inp = wrap.querySelector('input');
    inp.value = initial || '';
    var submit = async function () {
      var val = inp.value.trim();
      if (!val) return;
      closeModal();
      await onOk(val);
    };
    inp.addEventListener('keydown', function (ev) { if (ev.key === 'Enter') void submit(); });
    openModal(title, wrap, [
      { label: 'Cancel', onClick: closeModal },
      { label: 'Save', className: 'primary', onClick: submit }
    ]);
    setTimeout(function () { inp.focus(); inp.select(); }, 20);
  }

  function openNewDBModal() {
    var wrap = document.createElement('div');
    wrap.style.cssText = 'display:flex;flex-direction:column;gap:10px;';
    wrap.innerHTML =
      '<div class="form-row"><label>Workbook Name (.db)</label><input id="nd-name" class="ldb-input" placeholder="e.g. my_data" /></div>' +
      '<div class="form-row"><label>Initial Sheet</label><div class="radio-group">' +
      '<label><input type="radio" name="nd-tpl" value="blank" checked /> Empty Workbook</label>' +
      '<label><input type="radio" name="nd-tpl" value="issues" /> Issue Tracker Template</label>' +
      '</div></div>';
    var nameIn = wrap.querySelector('#nd-name');
    var submit = async function () {
      var nm = nameIn.value.trim().replace(/\.db$/i, '');
      if (!nm) return toast('Enter a workbook name', 'error');
      var tpl = wrap.querySelector('input[name="nd-tpl"]:checked').value;
      try {
        await apiJSON('/api/localdb/dbs', { method: 'POST', body: { name: nm, template: tpl } });
        closeModal();
        toast('Created ' + nm + '.db', 'success');
        await loadDBs(nm);
      } catch (e) {
        toast('Create failed: ' + e.message, 'error');
      }
    };
    nameIn.addEventListener('keydown', function (ev) { if (ev.key === 'Enter') void submit(); });
    openModal('New SQLite Workbook', wrap, [
      { label: 'Cancel', onClick: closeModal },
      { label: 'Create Workbook', className: 'primary', onClick: submit }
    ]);
    setTimeout(function () { nameIn.focus(); nameIn.select(); }, 20);
  }

  function openNewTableModal() {
    var wrap = document.createElement('div');
    wrap.style.cssText = 'display:flex;flex-direction:column;gap:10px;';
    wrap.innerHTML =
      '<div class="form-row"><label>Sheet Name</label><input id="nt-name" class="ldb-input" placeholder="e.g. Sheet1" /></div>' +
      '<div class="form-row"><label>Template</label><div class="radio-group">' +
      '<label><input type="radio" name="nt-tpl" value="blank" checked /> Blank Sheet (Title, Notes)</label>' +
      '<label><input type="radio" name="nt-tpl" value="issues" /> Issue Tracker (9 columns + Images)</label>' +
      '</div></div>';
    var nameIn = wrap.querySelector('#nt-name');
    nameIn.value = '';
    var submit = async function () {
      var nm = nameIn.value.trim();
      if (!nm) return toast('Enter a sheet name', 'error');
      var tpl = wrap.querySelector('input[name="nt-tpl"]:checked').value;
      try {
        var tbl = await apiJSON('/api/localdb/dbs/' + encodeURIComponent(state.activeDb) + '/tables', {
          method: 'POST',
          body: { displayName: nm, template: tpl }
        });
        closeModal();
        toast('Created sheet ' + tbl.displayName, 'success');
        await loadTables(tbl.name);
      } catch (e) {
        toast('Create sheet failed: ' + e.message, 'error');
      }
    };
    nameIn.addEventListener('keydown', function (ev) { if (ev.key === 'Enter') void submit(); });
    openModal('New Sheet', wrap, [
      { label: 'Cancel', onClick: closeModal },
      { label: 'Create Sheet', className: 'primary', onClick: submit }
    ]);
    setTimeout(function () { nameIn.focus(); nameIn.select(); }, 20);
  }

  async function persistColumnMeta() {
    if (!state.activeDb || !state.activeTable) return;
    try {
      await apiJSON(
        '/api/localdb/dbs/' + encodeURIComponent(state.activeDb) +
        '/tables/' + encodeURIComponent(state.activeTable),
        {
          method: 'PATCH',
          body: {
            columns: state.columns.map(function (c, idx) {
              return {
                name: c.name,
                displayName: c.displayName,
                type: c.type,
                options: c.options || [],
                width: c.width || 150,
                sortOrder: idx
              };
            })
          }
        }
      );
    } catch (e) {
      toast('Save column layout failed: ' + e.message, 'error');
    }
  }

  function openColumnManagerModal() {
    var draft = state.columns.map(function (c) {
      return {
        name: c.name,
        displayName: c.displayName,
        type: c.type,
        width: c.width,
        isNew: false,
        options: (c.options || []).map(function (o) { return { label: o.label, color: o.color }; })
      };
    });
    var deletedNames = [];
    var container = document.createElement('div');
    container.style.cssText = 'display:flex;flex-direction:column;gap:10px;';

    var listEl = document.createElement('div');
    listEl.className = 'col-mgr-list';

    function renderList() {
      listEl.innerHTML = '';
      draft.forEach(function (col, idx) {
        var card = document.createElement('div');
        card.className = 'col-mgr-item';
        var top = document.createElement('div');
        top.className = 'col-mgr-top';
        top.innerHTML =
          '<input class="ldb-input" value="' + escHtml(col.displayName) + '" />' +
          (col.isNew ? '<span class="col-badge-new">NEW</span>' : '') +
          '<select class="ldb-select">' +
          ['text', 'number', 'date', 'select', 'image', 'checkbox'].map(function (t) {
            return '<option value="' + t + '"' + (col.type === t ? ' selected' : '') + '>' + t + '</option>';
          }).join('') +
          '</select>' +
          '<button class="ldb-mini-btn" title="Move up" ' + (idx === 0 ? 'disabled' : '') + '>Up</button>' +
          '<button class="ldb-mini-btn" title="Move down" ' + (idx === draft.length - 1 ? 'disabled' : '') + '>Dn</button>' +
          '<button class="ldb-mini-btn danger" title="Delete column" ' + (draft.length <= 1 ? 'disabled' : '') + '>Del</button>';
        var nameIn = top.querySelector('input');
        var typeSel = top.querySelector('select');
        var btns = top.querySelectorAll('button');
        nameIn.addEventListener('input', function () { col.displayName = nameIn.value; });
        typeSel.addEventListener('change', function () { col.type = typeSel.value; renderList(); });
        btns[0].addEventListener('click', function () { var t = draft[idx - 1]; draft[idx - 1] = col; draft[idx] = t; renderList(); });
        btns[1].addEventListener('click', function () { var t = draft[idx + 1]; draft[idx + 1] = col; draft[idx] = t; renderList(); });
        btns[2].addEventListener('click', function () {
          if (draft.length <= 1) return;
          if (!col.isNew && col.name) deletedNames.push(col.name);
          draft.splice(idx, 1);
          renderList();
        });
        card.appendChild(top);

        if (col.type === 'select') {
          var safeHex = function (c) { return /^#[0-9a-fA-F]{6}$/.test(c || '') ? c : '#11769C'; };
          var optsRow = document.createElement('div');
          optsRow.className = 'col-opts-row';
          (col.options || []).forEach(function (opt, oi) {
            var chip = document.createElement('span');
            chip.className = 'opt-chip';
            chip.innerHTML = '<input type="color" class="opt-color" value="' + escHtml(safeHex(opt.color)) + '" title="Change tag color" aria-label="Change tag color" />' +
              escHtml(opt.label) + '<button class="opt-x" title="Remove" aria-label="Remove">' + CLOSE_SVG + '</button>';
            var colorIn = chip.querySelector('.opt-color');
            var onColor = function () { opt.color = colorIn.value.toUpperCase(); };
            colorIn.addEventListener('input', onColor);
            colorIn.addEventListener('change', onColor);
            chip.querySelector('.opt-x').addEventListener('click', function () { col.options.splice(oi, 1); renderList(); });
            optsRow.appendChild(chip);
          });
          var newColorIn = document.createElement('input');
          newColorIn.type = 'color';
          newColorIn.className = 'opt-color-new';
          newColorIn.value = TAG_PALETTE[(col.options || []).length % TAG_PALETTE.length];
          newColorIn.title = 'Tag color';
          newColorIn.setAttribute('aria-label', 'Tag color');
          var newOptIn = document.createElement('input');
          newOptIn.className = 'ldb-input';
          newOptIn.style.cssText = 'width:110px;height:21px;font-size:11px;';
          newOptIn.placeholder = '+ Tag label';
          var addOptBtn = document.createElement('button');
          addOptBtn.className = 'ldb-mini-btn accent';
          addOptBtn.textContent = 'Add Tag';
          var addTag = function () {
            var lv = newOptIn.value.trim();
            if (!lv) return;
            if (!Array.isArray(col.options)) col.options = [];
            col.options.push({ label: lv, color: (newColorIn.value || TAG_PALETTE[col.options.length % TAG_PALETTE.length]).toUpperCase() });
            renderList();
          };
          newOptIn.addEventListener('keydown', function (ev) { if (ev.key === 'Enter') addTag(); });
          addOptBtn.addEventListener('click', addTag);
          optsRow.appendChild(newColorIn);
          optsRow.appendChild(newOptIn);
          optsRow.appendChild(addOptBtn);
          card.appendChild(optsRow);
        }
        listEl.appendChild(card);
      });
    }
    renderList();
    container.appendChild(listEl);

    // Add new column bar (stages into draft — persisted on Save Changes)
    var addBar = document.createElement('div');
    addBar.className = 'form-inline';
    addBar.style.cssText = 'border-top:1px solid var(--border);padding-top:10px;';
    addBar.innerHTML =
      '<input id="nc-name" class="ldb-input" placeholder="New column name..." />' +
      '<select id="nc-type" class="ldb-select">' +
      '<option value="text">text</option><option value="number">number</option>' +
      '<option value="date">date</option><option value="select">select</option>' +
      '<option value="image">image</option><option value="checkbox">checkbox</option>' +
      '</select>' +
      '<button id="nc-add" class="ldb-btn">+ Add to List</button>';
    var stageNewCol = function () {
      var inp = addBar.querySelector('#nc-name');
      var nm = inp.value.trim();
      var tp = addBar.querySelector('#nc-type').value;
      if (!nm) return toast('Enter a column name', 'error');
      draft.push({ name: '', displayName: nm, type: tp, width: 160, options: [], isNew: true });
      inp.value = '';
      renderList();
      listEl.scrollTop = listEl.scrollHeight;
      inp.focus();
    };
    addBar.querySelector('#nc-add').addEventListener('click', stageNewCol);
    addBar.querySelector('#nc-name').addEventListener('keydown', function (ev) {
      if (ev.key === 'Enter') { ev.preventDefault(); stageNewCol(); }
    });
    container.appendChild(addBar);

    openModal('Manage Columns — ' + (activeTableObj() ? activeTableObj().displayName : ''), container, [
      { label: 'Cancel', onClick: closeModal },
      {
        label: 'Save Changes',
        className: 'primary',
        onClick: async function (btn) {
          btn.disabled = true;
          btn.textContent = 'Saving...';
          var base = '/api/localdb/dbs/' + encodeURIComponent(state.activeDb) +
            '/tables/' + encodeURIComponent(state.activeTable);
          try {
            // 1. Add new columns first so deleting old ones never violates "last column" guard.
            for (var i = 0; i < draft.length; i++) {
              if (draft[i].isNew) {
                var added = await apiJSON(base + '/columns', {
                  method: 'POST',
                  body: {
                    displayName: draft[i].displayName.trim() || 'Column',
                    type: draft[i].type,
                    width: draft[i].width || 160,
                    options: draft[i].options || []
                  }
                });
                draft[i].name = added.name;
                draft[i].isNew = false;
              }
            }
            // 2. Delete removed columns.
            for (var d = 0; d < deletedNames.length; d++) {
              await apiJSON(base + '/columns/' + encodeURIComponent(deletedNames[d]), { method: 'DELETE' });
              delete state.colFilters[deletedNames[d]];
            }
            // 3. Persist final order, labels, types, options, widths.
            state.columns = draft.map(function (c, idx) {
              return { name: c.name, displayName: c.displayName.trim() || c.name, type: c.type, options: c.options || [], width: c.width || 160, sortOrder: idx };
            });
            await persistColumnMeta();
            closeModal();
            clearUndoHistory();
            await loadTables(state.activeTable);
            toast('Columns saved', 'success');
          } catch (e) {
            btn.disabled = false;
            btn.textContent = 'Save Changes';
            toast('Save columns failed: ' + e.message, 'error', 4500);
          }
        }
      }
    ], true);
  }

  // ===== Import Modal =====
  function openImportModal(file) {
    var curFile = file;
    var preview = null;
    var wrap = document.createElement('div');
    wrap.style.cssText = 'display:flex;flex-direction:column;gap:10px;';

    async function fetchPreview(sheetName) {
      wrap.innerHTML = '<div class="info-note">Reading file preview...</div>';
      try {
        var fd = new FormData();
        fd.append('file', curFile, curFile.name);
        if (sheetName) fd.append('sheet', sheetName);
        preview = await apiJSON('/api/localdb/import/preview', { method: 'POST', body: fd });
        renderImportBody();
      } catch (e) {
        wrap.innerHTML = '<div class="sql-err">Preview error: ' + escHtml(e.message) + '</div>';
      }
    }

    function renderImportBody() {
      wrap.innerHTML = '';
      var topRow = document.createElement('div');
      topRow.className = 'info-note mono';
      topRow.textContent = preview.fileName + ' · ' + preview.totalRows + ' row(s) · ' +
        preview.columns.length + ' col(s)' +
        (preview.embeddedImageCount > 0 ? ' · ' + preview.embeddedImageCount + ' embedded image(s) detected!' : '');
      wrap.appendChild(topRow);

      var opts = document.createElement('div');
      opts.style.cssText = 'display:grid;grid-template-columns:1fr 1fr;gap:8px;';
      var defaultName = (preview.activeSheet && preview.activeSheet !== 'CSV' && preview.activeSheet !== 'Sheet1')
        ? preview.activeSheet
        : preview.fileName.replace(/\.[^.]+$/, '');
      opts.innerHTML =
        '<div class="form-row"><label>Sheet</label><select id="imp-sheet" class="ldb-select">' +
        preview.sheets.map(function (sh) {
          return '<option value="' + escHtml(sh) + '"' + (sh === preview.activeSheet ? ' selected' : '') + '>' + escHtml(sh) + '</option>';
        }).join('') + '</select></div>' +
        '<div class="form-row"><label>Target Table Name</label><input id="imp-tbl-name" class="ldb-input" value="' + escHtml(defaultName) + '" /></div>';
      wrap.appendChild(opts);
      opts.querySelector('#imp-sheet').addEventListener('change', function (ev) {
        void fetchPreview(ev.target.value);
      });

      var imgRow = document.createElement('label');
      imgRow.className = 'form-check';
      imgRow.innerHTML = '<input id="imp-images" type="checkbox" ' + (preview.embeddedImageCount > 0 ? 'checked' : '') + ' /> Import embedded Excel images';
      if (preview.fileType === 'xlsx') wrap.appendChild(imgRow);

      (preview.columns || []).forEach(function (c, idx) {
        c.include = true;
        c.sourceIndex = idx;
      });

      var colBar = document.createElement('div');
      colBar.className = 'pv-col-bar';
      colBar.innerHTML =
        '<span id="pv-col-count"></span>' +
        '<div class="pv-col-actions">' +
        '<button type="button" id="pv-sel-all" class="ldb-mini-btn">Select All</button>' +
        '<button type="button" id="pv-sel-none" class="ldb-mini-btn">Select None</button>' +
        '</div>';
      wrap.appendChild(colBar);

      var pWrap = document.createElement('div');
      pWrap.className = 'preview-wrap';
      var tbl = document.createElement('table');
      tbl.className = 'preview-tbl';
      var hRow = '<tr>' + preview.columns.map(function (c, idx) {
        return '<th data-col-idx="' + idx + '"><div class="pv-th-wrap">' +
          '<div class="pv-th-top">' +
          '<input type="checkbox" class="pv-col-chk" data-col-idx="' + idx + '" checked title="Include column in import" />' +
          '<span class="pv-th-name" title="' + escHtml(c.displayName) + '">' + escHtml(c.displayName) + '</span>' +
          '</div>' +
          '<select class="preview-type-sel" data-col-idx="' + idx + '">' +
          ['text', 'number', 'date', 'select', 'image', 'checkbox'].map(function (t) {
            return '<option value="' + t + '"' + (c.type === t ? ' selected' : '') + '>' + t + '</option>';
          }).join('') + '</select></div></th>';
      }).join('') + '</tr>';
      var bRows = (preview.previewRows || []).map(function (r) {
        return '<tr>' + r.map(function (v, idx) {
          return '<td data-col-idx="' + idx + '" title="' + escHtml(v) + '">' + escHtml(v) + '</td>';
        }).join('') + '</tr>';
      }).join('');
      tbl.innerHTML = '<thead>' + hRow + '</thead><tbody>' + bRows + '</tbody>';

      function syncImportColUI() {
        var total = preview.columns.length;
        var kept = 0;
        preview.columns.forEach(function (c, idx) {
          var skipped = !c.include;
          if (!skipped) kept++;
          var th = tbl.querySelector('th[data-col-idx="' + idx + '"]');
          if (th) th.classList.toggle('pv-col-skipped', skipped);
          var chk = tbl.querySelector('input.pv-col-chk[data-col-idx="' + idx + '"]');
          if (chk) chk.checked = !skipped;
          var sel = tbl.querySelector('select[data-col-idx="' + idx + '"]');
          if (sel) sel.disabled = skipped;
          var tds = tbl.querySelectorAll('td[data-col-idx="' + idx + '"]');
          for (var j = 0; j < tds.length; j++) tds[j].classList.toggle('pv-col-skipped', skipped);
        });
        var cntEl = colBar.querySelector('#pv-col-count');
        if (cntEl) cntEl.textContent = 'Columns: ' + kept + ' / ' + total + ' selected';
        var impBtn = $('modal-footer').querySelector('.ldb-btn.primary');
        if (impBtn) impBtn.disabled = kept === 0;
      }

      tbl.querySelectorAll('input.pv-col-chk[data-col-idx]').forEach(function (chk) {
        chk.addEventListener('change', function () {
          var ci = parseInt(chk.getAttribute('data-col-idx'), 10);
          preview.columns[ci].include = chk.checked;
          syncImportColUI();
        });
      });
      tbl.querySelectorAll('select[data-col-idx]').forEach(function (sel) {
        sel.addEventListener('change', function () {
          var ci = parseInt(sel.getAttribute('data-col-idx'), 10);
          preview.columns[ci].type = sel.value;
        });
      });
      colBar.querySelector('#pv-sel-all').addEventListener('click', function () {
        preview.columns.forEach(function (c) { c.include = true; });
        syncImportColUI();
      });
      colBar.querySelector('#pv-sel-none').addEventListener('click', function () {
        preview.columns.forEach(function (c) { c.include = false; });
        syncImportColUI();
      });

      pWrap.appendChild(tbl);
      wrap.appendChild(pWrap);
      syncImportColUI();
    }

    openModal('Import Excel / CSV', wrap, [
      { label: 'Cancel', onClick: closeModal },
      {
        label: 'Import Now',
        className: 'primary',
        onClick: async function (btn) {
          if (!preview) return;
          btn.disabled = true;
          btn.textContent = 'Importing...';
          try {
            if (!state.activeDb) {
              var baseName = preview.fileName.replace(/\.[^.]+$/, '').replace(/[^A-Za-z0-9_-]+/g, '_').slice(0, 40) || 'imported';
              await apiJSON('/api/localdb/dbs', { method: 'POST', body: { name: baseName, template: 'blank' } });
              state.activeDb = baseName;
              localStorage.setItem('localdb:activeDb', baseName);
            }
            var fd = new FormData();
            fd.append('file', curFile, curFile.name);
            fd.append('sheet', preview.activeSheet);
            fd.append('mode', 'create');
            fd.append('displayName', ($('imp-tbl-name') && $('imp-tbl-name').value.trim()) || preview.activeSheet);
            var colsPayload = preview.columns.map(function (c, idx) {
              return Object.assign({}, c, {
                sourceIndex: typeof c.sourceIndex === 'number' ? c.sourceIndex : idx,
                skip: c.include === false
              });
            });
            if (!colsPayload.some(function (c) { return !c.skip; })) {
              btn.disabled = false;
              btn.textContent = 'Import Now';
              toast('Select at least one column to import', 'error', 3000);
              return;
            }
            fd.append('columnsJson', JSON.stringify(colsPayload));
            fd.append('importImages', ($('imp-images') && $('imp-images').checked) ? 'true' : 'false');
            var res = await apiJSON('/api/localdb/dbs/' + encodeURIComponent(state.activeDb) + '/import', { method: 'POST', body: fd });
            closeModal();
            clearUndoHistory();
            toast('Imported ' + res.rowsImported + ' row(s), ' + res.imagesImported + ' image(s) (' + res.elapsedMs + ' ms)', 'success', 4500);
            await loadDBs(state.activeDb);
            await loadTables(res.tableName);
          } catch (e) {
            btn.disabled = false;
            btn.textContent = 'Import Now';
            toast('Import failed: ' + e.message, 'error', 5000);
          }
        }
      }
    ], true);
    void fetchPreview('');
  }

  // ===== Export Modal =====
  function hasExportTokens(raw) {
    return /\{\{\s*[A-Za-z0-9_]+\s*\}\}|\$\{\s*[A-Za-z0-9_]+\s*\}/.test(String(raw || ''));
  }

  function sanitizeFilenameSeg(raw) {
    return String(raw || '')
      .trim()
      .replace(/[<>:"/\\|?*\x00-\x1f]+/g, '_')
      .replace(/\s+/g, '_')
      .replace(/_{2,}/g, '_')
      .replace(/^[_.]+|[_.]+$/g, '');
  }

  function renderLocalExportName(pattern, tableName, ext) {
    var now = new Date();
    var pad = function (n) { return String(n).padStart(2, '0'); };
    var dateStr = '' + now.getFullYear() + pad(now.getMonth() + 1) + pad(now.getDate());
    var timeStr = '' + pad(now.getHours()) + pad(now.getMinutes()) + pad(now.getSeconds());
    var tsStr = dateStr + '_' + timeStr;
    var tblSeg = sanitizeFilenameSeg(tableName || '') || 'query_result';
    var dbStem = sanitizeFilenameSeg(String(state.activeDb || '').replace(/\.db$/i, ''));
    var vals = {
      TABLE: tblSeg,
      TIMESTAMP: tsStr,
      DATETIME: tsStr,
      DATE: dateStr,
      TIME: timeStr,
      DB: dbStem,
      DATABASE: dbStem,
      CONN: '',
      CONNECTION: '',
      ENV: '',
      SCHEMA: '',
      OWNER: '',
      USER: '',
      TAB: ''
    };
    var tpl = String(pattern || '').trim() || '{{table}}_{{timestamp}}';
    var base = tpl.replace(/\{\{\s*([A-Za-z0-9_]+)\s*\}\}|\$\{\s*([A-Za-z0-9_]+)\s*\}/g, function (_m, g1, g2) {
      var k = String(g1 || g2 || '').toUpperCase();
      return Object.prototype.hasOwnProperty.call(vals, k) ? vals[k] : '';
    });
    if (ext) base = base.replace(/\.(xlsx|csv|sql)$/i, '');
    base = base
      .replace(/[<>:"/\\|?*\x00-\x1f]+/g, '_')
      .replace(/_{2,}/g, '_')
      .replace(/-{2,}/g, '-')
      .replace(/([_-])\./g, '$1')
      .replace(/\.([_-])/g, '$1')
      .replace(/^[_.\-\s]+|[_.\-\s]+$/g, '');
    if (!base) base = tblSeg;
    return ext ? base + '.' + String(ext).replace(/^\.+/, '').toLowerCase() : base;
  }

  function openExportModal() {
    var tObj = activeTableObj();
    if (!tObj) return;
    var defaultDir = state.lastExportDir || state.defaultExportDir || '';
    var defaultName = renderLocalExportName(state.exportFilenamePattern, tObj.name, 'xlsx');

    var wrap = document.createElement('div');
    wrap.style.cssText = 'display:flex;flex-direction:column;gap:10px;';
    wrap.innerHTML =
      '<div class="form-row"><label>Format</label><div class="radio-group">' +
      '<label><input type="radio" name="exp-fmt" value="xlsx" checked /> Excel (.xlsx)</label>' +
      '<label><input type="radio" name="exp-fmt" value="csv" /> CSV (.csv UTF-8)</label>' +
      '</div></div>' +
      '<div class="form-row"><label>Scope</label><div class="radio-group">' +
      '<label><input type="radio" name="exp-scope" value="filtered" checked /> Current Filtered View (' + state.total + ' rows)</label>' +
      '<label><input type="radio" name="exp-scope" value="all" /> All Rows in Sheet</label>' +
      '</div></div>' +
      '<div class="form-row"><label>Folder</label><div class="form-inline">' +
      '<input id="exp-dir" class="ldb-input mono" value="' + escHtml(defaultDir) + '" />' +
      '<button id="exp-browse" class="ldb-btn">Browse...</button></div></div>' +
      '<div class="form-row"><label>File Name</label><input id="exp-name" class="ldb-input mono" value="' + escHtml(defaultName) + '" /></div>' +
      '<div class="form-check-row">' +
      '<label class="form-check"><input id="exp-imgs" type="checkbox" checked /> Embed images inside cells (.xlsx)</label>' +
      '<label class="form-check"><input id="exp-open" type="checkbox" checked /> Open file after export</label>' +
      '</div>';

    var fmtRadios = wrap.querySelectorAll('input[name="exp-fmt"]');
    var nameIn = wrap.querySelector('#exp-name');
    var imgChk = wrap.querySelector('#exp-imgs');
    fmtRadios.forEach(function (r) {
      r.addEventListener('change', function () {
        var fmt = wrap.querySelector('input[name="exp-fmt"]:checked').value;
        var base = nameIn.value.replace(/\.(xlsx|csv)$/i, '');
        nameIn.value = base + '.' + fmt;
        imgChk.disabled = fmt !== 'xlsx';
      });
    });
    wrap.querySelector('#exp-browse').addEventListener('click', async function () {
      var chosen = await browseDirectory('Select Export Folder');
      if (chosen) wrap.querySelector('#exp-dir').value = chosen;
    });

    openModal('Export — ' + tObj.displayName, wrap, [
      { label: 'Cancel', onClick: closeModal },
      {
        label: 'Export',
        className: 'primary',
        onClick: async function (btn) {
          btn.disabled = true;
          btn.textContent = 'Exporting...';
          var dirVal = wrap.querySelector('#exp-dir').value.trim();
          var fmtVal = wrap.querySelector('input[name="exp-fmt"]:checked').value;
          var scopeVal = wrap.querySelector('input[name="exp-scope"]:checked').value;
          try {
            var res = await apiJSON(
              '/api/localdb/dbs/' + encodeURIComponent(state.activeDb) +
              '/tables/' + encodeURIComponent(state.activeTable) + '/export',
              {
                method: 'POST',
                body: {
                  format: fmtVal,
                  dir: dirVal,
                  fileName: (function (raw) {
                    return hasExportTokens(raw) ? renderLocalExportName(raw, tObj.name, fmtVal) : raw;
                  })(nameIn.value.trim()),
                  scope: scopeVal,
                  query: currentQueryPayload(),
                  embedImages: imgChk.checked,
                  openAfter: wrap.querySelector('#exp-open').checked
                }
              }
            );
            if (dirVal) {
              state.lastExportDir = dirVal;
              localStorage.setItem('localdb:lastExportDir', dirVal);
            }
            closeModal();
            toast('Exported ' + res.rowsExported + ' row(s), ' + res.imagesExported + ' img(s) in ' + res.elapsedMs + ' ms', 'success', 4500);
          } catch (e) {
            btn.disabled = false;
            btn.textContent = 'Export';
            toast('Export failed: ' + e.message, 'error', 5000);
          }
        }
      }
    ]);
    setTimeout(function () {
      nameIn.focus();
      var dot = nameIn.value.lastIndexOf('.');
      if (dot > 0) nameIn.setSelectionRange(0, dot);
    }, 20);
  }

  // ===== SQL Workspace (Docked / Floating) =====
  var FLOAT_ICON_SVG = '<path d="M9 2.5h4.5V7M13.5 2.5L7.5 8.5M12.5 9.5v3a1 1 0 0 1-1 1h-8a1 1 0 0 1-1-1v-8a1 1 0 0 1 1-1h3"/>';
  var DOCK_ICON_SVG = '<rect x="2" y="2.5" width="12" height="11" rx="1.2"/><path d="M2 8.5h12"/>';

  function saveSqlFloatRect() {
    var ws = $('sql-workspace');
    if (!ws.classList.contains('floating')) return;
    var rect = ws.getBoundingClientRect();
    localStorage.setItem('localdb:sqlFloatRect', JSON.stringify({
      left: Math.round(rect.left),
      top: Math.round(rect.top),
      width: Math.round(rect.width),
      height: Math.round(rect.height)
    }));
  }

  function applySqlFloatRect(forceCenter) {
    var ws = $('sql-workspace');
    var vw = window.innerWidth;
    var vh = window.innerHeight;
    var saved = null;
    if (!forceCenter) {
      try { saved = JSON.parse(localStorage.getItem('localdb:sqlFloatRect') || 'null'); } catch (e) {}
    }
    var w = Math.min(vw - 24, Math.max(440, (saved && saved.width) || 780));
    var h = Math.min(vh - 24, Math.max(280, (saved && saved.height) || 480));
    var l = (saved && typeof saved.left === 'number') ? saved.left : Math.round((vw - w) / 2);
    var t = (saved && typeof saved.top === 'number') ? saved.top : Math.round((vh - h) / 2);
    l = Math.max(8, Math.min(vw - 120, l));
    t = Math.max(8, Math.min(vh - 48, t));
    ws.style.width = w + 'px';
    ws.style.height = h + 'px';
    ws.style.left = l + 'px';
    ws.style.top = t + 'px';
  }

  function setSqlMode(mode) {
    state.sqlMode = mode;
    var ws = $('sql-workspace');
    var btn = $('btn-sql-toggle');
    var isOpen = mode !== 'closed' && !!state.activeDb;
    ws.classList.toggle('hidden', !isOpen);
    ws.classList.toggle('floating', mode === 'floating');
    btn.classList.toggle('active', isOpen);
    $('sql-float-label').textContent = mode === 'floating' ? 'Dock' : 'Float';
    $('sql-float-icon').innerHTML = mode === 'floating' ? DOCK_ICON_SVG : FLOAT_ICON_SVG;
    $('btn-sql-float').title = mode === 'floating' ? 'Dock SQL Workspace to full pane' : 'Pop out into floating window';

    if (mode === 'floating') {
      applySqlFloatRect(false);
    } else {
      ws.style.left = '';
      ws.style.top = '';
      ws.style.width = '';
      ws.style.height = '';
    }
    renderWorkspace();
    renderSqlHistorySelect();
    if (isOpen) {
      if (!$('sql-input').value.trim() && state.activeTable) {
        $('sql-input').value = 'SELECT * FROM "' + state.activeTable + '" LIMIT 100;';
      }
      if (!$('sql-result').innerHTML.trim()) {
        $('sql-result').innerHTML = '<div class="sql-empty">Click a column chip above to insert at cursor. Press <b>F8</b> or <b>Ctrl+Enter</b> to run selection or statement at cursor.</div>';
      }
      $('sql-input').focus();
    }
  }

  function activeColDisplayMap() {
    var map = {};
    var tObj = activeTableObj();
    if (tObj && Array.isArray(tObj.columns)) {
      tObj.columns.forEach(function (c) {
        if (c.displayName && c.displayName !== c.name) map[c.name] = c.displayName;
      });
    }
    return map;
  }

  function insertAtCursor(el, text) {
    var start = typeof el.selectionStart === 'number' ? el.selectionStart : el.value.length;
    var end = typeof el.selectionEnd === 'number' ? el.selectionEnd : el.value.length;
    el.value = el.value.slice(0, start) + text + el.value.slice(end);
    var nextPos = start + text.length;
    el.focus();
    el.setSelectionRange(nextPos, nextPos);
  }

  function renderSqlSchemaBar() {
    var bar = $('sql-schema-bar');
    if (!bar) return;
    bar.innerHTML = '';
    var tObj = activeTableObj();
    if (!tObj) return;
    var tChip = document.createElement('button');
    tChip.className = 'sql-chip table-chip';
    tChip.title = 'Click to insert table name';
    tChip.innerHTML = '<span class="sql-chip-code">' + escHtml(tObj.name) + '</span>' +
      (tObj.displayName && tObj.displayName !== tObj.name ? '<span class="sql-chip-lbl">(' + escHtml(tObj.displayName) + ')</span>' : '');
    tChip.addEventListener('click', function () { insertAtCursor($('sql-input'), '"' + tObj.name + '"'); });
    bar.appendChild(tChip);

    (tObj.columns || []).forEach(function (c) {
      var chip = document.createElement('button');
      chip.className = 'sql-chip';
      chip.title = 'Click to insert column "' + c.name + '"' + (c.displayName ? ' — ' + c.displayName : '');
      chip.innerHTML = '<span class="sql-chip-code">' + escHtml(c.name) + '</span>' +
        (c.displayName && c.displayName !== c.name ? '<span class="sql-chip-lbl">' + escHtml(c.displayName) + '</span>' : '');
      chip.addEventListener('click', function () { insertAtCursor($('sql-input'), '"' + c.name + '"'); });
      bar.appendChild(chip);
    });
  }

  function renderSqlHistorySelect() {
    var sel = $('sql-history-select');
    if (!sel) return;
    sel.innerHTML = '<option value="">History...</option>';
    state.sqlHistory.forEach(function (q, idx) {
      var opt = document.createElement('option');
      opt.value = String(idx);
      var oneLine = q.replace(/\s+/g, ' ').trim();
      opt.textContent = oneLine.length > 48 ? oneLine.slice(0, 48) + '...' : oneLine;
      opt.title = q;
      sel.appendChild(opt);
    });
  }

  function pushSqlHistory(q) {
    var clean = q.trim();
    if (!clean) return;
    state.sqlHistory = state.sqlHistory.filter(function (x) { return x !== clean; });
    state.sqlHistory.unshift(clean);
    if (state.sqlHistory.length > 20) state.sqlHistory.length = 20;
    try { localStorage.setItem('localdb:sqlHistory', JSON.stringify(state.sqlHistory)); } catch (e) {}
    renderSqlHistorySelect();
  }

  function extractStatementToRun(ta) {
    var full = ta.value || '';
    var sStart = ta.selectionStart || 0;
    var sEnd = ta.selectionEnd || 0;
    if (sEnd > sStart) {
      return full.slice(sStart, sEnd).trim();
    }
    var stmts = [];
    var curStart = 0;
    var inSingle = false;
    var inDouble = false;
    for (var i = 0; i < full.length; i++) {
      var ch = full[i];
      if (ch === "'" && !inDouble) {
        if (inSingle && full[i + 1] === "'") { i++; continue; }
        inSingle = !inSingle;
      } else if (ch === '"' && !inSingle) {
        if (inDouble && full[i + 1] === '"') { i++; continue; }
        inDouble = !inDouble;
      } else if (ch === ';' && !inSingle && !inDouble) {
        stmts.push({ start: curStart, end: i, text: full.slice(curStart, i).trim() });
        curStart = i + 1;
      }
    }
    stmts.push({ start: curStart, end: full.length, text: full.slice(curStart).trim() });
    for (var j = 0; j < stmts.length; j++) {
      if (sStart >= stmts[j].start && sStart <= stmts[j].end + 1 && stmts[j].text) {
        return stmts[j].text;
      }
    }
    for (var k = stmts.length - 1; k >= 0; k--) {
      if (stmts[k].text) return stmts[k].text;
    }
    return '';
  }

  function updateSqlActionButtons() {
    var hasRows = !!(state.sqlLastResult && state.sqlLastResult.isQuery && Array.isArray(state.sqlLastResult.columns) && state.sqlLastResult.columns.length > 0);
    $('btn-sql-copy').disabled = !hasRows;
    $('btn-sql-export').disabled = !hasRows;
  }

  async function runSQLConsole() {
    if (!state.activeDb) return;
    var sql = extractStatementToRun($('sql-input'));
    if (!sql) return;
    $('sql-status').textContent = 'Running...';
    $('sql-result').innerHTML = '';
    try {
      var res = await apiJSON('/api/localdb/dbs/' + encodeURIComponent(state.activeDb) + '/sql', {
        method: 'POST',
        body: { sql: sql }
      });
      pushSqlHistory(sql);
      state.sqlLastQuery = sql;
      state.sqlLastResult = res;
      updateSqlActionButtons();
      if (!res.isQuery) {
        $('sql-status').textContent = res.rowsAffected + ' row(s) affected (' + res.elapsedMs + ' ms)';
        $('sql-result').innerHTML = '<div class="sql-empty">' + res.rowsAffected + ' row(s) affected in ' + res.elapsedMs + ' ms.</div>';
        await loadTables(state.activeTable);
        return;
      }
      var colMap = activeColDisplayMap();
      var rows = res.rows || [];
      $('sql-status').textContent = rows.length + ' row(s)' + (res.truncated ? ' (preview capped at 1000)' : '') + ' (' + res.elapsedMs + ' ms)';
      var tbl = document.createElement('table');
      var hdrHtml = '<tr><th class="sql-idx">#</th>' + (res.columns || []).map(function (c) {
        var sub = colMap[c];
        return '<th><span class="sql-th-code">' + escHtml(c) + '</span>' + (sub ? '<span class="sql-th-sub">' + escHtml(sub) + '</span>' : '') + '</th>';
      }).join('') + '</tr>';
      var bodyHtml = rows.map(function (r, idx) {
        return '<tr><td class="sql-idx mono">' + (idx + 1) + '</td>' + (res.columns || []).map(function (c) {
          var v = r[c];
          return '<td title="' + escHtml(v) + '">' + escHtml(v) + '</td>';
        }).join('') + '</tr>';
      }).join('');
      tbl.innerHTML = '<thead>' + hdrHtml + '</thead><tbody>' + bodyHtml + '</tbody>';
      $('sql-result').appendChild(tbl);
    } catch (e) {
      state.sqlLastResult = null;
      updateSqlActionButtons();
      $('sql-status').textContent = 'Error';
      $('sql-result').innerHTML = '<div class="sql-err">' + escHtml(e.message) + '</div>';
    }
  }

  function openSqlExportModal() {
    if (!state.sqlLastQuery || !state.sqlLastResult || !state.sqlLastResult.isQuery) return;
    var defaultDir = state.lastExportDir || state.defaultExportDir || '';
    var defaultName = renderLocalExportName(state.exportFilenamePattern, 'query_result', 'xlsx');
    var wrap = document.createElement('div');
    wrap.style.cssText = 'display:flex;flex-direction:column;gap:10px;';
    wrap.innerHTML =
      '<div class="form-row"><label>Format</label><div class="radio-group">' +
      '<label><input type="radio" name="sqe-fmt" value="xlsx" checked /> Excel (.xlsx)</label>' +
      '<label><input type="radio" name="sqe-fmt" value="csv" /> CSV (.csv UTF-8)</label>' +
      '</div></div>' +
      '<div class="form-row"><label>Folder</label><div class="form-inline">' +
      '<input id="sqe-dir" class="ldb-input mono" value="' + escHtml(defaultDir) + '" />' +
      '<button id="sqe-browse" class="ldb-btn">Browse...</button></div></div>' +
      '<div class="form-row"><label>File Name</label><input id="sqe-name" class="ldb-input mono" value="' + escHtml(defaultName) + '" /></div>' +
      '<div class="form-check-row">' +
      '<label class="form-check"><input id="sqe-hdrs" type="checkbox" checked /> Use sheet display names as headers</label>' +
      '<label class="form-check"><input id="sqe-open" type="checkbox" checked /> Open file after export</label>' +
      '</div>';

    var nameIn = wrap.querySelector('#sqe-name');
    wrap.querySelectorAll('input[name="sqe-fmt"]').forEach(function (r) {
      r.addEventListener('change', function () {
        var fmt = wrap.querySelector('input[name="sqe-fmt"]:checked').value;
        nameIn.value = nameIn.value.replace(/\.(xlsx|csv)$/i, '') + '.' + fmt;
      });
    });
    wrap.querySelector('#sqe-browse').addEventListener('click', async function () {
      var chosen = await browseDirectory('Select Export Folder');
      if (chosen) wrap.querySelector('#sqe-dir').value = chosen;
    });

    openModal('Export SQL Result', wrap, [
      { label: 'Cancel', onClick: closeModal },
      {
        label: 'Export',
        className: 'primary',
        onClick: async function (btn) {
          btn.disabled = true;
          btn.textContent = 'Exporting...';
          var dirVal = wrap.querySelector('#sqe-dir').value.trim();
          var fmtVal = wrap.querySelector('input[name="sqe-fmt"]:checked').value;
          var useFriendly = wrap.querySelector('#sqe-hdrs').checked;
          try {
            var res = await apiJSON('/api/localdb/dbs/' + encodeURIComponent(state.activeDb) + '/sql/export', {
              method: 'POST',
              body: {
                sql: state.sqlLastQuery,
                format: fmtVal,
                dir: dirVal,
                fileName: (function (raw) {
                  return hasExportTokens(raw) ? renderLocalExportName(raw, 'query_result', fmtVal) : raw;
                })(nameIn.value.trim()),
                headerMap: useFriendly ? activeColDisplayMap() : {},
                openAfter: wrap.querySelector('#sqe-open').checked
              }
            });
            if (dirVal) {
              state.lastExportDir = dirVal;
              localStorage.setItem('localdb:lastExportDir', dirVal);
            }
            closeModal();
            toast('Exported ' + res.rowsExported + ' row(s) in ' + res.elapsedMs + ' ms', 'success', 4000);
          } catch (e) {
            btn.disabled = false;
            btn.textContent = 'Export';
            toast('Export failed: ' + e.message, 'error', 5000);
          }
        }
      }
    ]);
    setTimeout(function () {
      nameIn.focus();
      var dot = nameIn.value.lastIndexOf('.');
      if (dot > 0) nameIn.setSelectionRange(0, dot);
    }, 20);
  }

  // ===== Event Wiring =====
  $('db-select').addEventListener('change', function (ev) {
    state.activeDb = ev.target.value;
    state.activeTable = '';
    state.selectedColName = '';
    state.selection = null;
    state.activeCell = null;
    clearUndoHistory();
    state.colFilters = {};
    state.drawerRowId = null;
    $('detail-drawer').classList.add('hidden');
    if (state.activeDb) {
      localStorage.setItem('localdb:activeDb', state.activeDb);
      void loadTables();
    }
  });

  $('btn-new-db').addEventListener('click', function () { openNewDBModal(false); });
  $('btn-rename-db').addEventListener('click', function () {
    if (!state.activeDb) return;
    promptModal('Rename Workbook', 'New name (without .db)', state.activeDb, async function (newName) {
      newName = newName.replace(/\.db$/i, '');
      try {
        await apiJSON('/api/localdb/dbs/' + encodeURIComponent(state.activeDb) + '/rename', { method: 'POST', body: { newName: newName } });
        toast('Renamed to ' + newName + '.db', 'success');
        await loadDBs(newName);
      } catch (e) {
        toast('Rename failed: ' + e.message, 'error');
      }
    });
  });
  $('btn-compact-db').addEventListener('click', async function () {
    if (!state.activeDb) return;
    try {
      var res = await apiJSON('/api/localdb/dbs/' + encodeURIComponent(state.activeDb) + '/compact', { method: 'POST' });
      state.dbStats.sizeBytes = res.afterBytes;
      renderStats();
      toast('Compacted: ' + formatBytes(res.beforeBytes) + ' → ' + formatBytes(res.afterBytes), 'success', 3500);
    } catch (e) {
      toast('Compact failed: ' + e.message, 'error');
    }
  });
  $('btn-open-folder').addEventListener('click', function () {
    void apiJSON('/api/localdb/open-folder', { method: 'POST', body: {} }).catch(function (e) { toast(e.message, 'error'); });
  });
  $('btn-delete-db').addEventListener('click', function () {
    if (!state.activeDb) return;
    var dbToDel = state.activeDb;
    confirmModal('Delete Workbook', 'Permanently delete "' + dbToDel + '.db" and all its sheets and images?', 'Delete', true, async function () {
      try {
        await apiJSON('/api/localdb/dbs/' + encodeURIComponent(dbToDel), { method: 'DELETE' });
        toast('Deleted ' + dbToDel + '.db', 'success');
        await loadDBs('');
      } catch (e) {
        toast('Delete failed: ' + e.message, 'error');
      }
    });
  });

  $('btn-new-table').addEventListener('click', function () { openNewTableModal(true); });
  $('btn-empty-issues').addEventListener('click', function () {
    if (!state.activeDb) openNewDBModal(true);
    else openNewTableModal(true);
  });
  $('btn-empty-import').addEventListener('click', function () { $('import-file-input').click(); });

  $('btn-toggle-sidebar').addEventListener('click', function () {
    $('sidebar').classList.toggle('collapsed');
  });

  $('btn-add-row').addEventListener('click', async function () {
    if (!state.activeDb || !state.activeTable) return;
    var vals = {};
    var dateCol = state.columns.find(function (c) { return c.type === 'date'; });
    if (dateCol) vals[dateCol.name] = new Date().toISOString().slice(0, 10);
    var statusCol = state.columns.find(function (c) { return c.name === 'status' && c.type === 'select' && c.options.length > 0; });
    if (statusCol) vals[statusCol.name] = statusCol.options[0].label;
    try {
      var res = await apiJSON(
        '/api/localdb/dbs/' + encodeURIComponent(state.activeDb) +
        '/tables/' + encodeURIComponent(state.activeTable) + '/rows',
        { method: 'POST', body: { values: vals } }
      );
      await queryRows();
      if (res.id) void openDrawer(res.id);
    } catch (e) {
      toast('Add row failed: ' + e.message, 'error');
    }
  });

  $('btn-edit-row').addEventListener('click', function () {
    if (!state.activeDb || !state.activeTable) return;
    var targetId = null;
    if (state.activeCell) targetId = state.activeCell.rowId;
    else if (state.selectedRowIds.size > 0) targetId = state.selectedRowIds.values().next().value;
    else if (state.drawerRowId != null) targetId = state.drawerRowId;
    if (targetId != null) void openDrawer(targetId);
    else toast('Select a row to edit', 'error', 2000);
  });

  $('btn-del-rows').addEventListener('click', function () {
    var ids = Array.from(state.selectedRowIds);
    if (ids.length === 0) return;
    confirmModal('Delete Rows', 'Delete ' + ids.length + ' selected row(s) and their attached images?', 'Delete', true, async function () {
      try {
        await apiJSON(
          '/api/localdb/dbs/' + encodeURIComponent(state.activeDb) +
          '/tables/' + encodeURIComponent(state.activeTable) + '/rows',
          { method: 'DELETE', body: { ids: ids } }
        );
        state.selectedRowIds.clear();
        if (state.drawerRowId && ids.indexOf(state.drawerRowId) >= 0) {
          state.drawerRowId = null;
          $('detail-drawer').classList.add('hidden');
        }
        toast('Deleted ' + ids.length + ' row(s)', 'success');
        await loadTables(state.activeTable);
      } catch (e) {
        toast('Delete rows failed: ' + e.message, 'error');
      }
    });
  });

  $('btn-columns').addEventListener('click', openColumnManagerModal);
  $('btn-import').addEventListener('click', function () { $('import-file-input').value = ''; $('import-file-input').click(); });
  $('btn-undo').addEventListener('click', function () { void performUndo(); });
  $('btn-redo').addEventListener('click', function () { void performRedo(); });
  $('import-file-input').addEventListener('change', function (ev) {
    var f = ev.target.files && ev.target.files[0];
    if (f) openImportModal(f);
  });
  $('btn-export').addEventListener('click', openExportModal);
  $('btn-refresh').addEventListener('click', function () { void loadTables(state.activeTable); });

  $('btn-sql-toggle').addEventListener('click', function () {
    setSqlMode(state.sqlMode === 'closed' ? 'docked' : 'closed');
  });
  $('btn-sql-float').addEventListener('click', function () {
    setSqlMode(state.sqlMode === 'floating' ? 'docked' : 'floating');
  });
  $('btn-close-sql').addEventListener('click', function () {
    setSqlMode('closed');
  });
  $('btn-run-sql').addEventListener('click', function () { void runSQLConsole(); });
  $('sql-input').addEventListener('keydown', function (ev) {
    if ((ev.ctrlKey && ev.key === 'Enter') || ev.key === 'F8') {
      ev.preventDefault();
      void runSQLConsole();
    }
  });
  $('sql-tpl-select').addEventListener('change', function (ev) {
    var k = ev.target.value;
    ev.target.value = '';
    if (!k) return;
    var tbl = state.activeTable || '<table_name>';
    var tObj = activeTableObj();
    var firstCol = (tObj && tObj.columns && tObj.columns[0]) ? tObj.columns[0].name : 'col_1';
    var q = '';
    if (k === 'select_100') q = 'SELECT * FROM "' + tbl + '" LIMIT 100;';
    if (k === 'count') q = 'SELECT COUNT(*) AS cnt FROM "' + tbl + '";';
    if (k === 'group_by') q = 'SELECT "' + firstCol + '", COUNT(*) AS cnt\nFROM "' + tbl + '"\nGROUP BY "' + firstCol + '"\nORDER BY cnt DESC;';
    if (k === 'tables') q = 'SELECT name, display_name FROM _ldb_tables ORDER BY sort_order;';
    if (q) {
      var ta = $('sql-input');
      ta.value = ta.value.trim() ? ta.value.replace(/\s*$/, '\n\n') + q : q;
      ta.focus();
      ta.setSelectionRange(ta.value.length - q.length, ta.value.length);
    }
  });
  $('sql-history-select').addEventListener('change', function (ev) {
    var idx = ev.target.value;
    ev.target.value = '';
    if (idx === '' || !state.sqlHistory[parseInt(idx, 10)]) return;
    var ta = $('sql-input');
    ta.value = state.sqlHistory[parseInt(idx, 10)];
    ta.focus();
  });
  $('btn-sql-copy').addEventListener('click', async function () {
    if (!state.sqlLastResult || !state.sqlLastResult.isQuery) return;
    var cols = state.sqlLastResult.columns || [];
    var rows = state.sqlLastResult.rows || [];
    var colMap = activeColDisplayMap();
    var header = cols.map(function (c) { return colMap[c] || c; }).join('\t');
    var lines = rows.map(function (r) {
      return cols.map(function (c) {
        var v = r[c];
        return v == null ? '' : String(v).replace(/[\t\r\n]+/g, ' ');
      }).join('\t');
    });
    try {
      await copyTextSafe([header].concat(lines).join('\n'));
      toast('Copied ' + rows.length + ' row(s) as TSV', 'success', 2000);
    } catch (e) {
      toast('Copy failed: ' + e.message, 'error');
    }
  });
  $('btn-sql-export').addEventListener('click', openSqlExportModal);

  // Drag Floating SQL Workspace by header
  (function initSqlFloatingDrag() {
    var hdr = $('sql-hdr');
    var ws = $('sql-workspace');
    hdr.addEventListener('dblclick', function (ev) {
      if (state.sqlMode !== 'floating') return;
      if (ev.target.closest('button,select,input')) return;
      applySqlFloatRect(true);
      saveSqlFloatRect();
    });
    hdr.addEventListener('mousedown', function (ev) {
      if (state.sqlMode !== 'floating') return;
      if (ev.target.closest('button,select,input')) return;
      ev.preventDefault();
      var r = ws.getBoundingClientRect();
      var ox = ev.clientX - r.left;
      var oy = ev.clientY - r.top;
      var onMove = function (me) {
        var nl = Math.max(8, Math.min(window.innerWidth - 120, me.clientX - ox));
        var nt = Math.max(8, Math.min(window.innerHeight - 48, me.clientY - oy));
        ws.style.left = nl + 'px';
        ws.style.top = nt + 'px';
      };
      var onUp = function () {
        document.removeEventListener('mousemove', onMove);
        document.removeEventListener('mouseup', onUp);
        saveSqlFloatRect();
      };
      document.addEventListener('mousemove', onMove);
      document.addEventListener('mouseup', onUp);
    });
    ws.addEventListener('mouseup', function () {
      if (state.sqlMode === 'floating') saveSqlFloatRect();
    });
  })();

  // Vertical Splitter between SQL Editor & Result
  $('sql-splitter').addEventListener('mousedown', function (ev) {
    ev.preventDefault();
    var ws = $('sql-workspace');
    var ta = $('sql-input');
    var startY = ev.clientY;
    var startH = ta.offsetHeight;
    var onMove = function (me) {
      var maxH = Math.max(120, ws.clientHeight - 160);
      var nh = Math.max(64, Math.min(maxH, startH + (me.clientY - startY)));
      ta.style.height = nh + 'px';
    };
    var onUp = function () {
      document.removeEventListener('mousemove', onMove);
      document.removeEventListener('mouseup', onUp);
    };
    document.addEventListener('mousemove', onMove);
    document.addEventListener('mouseup', onUp);
  });

  $('search-input').addEventListener('input', function (ev) {
    clearTimeout(searchTimer);
    searchTimer = setTimeout(function () {
      state.search = ev.target.value;
      state.page = 1;
      void queryRows();
    }, 200);
  });
  $('btn-clear-filters').addEventListener('click', function () {
    state.search = '';
    $('search-input').value = '';
    state.colFilters = {};
    state.page = 1;
    void queryRows();
  });

  $('btn-load-more').addEventListener('click', function () {
    void queryRows(true);
  });
  $('btn-load-all').addEventListener('click', function () {
    void loadAllRows();
  });
  $('btn-toggle-id').addEventListener('click', function () {
    state.showDbId = !state.showDbId;
    localStorage.setItem('localdb:showDbId', state.showDbId ? '1' : '0');
    $('btn-toggle-id').classList.toggle('active', state.showDbId);
    renderGridHead();
    renderGridBody(true);
  });

  // Virtual scroll listener (rAF-throttled + auto-fetch next chunk near bottom)
  (function initVirtualScroll() {
    var gw = $('grid-wrap');
    var rafPending = false;
    gw.addEventListener('scroll', function () {
      if (rafPending) return;
      rafPending = true;
      requestAnimationFrame(function () {
        rafPending = false;
        renderGridBody(false);
        if (!state.loadingMore && state.rows.length < state.total) {
          if (gw.scrollTop + gw.clientHeight >= gw.scrollHeight - 320) {
            void queryRows(true);
          }
        }
      });
    });
    window.addEventListener('resize', function () {
      if (state.activeTable && state.sqlMode !== 'docked') renderGridBody(true);
    });
  })();

  $('btn-close-drawer').addEventListener('click', function () { void closeDrawer(); });
  $('btn-cancel-drawer').addEventListener('click', function () { void closeDrawer(); });
  $('btn-save-drawer').addEventListener('click', function () { void flushDrawerChanges(true); });
  $('detail-drawer').addEventListener('keydown', function (ev) {
    if ((ev.ctrlKey || ev.metaKey) && ev.key.toLowerCase() === 's') {
      ev.preventDefault();
      ev.stopPropagation();
      void flushDrawerChanges(true);
    }
  });

  $('image-file-input').addEventListener('change', async function (ev) {
    var files = Array.from(ev.target.files || []);
    var target = state.pendingUpload;
    state.pendingUpload = null;
    if (!target || files.length === 0) return;
    for (var i = 0; i < files.length; i++) {
      await uploadImageToCell(target.rowId, target.colName, files[i]);
    }
  });

  // Modal & Lightbox buttons
  $('modal-close').addEventListener('click', closeModal);
  $('modal-backdrop').addEventListener('click', function (ev) {
    if (ev.target === $('modal-backdrop')) closeModal();
  });
  $('lb-close').addEventListener('click', closeLightbox);
  $('lb-zoom').addEventListener('click', function () { state.lightbox.zoomed = !state.lightbox.zoomed; renderLightbox(); });
  $('lb-prev').addEventListener('click', function () {
    var lb = state.lightbox;
    lb.index = (lb.index - 1 + lb.ids.length) % lb.ids.length;
    renderLightbox();
  });
  $('lb-next').addEventListener('click', function () {
    var lb = state.lightbox;
    lb.index = (lb.index + 1) % lb.ids.length;
    renderLightbox();
  });
  $('lb-download').addEventListener('click', function () {
    var attId = state.lightbox.ids[state.lightbox.index];
    if (!attId) return;
    var a = document.createElement('a');
    a.href = attUrl(attId, false, true);
    a.download = attId;
    document.body.appendChild(a);
    a.click();
    a.remove();
  });
  $('lb-copy').addEventListener('click', async function () {
    var attId = state.lightbox.ids[state.lightbox.index];
    if (!attId) return;
    try {
      var resp = await fetch(attUrl(attId, false, false));
      var blob = await resp.blob();
      var pngBlob = blob;
      if (blob.type !== 'image/png') {
        var img = await loadImageFromFile(new File([blob], 'copy.jpg', { type: blob.type }));
        var c = document.createElement('canvas');
        c.width = img.naturalWidth;
        c.height = img.naturalHeight;
        c.getContext('2d').drawImage(img, 0, 0);
        pngBlob = await canvasToBlob(c, 'image/png', 1);
      }
      await writeClipboardImageSafe(pngBlob);
      toast('Image copied to clipboard', 'success', 1800);
    } catch (e) {
      toast('Copy image failed: ' + e.message, 'error');
    }
  });
  $('lb-delete').addEventListener('click', function () {
    var lb = state.lightbox;
    var attId = lb.ids[lb.index];
    if (!attId) return;
    confirmModal('Delete Image', 'Permanently remove this image from the database?', 'Delete', true, async function () {
      var newIds = await deleteAttachment(attId, lb.rowId, lb.colName);
      if (newIds !== null) {
        lb.ids = newIds;
        if (lb.ids.length === 0) closeLightbox();
        else { lb.index = Math.min(lb.index, lb.ids.length - 1); renderLightbox(); }
      }
    });
  });

  // Global Smart Paste (Excel TSV matrix or images)
  document.addEventListener('paste', async function (ev) {
    lastPasteHandledAt = Date.now();
    if (!state.activeDb || !state.activeTable) return;
    var cd = ev.clipboardData;
    if (!cd) return;

    var tag = document.activeElement ? document.activeElement.tagName : '';
    var isTextControl = tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT';
    var imgFiles = extractClipboardImages(cd);
    var drawerImgCol = state.drawerFocusCol
      ? state.columns.find(function (c) { return c.name === state.drawerFocusCol && c.type === 'image'; })
      : null;

    if (isTextControl) {
      // Allow pasting images directly when drawer image slot is focused
      if (drawerImgCol && imgFiles.length > 0 && state.drawerRowId != null) {
        ev.preventDefault();
        for (var di = 0; di < imgFiles.length; di++) {
          await uploadImageToCell(state.drawerRowId, drawerImgCol.name, imgFiles[di]);
        }
      }
      return;
    }

    var text = cd.getData('text/plain') || '';
    var activeColObj = state.activeCell
      ? state.columns.find(function (c) { return c.name === state.activeCell.colName; })
      : null;
    var isExplicitImageTarget = (activeColObj && activeColObj.type === 'image') || !!drawerImgCol;

    // 1. Prioritize image paste ONLY when explicitly on an image column/drawer or when clipboard has no text
    // (Microsoft Excel puts an auxiliary image/png screenshot on the clipboard alongside text/plain TSV.)
    if (imgFiles.length > 0 && (isExplicitImageTarget || !text.trim())) {
      var target = resolveImagePasteTarget();
      if (target) {
        ev.preventDefault();
        for (var ii = 0; ii < imgFiles.length; ii++) {
          await uploadImageToCell(target.rowId, target.colName, imgFiles[ii]);
        }
        return;
      }
      toast('Select a row or open Row Detail to paste an image', 'error', 2800);
      return;
    }

    // 2. Smart TSV paste from Excel / clipboard text (supports quoted multiline cells like "Không\nwarning")
    if (text.length > 0) {
      var matrix = parseExcelTSV(text);
      if (matrix.length === 0) return;
      ev.preventDefault();

      var rng = getNormalizedRange();
      var startRowIdx = state.rows.length;
      var startColIdx = state.columns.findIndex(function (c) { return c.type !== 'image'; });
      if (rng) {
        startRowIdx = rng.minR;
        startColIdx = rng.minC;
      }
      if (startColIdx < 0) {
        toast('No editable non-image column available', 'error', 2500);
        return;
      }

      var updates = [];
      var inserts = [];
      // 1x1 fill paste: when copying a single cell and pasting onto a multi-cell range or column
      if (matrix.length === 1 && matrix[0].length === 1 && rng && (rng.maxR > rng.minR || rng.maxC > rng.minC)) {
        var fillRaw = matrix[0][0];
        for (var fr = rng.minR; fr <= rng.maxR; fr++) {
          var fRow = state.rows[fr];
          if (!fRow) continue;
          for (var fc = rng.minC; fc <= rng.maxC; fc++) {
            var fCol = state.columns[fc];
            if (!fCol || fCol.type === 'image') continue;
            updates.push({ rowId: fRow._id, colName: fCol.name, value: fillRaw });
          }
        }
      } else {
        for (var r = 0; r < matrix.length; r++) {
          var rowVals = {};
          var hasVal = false;
          var cells = matrix[r];
          var destIdx = startRowIdx + r;
          for (var c = 0; c < cells.length; c++) {
            var targetCol = state.columns[startColIdx + c];
            if (!targetCol || targetCol.type === 'image') continue;
            if (destIdx < state.rows.length) {
              updates.push({ rowId: state.rows[destIdx]._id, colName: targetCol.name, value: cells[c] });
            } else {
              rowVals[targetCol.name] = cells[c];
              hasVal = true;
            }
          }
          if (destIdx >= state.rows.length && hasVal) {
            inserts.push(rowVals);
          }
        }
      }
      if (updates.length === 0 && inserts.length === 0) {
        toast('Nothing pasted (target column is image-only)', 'error', 2500);
        return;
      }
      var res = await applyBulkCellChanges({ updates: updates, inserts: inserts }, 'Paste', {
        focus: startRowIdx < state.rows.length ? { r: startRowIdx, c: startColIdx } : null
      });
      if (res && !res.error) {
        var parts = [];
        if (res.updated > 0) parts.push(res.updated + ' updated');
        if (res.inserted > 0) parts.push(res.inserted + ' inserted');
        toast('Pasted: ' + (parts.join(', ') || '0 changes'), 'success', 2400);
      }
      return;
    }

    if (isExplicitImageTarget) {
      toast('No image in clipboard — copy a screenshot/image or drag & drop a file', 'error', 2800);
    }
  });

  async function copyActiveSelection() {
    var rng = getNormalizedRange();
    if (rng && (rng.maxR > rng.minR || rng.maxC > rng.minC) && !state.selectedColName) {
      var rLines = [];
      for (var ri = rng.minR; ri <= rng.maxR; ri++) {
        var rr = state.rows[ri];
        if (!rr) continue;
        var vals = [];
        for (var ci = rng.minC; ci <= rng.maxC; ci++) {
          var cc = state.columns[ci];
          if (!cc) continue;
          var rv = rr[cc.name];
          if (cc.type === 'image') {
            var imgN = parseIDs(rv).length;
            vals.push(imgN > 0 ? '[' + imgN + ' image(s)]' : '');
          } else {
            vals.push(formatTSVCell(rv));
          }
        }
        rLines.push(vals.join('\t'));
      }
      try {
        await copyTextSafe(rLines.join('\n'));
        var rc = (rng.maxR - rng.minR + 1) + '×' + (rng.maxC - rng.minC + 1);
        toast('Copied ' + rc + ' cells', 'success', 1500);
      } catch (e) {
        toast('Copy failed: ' + e.message, 'error');
      }
      return;
    }
    if (state.selectedRowIds.size > 0) {
      var selRows = state.rows.filter(function (r) { return state.selectedRowIds.has(r._id); });
      var hdr = state.columns.map(function (c) { return c.displayName; }).join('\t');
      var lines = selRows.map(function (r) {
        return state.columns.map(function (c) {
          var v = r[c.name];
          if (c.type === 'image') {
            var n = parseIDs(v).length;
            return n > 0 ? '[' + n + ' image(s)]' : '';
          }
          return formatTSVCell(v);
        }).join('\t');
      });
      try {
        await copyTextSafe([hdr].concat(lines).join('\n'));
        toast('Copied ' + selRows.length + ' row(s)', 'success', 1500);
      } catch (e) {
        toast('Copy failed: ' + e.message, 'error');
      }
      return;
    }
    if (state.selectedColName) {
      var selCol = state.columns.find(function (c) { return c.name === state.selectedColName; });
      if (selCol) {
        await copyColumnValues(selCol);
        return;
      }
    }
    if (!state.activeCell) return;
    var row = state.rows.find(function (r) { return r._id === state.activeCell.rowId; });
    var col = state.columns.find(function (c) { return c.name === state.activeCell.colName; });
    if (!row || !col) return;
    if (col.type === 'image') {
      var ids = parseIDs(row[col.name]);
      if (ids.length === 0) return;
      try {
        var resp = await fetch(attUrl(ids[0], false, false));
        var blob = await resp.blob();
        var pngBlob = blob;
        if (blob.type !== 'image/png') {
          var img = await loadImageFromFile(new File([blob], 'copy.jpg', { type: blob.type }));
          var c = document.createElement('canvas');
          c.width = img.naturalWidth;
          c.height = img.naturalHeight;
          c.getContext('2d').drawImage(img, 0, 0);
          pngBlob = await canvasToBlob(c, 'image/png', 1);
        }
        await writeClipboardImageSafe(pngBlob);
        toast('Copied image', 'success', 1500);
      } catch (e) {
        toast('Copy image failed: ' + e.message, 'error');
      }
      return;
    }
    var txt = row[col.name] == null ? '' : String(row[col.name]);
    try {
      await copyTextSafe(txt);
      toast('Copied', 'success', 1100);
    } catch (e) {
      toast('Copy failed: ' + e.message, 'error');
    }
  }

  async function clearActiveRange(label) {
    var rng = getNormalizedRange();
    if (!rng) return;
    var updates = [];
    for (var r = rng.minR; r <= rng.maxR; r++) {
      var row = state.rows[r];
      if (!row) continue;
      for (var c = rng.minC; c <= rng.maxC; c++) {
        var col = state.columns[c];
        if (!col || col.type === 'image') continue;
        var clearVal = col.type === 'number' ? null : (col.type === 'checkbox' ? 0 : '');
        updates.push({ rowId: row._id, colName: col.name, value: clearVal });
      }
    }
    if (updates.length === 0) return;
    await applyBulkCellChanges({ updates: updates }, label || 'Clear');
  }

  async function cutActiveSelection() {
    if (!getNormalizedRange() && state.selectedRowIds.size === 0 && !state.selectedColName) return;
    await copyActiveSelection();
    await clearActiveRange('Cut');
  }

  // ===== Selection, Fill Handle, Cell Bar & Footer Stats =====
  function getAnchorIndices() {
    if (state.selection && state.rows.length > 0 && state.columns.length > 0) {
      return {
        r: Math.max(0, Math.min(state.rows.length - 1, state.selection.r1)),
        c: Math.max(0, Math.min(state.columns.length - 1, state.selection.c1))
      };
    }
    if (state.activeCell) {
      var ri = state.rows.findIndex(function (r) { return r._id === state.activeCell.rowId; });
      var ci = state.columns.findIndex(function (c) { return c.name === state.activeCell.colName; });
      if (ri >= 0 && ci >= 0) return { r: ri, c: ci };
    }
    return null;
  }

  function getNormalizedRange() {
    if (state.rows.length === 0 || state.columns.length === 0) return null;
    if (state.selection) {
      var mr = state.rows.length - 1;
      var mc = state.columns.length - 1;
      var r1 = Math.max(0, Math.min(mr, state.selection.r1));
      var r2 = Math.max(0, Math.min(mr, state.selection.r2));
      var c1 = Math.max(0, Math.min(mc, state.selection.c1));
      var c2 = Math.max(0, Math.min(mc, state.selection.c2));
      return { minR: Math.min(r1, r2), maxR: Math.max(r1, r2), minC: Math.min(c1, c2), maxC: Math.max(c1, c2) };
    }
    if (state.selectedColName) {
      var sci = state.columns.findIndex(function (c) { return c.name === state.selectedColName; });
      if (sci >= 0) return { minR: 0, maxR: state.rows.length - 1, minC: sci, maxC: sci };
    }
    if (state.activeCell) {
      var ri = state.rows.findIndex(function (r) { return r._id === state.activeCell.rowId; });
      var ci = state.columns.findIndex(function (c) { return c.name === state.activeCell.colName; });
      if (ri >= 0 && ci >= 0) return { minR: ri, maxR: ri, minC: ci, maxC: ci };
    }
    return null;
  }

  function setSelection(r1, c1, r2, c2, opts) {
    opts = opts || {};
    if (state.rows.length === 0 || state.columns.length === 0) return null;
    var mr = state.rows.length - 1;
    var mc = state.columns.length - 1;
    r1 = Math.max(0, Math.min(mr, r1));
    r2 = Math.max(0, Math.min(mr, r2));
    c1 = Math.max(0, Math.min(mc, c1));
    c2 = Math.max(0, Math.min(mc, c2));
    if (!opts.keepColSelected && state.selectedColName) clearColSelectedDOM();
    state.selection = { r1: r1, c1: c1, r2: r2, c2: c2 };
    state.activeCell = { rowId: state.rows[r1]._id, colName: state.columns[c1].name };
    state.drawerFocusCol = '';

    var td = null;
    if (!opts.noScroll) {
      if (r2 < state.vStart || r2 >= state.vEnd) {
        var gw = $('grid-wrap');
        var rowH = getGridRowHeight();
        gw.scrollTop = Math.max(0, r2 * rowH - Math.floor((gw.clientHeight || 400) / 2));
        renderGridBody(true);
      }
      td = $('grid-body').querySelector('td[data-r="' + r2 + '"][data-c="' + c2 + '"]');
      if (td && td.scrollIntoView) td.scrollIntoView({ block: 'nearest', inline: 'nearest' });
    }
    applySelectionDOM();
    if (!opts.noFocus) {
      var gwEl = $('grid-wrap');
      if (gwEl && typeof gwEl.focus === 'function' && !state.editingCell) gwEl.focus({ preventScroll: true });
    }
    return td || $('grid-body').querySelector('td[data-r="' + r1 + '"][data-c="' + c1 + '"]');
  }

  function applySelectionDOM() {
    var tbody = $('grid-body');
    if (!tbody) return;
    var prevs = tbody.querySelectorAll('.cell-active, .cell-in-range, .range-top, .range-right, .range-bottom, .range-left');
    for (var i = 0; i < prevs.length; i++) {
      prevs[i].classList.remove('cell-active', 'cell-in-range', 'range-top', 'range-right', 'range-bottom', 'range-left');
    }
    var oldHandles = tbody.querySelectorAll('.fill-handle');
    for (var h = 0; h < oldHandles.length; h++) oldHandles[h].remove();

    var rng = getNormalizedRange();
    var anchor = getAnchorIndices();
    if (rng) {
      var isMulti = rng.maxR > rng.minR || rng.maxC > rng.minC;
      var tds = tbody.querySelectorAll('td[data-r][data-c]');
      for (var t = 0; t < tds.length; t++) {
        var td = tds[t];
        var r = parseInt(td.getAttribute('data-r'), 10);
        var c = parseInt(td.getAttribute('data-c'), 10);
        if (r < rng.minR || r > rng.maxR || c < rng.minC || c > rng.maxC) continue;
        if (isMulti) {
          td.classList.add('cell-in-range');
          if (r === rng.minR) td.classList.add('range-top');
          if (r === rng.maxR) td.classList.add('range-bottom');
          if (c === rng.minC) td.classList.add('range-left');
          if (c === rng.maxC) td.classList.add('range-right');
        }
        if (anchor && r === anchor.r && c === anchor.c) {
          td.classList.add('cell-active');
        }
        if (r === rng.maxR && c === rng.maxC && !state.editingCell) {
          var endCol = state.columns[c];
          if (endCol && endCol.type !== 'image') {
            var fh = document.createElement('div');
            fh.className = 'fill-handle';
            fh.title = 'Drag to fill cells';
            fh.addEventListener('mousedown', function (ev) {
              if (ev.button !== 0) return;
              ev.preventDefault();
              ev.stopPropagation();
              startFillDrag();
            });
            td.appendChild(fh);
          }
        }
      }
    }
    syncCellBar();
    renderSelectionStats();
    updateToolbarButtons();
  }

  function resizeCellBarInput(forceCollapse) {
    var inp = $('cb-input');
    if (!inp) return;
    if (forceCollapse) {
      inp.style.height = '22px';
      return;
    }
    inp.style.height = '22px';
    var next = Math.min(84, Math.max(22, inp.scrollHeight));
    inp.style.height = next + 'px';
  }

  function syncCellBar() {
    var refEl = $('cb-ref');
    var inp = $('cb-input');
    if (!refEl || !inp) return;
    if (document.activeElement === inp) return;

    var rng = getNormalizedRange();
    var anchor = getAnchorIndices();
    if (!rng || !anchor || !state.rows[anchor.r] || !state.columns[anchor.c]) {
      refEl.textContent = '—';
      refEl.title = 'Active cell or selected range';
      inp.value = '';
      inp.readOnly = true;
      resizeCellBarInput(true);
      return;
    }
    var row = state.rows[anchor.r];
    var col = state.columns[anchor.c];
    var isMulti = rng.maxR > rng.minR || rng.maxC > rng.minC;
    if (isMulti) {
      var rSpan = rng.maxR - rng.minR + 1;
      var cSpan = rng.maxC - rng.minC + 1;
      if (cSpan === 1) {
        refEl.textContent = col.displayName + ' (' + rSpan + 'r)';
      } else {
        refEl.textContent = 'R' + (rng.minR + 1) + ':R' + (rng.maxR + 1) + ' × ' + cSpan + 'c';
      }
    } else {
      refEl.textContent = 'R' + (anchor.r + 1) + ' · ' + col.displayName;
    }
    refEl.title = refEl.textContent;

    if (col.type === 'image') {
      var imgCount = parseIDs(row[col.name]).length;
      inp.readOnly = true;
      inp.value = imgCount + ' image(s) — press Enter to add or click thumbnail';
    } else if (col.type === 'checkbox') {
      inp.readOnly = true;
      inp.value = (String(row[col.name]) === '1' || row[col.name] === true)
        ? 'Checked (1) — press Space to toggle'
        : 'Unchecked (0) — press Space to toggle';
    } else {
      inp.readOnly = false;
      inp.value = row[col.name] == null ? '' : String(row[col.name]);
    }
    resizeCellBarInput(true);
  }

  function renderSelectionStats() {
    var el = $('selection-stats');
    if (!el) return;
    var rng = getNormalizedRange();
    var cells = [];
    if (rng && (rng.maxR > rng.minR || rng.maxC > rng.minC)) {
      for (var r = rng.minR; r <= rng.maxR; r++) {
        var row = state.rows[r];
        if (!row) continue;
        for (var c = rng.minC; c <= rng.maxC; c++) {
          var col = state.columns[c];
          if (!col || col.type === 'image' || col.type === 'checkbox') continue;
          cells.push(row[col.name]);
        }
      }
      var totalCells = (rng.maxR - rng.minR + 1) * (rng.maxC - rng.minC + 1);
      var nonEmpty = 0;
      var numCount = 0;
      var sum = 0;
      for (var i = 0; i < cells.length; i++) {
        var v = cells[i];
        if (v == null) continue;
        var s = String(v).trim();
        if (s === '') continue;
        nonEmpty++;
        var cleaned = s.replace(/,/g, '');
        if (/^-?\d+(\.\d+)?$/.test(cleaned)) {
          var n = Number(cleaned);
          if (isFinite(n)) { sum += n; numCount++; }
        }
      }
      var fmt = function (x) { return x.toLocaleString(undefined, { maximumFractionDigits: 4 }); };
      var parts = [totalCells.toLocaleString() + ' cells', 'Count: ' + nonEmpty.toLocaleString()];
      if (numCount > 0) {
        parts.push('Sum: ' + fmt(sum));
        parts.push('Avg: ' + fmt(sum / numCount));
      }
      el.textContent = parts.join(' · ');
      el.classList.remove('hidden');
      return;
    }
    if (state.selectedRowIds.size > 0) {
      el.textContent = state.selectedRowIds.size.toLocaleString() + ' row(s) selected';
      el.classList.remove('hidden');
      return;
    }
    el.classList.add('hidden');
    el.textContent = '';
  }

  function isCellNonEmpty(r, c) {
    var row = state.rows[r];
    var col = state.columns[c];
    if (!row || !col) return false;
    var v = row[col.name];
    if (col.type === 'image') return parseIDs(v).length > 0;
    return v != null && String(v).trim() !== '';
  }

  function jumpEdge(r, c, dr, dc) {
    var maxR = state.rows.length - 1;
    var maxC = state.columns.length - 1;
    var nr = r + dr;
    var nc = c + dc;
    if (nr < 0 || nr > maxR || nc < 0 || nc > maxC) return { r: r, c: c };
    var curNonEmpty = isCellNonEmpty(r, c);
    var nextNonEmpty = isCellNonEmpty(nr, nc);
    if (curNonEmpty && nextNonEmpty) {
      while (nr + dr >= 0 && nr + dr <= maxR && nc + dc >= 0 && nc + dc <= maxC && isCellNonEmpty(nr + dr, nc + dc)) {
        nr += dr;
        nc += dc;
      }
      return { r: nr, c: nc };
    }
    while (nr >= 0 && nr <= maxR && nc >= 0 && nc <= maxC && !isCellNonEmpty(nr, nc)) {
      if (nr + dr < 0 || nr + dr > maxR || nc + dc < 0 || nc + dc > maxC) break;
      nr += dr;
      nc += dc;
    }
    return { r: Math.max(0, Math.min(maxR, nr)), c: Math.max(0, Math.min(maxC, nc)) };
  }

  function computeFillSeries(srcValues, count) {
    var out = [];
    if (srcValues.length === 0 || count <= 0) return out;
    if (srcValues.length === 1) {
      for (var i = 0; i < count; i++) out.push(srcValues[0]);
      return out;
    }
    // Check pure numeric arithmetic progression
    var nums = srcValues.map(function (v) {
      if (v == null || String(v).trim() === '') return NaN;
      var cleaned = String(v).replace(/,/g, '').trim();
      return /^-?\d+(\.\d+)?$/.test(cleaned) ? Number(cleaned) : NaN;
    });
    if (nums.every(function (n) { return isFinite(n); })) {
      var step = nums[1] - nums[0];
      var isLinear = true;
      for (var j = 2; j < nums.length; j++) {
        if (Math.abs((nums[j] - nums[j - 1]) - step) > 1e-9) { isLinear = false; break; }
      }
      if (isLinear) {
        var maxDec = 0;
        srcValues.forEach(function (v) {
          var ds = String(v).split('.')[1];
          if (ds && ds.length > maxDec) maxDec = ds.length;
        });
        var last = nums[nums.length - 1];
        for (var k = 1; k <= count; k++) {
          var val = last + step * k;
          out.push(maxDec > 0 ? Number(val.toFixed(maxDec)) : Math.round(val));
        }
        return out;
      }
    }
    // Check prefix + trailing digits pattern (e.g. TC01, TC02 -> TC03, TC04)
    var parsed = srcValues.map(function (v) {
      var m = /^(.*?)(\d+)$/.exec(v == null ? '' : String(v));
      return m ? { prefix: m[1], num: parseInt(m[2], 10), pad: m[2].length } : null;
    });
    if (parsed.every(function (p) { return p !== null; })) {
      var pref = parsed[0].prefix;
      var pStep = parsed[1].num - parsed[0].num;
      var okPat = parsed.every(function (p) { return p.prefix === pref; });
      for (var m = 2; okPat && m < parsed.length; m++) {
        if (parsed[m].num - parsed[m - 1].num !== pStep) okPat = false;
      }
      if (okPat) {
        var lastP = parsed[parsed.length - 1];
        for (var q = 1; q <= count; q++) {
          var nextN = lastP.num + pStep * q;
          if (nextN < 0) break;
          var ns = String(nextN);
          while (ns.length < lastP.pad) ns = '0' + ns;
          out.push(pref + ns);
        }
        if (out.length === count) return out;
      }
    }
    // Fallback: repeat cycle
    for (var f = 0; f < count; f++) {
      out.push(srcValues[f % srcValues.length]);
    }
    return out;
  }

  async function fillDirection(dir) {
    var rng = getNormalizedRange();
    if (!rng) return;
    var updates = [];
    if (dir === 'down') {
      if (rng.maxR > rng.minR) {
        var srcRow = state.rows[rng.minR];
        for (var c = rng.minC; c <= rng.maxC; c++) {
          var col = state.columns[c];
          if (!col || col.type === 'image') continue;
          var val = srcRow[col.name];
          for (var r = rng.minR + 1; r <= rng.maxR; r++) {
            updates.push({ rowId: state.rows[r]._id, colName: col.name, value: val });
          }
        }
      } else if (rng.minR > 0) {
        var aboveRow = state.rows[rng.minR - 1];
        for (var c2 = rng.minC; c2 <= rng.maxC; c2++) {
          var col2 = state.columns[c2];
          if (!col2 || col2.type === 'image') continue;
          updates.push({ rowId: state.rows[rng.minR]._id, colName: col2.name, value: aboveRow[col2.name] });
        }
      }
    } else if (dir === 'right') {
      if (rng.maxC > rng.minC) {
        var srcCol = state.columns[rng.minC];
        if (srcCol && srcCol.type !== 'image') {
          for (var r2 = rng.minR; r2 <= rng.maxR; r2++) {
            var rv = state.rows[r2][srcCol.name];
            for (var c3 = rng.minC + 1; c3 <= rng.maxC; c3++) {
              var tc = state.columns[c3];
              if (!tc || tc.type === 'image') continue;
              updates.push({ rowId: state.rows[r2]._id, colName: tc.name, value: rv });
            }
          }
        }
      } else if (rng.minC > 0) {
        var leftCol = state.columns[rng.minC - 1];
        var dstCol = state.columns[rng.minC];
        if (leftCol && leftCol.type !== 'image' && dstCol && dstCol.type !== 'image') {
          for (var r3 = rng.minR; r3 <= rng.maxR; r3++) {
            updates.push({ rowId: state.rows[r3]._id, colName: dstCol.name, value: state.rows[r3][leftCol.name] });
          }
        }
      }
    }
    if (updates.length === 0) return;
    await applyBulkCellChanges({ updates: updates }, dir === 'down' ? 'Fill Down' : 'Fill Right');
  }

  function clearFillPreviewDOM() {
    var prev = $('grid-body').querySelectorAll('.cell-fill-preview');
    for (var i = 0; i < prev.length; i++) prev[i].classList.remove('cell-fill-preview');
  }

  function startRangeDrag() {
    rangeDrag = { active: true };
    document.body.classList.add('ldb-selecting');
  }

  function startFillDrag() {
    var src = getNormalizedRange();
    if (!src) return;
    fillDrag = { src: src, dir: null, target: null };
    document.body.classList.add('ldb-selecting');
  }

  function updateAutoScroll(clientX, clientY) {
    var gw = $('grid-wrap');
    if (!gw) return;
    var rect = gw.getBoundingClientRect();
    var dx = 0;
    var dy = 0;
    if (clientY < rect.top + 28) dy = -24;
    else if (clientY > rect.bottom - 28) dy = 24;
    if (clientX < rect.left + 28) dx = -30;
    else if (clientX > rect.right - 28) dx = 30;
    if (dx !== 0 || dy !== 0) {
      gw.scrollTop += dy;
      gw.scrollLeft += dx;
    }
  }

  function renderFillPreview() {
    clearFillPreviewDOM();
    if (!fillDrag || !fillDrag.target) return;
    var t = fillDrag.target;
    var tds = $('grid-body').querySelectorAll('td[data-r][data-c]');
    for (var i = 0; i < tds.length; i++) {
      var r = parseInt(tds[i].getAttribute('data-r'), 10);
      var c = parseInt(tds[i].getAttribute('data-c'), 10);
      if (r >= t.minR && r <= t.maxR && c >= t.minC && c <= t.maxC) {
        tds[i].classList.add('cell-fill-preview');
      }
    }
  }

  document.addEventListener('mousemove', function (ev) {
    if (!rangeDrag && !fillDrag) return;
    updateAutoScroll(ev.clientX, ev.clientY);
    var el = document.elementFromPoint(ev.clientX, ev.clientY);
    var td = el ? el.closest('#grid-body td[data-r][data-c]') : null;
    if (!td) return;
    var hr = parseInt(td.getAttribute('data-r'), 10);
    var hc = parseInt(td.getAttribute('data-c'), 10);
    if (isNaN(hr) || isNaN(hc)) return;

    if (rangeDrag && state.selection) {
      if (state.selection.r2 !== hr || state.selection.c2 !== hc) {
        state.selection.r2 = hr;
        state.selection.c2 = hc;
        applySelectionDOM();
      }
      return;
    }
    if (fillDrag) {
      var src = fillDrag.src;
      var down = Math.max(0, hr - src.maxR);
      var up = Math.max(0, src.minR - hr);
      var right = Math.max(0, hc - src.maxC);
      var left = Math.max(0, src.minC - hc);
      var maxD = Math.max(down, up, right, left);
      if (maxD === 0) {
        fillDrag.dir = null;
        fillDrag.target = null;
      } else if (down === maxD) {
        fillDrag.dir = 'down';
        fillDrag.target = { minR: src.maxR + 1, maxR: hr, minC: src.minC, maxC: src.maxC };
      } else if (up === maxD) {
        fillDrag.dir = 'up';
        fillDrag.target = { minR: hr, maxR: src.minR - 1, minC: src.minC, maxC: src.maxC };
      } else if (right === maxD) {
        fillDrag.dir = 'right';
        fillDrag.target = { minR: src.minR, maxR: src.maxR, minC: src.maxC + 1, maxC: hc };
      } else {
        fillDrag.dir = 'left';
        fillDrag.target = { minR: src.minR, maxR: src.maxR, minC: hc, maxC: src.minC - 1 };
      }
      renderFillPreview();
    }
  });

  document.addEventListener('mouseup', function () {
    if (rangeDrag) {
      rangeDrag = null;
      document.body.classList.remove('ldb-selecting');
    }
    if (fillDrag) {
      var fd = fillDrag;
      fillDrag = null;
      clearFillPreviewDOM();
      document.body.classList.remove('ldb-selecting');
      if (fd.dir && fd.target) {
        void commitFillDrag(fd);
      }
    }
  });

  async function commitFillDrag(fd) {
    var src = fd.src;
    var tgt = fd.target;
    var updates = [];
    if (fd.dir === 'down' || fd.dir === 'up') {
      var count = tgt.maxR - tgt.minR + 1;
      for (var c = src.minC; c <= src.maxC; c++) {
        var col = state.columns[c];
        if (!col || col.type === 'image') continue;
        var srcVals = [];
        if (fd.dir === 'down') {
          for (var r = src.minR; r <= src.maxR; r++) srcVals.push(state.rows[r][col.name]);
          var series = computeFillSeries(srcVals, count);
          for (var i = 0; i < count; i++) {
            updates.push({ rowId: state.rows[tgt.minR + i]._id, colName: col.name, value: series[i] });
          }
        } else {
          for (var ru = src.maxR; ru >= src.minR; ru--) srcVals.push(state.rows[ru][col.name]);
          var uSeries = computeFillSeries(srcVals, count);
          for (var j = 0; j < count; j++) {
            updates.push({ rowId: state.rows[tgt.maxR - j]._id, colName: col.name, value: uSeries[j] });
          }
        }
      }
    } else {
      var cCount = tgt.maxC - tgt.minC + 1;
      for (var rr = src.minR; rr <= src.maxR; rr++) {
        var hVals = [];
        if (fd.dir === 'right') {
          for (var cc = src.minC; cc <= src.maxC; cc++) hVals.push(state.rows[rr][state.columns[cc].name]);
          var rSeries = computeFillSeries(hVals, cCount);
          for (var k = 0; k < cCount; k++) {
            var dc = state.columns[tgt.minC + k];
            if (!dc || dc.type === 'image') continue;
            updates.push({ rowId: state.rows[rr]._id, colName: dc.name, value: rSeries[k] });
          }
        } else {
          for (var cl = src.maxC; cl >= src.minC; cl--) hVals.push(state.rows[rr][state.columns[cl].name]);
          var lSeries = computeFillSeries(hVals, cCount);
          for (var m = 0; m < cCount; m++) {
            var dlc = state.columns[tgt.maxC - m];
            if (!dlc || dlc.type === 'image') continue;
            updates.push({ rowId: state.rows[rr]._id, colName: dlc.name, value: lSeries[m] });
          }
        }
      }
    }
    var newMinR = Math.min(src.minR, tgt.minR);
    var newMaxR = Math.max(src.maxR, tgt.maxR);
    var newMinC = Math.min(src.minC, tgt.minC);
    var newMaxC = Math.max(src.maxC, tgt.maxC);
    await applyBulkCellChanges({ updates: updates }, 'Fill');
    setSelection(newMinR, newMinC, newMaxR, newMaxC);
  }

  // Cell Value Bar events
  (function initCellBar() {
    var inp = $('cb-input');
    if (!inp) return;
    inp.addEventListener('focus', function () {
      var anchor = getAnchorIndices();
      if (!anchor || inp.readOnly) return;
      cbEditingRowId = state.rows[anchor.r]._id;
      cbEditingColName = state.columns[anchor.c].name;
      cbInitialVal = inp.value;
      resizeCellBarInput(false);
    });
    inp.addEventListener('input', function () {
      resizeCellBarInput(false);
    });
    var commitBar = async function (moveDown) {
      if (cbEditingRowId == null || !cbEditingColName) return;
      var rid = cbEditingRowId;
      var cn = cbEditingColName;
      var nextVal = inp.value;
      var prevVal = cbInitialVal;
      cbEditingRowId = null;
      cbEditingColName = '';
      resizeCellBarInput(true);
      if (nextVal !== prevVal) {
        var col = state.columns.find(function (c) { return c.name === cn; });
        var ri = state.rows.findIndex(function (r) { return r._id === rid; });
        var ci = state.columns.findIndex(function (c) { return c.name === cn; });
        await applyBulkCellChanges(
          { updates: [{ rowId: rid, colName: cn, value: coerceLocalVal(col, nextVal) }] },
          'Edit Cell',
          { focus: ri >= 0 && ci >= 0 ? { r: ri, c: ci } : null }
        );
        if (moveDown && ri >= 0 && ci >= 0) {
          setSelection(Math.min(state.rows.length - 1, ri + 1), ci, Math.min(state.rows.length - 1, ri + 1), ci);
        }
      } else if (moveDown) {
        var ar = getAnchorIndices();
        if (ar) setSelection(Math.min(state.rows.length - 1, ar.r + 1), ar.c, Math.min(state.rows.length - 1, ar.r + 1), ar.c);
      }
    };
    inp.addEventListener('blur', function () { void commitBar(false); });
    inp.addEventListener('keydown', function (ev) {
      if (ev.key === 'Escape') {
        ev.preventDefault();
        ev.stopPropagation();
        inp.value = cbInitialVal;
        cbEditingRowId = null;
        cbEditingColName = '';
        resizeCellBarInput(true);
        var gw = $('grid-wrap');
        if (gw) gw.focus({ preventScroll: true });
        return;
      }
      if (ev.key === 'Enter' && ev.altKey) {
        ev.preventDefault();
        var s = inp.selectionStart || 0;
        var e = inp.selectionEnd || 0;
        inp.value = inp.value.slice(0, s) + '\n' + inp.value.slice(e);
        inp.setSelectionRange(s + 1, s + 1);
        resizeCellBarInput(false);
        return;
      }
      if (ev.key === 'Enter' && ev.shiftKey) {
        return; // native newline
      }
      if (ev.key === 'Enter') {
        ev.preventDefault();
        void commitBar(true);
      }
    });
  })();

  function focusGridCell(rowId, colName) {
    var rIdx = state.rows.findIndex(function (r) { return r._id === rowId; });
    var cIdx = state.columns.findIndex(function (c) { return c.name === colName; });
    if (rIdx >= 0 && cIdx >= 0) {
      return setSelection(rIdx, cIdx, rIdx, cIdx);
    }
    return null;
  }

  document.addEventListener('mousedown', function (ev) {
    var pop = $('col-filter-pop');
    if (pop && !pop.classList.contains('hidden')) {
      if (!pop.contains(ev.target) && !ev.target.closest('.th-filter-btn')) {
        closeColFilterPop();
      }
    }
    var cm = $('ctx-menu');
    if (cm && !cm.classList.contains('hidden') && !cm.contains(ev.target)) {
      closeCtxMenu();
    }
  });

  // Global keyboard shortcuts & Excel-like grid navigation
  document.addEventListener('keydown', function (ev) {
    if (ev.key === 'Escape') {
      if (state.lightbox.open) { closeLightbox(); return; }
      if (!$('ctx-menu').classList.contains('hidden')) { closeCtxMenu(); return; }
      if (!$('col-filter-pop').classList.contains('hidden')) { closeColFilterPop(); return; }
      if (!$('modal-backdrop').classList.contains('hidden')) { closeModal(); return; }
      if (state.drawerRowId != null) {
        void closeDrawer();
      }
      return;
    }
    if (state.lightbox.open) {
      if (ev.key === 'ArrowLeft') $('lb-prev').click();
      if (ev.key === 'ArrowRight') $('lb-next').click();
      return;
    }
    if (!$('modal-backdrop').classList.contains('hidden') || !$('col-filter-pop').classList.contains('hidden')) return;
    if (state.sqlMode === 'docked' || !state.activeDb || !state.activeTable) return;
    var tag = document.activeElement ? document.activeElement.tagName : '';
    if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT') return;

    var mod = ev.ctrlKey || ev.metaKey;
    var lk = ev.key.toLowerCase();

    if (mod && !ev.altKey && lk === 'z') {
      ev.preventDefault();
      if (ev.shiftKey) void performRedo();
      else void performUndo();
      return;
    }
    if (mod && !ev.altKey && lk === 'y') {
      ev.preventDefault();
      void performRedo();
      return;
    }
    if (mod && !ev.altKey && lk === 'f') {
      ev.preventDefault();
      var si = $('search-input');
      if (si) { si.focus(); si.select(); }
      return;
    }
    if (mod && !ev.altKey && lk === 'a') {
      if (state.rows.length > 0 && state.columns.length > 0) {
        ev.preventDefault();
        setSelection(0, 0, state.rows.length - 1, state.columns.length - 1, { noScroll: true });
      }
      return;
    }

    if (mod && !ev.altKey && lk === 'v') {
      var imgTarget = resolveImagePasteTarget();
      var activeColObj = state.activeCell ? state.columns.find(function (c) { return c.name === state.activeCell.colName; }) : null;
      if (imgTarget && ((activeColObj && activeColObj.type === 'image') || state.drawerFocusCol)) {
        var pressAt = Date.now();
        setTimeout(function () {
          if (lastPasteHandledAt < pressAt - 20) {
            void pasteImageFromClipboard(imgTarget.rowId, imgTarget.colName);
          }
        }, 90);
      }
      return;
    }

    if (mod && !ev.altKey && lk === 'c') {
      var selText = window.getSelection ? String(window.getSelection()) : '';
      if (!selText && (state.activeCell || state.selection || state.selectedColName || state.selectedRowIds.size > 0)) {
        ev.preventDefault();
        void copyActiveSelection();
      }
      return;
    }
    if (mod && !ev.altKey && lk === 'x') {
      var xSelText = window.getSelection ? String(window.getSelection()) : '';
      if (!xSelText && (state.activeCell || state.selection || state.selectedColName)) {
        ev.preventDefault();
        void cutActiveSelection();
      }
      return;
    }
    if (mod && !ev.altKey && lk === 'd') {
      ev.preventDefault();
      void fillDirection('down');
      return;
    }
    if (mod && !ev.altKey && lk === 'r') {
      ev.preventDefault();
      void fillDirection('right');
      return;
    }

    if (state.rows.length === 0 || state.columns.length === 0) return;
    var anchor = getAnchorIndices();
    if (!anchor) return;
    var rIdx = anchor.r;
    var cIdx = anchor.c;
    var extR = state.selection ? state.selection.r2 : rIdx;
    var extC = state.selection ? state.selection.c2 : cIdx;
    var curRow = state.rows[rIdx];
    var curCol = state.columns[cIdx];

    var navTarget = function (tr, tc) {
      if (ev.shiftKey) setSelection(rIdx, cIdx, tr, tc);
      else setSelection(tr, tc, tr, tc);
    };

    if (ev.key === 'ArrowUp' || ev.key === 'ArrowDown' || ev.key === 'ArrowLeft' || ev.key === 'ArrowRight') {
      ev.preventDefault();
      var dr = ev.key === 'ArrowUp' ? -1 : (ev.key === 'ArrowDown' ? 1 : 0);
      var dc = ev.key === 'ArrowLeft' ? -1 : (ev.key === 'ArrowRight' ? 1 : 0);
      var baseR = ev.shiftKey ? extR : rIdx;
      var baseC = ev.shiftKey ? extC : cIdx;
      if (mod) {
        var edge = jumpEdge(baseR, baseC, dr, dc);
        navTarget(edge.r, edge.c);
      } else {
        navTarget(baseR + dr, baseC + dc);
      }
    } else if (ev.key === 'Home') {
      ev.preventDefault();
      if (mod) navTarget(0, 0);
      else navTarget(ev.shiftKey ? extR : rIdx, 0);
    } else if (ev.key === 'End') {
      ev.preventDefault();
      if (mod) navTarget(state.rows.length - 1, state.columns.length - 1);
      else navTarget(ev.shiftKey ? extR : rIdx, state.columns.length - 1);
    } else if (ev.key === 'PageUp' || ev.key === 'PageDown') {
      ev.preventDefault();
      var pageStep = Math.max(1, Math.floor((($('grid-wrap').clientHeight || 400) / getGridRowHeight()) - 1));
      var pr = (ev.shiftKey ? extR : rIdx) + (ev.key === 'PageDown' ? pageStep : -pageStep);
      navTarget(pr, ev.shiftKey ? extC : cIdx);
    } else if (ev.key === 'Tab') {
      ev.preventDefault();
      var nextC = cIdx + (ev.shiftKey ? -1 : 1);
      var nextR = rIdx;
      if (nextC < 0) { nextC = state.columns.length - 1; nextR = Math.max(0, rIdx - 1); }
      if (nextC >= state.columns.length) { nextC = 0; nextR = Math.min(state.rows.length - 1, rIdx + 1); }
      setSelection(nextR, nextC, nextR, nextC);
    } else if (ev.key === ' ') {
      var spRng = getNormalizedRange();
      if (spRng && state.columns[spRng.minC].type === 'checkbox') {
        ev.preventDefault();
        var anyUnchecked = false;
        var chkUpdates = [];
        for (var sr = spRng.minR; sr <= spRng.maxR; sr++) {
          for (var sc = spRng.minC; sc <= spRng.maxC; sc++) {
            var scol = state.columns[sc];
            if (!scol || scol.type !== 'checkbox') continue;
            if (String(state.rows[sr][scol.name]) !== '1' && state.rows[sr][scol.name] !== true) anyUnchecked = true;
          }
        }
        var nextChk = anyUnchecked ? 1 : 0;
        for (var sr2 = spRng.minR; sr2 <= spRng.maxR; sr2++) {
          for (var sc2 = spRng.minC; sc2 <= spRng.maxC; sc2++) {
            var scol2 = state.columns[sc2];
            if (!scol2 || scol2.type !== 'checkbox') continue;
            chkUpdates.push({ rowId: state.rows[sr2]._id, colName: scol2.name, value: nextChk });
          }
        }
        void applyBulkCellChanges({ updates: chkUpdates }, 'Toggle Checkbox');
      } else if (curCol.type === 'select') {
        ev.preventDefault();
        var selTd = setSelection(rIdx, cIdx, rIdx, cIdx);
        if (selTd) startCellEdit(selTd, curRow, curCol);
      }
    } else if (ev.key === 'Enter' || ev.key === 'F2') {
      ev.preventDefault();
      if (curCol.type === 'image') triggerImagePicker(curRow._id, curCol.name);
      else if (curCol.type === 'checkbox') void saveCell(curRow._id, curCol.name, String(curRow[curCol.name]) === '1' ? 0 : 1, 'Toggle Checkbox');
      else {
        var td = setSelection(rIdx, cIdx, rIdx, cIdx);
        if (td) startCellEdit(td, curRow, curCol);
      }
    } else if (ev.key === 'Delete' || ev.key === 'Backspace') {
      ev.preventDefault();
      void clearActiveRange('Clear');
    } else if (!mod && !ev.altKey && ev.key.length === 1) {
      if (curCol.type === 'text' || curCol.type === 'number' || curCol.type === 'select' || curCol.type === 'date') {
        ev.preventDefault();
        var editTd = setSelection(rIdx, cIdx, rIdx, cIdx);
        if (editTd) startCellEdit(editTd, curRow, curCol, ev.key);
      }
    }
  });

  // Boot
  void loadDBs('');
})();
