package pluginhost

const extShimJS = `(function() {
  var cfg = window.__AZUR_SHIM_CFG__ || {};
  var pluginId = cfg.pluginId || '';
  var extId = cfg.extId || '';
  var token = cfg.token || '';
  var role = cfg.role || 'page';
  var extOrigin = window.location.origin;

  window.__AZUR_EXT_SHIMS__ = window.__AZUR_EXT_SHIMS__ || {};
  if (window.__AZUR_EXT_SHIMS__[extId] && role === 'content') return;

  var senderId = role + '_' + Math.random().toString(36).slice(2);
  var bcName = 'azur-ext:' + pluginId + ':' + extId;
  var bc = typeof BroadcastChannel !== 'undefined' ? new BroadcastChannel(bcName) : null;
  var msgListeners = [];
  var installedListeners = [];
  var storageListeners = [];
  var menuListeners = [];
  var pendingReplies = {};

  function resolveExtUrl(rel) {
    if (!rel) return extOrigin + '/ext-raw/' + pluginId + '/' + extId + '/';
    if (/^https?:/i.test(rel)) return rel;
    rel = String(rel).replace(/^\/+/, '');
    return extOrigin + '/ext-raw/' + pluginId + '/' + extId + '/' + rel;
  }

  // Raw loopback fetch saved before patching
  var nativeFetch = window.fetch.bind(window);
  var NativeXHR = window.XMLHttpRequest;

  function toExtFetchURL(rawUrl) {
    return extOrigin + '/ext-fetch?token=' + encodeURIComponent(token) + '&url=' + encodeURIComponent(rawUrl);
  }

  function extFetch(input, init) {
    var rawUrl = typeof input === 'string' ? input : (input && input.url) || '';
    if (/^https?:/i.test(rawUrl) && rawUrl.indexOf(extOrigin) !== 0) {
      return nativeFetch(toExtFetchURL(rawUrl), init);
    }
    return nativeFetch(input, init);
  }

  function ExtXMLHttpRequest() {
    var xhr = new NativeXHR();
    var origOpen = xhr.open.bind(xhr);
    xhr.open = function(method, url, async, user, pass) {
      if (typeof url === 'string' && /^https?:/i.test(url) && url.indexOf(extOrigin) !== 0) {
        url = toExtFetchURL(url);
      }
      return origOpen(method, url, async !== false, user, pass);
    };
    return xhr;
  }
  ExtXMLHttpRequest.DONE = 4;
  ExtXMLHttpRequest.HEADERS_RECEIVED = 2;
  ExtXMLHttpRequest.LOADING = 3;
  ExtXMLHttpRequest.OPENED = 1;
  ExtXMLHttpRequest.UNSENT = 0;

  if (role === 'background' || role === 'popup') {
    window.fetch = extFetch;
    window.XMLHttpRequest = ExtXMLHttpRequest;
  }

  if (role === 'popup') {
    var origOpenWin = window.open ? window.open.bind(window) : null;
    window.open = function(url) {
      var target = url ? String(url) : '';
      if (target && !/^https?:/i.test(target) && target.indexOf('/ext-raw/') !== 0) {
        try {
          target = new URL(target, window.location.href).href;
        } catch (e) {}
      }
      window.parent.postMessage({
        type: 'miniweb:open-ext-subwindow',
        extId: extId,
        url: target,
        title: extId
      }, '*');
      return { closed: false, focus: function() {}, close: function() {} };
    };
    void origOpenWin;
  }

  function storageUrl(area) {
    return extOrigin + '/api/ext-storage/' + encodeURIComponent(pluginId) + '/' + encodeURIComponent(extId) + '/' + encodeURIComponent(area) + '?token=' + encodeURIComponent(token);
  }

  function readStorageAll(area) {
    return nativeFetch(storageUrl(area)).then(function(r) {
      if (!r.ok) return {};
      return r.json();
    }).catch(function() { return {}; });
  }

  function writeStorageAll(area, data) {
    return nativeFetch(storageUrl(area), {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(data || {})
    });
  }

  function filterKeys(store, keys) {
    if (keys === null || keys === undefined) return Object.assign({}, store);
    var out = {};
    if (typeof keys === 'string') {
      if (Object.prototype.hasOwnProperty.call(store, keys)) out[keys] = store[keys];
      return out;
    }
    if (Array.isArray(keys)) {
      for (var i = 0; i < keys.length; i++) {
        var k = keys[i];
        if (Object.prototype.hasOwnProperty.call(store, k)) out[k] = store[k];
      }
      return out;
    }
    if (typeof keys === 'object') {
      var ks = Object.keys(keys);
      for (var j = 0; j < ks.length; j++) {
        var dk = ks[j];
        out[dk] = Object.prototype.hasOwnProperty.call(store, dk) ? store[dk] : keys[dk];
      }
      return out;
    }
    return out;
  }

  function makeStorageArea(area) {
    return {
      get: function(keys, cb) {
        if (typeof keys === 'function') { cb = keys; keys = null; }
        var p = readStorageAll(area).then(function(store) {
          var res = filterKeys(store, keys);
          if (typeof cb === 'function') cb(res);
          return res;
        });
        return p;
      },
      set: function(items, cb) {
        var p = readStorageAll(area).then(function(store) {
          var changes = {};
          var keys = Object.keys(items || {});
          for (var i = 0; i < keys.length; i++) {
            var k = keys[i];
            changes[k] = { oldValue: store[k], newValue: items[k] };
            store[k] = items[k];
          }
          return writeStorageAll(area, store).then(function() {
            if (bc) {
              bc.postMessage({ __kind: 'storageChanged', area: area, changes: changes, from: senderId });
            }
            for (var j = 0; j < storageListeners.length; j++) {
              try { storageListeners[j](changes, area); } catch (e) {}
            }
            if (typeof cb === 'function') cb();
          });
        });
        return p;
      },
      remove: function(keys, cb) {
        var list = Array.isArray(keys) ? keys : [keys];
        var p = readStorageAll(area).then(function(store) {
          var changes = {};
          for (var i = 0; i < list.length; i++) {
            var k = list[i];
            if (Object.prototype.hasOwnProperty.call(store, k)) {
              changes[k] = { oldValue: store[k], newValue: undefined };
              delete store[k];
            }
          }
          return writeStorageAll(area, store).then(function() {
            if (bc) {
              bc.postMessage({ __kind: 'storageChanged', area: area, changes: changes, from: senderId });
            }
            for (var j = 0; j < storageListeners.length; j++) {
              try { storageListeners[j](changes, area); } catch (e) {}
            }
            if (typeof cb === 'function') cb();
          });
        });
        return p;
      },
      clear: function(cb) {
        var p = writeStorageAll(area, {}).then(function() {
          if (typeof cb === 'function') cb();
        });
        return p;
      }
    };
  }

  function dispatchMessage(payload, cb) {
    var msgId = 'm_' + Math.random().toString(36).slice(2) + '_' + Date.now();
    var p = new Promise(function(resolve) {
      var settled = false;
      var timer = setTimeout(function() {
        if (settled) return;
        settled = true;
        delete pendingReplies[msgId];
        if (typeof cb === 'function') cb(undefined);
        resolve(undefined);
      }, 15000);
      pendingReplies[msgId] = function(resp) {
        if (settled) return;
        settled = true;
        clearTimeout(timer);
        delete pendingReplies[msgId];
        if (typeof cb === 'function') cb(resp);
        resolve(resp);
      };
      if (bc) {
        bc.postMessage({
          __kind: 'runtimeMsg',
          msgId: msgId,
          from: senderId,
          payload: payload,
          sender: { id: extId, url: (window.__AZUR_TARGET_URL__ || window.location.href), tab: { id: 1, url: (window.__AZUR_TARGET_URL__ || window.location.href) } }
        });
      } else {
        pendingReplies[msgId](undefined);
      }
    });
    return p;
  }

  if (bc) {
    bc.onmessage = function(ev) {
      var d = ev.data || {};
      if (d.from === senderId) return;
      if (d.__kind === 'runtimeMsg') {
        var responded = false;
        var reply = function(resp) {
          if (responded) return;
          responded = true;
          bc.postMessage({ __kind: 'runtimeReply', msgId: d.msgId, from: senderId, response: resp });
        };
        for (var i = 0; i < msgListeners.length; i++) {
          try {
            var keepAsync = msgListeners[i](d.payload, d.sender || {}, reply);
            if (keepAsync === true) {
              // async response will invoke reply later
            }
          } catch (e) {
            console.error('[ext-msg]', extId, e);
          }
        }
      } else if (d.__kind === 'runtimeReply') {
        var fn = pendingReplies[d.msgId];
        if (fn) fn(d.response);
      } else if (d.__kind === 'storageChanged') {
        for (var j = 0; j < storageListeners.length; j++) {
          try { storageListeners[j](d.changes, d.area); } catch (e) {}
        }
      }
    };
  }

  function detectLang(text, cb) {
    var s = String(text || '');
    var zhCount = (s.match(/[\u4e00-\u9fff]/g) || []).length;
    var ratio = s.length > 0 ? Math.round((zhCount / s.length) * 100) : 0;
    var langs = zhCount > 0 ? [{ language: 'zh', percentage: Math.max(50, ratio) }] : [{ language: 'vi', percentage: 90 }];
    var res = { isReliable: true, languages: langs };
    if (typeof cb === 'function') cb(res);
    return Promise.resolve(res);
  }

  var pageUrlProvider = function() { return window.__AZUR_TARGET_URL__ || window.location.href; };

  var chromeObj = {
    runtime: {
      id: extId,
      lastError: null,
      getURL: resolveExtUrl,
      sendMessage: function(extOrMsg, msgOrCb, maybeCb) {
        var payload = extOrMsg;
        var cb = typeof msgOrCb === 'function' ? msgOrCb : maybeCb;
        if (typeof extOrMsg === 'string' && msgOrCb && typeof msgOrCb !== 'function') {
          payload = msgOrCb;
        }
        return dispatchMessage(payload, cb);
      },
      onMessage: {
        addListener: function(fn) { if (typeof fn === 'function') msgListeners.push(fn); },
        removeListener: function(fn) { msgListeners = msgListeners.filter(function(f) { return f !== fn; }); }
      },
      onInstalled: {
        addListener: function(fn) {
          if (typeof fn === 'function') {
            installedListeners.push(fn);
            setTimeout(function() { try { fn({ reason: 'install' }); } catch (e) {} }, 50);
          }
        }
      }
    },
    storage: {
      local: makeStorageArea('local'),
      sync: makeStorageArea('sync'),
      onChanged: {
        addListener: function(fn) { if (typeof fn === 'function') storageListeners.push(fn); },
        removeListener: function(fn) { storageListeners = storageListeners.filter(function(f) { return f !== fn; }); }
      }
    },
    tabs: {
      query: function(_q, cb) {
        var activeUrl = pageUrlProvider();
        try {
          if (window.__AZUR_LAST_PAGE_URL__) activeUrl = window.__AZUR_LAST_PAGE_URL__;
        } catch (e) {}
        var list = [{ id: 1, active: true, url: activeUrl, title: document.title || activeUrl }];
        if (typeof cb === 'function') cb(list);
        return Promise.resolve(list);
      },
      sendMessage: function(_tabId, msg, cb) {
        return dispatchMessage(msg, cb);
      }
    },
    i18n: {
      detectLanguage: detectLang
    },
    contextMenus: {
      create: function(_props, cb) { if (typeof cb === 'function') cb(); },
      removeAll: function(cb) { if (typeof cb === 'function') cb(); },
      onClicked: {
        addListener: function(fn) { if (typeof fn === 'function') menuListeners.push(fn); }
      }
    },
    scripting: {
      executeScript: function(_inj, cb) {
        if (typeof cb === 'function') cb([]);
        return Promise.resolve([]);
      }
    }
  };

  if (role === 'popup') {
    window.__AZUR_LAST_PAGE_URL__ = cfg.targetUrl || '';
    var pageBc = typeof BroadcastChannel !== 'undefined' ? new BroadcastChannel('azur-miniweb-page:' + pluginId) : null;
    if (pageBc) {
      pageBc.onmessage = function(ev) {
        if (ev.data && ev.data.url) {
          window.__AZUR_LAST_PAGE_URL__ = ev.data.url;
        }
      };
    }
  }

  window.__AZUR_EXT_SHIMS__[extId] = {
    chrome: chromeObj,
    fetch: extFetch,
    XMLHttpRequest: ExtXMLHttpRequest
  };
  if (role === 'background' || role === 'popup') {
    window.chrome = chromeObj;
  }
})();`

