(function () {
  var cfg = window.__AZUR_PLUGIN_CFG__ || {};
  var pluginId = cfg.pluginId || 'mini-web';
  var token = cfg.token || '';
  var origin = window.location.origin;

  var state = {
    currentUrl: '',
    history: [],
    scrollMap: {},
    noImg: false,
    noCSS: false,
    adBlock: true,
    readerCss: false,
    theme: 'ide',
    fontSize: 14,
    contrast: 1.0,
    zen: false,
    engine: 'auto' // 'auto' | 'native' | 'proxy'
  };
  var extensions = [];
  var lastNavUrl = '';
  var lastNavId = '';
  var pendingRestore = null;
  var browseHtmlResolvers = {};
  var browseHtmlSeq = 1;
  var nativeAvailable = false;
  var nativeES = null;
  var nativeExtStatus = {};
  var nativeActivePage = false;
  var hostRect = { x: 0, y: 0, width: 0, height: 0, dpr: window.devicePixelRatio || 1, visible: false };

  var $ = function (id) { return document.getElementById(id); };
  var toolbar = $('toolbar');
  var btnZenExit = $('btn-zen-exit');
  var statusBar = $('status-bar');
  var loadingBar = $('loading-bar');
  var startView = $('start-view');
  var startHistoryWrap = $('start-history-wrap');
  var startHistory = $('start-history');
  var startExtHint = $('start-ext-hint');
  var urlInput = $('url-input');
  var urlHistoryList = $('url-history');
  var stageEl = document.querySelector('.mw-stage');
  var pageFrame = $('page-frame');
  var nativePh = $('native-placeholder');
  var btnEngine = $('btn-engine');
  var btnNoImg = $('btn-noimg');
  var btnNoCSS = $('btn-nocss');
  var btnAdBlock = $('btn-adblock');
  var btnReader = $('btn-reader');
  var selTheme = $('sel-theme');
  var rngContrast = $('rng-contrast');
  var extStrip = $('ext-strip');
  var extPopupBox = $('ext-popup-box');
  var extPopupTitle = $('ext-popup-title');
  var extPopupFrame = $('ext-popup-frame');
  var extMgrBox = $('ext-mgr-box');
  var extList = $('ext-list');
  var extSubBg = $('ext-sub-backdrop');
  var extSubTitle = $('ext-sub-title');
  var extSubFrame = $('ext-sub-frame');
  var bgHosts = $('bg-hosts');

  var noticeTimer = null;
  function showNotice(msg, ms) {
    if (!msg) return;
    if (noticeTimer) clearTimeout(noticeTimer);
    statusBar.textContent = msg;
    statusBar.classList.remove('hidden');
    noticeTimer = setTimeout(function () { statusBar.classList.add('hidden'); }, ms || 3000);
  }

  function setLoading(on) {
    loadingBar.classList.toggle('hidden', !on);
  }

  function apiUrl(path) {
    var sep = path.indexOf('?') >= 0 ? '&' : '?';
    return origin + path + sep + 'token=' + encodeURIComponent(token);
  }

  function pluginLog(level, message, detail) {
    try {
      fetch(apiUrl('/api/log/' + encodeURIComponent(pluginId)), {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          level: level || 'INFO',
          message: String(message || ''),
          detail: detail ? String(detail) : ''
        })
      }).catch(function () {});
    } catch (e) {}
  }

  window.addEventListener('error', function (ev) {
    pluginLog('ERROR', 'Unhandled plugin error', (ev.message || 'unknown') + ' @ ' + (ev.filename || '') + ':' + (ev.lineno || 0));
  });
  window.addEventListener('unhandledrejection', function (ev) {
    var reason = ev && ev.reason ? (ev.reason.stack || ev.reason.message || String(ev.reason)) : 'unknown';
    pluginLog('ERROR', 'Unhandled plugin rejection', reason);
  });

  function stripQuotes(raw) {
    var s = String(raw || '').trim();
    if (s.length >= 2 && ((s[0] === '"' && s[s.length - 1] === '"') || (s[0] === '\'' && s[s.length - 1] === '\''))) {
      return s.slice(1, -1).trim();
    }
    return s;
  }

  function isLocalHtmlInput(raw) {
    var s = stripQuotes(raw);
    if (!s) return false;
    return /^file:\/\//i.test(s) || /^[a-zA-Z]:[\\/]/.test(s) || /^\\\\/.test(s) || /^\/.+\.html?$/i.test(s);
  }

  function formatHistoryLabel(u) {
    if (/^file:\/\//i.test(u)) {
      try {
        var dec = decodeURIComponent(u.replace(/^file:\/+/i, ''));
        var parts = dec.split(/[\\/]/).filter(Boolean);
        return 'File: ' + (parts[parts.length - 1] || dec);
      } catch (e) {
        return 'File: ' + u.replace(/^file:\/+/i, '');
      }
    }
    return u.replace(/^https?:\/\//i, '');
  }

  function browseHtmlFile() {
    return new Promise(function (resolve) {
      var reqId = 'bh_' + (browseHtmlSeq++);
      browseHtmlResolvers[reqId] = resolve;
      window.parent.postMessage({ type: 'azur:browse-html-file', reqId: reqId, title: 'Open HTML File' }, '*');
      setTimeout(function () {
        if (browseHtmlResolvers[reqId]) {
          delete browseHtmlResolvers[reqId];
          resolve('');
        }
      }, 60000);
    });
  }

  function toProxyUrl(target) {
    var raw = String(target || '').trim();
    if (!raw) return '';
    if (!/^https?:\/\//i.test(raw)) raw = 'https://' + raw;
    try {
      var u = new URL(raw);
      var sc = u.protocol.replace(':', '');
      return origin + '/p/' + encodeURIComponent(pluginId) + '/' + sc + '/' + u.host + u.pathname + u.search + u.hash;
    } catch (e) {
      return '';
    }
  }

  function saveState() {
    fetch(apiUrl('/api/storage/' + encodeURIComponent(pluginId)), {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(state)
    }).catch(function () {});
  }

  var saveDebounceTimer = null;
  function saveStateDebounced() {
    if (saveDebounceTimer) clearTimeout(saveDebounceTimer);
    saveDebounceTimer = setTimeout(saveState, 600);
  }

  function isNativeMode() {
    if (!nativeAvailable) return false;
    return state.engine !== 'proxy';
  }

  function toLocalFileUrl(raw) {
    var s = stripQuotes(raw);
    if (/^file:\/\//i.test(s)) return s;
    var slashed = s.replace(/\\/g, '/');
    if (slashed.indexOf('//') === 0) return 'file:' + slashed;
    if (slashed.charAt(0) === '/') return 'file://' + slashed;
    return 'file:///' + slashed;
  }

  function sendNativeCmd(payload) {
    return fetch(apiUrl('/api/native-web/' + encodeURIComponent(pluginId) + '/cmd'), {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(payload || {})
    }).then(function (r) {
      if (!r.ok) {
        return r.text().then(function (t) {
          var d = null;
          try { d = JSON.parse(t); } catch (e) {}
          throw new Error((d && d.error) || t || ('HTTP ' + r.status));
        });
      }
      return r.json();
    });
  }

  function syncNativeBounds() {
    if (!isNativeMode()) {
      nativePh.classList.add('hidden');
      pageFrame.classList.remove('hidden');
      return;
    }
    pageFrame.classList.add('hidden');
    var sr = stageEl.getBoundingClientRect();
    var dpr = hostRect.dpr || window.devicePixelRatio || 1;
    var overlayBlocking = !startView.classList.contains('hidden') ||
      !extMgrBox.classList.contains('hidden') ||
      !extSubBg.classList.contains('hidden');
    var wantVis = !!(hostRect.visible && nativeActivePage && !overlayBlocking && sr.width > 10 && sr.height > 10);
    nativePh.classList.toggle('hidden', !nativeActivePage || wantVis || !startView.classList.contains('hidden'));
    var bx = Math.round((hostRect.x + sr.left) * dpr);
    var by = Math.round((hostRect.y + sr.top) * dpr);
    var bw = Math.round(sr.width * dpr);
    var bh = Math.round(sr.height * dpr);
    sendNativeCmd({ cmd: 'set-bounds', x: bx, y: by, w: bw, h: bh, visible: wantVis }).catch(function () {});
  }

  function ensureNativeEventStream() {
    if (nativeES || !isNativeMode()) return;
    try {
      nativeES = new EventSource(apiUrl('/api/native-web/' + encodeURIComponent(pluginId) + '/events'));
      nativeES.onmessage = function (ev) {
        var d = null;
        try { d = JSON.parse(ev.data); } catch (e) { return; }
        if (!d || !d.event) return;
        if (d.event === 'ready') {
          showNotice('Native WebView2 ready (Pixiv & extensions enabled)', 2200);
          syncProxyOpts();
          pushStyleToPage();
          syncNativeBounds();
        } else if (d.event === 'nav-start') {
          setLoading(true);
        } else if (d.event === 'nav-done') {
          setLoading(false);
          if (d.url && d.url !== 'about:blank') {
            recordUrl(d.url);
            lastNavUrl = d.url;
          }
          if (d.title) {
            // keep IDE tab title stealthy (don't leak novel title to tab bar)
          }
        } else if (d.event === 'scroll' && d.url && typeof d.y === 'number') {
          if (lastNavUrl && d.url !== lastNavUrl) return;
          if (!state.scrollMap || typeof state.scrollMap !== 'object' || Array.isArray(state.scrollMap)) {
            state.scrollMap = {};
          }
          state.scrollMap[d.url] = Math.max(0, Math.round(d.y));
          saveStateDebounced();
        } else if (d.event === 'boss-key') {
          window.parent.postMessage({ type: 'azur:boss-key' }, '*');
        } else if (d.event === 'zen') {
          toggleZen();
        } else if (d.event === 'ext-sync' && Array.isArray(d.items)) {
          nativeExtStatus = {};
          d.items.forEach(function (it) {
            if (it && it.id) nativeExtStatus[it.id] = it;
          });
        } else if (d.event === 'data-cleared') {
          showNotice('Native WebView2 cookies & cache cleared.', 2800);
        } else if (d.event === 'error' && d.message) {
          setLoading(false);
          showNotice(d.message, 4500);
          pluginLog('ERROR', 'Native WebView2 error', d.message);
        }
      };
    } catch (e) {
      pluginLog('WARN', 'EventSource unavailable', e && e.message);
    }
  }

  function restoreScrollForUrl(url, explicitY) {
    if (!url) return;
    var y = explicitY !== undefined ? Number(explicitY) : Number(state.scrollMap && state.scrollMap[url]);
    if (!y || y <= 0) return;
    if (isNativeMode()) {
      sendNativeCmd({ cmd: 'restore-scroll', url: url, y: Math.round(y) }).catch(function () {});
      return;
    }
    try {
      pageFrame.contentWindow.postMessage({ type: 'miniweb:restore-scroll', url: url, y: y }, '*');
    } catch (e) {}
  }

  function syncProxyOpts() {
    if (isNativeMode()) {
      return sendNativeCmd({ cmd: 'set-opts', noImg: !!state.noImg, noCSS: !!state.noCSS, adBlock: !!state.adBlock }).catch(function () {});
    }
    return fetch(apiUrl('/api/proxy-opts/' + encodeURIComponent(pluginId)), {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ noImg: !!state.noImg, noCSS: !!state.noCSS, adBlock: !!state.adBlock })
    }).catch(function (err) {
      pluginLog('WARN', 'syncProxyOpts failed', err && err.message);
    });
  }

  function pushStyleToPage() {
    if (isNativeMode()) {
      sendNativeCmd({
        cmd: 'set-style',
        noImg: !!state.noImg,
        noCSS: !!state.noCSS,
        readerCss: !!state.readerCss,
        theme: state.theme,
        fontSize: state.fontSize,
        contrast: state.contrast
      }).catch(function () {});
      return;
    }
    try {
      pageFrame.contentWindow.postMessage({
        type: 'miniweb:style',
        noImg: !!state.noImg,
        noCSS: !!state.noCSS,
        adblock: !!state.adBlock,
        readerCss: !!state.readerCss,
        theme: state.theme,
        fontSize: state.fontSize,
        contrast: state.contrast
      }, '*');
    } catch (e) {}
  }

  function renderStartView() {
    var hasUrl = !!(state.currentUrl && state.currentUrl.trim());
    startView.classList.toggle('hidden', hasUrl);
    startHistory.innerHTML = '';
    var hist = (state.history || []).slice(0, 12);
    startHistoryWrap.classList.toggle('hidden', hist.length === 0);
    hist.forEach(function (u) {
      var btn = document.createElement('button');
      btn.className = 'mw-hist-chip';
      btn.textContent = formatHistoryLabel(u);
      btn.title = u;
      btn.addEventListener('click', function () {
        navigate(u);
      });
      startHistory.appendChild(btn);
    });
    var enabledCount = extensions.filter(function (x) { return x.enabled; }).length;
    startExtHint.textContent = extensions.length > 0
      ? ('Extensions loaded: ' + enabledCount + '/' + extensions.length + ' enabled.')
      : 'No unpacked Chrome extensions installed yet (open Ext to add one).';
  }

  function renderToolbarState() {
    btnNoImg.classList.toggle('active', !!state.noImg);
    btnNoCSS.classList.toggle('active', !!state.noCSS);
    btnAdBlock.classList.toggle('active', !!state.adBlock);
    btnReader.classList.toggle('active', !!state.readerCss);
    btnEngine.disabled = !nativeAvailable;
    btnEngine.textContent = isNativeMode() ? 'Native' : 'Proxy';
    btnEngine.classList.toggle('active', isNativeMode());
    btnEngine.title = nativeAvailable
      ? (isNativeMode() ? 'Using Native WebView2 (click to switch to Proxy iframe)' : 'Using Proxy iframe (click to switch to Native WebView2)')
      : 'webview-host.exe unavailable — using Proxy iframe';
    selTheme.value = state.theme || 'ide';
    rngContrast.value = String(state.contrast ?? 1);
    toolbar.classList.toggle('hidden', !!state.zen);
    btnZenExit.classList.toggle('hidden', !state.zen);

    urlHistoryList.innerHTML = '';
    (state.history || []).slice(0, 30).forEach(function (u) {
      var opt = document.createElement('option');
      opt.value = u;
      urlHistoryList.appendChild(opt);
    });
    renderStartView();
    if (nativeAvailable) syncNativeBounds();
  }

  function recordUrl(u) {
    if (!u || !/^(https?|file):\/\//i.test(u)) return;
    state.currentUrl = u;
    urlInput.value = u;
    var hist = (state.history || []).filter(function (x) { return x !== u; });
    hist.unshift(u);
    state.history = hist.slice(0, 40);
    renderToolbarState();
    saveState();
  }

  function navigate(targetUrl, opts) {
    if (!(opts && opts.fromBoot)) pendingRestore = null;
    var raw = stripQuotes(targetUrl);
    if (!raw) {
      state.currentUrl = '';
      nativeActivePage = false;
      setLoading(false);
      renderToolbarState();
      urlInput.focus();
      return;
    }
    if (isNativeMode()) {
      var navTarget = isLocalHtmlInput(raw)
        ? toLocalFileUrl(raw)
        : (/^https?:\/\//i.test(raw) ? raw : 'https://' + raw);
      nativeActivePage = true;
      setLoading(true);
      recordUrl(navTarget);
      ensureNativeEventStream();
      var savedScroll = pendingRestore && pendingRestore.url === navTarget ? pendingRestore.y : 0;
      pendingRestore = null;
      sendNativeCmd({ cmd: 'set-opts', noImg: !!state.noImg, noCSS: !!state.noCSS, adBlock: !!state.adBlock })
        .then(function () {
          return sendNativeCmd({
            cmd: 'set-style',
            noImg: !!state.noImg,
            noCSS: !!state.noCSS,
            readerCss: !!state.readerCss,
            theme: state.theme,
            fontSize: state.fontSize,
            contrast: state.contrast
          });
        })
        .then(function () {
          if (savedScroll > 0) return sendNativeCmd({ cmd: 'restore-scroll', url: navTarget, y: Math.round(savedScroll) });
        })
        .then(function () {
          return sendNativeCmd({ cmd: 'navigate', url: navTarget });
        })
        .then(function () {
          syncNativeBounds();
        })
        .catch(function (err) {
          setLoading(false);
          var em = (err && err.message) || 'Native WebView2 navigation failed';
          showNotice(em, 4500);
          pluginLog('ERROR', 'Native navigate failed', em);
        });
      return;
    }
    if (isLocalHtmlInput(raw)) {
      setLoading(true);
      pluginLog('INFO', 'Open local HTML requested', raw);
      fetch(apiUrl('/api/local-file/' + encodeURIComponent(pluginId)), {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ path: raw })
      })
        .then(function (r) {
          return r.text().then(function (txt) {
            var data = null;
            try { data = txt ? JSON.parse(txt) : null; } catch (e) {}
            if (!r.ok) {
              throw new Error((data && data.error) || txt || ('HTTP ' + r.status));
            }
            return data;
          });
        })
        .then(function (res) {
          if (!res || !res.url) throw new Error('Invalid local file response');
          recordUrl(res.fileUrl || raw);
          return syncProxyOpts().then(function () {
            pageFrame.src = origin + res.url;
          });
        })
        .catch(function (err) {
          setLoading(false);
          var msg = (err && err.message) || 'Cannot open local HTML file';
          showNotice(msg, 4500);
          pluginLog('ERROR', 'Open local HTML failed', raw + ' :: ' + msg);
        });
      return;
    }
    var proxied = toProxyUrl(raw);
    if (!proxied) {
      showNotice('Invalid URL: ' + raw);
      pluginLog('WARN', 'Invalid URL entered', raw);
      return;
    }
    var clean = /^https?:\/\//i.test(raw) ? raw : 'https://' + raw;
    pluginLog('INFO', 'Navigate requested', clean);
    setLoading(true);
    recordUrl(clean);
    syncProxyOpts().then(function () {
      pageFrame.src = proxied;
    });
  }

  function closePopovers() {
    extPopupBox.classList.add('hidden');
    extMgrBox.classList.add('hidden');
    if (isNativeMode()) {
      sendNativeCmd({ cmd: 'close-ext-popup' }).catch(function () {});
      syncNativeBounds();
    }
  }

  function renderExtensions() {
    extStrip.innerHTML = '';
    extList.innerHTML = '';
    bgHosts.innerHTML = '';

    extensions.forEach(function (ext) {
      if (!isNativeMode() && ext.enabled && ext.hasBackground) {
        var bg = document.createElement('iframe');
        bg.src = apiUrl('/ext-bg/' + encodeURIComponent(pluginId) + '/' + encodeURIComponent(ext.id));
        bgHosts.appendChild(bg);
      }
      if (ext.enabled && ext.popupPath) {
        var btn = document.createElement('button');
        btn.className = 'mw-ext-btn';
        btn.title = ext.name + ' v' + (ext.version || '') + ' — Click to open extension settings';
        if (ext.iconPath) {
          var img = document.createElement('img');
          img.className = 'mw-ext-ico';
          img.src = origin + '/ext-raw/' + encodeURIComponent(pluginId) + '/' + encodeURIComponent(ext.id) + '/' + ext.iconPath;
          btn.appendChild(img);
        }
        var lbl = document.createElement('span');
        lbl.textContent = ext.name.length > 14 ? ext.name.slice(0, 12) + '..' : ext.name;
        btn.appendChild(lbl);
        btn.addEventListener('click', function (ev) {
          ev.stopPropagation();
          if (isNativeMode()) {
            extMgrBox.classList.add('hidden');
            var br = btn.getBoundingClientRect();
            var dpr = hostRect.dpr || window.devicePixelRatio || 1;
            ensureNativeEventStream();
            sendNativeCmd({
              cmd: 'open-ext-popup',
              id: ext.id,
              popupPath: ext.popupPath,
              x: Math.round((hostRect.x + br.left) * dpr),
              y: Math.round((hostRect.y + br.bottom + 4) * dpr),
              w: Math.round(360 * dpr),
              h: Math.round(480 * dpr)
            }).catch(function (err) {
              showNotice((err && err.message) || 'Cannot open extension popup', 3500);
            });
            return;
          }
          var wasOpen = !extPopupBox.classList.contains('hidden') && extPopupTitle.textContent === ext.name;
          closePopovers();
          if (!wasOpen) {
            extPopupTitle.textContent = ext.name;
            extPopupFrame.src =
              origin + '/ext-raw/' + encodeURIComponent(pluginId) + '/' + encodeURIComponent(ext.id) + '/' + ext.popupPath +
              '?target=' + encodeURIComponent(state.currentUrl || '');
            extPopupBox.classList.remove('hidden');
          }
        });
        extStrip.appendChild(btn);
      }

      var card = document.createElement('div');
      card.className = 'mw-ext-card';
      var infoDiv = document.createElement('div');
      infoDiv.className = 'mw-ext-info';
      var n = document.createElement('div');
      n.className = 'mw-ext-name';
      n.textContent = ext.name + (ext.version ? ' (v' + ext.version + ')' : '');
      var d = document.createElement('div');
      d.className = 'mw-ext-desc';
      d.textContent = ext.description || ext.id;
      infoDiv.appendChild(n);
      infoDiv.appendChild(d);

      var chk = document.createElement('input');
      chk.type = 'checkbox';
      chk.checked = !!ext.enabled;
      chk.title = 'Enable / Disable extension';
      chk.addEventListener('change', function () {
        pluginLog('INFO', 'Toggle extension', ext.id + ' -> ' + chk.checked);
        fetch(apiUrl('/api/extensions/' + encodeURIComponent(pluginId) + '/' + encodeURIComponent(ext.id) + '/toggle'), {
          method: 'POST',
          headers: { 'Content-Type': 'application/json' },
          body: JSON.stringify({ enabled: chk.checked })
        }).then(function () {
          loadExtensions().then(function () {
            if (pageFrame.src && pageFrame.src !== 'about:blank') pageFrame.contentWindow.location.reload();
          });
        });
      });

      card.appendChild(infoDiv);
      card.appendChild(chk);
      extList.appendChild(card);
    });

    if (extensions.length === 0) {
      var empty = document.createElement('div');
      empty.className = 'mw-ext-desc';
      empty.textContent = 'No extensions installed yet.';
      extList.appendChild(empty);
    }
    renderStartView();
  }

  function loadExtensions() {
    return fetch(apiUrl('/api/extensions/' + encodeURIComponent(pluginId)))
      .then(function (r) { return r.json(); })
      .then(function (list) {
        extensions = Array.isArray(list) ? list : [];
        pluginLog('INFO', 'Loaded extensions list', 'count=' + extensions.length);
        renderExtensions();
      })
      .catch(function (err) {
        pluginLog('ERROR', 'Failed loading extensions list', err && err.message);
      });
  }

  // Event wiring
  $('btn-back').addEventListener('click', function () {
    if (isNativeMode()) { sendNativeCmd({ cmd: 'back' }).catch(function () {}); return; }
    try { pageFrame.contentWindow.history.back(); } catch (e) {}
  });
  $('btn-fwd').addEventListener('click', function () {
    if (isNativeMode()) { sendNativeCmd({ cmd: 'forward' }).catch(function () {}); return; }
    try { pageFrame.contentWindow.history.forward(); } catch (e) {}
  });
  $('btn-reload').addEventListener('click', function () {
    if (!state.currentUrl) return;
    setLoading(true);
    if (isNativeMode()) { sendNativeCmd({ cmd: 'reload' }).catch(function () { setLoading(false); }); return; }
    try { pageFrame.contentWindow.location.reload(); } catch (e) { setLoading(false); }
  });
  $('btn-engine').addEventListener('click', function () {
    if (!nativeAvailable) return;
    var next = isNativeMode() ? 'proxy' : 'native';
    state.engine = next;
    saveState();
    if (next === 'proxy') {
      sendNativeCmd({ cmd: 'hide' }).catch(function () {});
      nativePh.classList.add('hidden');
      pageFrame.classList.remove('hidden');
    } else {
      pageFrame.src = 'about:blank';
      pageFrame.classList.add('hidden');
      ensureNativeEventStream();
    }
    renderExtensions();
    renderToolbarState();
    showNotice('Switched to ' + (next === 'native' ? 'Native WebView2' : 'Proxy iframe') + ' mode.', 2000);
    if (state.currentUrl) navigate(state.currentUrl);
  });
  $('btn-clear-data').addEventListener('click', function () {
    if (isNativeMode()) {
      sendNativeCmd({ cmd: 'clear-data' }).catch(function (e) { showNotice(e.message, 3500); });
    } else {
      showNotice('Switch to Native mode to clear WebView2 cookies.', 2500);
    }
  });
  $('btn-go').addEventListener('click', function () { navigate(urlInput.value); });
  $('btn-open-file').addEventListener('click', function () {
    browseHtmlFile().then(function (chosen) {
      if (chosen) navigate(chosen);
    });
  });
  urlInput.addEventListener('keydown', function (e) { if (e.key === 'Enter') navigate(urlInput.value); });

  btnNoImg.addEventListener('click', function () {
    state.noImg = !state.noImg;
    renderToolbarState();
    saveState();
    syncProxyOpts().then(pushStyleToPage);
  });
  btnNoCSS.addEventListener('click', function () {
    state.noCSS = !state.noCSS;
    renderToolbarState();
    saveState();
    pluginLog('INFO', 'Toggle No-CSS', String(state.noCSS));
    syncProxyOpts().then(function () {
      if (!state.noCSS && state.currentUrl && pageFrame.src && pageFrame.src !== 'about:blank') {
        setLoading(true);
        try {
          pageFrame.contentWindow.location.reload();
        } catch (e) {
          setLoading(false);
          pushStyleToPage();
        }
      } else {
        pushStyleToPage();
      }
    });
  });
  btnAdBlock.addEventListener('click', function () {
    state.adBlock = !state.adBlock;
    renderToolbarState();
    saveState();
    syncProxyOpts().then(pushStyleToPage);
  });
  btnReader.addEventListener('click', function () {
    state.readerCss = !state.readerCss;
    renderToolbarState();
    saveState();
    pushStyleToPage();
  });
  selTheme.addEventListener('change', function () {
    state.theme = selTheme.value;
    saveState();
    pushStyleToPage();
  });
  $('btn-font-dec').addEventListener('click', function () {
    state.fontSize = Math.max(11, (state.fontSize || 14) - 1);
    saveState();
    pushStyleToPage();
  });
  $('btn-font-inc').addEventListener('click', function () {
    state.fontSize = Math.min(26, (state.fontSize || 14) + 1);
    saveState();
    pushStyleToPage();
  });
  rngContrast.addEventListener('input', function () {
    state.contrast = parseFloat(rngContrast.value) || 1;
    saveState();
    pushStyleToPage();
  });

  function toggleZen() {
    state.zen = !state.zen;
    renderToolbarState();
    saveState();
  }
  $('btn-zen').addEventListener('click', toggleZen);
  btnZenExit.addEventListener('click', toggleZen);

  $('btn-boss').addEventListener('click', function () {
    window.parent.postMessage({ type: 'azur:boss-key' }, '*');
  });

  $('btn-ext-mgr').addEventListener('click', function (ev) {
    ev.stopPropagation();
    var wasOpen = !extMgrBox.classList.contains('hidden');
    closePopovers();
    if (!wasOpen) {
      loadExtensions();
      extMgrBox.classList.remove('hidden');
      syncNativeBounds();
    }
  });
  $('btn-close-popup').addEventListener('click', function () { extPopupBox.classList.add('hidden'); syncNativeBounds(); });
  $('btn-close-mgr').addEventListener('click', function () { extMgrBox.classList.add('hidden'); syncNativeBounds(); });
  $('btn-close-sub').addEventListener('click', function () { extSubBg.classList.add('hidden'); extSubFrame.src = 'about:blank'; syncNativeBounds(); });
  $('btn-reload-ext').addEventListener('click', function () {
    loadExtensions().then(function () { showNotice('Reloaded extensions list.'); });
  });
  $('btn-open-ext-dir').addEventListener('click', function () {
    window.parent.postMessage({ type: 'azur:open-extensions-folder' }, '*');
  });
  $('btn-add-ext').addEventListener('click', function () {
    window.parent.postMessage({ type: 'azur:install-extension' }, '*');
  });

  pageFrame.addEventListener('load', function () {
    setLoading(false);
    if (state.currentUrl) {
      pushStyleToPage();
    }
  });

  window.addEventListener('message', function (ev) {
    var d = ev.data || {};
    if (d.type === 'azur:theme') {
      document.documentElement.setAttribute('data-ide-theme', d.mode === 'dark' || d.theme === 'night' ? 'night' : 'classic');
      if (d.vars && typeof d.vars === 'object') {
        var rs = document.documentElement.style;
        var map = {
          bgChrome: '--bg',
          bgSubtle: '--chrome',
          bgSurface: '--surface',
          border: '--border',
          text: '--text',
          muted: '--muted',
          accent: '--accent',
          bgSelected: '--accent-bg'
        };
        Object.keys(map).forEach(function (k) {
          if (d.vars[k]) rs.setProperty(map[k], d.vars[k]);
        });
      }
    } else if (d.type === 'azur:host-rect') {
      hostRect = {
        x: Number(d.x) || 0,
        y: Number(d.y) || 0,
        width: Number(d.width) || 0,
        height: Number(d.height) || 0,
        dpr: Number(d.dpr) || window.devicePixelRatio || 1,
        visible: !!d.visible
      };
      syncNativeBounds();
    } else if (d.type === 'azur:boss-key') {
      window.parent.postMessage({ type: 'azur:boss-key' }, '*');
    } else if (d.type === 'miniweb:zen') {
      toggleZen();
    } else if (d.type === 'miniweb:nav' && d.url) {
      setLoading(false);
      recordUrl(d.url);
      pushStyleToPage();
      var isNewDoc = !d.navId || d.navId !== lastNavId;
      if (isNewDoc) {
        if (pendingRestore) {
          var pr = pendingRestore;
          pendingRestore = null;
          if (pr.url === d.url && pr.y > 0) {
            restoreScrollForUrl(d.url, pr.y);
          }
        } else if (lastNavUrl && d.url === lastNavUrl) {
          restoreScrollForUrl(d.url);
        } else if (state.scrollMap && Object.prototype.hasOwnProperty.call(state.scrollMap, d.url)) {
          delete state.scrollMap[d.url];
          saveStateDebounced();
        }
        lastNavUrl = d.url;
        lastNavId = d.navId || '';
      }
    } else if (d.type === 'miniweb:scroll' && d.url && typeof d.y === 'number') {
      if (lastNavUrl && d.url !== lastNavUrl) return;
      if (!state.scrollMap || typeof state.scrollMap !== 'object' || Array.isArray(state.scrollMap)) {
        state.scrollMap = {};
      }
      state.scrollMap[d.url] = Math.max(0, Math.round(d.y));
      var sk = Object.keys(state.scrollMap);
      while (sk.length > 40) {
        delete state.scrollMap[sk.shift()];
      }
      saveStateDebounced();
    } else if (d.type === 'miniweb:error') {
      setLoading(false);
      showNotice(d.error || 'Cannot load page', 5000);
      pluginLog('ERROR', 'Proxied page failed to load', (d.url || '') + ' :: ' + (d.error || ''));
    } else if (d.type === 'miniweb:open-ext-subwindow' && d.url) {
      extSubTitle.textContent = d.title || 'Extension Options';
      extSubFrame.src = d.url;
      extSubBg.classList.remove('hidden');
    } else if (d.type === 'azur:browse-html-file-result' && d.reqId && browseHtmlResolvers[d.reqId]) {
      var hres = browseHtmlResolvers[d.reqId];
      delete browseHtmlResolvers[d.reqId];
      hres(d.path || '');
    } else if (d.type === 'azur:extension-installed') {
      if (d.ok && d.info && d.info.id) {
        pluginLog('INFO', 'Installed extension via UI', d.info.name + ' (' + d.info.id + ')');
        loadExtensions().then(function () {
          showNotice('Installed extension: ' + d.info.name);
          if (pageFrame.src && pageFrame.src !== 'about:blank') pageFrame.contentWindow.location.reload();
        });
      } else if (d.error) {
        pluginLog('ERROR', 'Install extension failed', d.error);
        showNotice('Install failed: ' + d.error, 4000);
      }
    }
  });

  window.addEventListener('keydown', function (e) {
    if (e.altKey && !e.ctrlKey && !e.metaKey) {
      var k = (e.key || '').toLowerCase();
      if (k === 'q') {
        e.preventDefault();
        window.parent.postMessage({ type: 'azur:boss-key' }, '*');
      } else if (k === 'z') {
        e.preventDefault();
        toggleZen();
      }
    }
  });

  if (typeof ResizeObserver !== 'undefined' && stageEl) {
    new ResizeObserver(function () { if (isNativeMode()) syncNativeBounds(); }).observe(stageEl);
  }
  window.addEventListener('pagehide', function () {
    if (isNativeMode()) {
      sendNativeCmd({ cmd: 'hide' }).catch(function () {});
    }
  });

  // Boot: check native engine availability + restore saved state & extensions
  Promise.all([
    fetch(apiUrl('/api/storage/' + encodeURIComponent(pluginId))).then(function (r) { return r.json(); }).catch(function () { return null; }),
    fetch(apiUrl('/api/native-web/' + encodeURIComponent(pluginId) + '/status')).then(function (r) { return r.json(); }).catch(function () { return null; })
  ])
    .then(function (results) {
      var saved = results[0];
      var nat = results[1];
      if (saved && typeof saved === 'object') {
        Object.assign(state, saved);
      }
      if (!state.scrollMap || typeof state.scrollMap !== 'object' || Array.isArray(state.scrollMap)) {
        state.scrollMap = {};
      }
      nativeAvailable = !!(nat && nat.available);
      if (nativeAvailable && state.engine === 'auto') {
        state.engine = 'native';
      }
    })
    .finally(function () {
      pluginLog('INFO', 'Mini-Web UI booted', 'engine=' + (isNativeMode() ? 'native' : 'proxy') + (state.currentUrl ? (' lastUrl=' + state.currentUrl) : ' start-view'));
      renderToolbarState();
      urlInput.value = state.currentUrl || '';
      if (isNativeMode()) ensureNativeEventStream();
      loadExtensions();
      window.parent.postMessage({ type: 'azur:request-host-rect' }, '*');
      if (state.currentUrl) {
        var savedY = Number(state.scrollMap && state.scrollMap[state.currentUrl]) || 0;
        pendingRestore = savedY > 0 ? { url: state.currentUrl, y: savedY } : null;
        navigate(state.currentUrl, { fromBoot: true });
      } else {
        urlInput.focus();
      }
    });
})();
