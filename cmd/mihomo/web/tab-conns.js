/* Tab 1: Live Connections & Live Core Logs Sub-View */
(function () {
  'use strict';
  var MH = window.MH;
  var $ = MH.$;
  var d = MH.d;
  var esc = MH.esc;
  var state = MH.state;

  var subView = 'conns'; // "conns" | "logs"
  var connFilter = 'all';
  var connDevice = 'all';
  var connSort = 'rate';
  var lastRates = { per_conn: {}, per_dev: {} };
  var connPaused = false;
  var lastConnsList = [];
  var qrIPValue = '';
  var qrSrcIPValue = '';

  // ---- Core Logs State ----
  var logEntries = [];
  var logLevel = 'info';
  var logPaused = false;
  var logAbort = null;
  var logReconnectTimer = null;

  function deviceCellHtml(ip) {
    var dv = state.deviceMap[ip];
    var name = dv ? dv.name : (ip || '-');
    return '<div class="cell-clip clip-dev" title="' + esc(name) + '"><b>' + esc(name) + '</b></div><div class="muted sm mono col-nowrap">' + esc(ip || '-') + '</div>';
  }

  function updateDeviceFilterOptions() {
    var sel = $('connDeviceFilter');
    if (!sel) return;
    var ips = {};
    lastConnsList.forEach(function (c) {
      var sip = (c.metadata && c.metadata.sourceIP) || '';
      if (sip) ips[sip] = (ips[sip] || 0) + 1;
    });
    var cur = sel.value || 'all';
    var html = '<option value="all">全部设备</option>';
    Object.keys(ips).sort(function (a, b) {
      var na = (state.deviceMap[a] && state.deviceMap[a].name) || a;
      var nb = (state.deviceMap[b] && state.deviceMap[b].name) || b;
      return na.localeCompare(nb);
    }).forEach(function (ip) {
      var name = (state.deviceMap[ip] && state.deviceMap[ip].name) || ip;
      html += '<option value="' + esc(ip) + '">' + esc(name) + '</option>';
    });
    sel.innerHTML = html;
    sel.value = (cur === 'all' || ips[cur]) ? cur : 'all';
    connDevice = sel.value;
  }

  function renderConnsRows() {
    updateDeviceFilterOptions();
    var list = (lastConnsList || []).slice();
    var rates = lastRates || { per_conn: {}, per_dev: {} };
    if (connSort === 'rate') {
      list.sort(function (a, b) {
        var ra = (rates.per_conn || {})[a.id] || [0, 0];
        var rb = (rates.per_conn || {})[b.id] || [0, 0];
        return (rb[0] + rb[1]) - (ra[0] + ra[1]);
      });
    } else if (connSort === 'down') {
      list.sort(function (a, b) { return ((b.download || 0) + (b.upload || 0)) - ((a.download || 0) + (a.upload || 0)); });
    } else {
      list.sort(function (a, b) { return String(b.start || '').localeCompare(String(a.start || '')); });
    }

    var q = ($('connSearch').value || '').trim().toLowerCase();
    var html = '', proxyN = 0, shown = 0;

    list.forEach(function (c) {
      var chains = c.chains || [];
      var isDirect = chains.length > 0 && chains[0] === 'DIRECT';
      var isReject = chains.length > 0 && chains[0] === 'REJECT';
      if (!isDirect && !isReject) proxyN++;
      if (connFilter === 'proxy' && (isDirect || isReject)) return;
      if (connFilter === 'direct' && !isDirect) return;

      var meta = c.metadata || {};
      var host = meta.host || meta.destinationIP || '-';
      var dstPort = meta.destinationPort ? (':' + meta.destinationPort) : '';
      var srcIp = meta.sourceIP || '';
      if (connDevice !== 'all' && srcIp !== connDevice) return;

      var devName = (state.deviceMap[srcIp] && state.deviceMap[srcIp].name) || '';
      var ruleName = c.rule || '';
      var rulePayload = c.rulePayload || '';
      var ruleText = rulePayload ? (ruleName + ': ' + rulePayload) : (ruleName || '-');
      var chainText = chains.slice().reverse().join(' → ');

      if (q) {
        var hay = (host + ' ' + srcIp + ' ' + devName + ' ' + ruleText + ' ' + chainText).toLowerCase();
        if (hay.indexOf(q) < 0) return;
      }
      shown++;
      var badgeCls = isReject ? 'red' : (isDirect ? 'green' : 'blue');
      var badgeTxt = isReject ? '拦截' : (isDirect ? '直连' : '代理');
      var cr = (rates.per_conn || {})[c.id] || [0, 0];

      html += '<tr>' +
        '<td class="col-nowrap">' + deviceCellHtml(srcIp) + '</td>' +
        '<td><div class="mono cell-clip clip-host" title="' + esc(host + dstPort) + '"><b>' + esc(host) + '</b><span class="muted">' + esc(dstPort) + '</span></div>' +
          (meta.host && meta.destinationIP ? '<div class="mini-muted mono col-nowrap">' + esc(meta.destinationIP) + '</div>' : '') + '</td>' +
        '<td class="conn-rule-route"><div class="conn-rule-line">' + esc(ruleText) + '</div>' +
          '<div class="conn-route-line"><span class="badge ' + badgeCls + '">' + badgeTxt + '</span><span class="conn-chain-full">' + esc(chainText) + '</span></div></td>' +
        '<td class="mono col-nowrap conn-rate-cell" title="累计流量 ↓ ' + MH.fmtBytes(c.download || 0) + ' / ↑ ' + MH.fmtBytes(c.upload || 0) + '"><div><b>↓ ' + MH.fmtSpeed(cr[0] || 0) + '</b></div><div class="mini-muted">↑ ' + MH.fmtSpeed(cr[1] || 0) + '</div></td>' +
        '<td class="col-nowrap"><div class="row-actions">' +
          '<button type="button" class="btn primary mini-btn c-qrule" data-id="' + esc(c.id || '') + '" data-host="' + esc(meta.host || '') + '" data-ip="' + esc(meta.destinationIP || '') + '" data-src="' + esc(srcIp) + '" title="快捷加入置顶自定义规则">加规则</button>' +
          '<button type="button" class="btn ghost mini-btn c-close" data-id="' + esc(c.id || '') + '">断开</button>' +
        '</div></td></tr>';
    });

    if (subView === 'conns') {
      $('connSummary').textContent = '共 ' + list.length + ' 条活动连接（代理 ' + proxyN + ' / 直连 ' + (list.length - proxyN) + '），显示 ' + shown + ' 条' + (connPaused ? ' · 已暂停' : '');
    }
    $('connBody').innerHTML = html || '<tr><td colspan="5" class="empty">暂无匹配的活动连接</td></tr>';

    var tbody = $('connBody');
    Array.prototype.forEach.call(tbody.querySelectorAll('.c-close'), function (b) {
      b.onclick = function () {
        MH.api('api/connections/close', { id: b.getAttribute('data-id') }).then(function () {
          loadConns(true);
        });
      };
    });
    Array.prototype.forEach.call(tbody.querySelectorAll('.c-qrule'), function (b) {
      b.onclick = function () {
        openQuickRuleModal(
          b.getAttribute('data-host') || '',
          b.getAttribute('data-ip') || '',
          b.getAttribute('data-src') || '',
          b.getAttribute('data-id') || ''
        );
      };
    });
    renderTopDevices(rates);
    MH.sync();
  }

  function renderTopDevices(rates) {
    var bar = $('topDevicesBar');
    if (!bar) return;
    var arr = [];
    var devRates = (rates && rates.per_dev) || {};
    Object.keys(devRates).forEach(function (ip) {
      var pair = devRates[ip] || [0, 0];
      var speed = (pair[0] || 0) + (pair[1] || 0);
      if (speed > 1024) {
        arr.push({ ip: ip, speed: speed, down: pair[0] || 0, up: pair[1] || 0 });
      }
    });
    arr.sort(function (a, b) { return b.speed - a.speed; });
    arr = arr.slice(0, 5);
    if (!arr.length) {
      bar.style.display = 'none';
      bar.innerHTML = '';
      return;
    }
    bar.style.display = '';
    var html = '<span class="top-dev-label">当前流量大户 Top ' + arr.length + '</span>';
    arr.forEach(function (it, idx) {
      var nm = (state.deviceMap[it.ip] && state.deviceMap[it.ip].name) || it.ip;
      html += '<span class="top-dev-pill" title="' + esc(nm + ' (' + it.ip + ') ↓ ' + MH.fmtSpeed(it.down) + ' / ↑ ' + MH.fmtSpeed(it.up)) + '">' +
        '<b>' + (idx + 1) + '.</b> ' + esc(nm) +
        ' <span class="top-dev-rate">↓ ' + MH.fmtSpeed(it.down) + '</span></span>';
    });
    bar.innerHTML = html;
  }

  function loadConns(force) {
    if (state.currentTab !== 'conns') return;
    if (subView === 'logs') {
      if (force) startLogView();
      return;
    }
    if (connPaused && !force) return;
    MH.refreshDeviceMap(false, function () {
      if (state.currentTab === 'conns' && subView === 'conns') renderConnsRows();
    });
    MH.api('api/connections').then(function (res) {
      lastConnsList = (res && res.connections) || [];
      lastRates = (res && res.rates) || { per_conn: {}, per_dev: {} };
      renderConnsRows();
    }).catch(function () {});
  }

  // ---- Core Logs View ----
  function levelRank(lv) {
    return { debug: 0, info: 1, warning: 2, warn: 2, error: 3 }[String(lv || 'info').toLowerCase()] || 1;
  }

  function normLevel(lv) {
    var s = String(lv || 'info').toLowerCase();
    if (s === 'warn') return 'warning';
    if (s === 'debug' || s === 'info' || s === 'warning' || s === 'error') return s;
    return 'info';
  }

  function getFilteredLogs() {
    var minRank = logLevel === 'debug' ? 0 : levelRank(logLevel);
    var q = ($('logSearch').value || '').trim().toLowerCase();
    return logEntries.filter(function (it) {
      if (levelRank(it.level) < minRank) return false;
      if (q && (it.message + ' ' + it.level + ' ' + it.time).toLowerCase().indexOf(q) < 0) return false;
      return true;
    });
  }

  function renderLogBox(autoScroll) {
    var box = $('logBox');
    if (!box) return;
    var list = getFilteredLogs();
    if (subView === 'logs') {
      $('connSummary').textContent = '已缓存 ' + logEntries.length + ' 条内核日志，当前筛选显示 ' + list.length + ' 条' + (logPaused ? ' · 已暂停滚动' : '');
    }
    if (!list.length) {
      box.innerHTML = '<div class="empty">暂无匹配的内核日志（可切换日志级别或等待新请求）</div>';
      return;
    }
    var html = '';
    list.forEach(function (it) {
      var lv = normLevel(it.level);
      html += '<div class="log-row lvl-' + lv + '">' +
        '<span class="log-time">' + esc(it.ts_ms ? MH.fmtLocalDateTime(it.ts_ms) : (it.time || '')) + '</span>' +
        '<span class="log-lvl ' + lv + '">' + esc(lv === 'warning' ? 'WARN' : lv.toUpperCase()) + '</span>' +
        '<span class="log-msg">' + esc(it.message || '') + '</span>' +
      '</div>';
    });
    box.innerHTML = html;
    if (autoScroll && !logPaused) {
      box.scrollTop = box.scrollHeight;
    }
  }

  function pushLogEntry(entry) {
    // Avoid immediate duplicate right after initial history fetch.
    var last = logEntries.length ? logEntries[logEntries.length - 1] : null;
    if (last && last.message === entry.message && last.level === entry.level && last.time === entry.time) return;
    logEntries.push(entry);
    if (logEntries.length > 500) logEntries.splice(0, logEntries.length - 500);
    if (subView === 'logs' && state.currentTab === 'conns') {
      renderLogBox(true);
    }
  }

  function stopLogStream() {
    if (logReconnectTimer) { clearTimeout(logReconnectTimer); logReconnectTimer = null; }
    if (logAbort) {
      try { logAbort.abort(); } catch (_) {}
      logAbort = null;
    }
    var b = $('logStreamBadge');
    if (b) { b.className = 'badge muted'; b.textContent = '已暂停连接'; }
  }

  function connectLogStream() {
    stopLogStream();
    if (state.currentTab !== 'conns' || subView !== 'logs') return;
    var badge = $('logStreamBadge');
    if (badge) { badge.className = 'badge blue'; badge.textContent = '实时连接中…'; }

    var ctrl = typeof AbortController !== 'undefined' ? new AbortController() : null;
    logAbort = ctrl;
    var reqLevel = logLevel;

    fetch(MH.base + '/api/logs/stream?level=' + encodeURIComponent(reqLevel), {
      credentials: 'same-origin',
      signal: ctrl ? ctrl.signal : undefined
    }).then(function (res) {
      if (!res.ok || !res.body) throw new Error('HTTP ' + res.status);
      if (badge) { badge.className = 'badge green'; badge.textContent = '实时推流中'; }
      var reader = res.body.getReader();
      var dec = new TextDecoder(), buf = '';
      function pump() {
        reader.read().then(function (r) {
          if (r.done) {
            if (state.currentTab === 'conns' && subView === 'logs') {
              logReconnectTimer = setTimeout(connectLogStream, 1500);
            }
            return;
          }
          buf += dec.decode(r.value, { stream: true });
          var lines = buf.split('\n'); buf = lines.pop();
          lines.forEach(function (ln) {
            if (!ln.trim()) return;
            try {
              var obj = JSON.parse(ln);
              var now = new Date();
              var hh = String(now.getHours()).padStart(2, '0');
              var mm = String(now.getMinutes()).padStart(2, '0');
              var ss = String(now.getSeconds()).padStart(2, '0');
              pushLogEntry({
                time: hh + ':' + mm + ':' + ss,
                level: normLevel(obj.type || obj.level || 'info'),
                message: obj.payload || obj.message || ln
              });
            } catch (_) {}
          });
          pump();
        }).catch(function () {
          if (state.currentTab === 'conns' && subView === 'logs' && logAbort === ctrl) {
            if (badge) { badge.className = 'badge amber'; badge.textContent = '重连中…'; }
            logReconnectTimer = setTimeout(connectLogStream, 2500);
          }
        });
      }
      pump();
    }).catch(function () {
      if (state.currentTab === 'conns' && subView === 'logs' && logAbort === ctrl) {
        if (badge) { badge.className = 'badge amber'; badge.textContent = '等待内核…'; }
        logReconnectTimer = setTimeout(connectLogStream, 3000);
      }
    });
  }

  function startLogView() {
    MH.api('api/logs?level=all&limit=250').then(function (res) {
      logEntries = (res && res.items) || [];
      renderLogBox(true);
      connectLogStream();
    }).catch(function () {
      connectLogStream();
    });
  }

  function switchSubView(next) {
    subView = next;
    d.querySelectorAll('#connSubTabs button').forEach(function (b) {
      b.setAttribute('aria-pressed', b.getAttribute('data-sub') === next ? 'true' : 'false');
    });
    var isLogs = next === 'logs';
    $('connsView').style.display = isLogs ? 'none' : '';
    $('logsView').style.display = isLogs ? '' : 'none';
    $('connsHeadActions').style.display = isLogs ? 'none' : '';
    $('logsHeadActions').style.display = isLogs ? '' : 'none';
    if (isLogs) {
      startLogView();
    } else {
      stopLogStream();
      loadConns(true);
    }
    MH.sync();
  }

  function openQuickRuleModal(host, ip, srcIp, connId) {
    host = (host || '').trim();
    ip = (ip || '').trim();
    srcIp = (srcIp || '').trim();
    if (!host && !ip && !srcIp) {
      MH.toast('该连接没有可识别的目标域名或 IP', 'warn');
      return;
    }
    MH.ensureGroupNames().then(function () {
      qrIPValue = ip;
      qrSrcIPValue = srcIp;
      $('qrConnId').value = connId || '';
      $('qrTargetDomain').value = host || ip || srcIp;
      $('qrDomainView').value = host || ip || srcIp;

      var opts = '';
      if (host) {
        opts += '<option value="suffix">域名后缀（包含全部子域名，推荐）</option>';
        opts += '<option value="domain">精确匹配该域名</option>';
        opts += '<option value="keyword">域名关键词匹配</option>';
      }
      if (ip && ip.indexOf('198.18.') !== 0 && ip.indexOf('198.19.') !== 0) {
        opts += '<option value="ipc">按目标 IP 匹配 (' + esc(ip) + ')</option>';
      }
      if (srcIp) {
        var dev = state.deviceMap[srcIp] ? (state.deviceMap[srcIp].name + ' · ' + srcIp) : srcIp;
        opts += '<option value="src-ipc">按来源设备分流 (' + esc(dev) + ')</option>';
      }
      var qtSel = $('qrType');
      qtSel.innerHTML = opts;
      qtSel.value = host ? 'suffix' : (ip ? 'ipc' : 'src-ipc');
      qtSel.onchange = function () {
        if (qtSel.value === 'ipc') $('qrDomainView').value = qrIPValue ? (qrIPValue + '/32') : '';
        else if (qtSel.value === 'src-ipc') $('qrDomainView').value = qrSrcIPValue ? (qrSrcIPValue + '/32') : '';
        else $('qrDomainView').value = host || ip;
      };

      MH.fillTargets($('qrTarget'), 'PROXY', true);
      var closeCb = $('qrCloseConn');
      if (closeCb) closeCb.checked = true;
      MH.openHostModal('quickRuleModal', '快捷加入自定义分流规则', false);
    });
  }

  function initConnsTab() {
    d.querySelectorAll('#connSubTabs button').forEach(function (b) {
      b.onclick = function () { switchSubView(b.getAttribute('data-sub')); };
    });

    d.querySelectorAll('#connFilterTabs button').forEach(function (b) {
      b.onclick = function () {
        connFilter = b.getAttribute('data-cf');
        d.querySelectorAll('#connFilterTabs button').forEach(function (x) {
          x.setAttribute('aria-pressed', x === b ? 'true' : 'false');
        });
        renderConnsRows();
      };
    });
    $('connDeviceFilter').onchange = function (e) { connDevice = e.target.value; renderConnsRows(); };
    $('connSortBy').onchange = function (e) { connSort = e.target.value; renderConnsRows(); };
    $('connSearch').oninput = renderConnsRows;

    $('btnConnPause').onclick = function () {
      connPaused = !connPaused;
      $('btnConnPause').textContent = connPaused ? '继续刷新' : '暂停刷新';
      $('btnConnPause').className = connPaused ? 'btn primary' : 'btn ghost';
      renderConnsRows();
      if (!connPaused) loadConns(true);
    };
    $('btnConnRefresh').onclick = function () {
      MH.refreshDeviceMap(true, renderConnsRows);
      loadConns(true);
    };
    $('btnCloseAll').onclick = function () {
      MH.askConfirm({
        title: '断开全部活动连接',
        message: '确定断开当前所有局域网活动连接？正在进行的下载、视频或聊天会自动重新建立连接。',
        okText: '断开全部',
        danger: true,
        onConfirm: function () {
          MH.api('api/connections/close', { close_all: true }).then(function () {
            MH.toast('已断开全部活动连接', 'ok');
            loadConns(true);
          }).catch(function (e) { MH.toast('断开失败：' + e.message, 'err'); });
        }
      });
    };

    // Log view controls
    $('logLevelSelect').onchange = function (e) {
      logLevel = e.target.value || 'info';
      renderLogBox(true);
      if (subView === 'logs') connectLogStream();
    };
    $('logSearch').oninput = function () { renderLogBox(false); };
    $('btnLogPause').onclick = function () {
      logPaused = !logPaused;
      $('btnLogPause').textContent = logPaused ? '恢复滚动' : '暂停滚动';
      $('btnLogPause').className = logPaused ? 'btn primary' : 'btn ghost';
      renderLogBox(!logPaused);
    };
    $('btnLogClear').onclick = function () {
      logEntries = [];
      renderLogBox(false);
      MH.api('api/logs/clear', {}).catch(function () {});
      MH.toast('已清空当前日志视图', 'ok');
    };
    $('btnLogCopy').onclick = function () {
      var text = getFilteredLogs().map(function (it) {
        return '[' + (it.ts_ms ? MH.fmtLocalDateTime(it.ts_ms) : (it.time || '')) + '] [' + String(it.level || 'info').toUpperCase() + '] ' + (it.message || '');
      }).join('\n');
      if (!text) { MH.toast('当前没有可复制的日志', 'warn'); return; }
      if (navigator.clipboard && navigator.clipboard.writeText) {
        navigator.clipboard.writeText(text).then(function () {
          MH.toast('已复制 ' + getFilteredLogs().length + ' 条日志到剪贴板', 'ok');
        }).catch(function () { fallbackCopy(text); });
      } else {
        fallbackCopy(text);
      }
    };

    $('btnConfirmQuickRule').onclick = function () {
      var qt = $('qrType').value;
      var target = $('qrTarget').value || 'PROXY';
      var val = ($('qrDomainView').value || '').trim();
      if (!val) { MH.toast('请输入有效的匹配目标', 'err'); return; }
      if ((qt === 'ipc' || qt === 'src-ipc') && val.indexOf('/') < 0) val += '/32';
      var closeMatch = !!($('qrCloseConn') && $('qrCloseConn').checked);
      var btn = $('btnConfirmQuickRule');
      MH.setBtnLoading(btn, true, '正在加入');
      MH.api('api/rules/add', {
        type: qt,
        value: val,
        target: target,
        label: '来自实时连接快捷添加',
        close_match: closeMatch,
        close_conn_id: closeMatch ? ($('qrConnId').value || '') : ''
      }).then(function () {
        MH.closeHostModal('quickRuleModal');
        MH.toast('已置顶加入规则：' + val + ' → ' + MH.targetLabel(target), 'ok');
        if (MH.refreshOverview) MH.refreshOverview();
        loadConns(true);
      }).catch(function (e) {
        MH.toast('添加规则失败：' + e.message, 'err');
      }).finally(function () {
        btn.disabled = false; btn.textContent = '确认加入规则';
      });
    };
  }

  function fallbackCopy(text) {
    var ta = d.createElement('textarea');
    ta.value = text;
    ta.style.cssText = 'position:fixed;opacity:0';
    d.body.appendChild(ta);
    ta.select();
    try {
      d.execCommand('copy');
      MH.toast('已复制日志到剪贴板', 'ok');
    } catch (_) {
      MH.toast('复制失败，请手动选中日志内容复制', 'warn');
    }
    d.body.removeChild(ta);
  }

  MH.loadConns = loadConns;
  MH.stopLogStream = stopLogStream;
  MH.openQuickRuleModal = openQuickRuleModal;
  MH.initConnsTab = initConnsTab;
})();