const pageBridgeJS = `(function() {
  var cfg = window.__AZUR_PAGE_CFG__ || {};
  var targetUrl = cfg.targetUrl || '';
  var pluginId = cfg.pluginId || '';
  var token = cfg.token || '';
  var proxyOrigin = window.location.origin;

  window.__AZUR_TARGET_URL__ = targetUrl;
  try { if (window.history && 'scrollRestoration' in window.history) window.history.scrollRestoration = 'manual'; } catch (e) {}

  var parsedTarget;
  try {
    parsedTarget = new URL(targetUrl);
  } catch (e) {
    parsedTarget = new URL('http://localhost/');
  }

  // Scope document.cookie writes to the proxy origin/path so domain=/secure cookies are accepted by WebView2
  if (parsedTarget.protocol === 'http:' || parsedTarget.protocol === 'https:') {
    var cookieScopePath = '/p/' + encodeURIComponent(pluginId) + '/' + parsedTarget.protocol.replace(':', '') + '/' + parsedTarget.host;
    try {
      var cookieProto = Document.prototype;
      var origCookieDesc = Object.getOwnPropertyDescriptor(cookieProto, 'cookie');
      if (!origCookieDesc && window.HTMLDocument && HTMLDocument.prototype) {
        cookieProto = HTMLDocument.prototype;
        origCookieDesc = Object.getOwnPropertyDescriptor(cookieProto, 'cookie');
      }
      if (origCookieDesc && origCookieDesc.get && origCookieDesc.set && origCookieDesc.configurable) {
        Object.defineProperty(cookieProto, 'cookie', {
          configurable: true,
          enumerable: origCookieDesc.enumerable,
          get: function() {
            return origCookieDesc.get.call(this);
          },
          set: function(val) {
            var parts = String(val || '').split(';');
            var out = [parts[0].trim()];
            for (var i = 1; i < parts.length; i++) {
              var attr = parts[i].trim();
              if (!attr) continue;
              var low = attr.toLowerCase();
              if (low.indexOf('domain=') === 0 || low.indexOf('path=') === 0 || low === 'secure') {
                continue;
              }
              if (low === 'samesite=none') {
                out.push('SameSite=Lax');
                continue;
              }
              out.push(attr);
            }
            out.push('path=' + cookieScopePath);
            return origCookieDesc.set.call(this, out.join('; '));
          }
        });
      }
    } catch (e) {}
  }

  function toProxyUrl(raw) {
    if (!raw || typeof raw !== 'string') return raw;
    var trimmed = raw.trim();
    if (!trimmed || trimmed.charAt(0) === '#' || /^(javascript|mailto|tel|data|blob):/i.test(trimmed)) {
      return raw;
    }
    if (trimmed.indexOf(proxyOrigin + '/p/') === 0 || trimmed.indexOf('/p/') === 0 ||
        trimmed.indexOf(proxyOrigin + '/local/') === 0 || trimmed.indexOf('/local/') === 0) {
      return raw;
    }
    if (trimmed.indexOf(proxyOrigin + '/ext-') === 0 || trimmed.indexOf(proxyOrigin + '/api/') === 0 || trimmed.indexOf(proxyOrigin + '/runtime/') === 0) {
      return raw;
    }
    if (trimmed === proxyOrigin) {
      trimmed = '/';
    } else if (trimmed.indexOf(proxyOrigin + '/') === 0) {
      trimmed = trimmed.slice(proxyOrigin.length);
    }
    try {
      var abs = new URL(trimmed, parsedTarget);
      if (abs.protocol === 'http:' || abs.protocol === 'https:') {
        var scheme = abs.protocol.replace(':', '');
        return proxyOrigin + '/p/' + encodeURIComponent(pluginId) + '/' + scheme + '/' + abs.host + abs.pathname + abs.search + abs.hash;
      }
    } catch (e) {}
    return raw;
  }

  // Patch page fetch & XHR so dynamic chapter loading works seamlessly inside proxy
  var origFetch = window.fetch.bind(window);
  window.fetch = function(input, init) {
    if (typeof input === 'string') {
      input = toProxyUrl(input);
    } else if (input && typeof input === 'object' && input.url) {
      var rewritten = toProxyUrl(input.url);
      if (rewritten !== input.url) {
        input = new Request(rewritten, input);
      }
    }
    return origFetch(input, init);
  };

  var OrigXHR = window.XMLHttpRequest;
  var origXHROpen = OrigXHR.prototype.open;
  OrigXHR.prototype.open = function(method, url) {
    var args = Array.prototype.slice.call(arguments);
    if (typeof url === 'string') {
      args[1] = toProxyUrl(url);
    }
    return origXHROpen.apply(this, args);
  };

  // Throttled JS/resource error forwarding to pluginhost log
  var reportedErrCount = 0;
  function reportPageError(level, message, detail) {
    if (!token || reportedErrCount >= 10) return;
    reportedErrCount++;
    try {
      origFetch(proxyOrigin + '/api/log/' + encodeURIComponent(pluginId) + '?token=' + encodeURIComponent(token), {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({
          level: level || 'ERROR',
          message: String(message || ''),
          detail: detail ? String(detail) : ''
        })
      }).catch(function() {});
    } catch (e) {}
  }

  window.addEventListener('error', function(e) {
    if (e && e.target && e.target !== window && e.target.tagName) {
      var resUrl = e.target.src || e.target.href || '';
      if (resUrl) {
        reportPageError('WARN', 'Resource load failed', e.target.tagName + ' ' + resUrl + ' @ ' + targetUrl);
      }
      return;
    }
    var msg = (e && e.message) ? e.message : 'Script error';
    var loc = (e && e.filename ? e.filename : targetUrl) + ':' + (e && e.lineno ? e.lineno : 0);
    reportPageError('ERROR', 'Page JS error', msg + ' @ ' + loc);
  }, true);

  window.addEventListener('unhandledrejection', function(e) {
    var reason = e && e.reason ? (e.reason.stack || e.reason.message || String(e.reason)) : 'unknown';
    reportPageError('ERROR', 'Page unhandled rejection', reason + ' @ ' + targetUrl);
  });

  // Intercept dynamic DOM URL properties & setAttribute so JS-loaded scripts/links/iframes stay inside proxy
  function patchUrlProp(Ctor, prop) {
    try {
      if (!Ctor || !Ctor.prototype) return;
      var desc = Object.getOwnPropertyDescriptor(Ctor.prototype, prop);
      if (!desc || !desc.set || !desc.configurable) return;
      Object.defineProperty(Ctor.prototype, prop, {
        configurable: true,
        enumerable: desc.enumerable,
        get: desc.get,
        set: function(val) {
          if (typeof val === 'string') val = toProxyUrl(val);
          return desc.set.call(this, val);
        }
      });
    } catch (e) {}
  }
  patchUrlProp(window.HTMLScriptElement, 'src');
  patchUrlProp(window.HTMLImageElement, 'src');
  patchUrlProp(window.HTMLIFrameElement, 'src');
  patchUrlProp(window.HTMLLinkElement, 'href');
  patchUrlProp(window.HTMLFormElement, 'action');

  try {
    var origSetAttr = Element.prototype.setAttribute;
    Element.prototype.setAttribute = function(name, value) {
      if (typeof name === 'string' && typeof value === 'string') {
        var ln = name.toLowerCase();
        if (ln === 'src' || ln === 'href' || ln === 'action') {
          value = toProxyUrl(value);
        }
      }
      return origSetAttr.call(this, name, value);
    };
  } catch (e) {}

  try {
    if (navigator && typeof navigator.sendBeacon === 'function') {
      var origSendBeacon = navigator.sendBeacon.bind(navigator);
      navigator.sendBeacon = function(url, data) {
        if (typeof url === 'string') url = toProxyUrl(url);
        return origSendBeacon(url, data);
      };
    }
  } catch (e) {}

  // Intercept clicks on dynamic links & form submissions
  document.addEventListener('click', function(e) {
    var a = e.target && e.target.closest ? e.target.closest('a[href]') : null;
    if (!a) return;
    var href = a.getAttribute('href');
    if (!href || href.charAt(0) === '#' || /^(javascript|mailto|tel):/i.test(href)) return;
    e.preventDefault();
    var proxied = toProxyUrl(href);
    window.location.href = proxied;
  }, true);

  document.addEventListener('submit', function(e) {
    var form = e.target;
    if (!form || !form.getAttribute) return;
    var act = form.getAttribute('action') || '';
    if (act.indexOf('/p/') !== 0) {
      form.setAttribute('action', toProxyUrl(act || parsedTarget.pathname));
    }
  }, true);

  // Route window.open calls inside the proxy sandbox back into the same tab
  try {
    window.open = function(u) {
      if (u && typeof u === 'string' && !/^(javascript|about|blob):/i.test(u)) {
        window.location.href = toProxyUrl(u);
      }
      return window;
    };
  } catch (e) {}

  // Sync current page URL/title to Mini-Web toolbar & extension popup
  var navId = Date.now().toString(36) + '_' + Math.random().toString(36).slice(2, 7);
  var pageBc = typeof BroadcastChannel !== 'undefined' ? new BroadcastChannel('azur-miniweb-page:' + pluginId) : null;
  function notifyHostNav() {
    var payload = { type: 'miniweb:nav', url: targetUrl, title: document.title || targetUrl, navId: navId };
    try { window.parent.postMessage(payload, '*'); } catch (e) {}
    try { if (pageBc) pageBc.postMessage(payload); } catch (e) {}
  }
  window.addEventListener('DOMContentLoaded', notifyHostNav);
  window.addEventListener('load', notifyHostNav);
  setTimeout(notifyHostNav, 50);

  // Live Reader / Stealth / AdBlock / No-CSS injection
  var styleEl = null;
  var noCSSActive = false;
  var noCSSObserver = null;

  function stripPageCSS() {
    var links = document.querySelectorAll('link[rel~="stylesheet" i]');
    for (var i = 0; i < links.length; i++) {
      var l = links[i];
      var href = l.getAttribute('href') || '';
      if (href.indexOf('/ext-raw/') >= 0) continue;
      if (!l.disabled || l.getAttribute('data-azur-nocss') !== '1') {
        l.disabled = true;
        l.setAttribute('data-azur-nocss', '1');
      }
    }
    var styles = document.querySelectorAll('style');
    for (var j = 0; j < styles.length; j++) {
      var s = styles[j];
      if (s.id === 'azur-miniweb-style' || s.getAttribute('data-azur-keep') === '1') continue;
      if (!s.disabled || s.getAttribute('data-azur-nocss') !== '1') {
        s.disabled = true;
        s.setAttribute('data-azur-nocss', '1');
      }
    }
    var inlines = document.querySelectorAll('[style]');
    for (var k = 0; k < inlines.length; k++) {
      var el = inlines[k];
      if (el.getAttribute('data-azur-orig-style') === null) {
        el.setAttribute('data-azur-orig-style', el.getAttribute('style') || '');
      }
      el.removeAttribute('style');
    }
  }

  function restorePageCSS() {
    var disabledNodes = document.querySelectorAll('[data-azur-nocss="1"]');
    for (var i = 0; i < disabledNodes.length; i++) {
      disabledNodes[i].disabled = false;
      disabledNodes[i].removeAttribute('data-azur-nocss');
    }
    var inlineNodes = document.querySelectorAll('[data-azur-orig-style]');
    for (var j = 0; j < inlineNodes.length; j++) {
      var orig = inlineNodes[j].getAttribute('data-azur-orig-style');
      if (orig) inlineNodes[j].setAttribute('style', orig);
      inlineNodes[j].removeAttribute('data-azur-orig-style');
    }
  }

  function applyNoCSS(enabled) {
    noCSSActive = !!enabled;
    if (noCSSActive) {
      stripPageCSS();
      if (!noCSSObserver && typeof MutationObserver !== 'undefined' && document.documentElement) {
        noCSSObserver = new MutationObserver(function() {
          if (noCSSActive) stripPageCSS();
        });
        noCSSObserver.observe(document.documentElement, { childList: true, subtree: true });
      }
    } else {
      if (noCSSObserver) {
        noCSSObserver.disconnect();
        noCSSObserver = null;
      }
      restorePageCSS();
    }
  }

  function applyReaderStyle(opts) {
    opts = opts || {};
    applyNoCSS(!!opts.noCSS);
    if (!styleEl) {
      styleEl = document.createElement('style');
      styleEl.id = 'azur-miniweb-style';
      (document.head || document.documentElement).appendChild(styleEl);
    }
    var rules = [];
    if (opts.adblock !== false) {
      rules.push('[id*="adsbox"],[class*="adsbygoogle"],ins.adsbygoogle,iframe[src*="ads"],iframe[src*="doubleclick"],[id^="ad_"],[class*="popup-ad"],.banner-ad,.ad-container{display:none!important;visibility:hidden!important;height:0!important;}');
    }
    if (opts.noImg) {
      rules.push('img,picture,video,svg.banner,figure{display:none!important;}');
    }
    if (opts.contrast !== undefined && opts.contrast < 0.99) {
      rules.push('html{opacity:' + opts.contrast + '!important;}');
    }
    if (opts.readerCss) {
      var palettes = {
        ide:   { bg: '#F0F2F5', fg: '#1E293B', link: '#11769C', box: '#FFFFFF' },
        light: { bg: '#FCFCFC', fg: '#202020', link: '#0B57D0', box: '#FFFFFF' },
        sepia: { bg: '#F6F0E0', fg: '#3A2E21', link: '#7C4D12', box: '#FBF7EC' },
        dark:  { bg: '#1B2226', fg: '#D4DCE2', link: '#52B4D6', box: '#232C31' },
        mono:  { bg: '#FFFFFF', fg: '#111111', link: '#333333', box: '#F9F9F9' }
      };
      var pal = palettes[opts.theme] || palettes.ide;
      var fs = Number(opts.fontSize) || 15;
      rules.push(
        'html,body{background:' + pal.bg + '!important;color:' + pal.fg + '!important;font-family:"Segoe UI",Tahoma,Arial,sans-serif!important;font-size:' + fs + 'px!important;line-height:1.7!important;margin:0 auto!important;padding:12px 18px!important;max-width:960px!important;}' +
        'body *{color:' + pal.fg + '!important;background-color:transparent!important;background-image:none!important;border-color:rgba(128,128,128,0.22)!important;max-width:100%!important;}' +
        'a,a *{color:' + pal.link + '!important;text-decoration:none!important;}a:hover{text-decoration:underline!important;}' +
        'pre,code,div.contentbox,#contentcontainer,.content{background:' + pal.box + '!important;padding:8px 12px!important;border-radius:3px!important;}' +
        'header,footer,.footer,#footer,.share,.social,.cmt-ads{opacity:0.85;}'
      );
    }
    styleEl.textContent = rules.join('\n');
  }

  // Track & restore scroll position across reloads / app restarts
  var userScrolled = false;
  var scrollReportTimer = null;
  var restoreTimers = [];
  var restoringScroll = false;

  function cancelPendingRestore() {
    for (var i = 0; i < restoreTimers.length; i++) {
      clearTimeout(restoreTimers[i]);
    }
    restoreTimers = [];
    restoringScroll = false;
  }

  function markUserScroll() {
    userScrolled = true;
    cancelPendingRestore();
  }

  function reportScrollNow() {
    var y = Math.round(window.scrollY || (document.documentElement && document.documentElement.scrollTop) || 0);
    try {
      window.parent.postMessage({ type: 'miniweb:scroll', url: targetUrl, y: y }, '*');
    } catch (e) {}
  }

  window.addEventListener('wheel', markUserScroll, { passive: true });
  window.addEventListener('touchstart', markUserScroll, { passive: true });
  window.addEventListener('pointerdown', markUserScroll, { passive: true });
  window.addEventListener('keydown', function(e) {
    var k = e && e.key;
    if (k === 'ArrowUp' || k === 'ArrowDown' || k === 'PageUp' || k === 'PageDown' || k === 'Home' || k === 'End' || k === ' ') {
      markUserScroll();
    }
  }, true);
  window.addEventListener('scroll', function() {
    if (restoringScroll) return;
    if (scrollReportTimer) clearTimeout(scrollReportTimer);
    scrollReportTimer = setTimeout(function() {
      if (restoringScroll) return;
      reportScrollNow();
    }, 300);
  }, { passive: true });
  window.addEventListener('pagehide', function() {
    if (!restoringScroll) reportScrollNow();
  });

  function tryRestoreScroll(targetY, expectedUrl) {
    if ((expectedUrl && expectedUrl !== targetUrl) || !targetY || targetY <= 0 || userScrolled) return;
    cancelPendingRestore();
    restoringScroll = true;
    var apply = function() {
      if (userScrolled) {
        cancelPendingRestore();
        return;
      }
      var cur = window.scrollY || (document.documentElement && document.documentElement.scrollTop) || 0;
      if (Math.abs(cur - targetY) > 20) {
        window.scrollTo(0, targetY);
      }
    };
    apply();
    restoreTimers.push(setTimeout(apply, 180));
    restoreTimers.push(setTimeout(apply, 600));
    restoreTimers.push(setTimeout(function() {
      restoringScroll = false;
      restoreTimers = [];
    }, 700));
  }

  window.addEventListener('message', function(ev) {
    if (!ev.data) return;
    if (ev.data.type === 'miniweb:style') {
      applyReaderStyle(ev.data);
    } else if (ev.data.type === 'miniweb:restore-scroll') {
      tryRestoreScroll(Number(ev.data.y) || 0, ev.data.url || '');
    }
  });

  // Forward Boss Key / Zen / Nav shortcuts even when iframe has focus
  window.addEventListener('keydown', function(e) {
    if (e.altKey && !e.ctrlKey && !e.metaKey) {
      var k = (e.key || '').toLowerCase();
      if (k === 'q') {
        e.preventDefault();
        window.parent.postMessage({ type: 'azur:boss-key' }, '*');
      } else if (k === 'z') {
        e.preventDefault();
        window.parent.postMessage({ type: 'miniweb:zen' }, '*');
      } else if (e.key === 'ArrowLeft') {
        e.preventDefault();
        window.history.back();
      } else if (e.key === 'ArrowRight') {
        e.preventDefault();
        window.history.forward();
      }
    }
  }, true);

  // Build isolated Extension execution environment so window === window.top and location reflects target site
  window.__AZUR_MAKE_EXT_ENV__ = function(extId) {
    var shim = (window.__AZUR_EXT_SHIMS__ && window.__AZUR_EXT_SHIMS__[extId]) || {};
    var fakeLoc = {
      get href() { return parsedTarget.href; },
      get origin() { return parsedTarget.origin; },
      get protocol() { return parsedTarget.protocol; },
      get host() { return parsedTarget.host; },
      get hostname() { return parsedTarget.hostname; },
      get port() { return parsedTarget.port; },
      get pathname() { return parsedTarget.pathname; },
      get search() { return parsedTarget.search; },
      get hash() { return window.location.hash || parsedTarget.hash; },
      toString: function() { return parsedTarget.href; }
    };
    var winProxy = new Proxy(window, {
      get: function(target, prop) {
        if (prop === 'top' || prop === 'self' || prop === 'window' || prop === 'globalThis') return winProxy;
        if (prop === 'location') return fakeLoc;
        if (prop === 'chrome') return shim.chrome;
        if (prop === 'fetch') return shim.fetch || target.fetch;
        if (prop === 'XMLHttpRequest') return shim.XMLHttpRequest || target.XMLHttpRequest;
        var val = target[prop];
        return typeof val === 'function' ? val.bind(target) : val;
      },
      set: function(target, prop, value) {
        if (prop === 'location') {
          if (typeof value === 'string') window.location.href = toProxyUrl(value);
          return true;
        }
        target[prop] = value;
        return true;
      }
    });
    return {
      window: winProxy,
      top: winProxy,
      location: fakeLoc,
      chrome: shim.chrome,
      fetch: shim.fetch || window.fetch,
      XMLHttpRequest: shim.XMLHttpRequest || window.XMLHttpRequest
    };
  };
})();`
