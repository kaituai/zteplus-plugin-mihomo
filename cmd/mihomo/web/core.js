/* Shared state, API client, formatters, and device directory for mihomo UI */
(function () {
  'use strict';
  var d = document;
  var sdk = window.ZTEPlusSDK;
  var base = (sdk && sdk.apiBase()) || '/api/v1/rpkg-ui/mihomo';

  function getHostDoc() {
    try {
      if (window.parent && window.parent !== window && window.parent.document && window.parent.document.body) {
        return window.parent.document;
      }
    } catch (_) {}
    return d;
  }

  // Unified element lookup: checks iframe doc first, then host dialog doc.
  function $(id) {
    var el = d.getElementById(id);
    if (el) return el;
    try {
      var hd = getHostDoc();
      if (hd && hd !== d) return hd.getElementById(id);
    } catch (_) {}
    return null;
  }

  function api(rel, body) {
    var url = base + '/' + String(rel || '').replace(/^\/+/, '');
    var opts = { method: body === undefined ? 'GET' : 'POST', credentials: 'same-origin', headers: {} };
    if (body !== undefined) {
      opts.headers['Content-Type'] = 'application/json';
      opts.body = JSON.stringify(body);
    }
    return fetch(url, opts).then(function (res) {
      return res.text().then(function (txt) {
        var v = null;
        try { v = JSON.parse(txt); } catch (_) { v = { raw: txt }; }
        return { ok: res.ok, status: res.status, data: v };
      });
    }).then(function (pack) {
      if (!pack.ok) {
        var msg = (pack.data && (pack.data.error || pack.data.message)) || ('HTTP ' + pack.status);
        throw new Error(msg);
      }
      return pack.data;
    });
  }

  function toast(msg, tone) {
    if (sdk && typeof sdk.toast === 'function' && d.documentElement.dataset.embedded === '1') {
      sdk.toast(msg, tone || 'ok');
      return;
    }
    console.log('[mihomo:' + (tone || 'ok') + ']', msg);
  }

  function sync() {
    if (sdk && sdk.syncHeight) sdk.syncHeight();
  }

  function esc(s) {
    return String(s == null ? '' : s).replace(/[&<>"']/g, function (c) {
      return { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c];
    });
  }

  function fmtSpeed(b) {
    b = Number(b || 0);
    if (!isFinite(b) || b < 0) b = 0;
    if (b >= 1048576) return (b / 1048576).toFixed(2) + ' MB/s';
    if (b >= 1024) return Math.round(b / 1024) + ' KB/s';
    return Math.round(b) + ' B/s';
  }

  function fmtBytes(b) {
    b = Number(b || 0);
    if (b >= 1073741824) return (b / 1073741824).toFixed(2) + ' GB';
    if (b >= 1048576) return (b / 1048576).toFixed(1) + ' MB';
    if (b >= 1024) return (b / 1024).toFixed(0) + ' KB';
    return b + ' B';
  }

  function targetLabel(v) {
    if (v === 'DIRECT') return '直连 (DIRECT)';
    if (v === 'REJECT') return '拦截 (REJECT)';
    return v;
  }

  function groupTypeLabel(t) {
    return {
      'select': '手动选择',
      'url-test': '自动低延迟',
      'fallback': '故障转移',
      'load-balance': '负载均衡'
    }[t] || t;
  }

  function isConcreteNode(p) {
    var t = String((p && p.type) || '').toLowerCase();
    return !(t === 'selector' || t === 'urltest' || t === 'url-test' || t === 'fallback' ||
      t === 'loadbalance' || t === 'load-balance' || t === 'relay' || t === 'compatible' ||
      t === 'pass' || t === 'pass-rule' || t === 'direct' || t === 'reject' || t === 'rejectdrop');
  }

  var state = {
    favoritesMap: {},
    currentTab: 'conns',
    groupsInfo: [],
    groupNames: [],
    proxiesMap: {},
    delayCache: {},
    speedCache: {},
    exitCache: {},
    poolItems: [],
    subItems: [],
    rules: [],
    devicePolicies: [],
    ruleProviders: [],
    rpProviderState: {},
    sceneRules: [],
    defaultTarget: 'DIRECT',
    deviceMap: {},
    deviceList: [],
    deviceMapAt: 0,
    deviceFetching: false,
    testedOnce: false,
    lastWorkMode: 'rule'
  };

  function delayTagHtml(name, histDelay) {
    var ms = state.delayCache[name] !== undefined ? state.delayCache[name] : histDelay;
    if (ms === undefined || ms === null) return '<span class="badge muted">未测速</span>';
    if (!ms) return '<span class="badge red">超时</span>';
    var cls = ms < 150 ? 'green' : (ms < 350 ? 'amber' : 'red');
    return '<span class="badge ' + cls + '">' + ms + 'ms</span>';
  }

  // Unified node delay lookup (ms) and 3-mode sorting: 'default' | 'delay' | 'name'.
  function getDelayFor(name) {
    if (!name) return undefined;
    if (state.delayCache[name] !== undefined && state.delayCache[name] !== null && state.delayCache[name] !== '') {
      var dc = Number(state.delayCache[name]);
      if (isFinite(dc)) return dc > 0 ? dc : 0;
    }
    var m = state.proxiesMap[name] || {};
    if (m.history && m.history.length) {
      var h = m.history[m.history.length - 1];
      if (h && h.delay !== undefined && h.delay !== null) {
        var hv = Number(h.delay);
        if (isFinite(hv)) return hv > 0 ? hv : 0;
      }
    }
    return undefined;
  }

  function naturalCmpName(a, b) {
    var sa = String(a || ''), sb = String(b || '');
    try {
      return sa.localeCompare(sb, 'zh-CN', { numeric: true, sensitivity: 'base' });
    } catch (_) {
      return sa < sb ? -1 : (sa > sb ? 1 : 0);
    }
  }

  // sortItemsByMode(list, mode, getName, getDelay):
  // - 'default': keep original array order untouched (returns shallow copy)
  // - 'delay': lowest delay first; untested/timeout always at bottom (keeps relative order)
  // - 'name': natural name order (e.g. 台湾-2 before 台湾-10)
  function sortItemsByMode(list, mode, getName, getDelay) {
    var arr = (list || []).slice();
    getName = getName || function (x) { return (x && x.name) || ''; };
    if (mode !== 'delay' && mode !== 'name') return arr;
    getDelay = getDelay || function (x) { return getDelayFor(getName(x)); };
    var tagged = arr.map(function (it, idx) {
      return { it: it, idx: idx, name: getName(it), delay: getDelay(it) };
    });
    tagged.sort(function (a, b) {
      if (mode === 'name') {
        var c = naturalCmpName(a.name, b.name);
        return c !== 0 ? c : (a.idx - b.idx);
      }
      var da = (a.delay !== undefined && a.delay !== null && a.delay !== '') ? Number(a.delay) : NaN;
      var db = (b.delay !== undefined && b.delay !== null && b.delay !== '') ? Number(b.delay) : NaN;
      var va = (isFinite(da) && da > 0) ? da : 1000000000;
      var vb = (isFinite(db) && db > 0) ? db : 1000000000;
      if (va !== vb) return va - vb;
      return a.idx - b.idx;
    });
    return tagged.map(function (t) { return t.it; });
  }

  function sortModeSelectHtml(id, cur, styleStr) {
    cur = (cur === 'delay' || cur === 'name') ? cur : 'default';
    return '<select id="' + esc(id) + '" data-mini="1" class="node-sort-select" style="' + (styleStr || '--sel-w:126px') + '" title="排序方式：默认 / 延迟（从低到高） / 名称">' +
      '<option value="default"' + (cur === 'default' ? ' selected' : '') + '>排序：默认</option>' +
      '<option value="delay"' + (cur === 'delay' ? ' selected' : '') + '>排序：延迟</option>' +
      '<option value="name"' + (cur === 'name' ? ' selected' : '') + '>排序：名称</option>' +
      '</select>';
  }

  var SPINNER_SVG = '<svg class="btn-spin" viewBox="0 0 24 24" width="13" height="13" fill="none" stroke="currentColor" stroke-width="2.6" stroke-linecap="round" aria-hidden="true"><path d="M21 12a9 9 0 1 1-6.2-8.56"></path></svg>';

  // Unified button loading helper: shows a spinning icon BEFORE the label (never appends "...").
  // Preserves original label & restores it when loading is set to false.
  function setBtnLoading(btn, loading, label) {
    if (!btn) return;
    if (loading) {
      if (btn.dataset.loading !== '1') {
        btn.dataset.origHtml = btn.innerHTML;
      }
      btn.dataset.loading = '1';
      btn.classList.add('is-loading');
      btn.disabled = true;
      var txt = label || btn.dataset.loadLabel || (btn.textContent || '').replace(/[…]+$/, '') || '处理中';
      btn.innerHTML = SPINNER_SVG + '<span class="btn-load-txt">' + esc(txt) + '</span>';
    } else {
      btn.dataset.loading = '';
      btn.classList.remove('is-loading');
      btn.disabled = false;
      if (btn.dataset.origHtml) {
        btn.innerHTML = btn.dataset.origHtml;
        delete btn.dataset.origHtml;
      }
    }
  }

  function fmtLocalDateTime(ms) {
    var d = new Date(Number(ms) || Date.now());
    if (isNaN(d.getTime())) return '';
    var p = function (n) { return (n < 10 ? '0' : '') + n; };
    return d.getFullYear() + '-' + p(d.getMonth() + 1) + '-' + p(d.getDate()) + ' ' + p(d.getHours()) + ':' + p(d.getMinutes()) + ':' + p(d.getSeconds());
  }

  function targetOptionsHtml(allowReject) {
    var opts = '<option value="DIRECT">直连 (DIRECT)</option>';
    state.groupNames.forEach(function (g) {
      opts += '<option value="' + esc(g) + '">' + esc(g) + '</option>';
    });
    if (allowReject) opts += '<option value="REJECT">拦截 (REJECT)</option>';
    return opts;
  }

  function fillTargets(sel, cur, allowReject) {
    if (!sel) return;
    sel.innerHTML = targetOptionsHtml(allowReject);
    sel.value = cur || 'DIRECT';
    if (!sel.value && sel.options.length) sel.selectedIndex = 0;
  }

  function ensureGroupNames() {
    return api('api/groups').then(function (r) {
      var gs = r.groups || [];
      if (gs.length) state.groupsInfo = gs;
      state.groupNames = state.groupsInfo.map(function (g) { return g.name; });
      return state.groupsInfo;
    }).catch(function () { return state.groupsInfo; });
  }

  function loadProxiesOnly() {
    return api('api/proxies').then(function (data) {
      state.proxiesMap = (data.raw && data.raw.proxies) || {};
      if (data.user_groups && data.user_groups.length) {
        state.groupsInfo = data.user_groups;
        state.groupNames = state.groupsInfo.map(function (g) { return g.name; });
      }
      return data;
    });
  }

  function refreshDeviceMap(force, onUpdate) {
    var now = Date.now();
    if (state.deviceFetching || (!force && now - state.deviceMapAt < 30000)) {
      return Promise.resolve(state.deviceMap);
    }
    state.deviceFetching = true;
    return fetch('/api/v1/devices', { credentials: 'same-origin' })
      .then(function (r) { return r.ok ? r.json() : null; })
      .then(function (res) {
        state.deviceFetching = false;
        if (!res) return state.deviceMap;
        var arr = Array.isArray(res) ? res : (res.devices || res.items || []);
        var nextMap = {};
        var nextList = [];
        arr.forEach(function (it) {
          var ip = it.ip || it.ipv4 || it.ip_address || '';
          if (!ip || ip === '0.0.0.0' || nextMap[ip]) return;
          var name = it.alias || it.label || it.hostname || it.vendor || '';
          if (!name || name === '随机 MAC 设备') name = it.hostname || it.vendor || ('设备 ' + ip.split('.').pop());
          var entry = { ip: ip, name: name, vendor: it.vendor || '', mac: it.mac || '', online: it.online !== false };
          nextMap[ip] = entry;
          nextList.push(entry);
        });
        nextList.sort(function (a, b) { return a.name.localeCompare(b.name); });
        state.deviceMapAt = Date.now();
        var changed = JSON.stringify(nextMap) !== JSON.stringify(state.deviceMap);
        state.deviceMap = nextMap;
        state.deviceList = nextList;
        if (changed && typeof onUpdate === 'function') onUpdate();
        return state.deviceMap;
      })
      .catch(function () {
        state.deviceFetching = false;
        return state.deviceMap;
      });
  }

  function hydrateProbeCaches() {
    return Promise.all([
      api('api/benchmark').catch(function () { return null; }),
      api('api/exit-info').catch(function () { return null; })
    ]).then(function (res) {
      var bench = res[0], ex = res[1];
      if (bench && bench.details) {
        Object.keys(bench.details).forEach(function (k) { state.speedCache[k] = bench.details[k]; });
      }
      if (ex && ex.results) {
        Object.keys(ex.results).forEach(function (k) { state.exitCache[k] = ex.results[k]; });
      }
      return { bench: bench, exit: ex };
    });
  }

  function exitTitleText(info) {
    if (!info) return '';
    if (info.error) return '落地探测失败：' + info.error + (info.checked_at ? ' (' + info.checked_at + ')' : '');
    var parts = [];
    if (info.ip) parts.push('出口 IP：' + info.ip);
    if (info.summary) parts.push('归属地：' + info.summary);
    if (info.org) parts.push('运营商：' + info.org);
    if (info.asn) parts.push('ASN：' + info.asn);
    if (info.checked_at) parts.push('检测时间：' + info.checked_at);
    return parts.join('\n');
  }

  window.MH = {
    d: d,
    sdk: sdk,
    base: base,
    $: $,
    getHostDoc: getHostDoc,
    api: api,
    toast: toast,
    sync: sync,
    esc: esc,
    fmtSpeed: fmtSpeed,
    fmtBytes: fmtBytes,
    targetLabel: targetLabel,
    groupTypeLabel: groupTypeLabel,
    isConcreteNode: isConcreteNode,
    delayTagHtml: delayTagHtml,
    getDelayFor: getDelayFor,
    naturalCmpName: naturalCmpName,
    sortItemsByMode: sortItemsByMode,
    sortModeSelectHtml: sortModeSelectHtml,
    setBtnLoading: setBtnLoading,
    spinnerSVG: SPINNER_SVG,
    fmtLocalDateTime: fmtLocalDateTime,
    targetOptionsHtml: targetOptionsHtml,
    fillTargets: fillTargets,
    ensureGroupNames: ensureGroupNames,
    loadProxiesOnly: loadProxiesOnly,
    refreshDeviceMap: refreshDeviceMap,
    hydrateProbeCaches: hydrateProbeCaches,
    exitTitleText: exitTitleText,
    state: state
  };
})();
