/* Tab 3: Proxy Nodes Pool + Stacked Subscriptions Modal + Multi-Protocol Manual Nodes Modal */
(function () {
  'use strict';
  var MH = window.MH;
  var $ = MH.$;
  var esc = MH.esc;
  var state = MH.state;

  var poolChecked = {};
  // Full supported outbound protocol catalog (canonical key -> display label & aliases).
  var ALL_PROTO_CATALOG = [
    { key: 'VLESS', label: 'VLESS', aliases: ['VLESS'] },
    { key: 'VMESS', label: 'VMess', aliases: ['VMess'] },
    { key: 'SS', label: 'Shadowsocks (SS)', aliases: ['SS', 'Shadowsocks'] },
    { key: 'SSR', label: 'ShadowsocksR (SSR)', aliases: ['SSR'] },
    { key: 'TROJAN', label: 'Trojan', aliases: ['Trojan'] },
    { key: 'HYSTERIA2', label: 'Hysteria2 (Hy2)', aliases: ['HYSTERIA2', 'HY2'] },
    { key: 'HYSTERIA', label: 'Hysteria (Hy1)', aliases: ['HYSTERIA', 'HY1'] },
    { key: 'TUIC', label: 'TUIC', aliases: ['TUIC'] },
    { key: 'ANYTLS', label: 'AnyTLS', aliases: ['ANYTLS'] },
    { key: 'WIREGUARD', label: 'WireGuard (WG)', aliases: ['WIREGUARD', 'WG', 'AMNEZIAWG', 'AMNEZIAWG2', 'AWG'] },
    { key: 'SOCKS5', label: 'SOCKS5 / SOCKS', aliases: ['SOCKS5', 'SOCKS'] },
    { key: 'HTTP', label: 'HTTP / HTTPS', aliases: ['HTTP', 'HTTPS'] },
    { key: 'TROJAN-GO', label: 'Trojan-Go', aliases: ['TROJAN-GO'] },
    { key: 'MIERU', label: 'Mieru', aliases: ['MIERU'] },
    { key: 'SNELL', label: 'Snell', aliases: ['SNELL'] },
    { key: 'SSH', label: 'SSH', aliases: ['SSH'] },
    { key: 'SHADOWQUIC', label: 'ShadowQUIC', aliases: ['SHADOWQUIC'] },
    { key: 'TRUSTTUNNEL', label: 'TrustTunnel', aliases: ['TRUSTTUNNEL'] },
    { key: 'MASQUE', label: 'MASQUE', aliases: ['MASQUE'] },
    { key: 'H2-CONNECT', label: 'H2-Connect', aliases: ['H2-CONNECT'] },
    { key: 'SOCKS4', label: 'SOCKS4', aliases: ['SOCKS4'] }
  ];
  var PROTO_NAMES_ZH = {};
  var PROTO_ALIAS_MAP = {};
  ALL_PROTO_CATALOG.forEach(function (p) {
    p.aliases.forEach(function (al) { PROTO_ALIAS_MAP[al] = p.key; });
    PROTO_NAMES_ZH[p.key] = p.label;
    p.aliases.forEach(function (al) { PROTO_NAMES_ZH[al] = p.label; });
  });
  PROTO_NAMES_ZH['Hysteria'] = 'Hysteria (Hy1)';

  function canonicalProto(raw) {
    var up = String(raw || '').trim().toUpperCase();
    return PROTO_ALIAS_MAP[up] || up || 'PROXY';
  }
  function protoLabel(raw) {
    var key = canonicalProto(raw);
    return PROTO_NAMES_ZH[key] || String(raw || '').toUpperCase();
  }

  function getDelayFor(name) {
    if (state.delayCache[name] !== undefined) return state.delayCache[name];
    var m = state.proxiesMap[name] || {};
    if (m.history && m.history.length) return m.history[m.history.length - 1].delay;
    return undefined;
  }

  function updatePoolHeaderCounts() {
    var manualN = 0;
    state.poolItems.forEach(function (it) { if (it.source_type === 'manual') manualN++; });
    var sp = $('subCountPill');
    var mp = $('manualCountPill');
    if (sp) sp.textContent = String(state.subItems.length);
    if (mp) mp.textContent = String(manualN);
  }

  function renderPoolFilter() {
    var sel = $('poolSourceFilter');
    var cur = sel.value || 'all';
    var srcs = [];
    var labelMap = {};
    var protoCounts = {};
    var extraProtos = [];

    state.poolItems.forEach(function (it) {
      var key = it.source_type + '|' + (it.source_id || it.source_name);
      if (srcs.indexOf(key) < 0) {
        srcs.push(key);
        labelMap[key] = it.source_type === 'manual' ? '手动节点' : ('【' + (it.tag || it.source_name) + '】' + it.source_name);
      }
      var cp = canonicalProto(it.type);
      protoCounts[cp] = (protoCounts[cp] || 0) + 1;
      var known = ALL_PROTO_CATALOG.some(function (p) { return p.key === cp; });
      if (!known && extraProtos.indexOf(cp) < 0) extraProtos.push(cp);
    });

    var favCnt = Object.keys(state.favoritesMap || {}).filter(function (k) { return state.favoritesMap[k]; }).length;
    var html = '<option value="all">全部来源 / 标签 (' + state.poolItems.length + ')</option>';
    html += '<option value="__fav">★ 仅看收藏节点 (' + favCnt + ')</option>';
    srcs.forEach(function (s) {
      html += '<option value="' + esc(s) + '">' + esc(labelMap[s]) + '</option>';
    });
    sel.innerHTML = html;
    sel.value = (cur === 'all' || cur === '__fav' || srcs.indexOf(cur) >= 0) ? cur : 'all';

    // Protocol dropdown: show the full supported protocol catalog (with current pool counts),
    // present-in-pool protocols listed first so common ones are easy to pick, followed by all others.
    var psel = $('poolProtoFilter');
    var pcur = canonicalProto(psel.value || 'all');
    if (!psel.value || psel.value === 'all') pcur = 'all';
    var presentList = ALL_PROTO_CATALOG.filter(function (p) { return protoCounts[p.key] > 0; });
    var restList = ALL_PROTO_CATALOG.filter(function (p) { return !protoCounts[p.key]; });
    var phtml = '<option value="all">全部协议 (' + state.poolItems.length + ')</option>';
    presentList.forEach(function (p) {
      phtml += '<option value="' + esc(p.key) + '">' + esc(p.label + ' (' + protoCounts[p.key] + ')') + '</option>';
    });
    if (presentList.length && (restList.length || extraProtos.length)) {
    }
    restList.forEach(function (p) {
      phtml += '<option value="' + esc(p.key) + '">' + esc(p.label) + '</option>';
    });
    extraProtos.sort().forEach(function (ep) {
      phtml += '<option value="' + esc(ep) + '">' + esc(ep + ' (' + (protoCounts[ep] || 0) + ')') + '</option>';
    });
    psel.innerHTML = phtml;
    var validVals = ['all'].concat(ALL_PROTO_CATALOG.map(function (p) { return p.key; })).concat(extraProtos);
    psel.value = validVals.indexOf(pcur) >= 0 ? pcur : 'all';

    var bsel = $('poolBatchGroup');
    var bcur = bsel.value || 'PROXY';
    var bhtml = '';
    state.groupNames.forEach(function (g) { bhtml += '<option value="' + esc(g) + '">' + esc(g) + '</option>'; });
    bsel.innerHTML = bhtml || '<option value="PROXY">PROXY</option>';
    bsel.value = state.groupNames.indexOf(bcur) >= 0 ? bcur : (state.groupNames[0] || 'PROXY');
  }

  function getFilteredPoolItems() {
    var f = $('poolSourceFilter').value || 'all';
    var pf = $('poolProtoFilter').value || 'all';
    var q = ($('poolSearch').value || '').trim().toLowerCase();
    var sortBy = $('poolSortBy').value || 'name';

    var list = state.poolItems.filter(function (it) {
      var key = it.source_type + '|' + (it.source_id || it.source_name);
      if (f === '__fav') { if (!state.favoritesMap[it.name]) return false; }
      else if (f !== 'all' && f !== key) return false;
      if (pf !== 'all' && canonicalProto(it.type) !== pf) return false;
      if (q) {
        var hay = (it.name + ' ' + it.server + ' ' + it.type + ' ' + (it.tag || '') + ' ' + (it.source_name || '')).toLowerCase();
        if (hay.indexOf(q) < 0) return false;
      }
      return true;
    });

    if (sortBy === 'delay' || sortBy === 'fav') {
      list.sort(function (a, b) {
        if (sortBy === 'fav') {
          var fa = state.favoritesMap[a.name] ? 1 : 0;
          var fb = state.favoritesMap[b.name] ? 1 : 0;
          if (fa !== fb) return fb - fa;
        }
        var da = getDelayFor(a.name);
        var db = getDelayFor(b.name);
        var va = (da && da > 0) ? da : 999999;
        var vb = (db && db > 0) ? db : 999999;
        if (va !== vb) return va - vb;
        return a.name.localeCompare(b.name);
      });
    } else {
      list.sort(function (a, b) { return a.name.localeCompare(b.name); });
    }
    return list;

  function saveFavoritesNow() {
    var names = Object.keys(state.favoritesMap || {}).filter(function (k) { return state.favoritesMap[k]; });
    return MH.api('api/pool/favorites', { names: names }).then(function (r) {
      state.favoritesMap = {};
      (r.favorites || names).forEach(function (n) { state.favoritesMap[n] = true; });
      renderPoolFilter();
      updatePoolHeaderCounts();
    });
  }

  function toggleFavorite(name) {
    state.favoritesMap = state.favoritesMap || {};
    if (state.favoritesMap[name]) delete state.favoritesMap[name];
    else state.favoritesMap[name] = true;
    renderPoolFilter();
    renderPoolTable();
    saveFavoritesNow().catch(function (e) { MH.toast('保存收藏失败：' + e.message, 'err'); });
  }
  }

  function renderPoolTable() {
    var list = getFilteredPoolItems();
    var html = '';
    list.forEach(function (it) {
      var dly = getDelayFor(it.name);
      var tagsHtml = '';
      (it.groups || []).forEach(function (g) {
        tagsHtml += '<span class="pool-tag">' + esc(g) + ' <button type="button" class="pool-rm" data-n="' + esc(it.name) + '" data-g="' + esc(g) + '" title="从该组移出">×</button></span>';
      });
      var addr = it.server + (it.port ? (':' + it.port) : '');
      var ex = state.exitCache[it.name];
      var exLine = '';
      if (ex) {
        var exTxt = ex.error ? ('落地失败: ' + ex.error) : ((ex.summary || ex.ip) + (ex.ip ? ' · ' + ex.ip : ''));
        exLine = '<div style="margin-top:2px"><span class="exit-pill' + (ex.error ? ' err' : '') + '" title="' + esc(MH.exitTitleText(ex)) + '">' + esc(exTxt) + '</span></div>';
      }
      var spdLine = state.speedCache[it.name] ? '<div class="mini-muted" style="color:var(--primary-text);font-weight:600">' + esc(state.speedCache[it.name]) + '</div>' : '';
      var isFav = !!(state.favoritesMap && state.favoritesMap[it.name]);
      html += '<tr>' +
        '<td class="col-nowrap"><input type="checkbox" class="pool-chk" data-n="' + esc(it.name) + '" ' + (poolChecked[it.name] ? 'checked' : '') + ' style="width:15px;height:15px"></td>' +
        '<td class="col-nowrap" style="text-align:center"><button type="button" class="fav-star-btn' + (isFav ? ' on' : '') + '" data-n="' + esc(it.name) + '" title="' + (isFav ? '取消收藏' : '收藏该节点（收藏后可只测收藏节点、收藏优先排序）') + '" aria-label="收藏">' + (isFav ? '★' : '☆') + '</button></td>' +
        '<td><div class="cell-clip clip-node" title="' + esc(it.name) + '"><b>' + esc(it.name) + '</b></div><div class="mini-muted mono cell-clip clip-node" title="' + esc(addr) + '">' + esc(addr) + '</div>' + exLine + '</td>' +
        '<td class="col-nowrap"><span class="src-pill">' + esc(protoLabel(it.type)) + '</span> <span class="sub-tag-badge">' + esc(it.tag || it.source_name) + '</span></td>' +
        '<td class="col-nowrap">' + MH.delayTagHtml(it.name, dly) + spdLine + '</td>' +
        '<td>' + (tagsHtml || '<span class="muted sm">未加入组</span>') + '</td>' +
        '<td class="col-nowrap"><div class="row-actions">' +
          '<button type="button" class="btn ghost mini-btn pool-ping-btn" data-n="' + esc(it.name) + '">测速</button>' +
          '<button type="button" class="btn ghost mini-btn pool-exit-btn" data-n="' + esc(it.name) + '" title="探测该节点真实落地 IP 与归属地">落地</button>' +
          '<button type="button" class="btn mini-btn pool-add-btn" data-n="' + esc(it.name) + '">加入</button>' +
        '</div></td></tr>';
    });

    var tbody = $('poolTableBody');
    tbody.innerHTML = list.length ? html : '<tr><td colspan="7" class="empty">暂无匹配线路。点击右上角「订阅源」或「手动节点」添加。</td></tr>';
    updatePoolSelectedCount();

    Array.prototype.forEach.call(tbody.querySelectorAll('.pool-chk'), function (cb) {
      cb.onchange = function () { poolChecked[cb.getAttribute('data-n')] = cb.checked; updatePoolSelectedCount(); };
    });
    Array.prototype.forEach.call(tbody.querySelectorAll('.fav-star-btn'), function (btn) {
      btn.onclick = function () { toggleFavorite(btn.getAttribute('data-n')); };
    });
    Array.prototype.forEach.call(tbody.querySelectorAll('.pool-rm'), function (btn) {
      btn.onclick = function () {
        MH.api('api/pool/assign', { name: btn.getAttribute('data-n'), group: btn.getAttribute('data-g'), action: 'remove' }).then(function () {
          MH.toast('已从 ' + btn.getAttribute('data-g') + ' 移出', 'ok');
          loadPool();
        }).catch(function (e) { MH.toast(e.message, 'err'); });
      };
    });
    Array.prototype.forEach.call(tbody.querySelectorAll('.pool-ping-btn'), function (btn) {
      btn.onclick = function () {
        var n = btn.getAttribute('data-n');
        btn.disabled = true; btn.textContent = '…';
        MH.api('api/node/delay', { name: n }).then(function (r) {
          state.delayCache[n] = r.timeout ? 0 : (r.delay || 0);
          renderPoolTable();
        }).catch(function () { btn.disabled = false; btn.textContent = '测速'; });
      };
    });
    Array.prototype.forEach.call(tbody.querySelectorAll('.pool-exit-btn'), function (btn) {
      btn.onclick = function () {
        var n = btn.getAttribute('data-n');
        btn.disabled = true; btn.textContent = '…';
        MH.api('api/exit-info/probe', { node: n }).then(function (r) {
          if (r && r.item) {
            state.exitCache[n] = r.item;
            MH.toast(r.item.error ? (n + ' 落地探测失败：' + r.item.error) : (n + ' 落地：' + r.item.summary + ' (' + r.item.ip + ')'), r.item.error ? 'err' : 'ok');
          }
          renderPoolTable();
        }).catch(function (e) { MH.toast('落地探测失败：' + e.message, 'err'); btn.disabled = false; btn.textContent = '落地'; });
      };
    });
    Array.prototype.forEach.call(tbody.querySelectorAll('.pool-add-btn'), function (btn) {
      btn.onclick = function () {
        var group = $('poolBatchGroup').value;
        MH.api('api/pool/assign', { name: btn.getAttribute('data-n'), group: group, action: 'add' }).then(function (res) {
          MH.toast(res.message || ('已加入 ' + group), 'ok');
          loadPool();
        }).catch(function (e) { MH.toast('加入失败：' + e.message, 'err'); });
      };
    });
    MH.sync();
  }

  function updatePoolSelectedCount() {
    var n = 0;
    Object.keys(poolChecked).forEach(function (k) { if (poolChecked[k]) n++; });
    $('poolSelectedCount').textContent = '已选 ' + n + ' 条';
  }

  function doPoolBatchAssign(action) {
    var names = Object.keys(poolChecked).filter(function (k) { return poolChecked[k]; });
    if (!names.length) { MH.toast('请先勾选至少一条线路', 'warn'); return; }
    var group = $('poolBatchGroup').value;
    var newG = $('poolBatchNewGroup').value.trim();
    var targetG = (action === 'add' && newG) ? newG : group;
    MH.api('api/pool/assign', { names: names, group: targetG, action: action }).then(function (res) {
      MH.toast(res.message || '操作成功', 'ok');
      poolChecked = {};
      $('poolBatchNewGroup').value = '';
      $('poolCheckAll').checked = false;
      MH.ensureGroupNames().then(loadPool);
      if (MH.refreshOverview) MH.refreshOverview();
    }).catch(function (e) { MH.toast('操作失败：' + e.message, 'err'); });
  }

  function loadPool() {
    return Promise.all([MH.api('api/pool'), MH.api('api/providers'), MH.hydrateProbeCaches()]).then(function (res) {
      state.poolItems = res[0].items || [];
      state.favoritesMap = {};
      (res[0].favorites || []).forEach(function (n) { state.favoritesMap[n] = true; });
      if (res[0].groups && res[0].groups.length) state.groupNames = res[0].groups;
      state.subItems = res[1].sub_providers || [];
      updatePoolHeaderCounts();
      renderPoolFilter();
      renderPoolTable();
      renderManualTable();
      renderSubs();
    }).catch(function () {});
  }

  // ---- Subscriptions Modal (scoped queries inside host dialog!) ----
  function renderSubs() {
    var grid = $('subCardsGrid');
    if (!grid) return;
    var html = '';
    state.subItems.forEach(function (s, i) {
      var cnt = s.node_count || 0;
      if (!cnt) {
        state.poolItems.forEach(function (it) {
          if (it.source_type === 'sub' && (it.source_id === s.id || it.source_name === s.name)) cnt++;
        });
      }
      var urlShow = (s.url || '').length > 52 ? s.url.slice(0, 52) + '…' : (s.url || '');
      var metaParts = ['每 ' + Math.round((s.interval_sec || 86400) / 3600) + ' 小时更新'];
      if (s.total_bytes > 0) {
        var used = (s.upload_bytes || 0) + (s.download_bytes || 0);
        metaParts.push('已用 ' + MH.fmtBytes(used) + ' / ' + MH.fmtBytes(s.total_bytes));
      }
      if (s.expire_at > 0) {
        var dt = new Date(s.expire_at * 1000);
        if (!isNaN(dt.getTime()) && dt.getFullYear() > 2000) metaParts.push('到期 ' + dt.toLocaleDateString());
      }
      if (s.updated_at && String(s.updated_at).indexOf('0001-') !== 0) {
        var ud = new Date(s.updated_at);
        if (!isNaN(ud.getTime())) metaParts.push('上次同步 ' + ud.toLocaleTimeString());
      }
      var errHtml = s.last_error ? '<div style="font-size:11.5px;color:var(--red,#dc2626)">最近拉取异常：' + esc(s.last_error) + '</div>' : '';

      html += '<div class="sub-card' + (s.enabled ? '' : ' off') + '">' +
        '<div class="sub-card-head"><span class="sub-card-title" title="' + esc(s.name) + '">' + esc(s.name || s.id) + '</span>' +
          '<input type="checkbox" class="toggle s-en" data-i="' + i + '" ' + (s.enabled ? 'checked' : '') + ' title="启用/停用此订阅"></div>' +
        '<div class="row wrap" style="gap:6px"><span class="sub-tag-badge">标签：' + esc(s.tag || s.name) + '</span><span class="src-pill">' + cnt + ' 条线路</span></div>' +
        '<div class="mini-muted mono ell" title="' + esc(s.url) + '">' + esc(urlShow) + '</div>' +
        '<div class="mini-muted">' + esc(metaParts.join(' · ')) + '</div>' + errHtml +
        '<div class="mgr-actions">' +
          '<button type="button" class="btn mini-btn s-edit" data-i="' + i + '">编辑</button>' +
          '<button type="button" class="btn ghost mini-btn s-refresh" data-i="' + i + '">拉取更新</button>' +
          '<button type="button" class="btn ghost mini-btn s-del" data-i="' + i + '">删除</button>' +
        '</div></div>';
    });
    grid.innerHTML = html || '<div class="empty" style="grid-column:1/-1;padding:24px;text-align:center;color:var(--muted)">暂无订阅源。点右上角「+ 添加订阅源」支持 Clash YAML、Base64 与混合分享链接。</div>';

    Array.prototype.forEach.call(grid.querySelectorAll('.s-en'), function (cb) {
      cb.onchange = function () {
        state.subItems[Number(cb.getAttribute('data-i'))].enabled = cb.checked;
        saveSubsList(false);
      };
    });
    Array.prototype.forEach.call(grid.querySelectorAll('.s-edit'), function (btn) {
      btn.onclick = function () { openSubModal(Number(btn.getAttribute('data-i'))); };
    });
    Array.prototype.forEach.call(grid.querySelectorAll('.s-refresh'), function (btn) {
      btn.onclick = function () {
        var s = state.subItems[Number(btn.getAttribute('data-i'))];
        btn.disabled = true; btn.textContent = '拉取中…';
        MH.api('api/providers/update', { id: s.id }).then(function () {
          MH.toast('正在后台拉取并解析「' + s.name + '」…', 'ok');
          setTimeout(function () { loadPool(); }, 3500);
        }).catch(function (e) { MH.toast(e.message, 'err'); btn.disabled = false; btn.textContent = '拉取更新'; });
      };
    });
    Array.prototype.forEach.call(grid.querySelectorAll('.s-del'), function (btn) {
      btn.onclick = function () {
        var idx = Number(btn.getAttribute('data-i'));
        var s = state.subItems[idx];
        MH.askConfirm({
          title: '删除订阅源',
          message: '确定删除订阅源「' + s.name + '」？其线路会从代理池和关联分组中移除（分组本身保留）。',
          okText: '删除订阅',
          danger: true,
          onConfirm: function () {
            state.subItems.splice(idx, 1);
            saveSubsList(true);
          }
        });
      };
    });
  }

  function saveSubsList(notifyMsg) {
    state.subItems.forEach(function (s, i) {
      if (!s.id) s.id = 'sub-u' + i + '-' + Math.random().toString(36).slice(2, 6);
    });
    return MH.api('api/providers/save', { providers: state.subItems }).then(function () {
      if (notifyMsg !== false) MH.toast('订阅源已保存', 'ok');
      setTimeout(function () {
        loadPool();
        if (MH.refreshOverview) MH.refreshOverview();
      }, 2800);
    }).catch(function (e) { MH.toast('保存失败：' + e.message, 'err'); });
  }

  function openSubModal(editIdx) {
    $('subModalEditIdx').value = String(editIdx);
    var title;
    if (editIdx >= 0) {
      var s = state.subItems[editIdx];
      title = '编辑订阅源：' + s.name;
      $('subModalName').value = s.name || '';
      $('subModalTag').value = s.tag || s.name || '';
      $('subModalUrl').value = s.url || '';
      $('subModalInterval').value = Math.round((s.interval_sec || 86400) / 3600);
    } else {
      title = '添加订阅源';
      $('subModalName').value = '';
      $('subModalTag').value = '';
      $('subModalUrl').value = '';
      $('subModalInterval').value = 24;
    }
    MH.openHostModal('subModal', title, false);
  }

  // ---- Manual Multi-Protocol Nodes Modal (restores openManualModal + lossless edit) ----
  function renderManualTable() {
    var tbody = $('manualNodesBody');
    if (!tbody) return;
    var html = '', count = 0;
    state.poolItems.forEach(function (it) {
      if (it.source_type !== 'manual') return;
      count++;
      var tags = '';
      (it.groups || []).forEach(function (g) { tags += '<span class="pool-tag">' + esc(g) + '</span>'; });
      var dly = getDelayFor(it.name);
      html += '<tr>' +
        '<td class="col-nowrap"><b>' + esc(it.name) + '</b></td>' +
        '<td class="col-nowrap"><span class="src-pill">' + esc(protoLabel(it.type)) + '</span></td>' +
        '<td class="mono"><span class="cell-clip" title="' + esc(it.server + (it.port ? (':' + it.port) : '')) + '">' + esc(it.server + (it.port ? (':' + it.port) : '')) + '</span></td>' +
        '<td>' + (tags || '<span class="mini-muted">未分组</span>') + '</td>' +
        '<td class="col-nowrap">' + MH.delayTagHtml(it.name, dly) + '</td>' +
        '<td class="col-nowrap"><div class="row" style="gap:5px;flex-wrap:nowrap">' +
          '<button type="button" class="btn ghost mini-btn m-edit-node" data-n="' + esc(it.name) + '">编辑</button>' +
          '<button type="button" class="btn ghost mini-btn m-del-node" data-n="' + esc(it.name) + '">删除</button>' +
        '</div></td></tr>';
    });
    tbody.innerHTML = count ? html : '<tr><td colspan="6" class="empty">暂无手动节点。点右上角「+ 添加手动节点」粘贴任意协议分享链接。</td></tr>';

    Array.prototype.forEach.call(tbody.querySelectorAll('.m-edit-node'), function (btn) {
      btn.onclick = function () {
        var n = btn.getAttribute('data-n');
        var it = null;
        state.poolItems.forEach(function (x) { if (x.name === n && x.source_type === 'manual') it = x; });
        if (it) openManualModal(it);
      };
    });
    Array.prototype.forEach.call(tbody.querySelectorAll('.m-del-node'), function (btn) {
      btn.onclick = function () {
        var n = btn.getAttribute('data-n');
        MH.askConfirm({
          title: '删除手动节点',
          message: '确定删除手动节点「' + n + '」？它会同时从所有代理分组中移除。',
          okText: '删除节点',
          danger: true,
          onConfirm: function () {
            MH.api('api/pool/manual/remove', { names: [n] }).then(function () {
              MH.toast('已删除节点并清理分组引用', 'ok');
              loadPool();
              if (MH.refreshOverview) MH.refreshOverview();
            }).catch(function (e) { MH.toast(e.message, 'err'); });
          }
        });
      };
    });
  }

  function openManualModal(item) {
    MH.ensureGroupNames().then(function () {
      var isEdit = !!item;
      $('manualModalOldName').value = isEdit ? item.name : '';
      $('manualModalLinks').value = isEdit ? (item.raw_url || '') : '';
      $('manualBatchHint').textContent = isEdit ? '（修改原链接或下方名称，原传输参数无损保留）' : '（可一次粘贴多行不同协议链接）';
      $('manualRenameWrap').style.display = isEdit ? '' : 'none';
      $('manualModalNewName').value = isEdit ? item.name : '';
      $('manualModalNewGroup').value = '';

      var assigned = {};
      if (isEdit && item.groups) {
        item.groups.forEach(function (g) { assigned[g] = true; });
      } else {
        assigned['PROXY'] = true;
        assigned['AUTO-DELAY'] = true;
      }

      var gHtml = '';
      state.groupNames.forEach(function (g) {
        gHtml += '<label><input type="checkbox" class="m-g-check" value="' + esc(g) + '" ' + (assigned[g] ? 'checked' : '') + '><span>' + esc(g) + '</span></label>';
      });
      $('manualModalGroups').innerHTML = gHtml || '<span class="mini-muted">暂无分组</span>';

      MH.openHostModal('manualModal', isEdit ? ('编辑手动节点：' + item.name) : '添加手动节点（支持全协议）', true);
    });
  }

  function initNodesTab() {
    function populateSubUpdateGroups(curGroup) {
      var sel = $('subUpdateGroupSel');
      if (!sel) return;
      var names = ['PROXY'];
      (state.groupNames || []).forEach(function (g) { if (names.indexOf(g) < 0) names.push(g); });
      var h = '';
      names.forEach(function (g) { h += '<option value="' + esc(g) + '">' + esc(g === 'PROXY' ? 'PROXY (主代理组)' : g) + '</option>'; });
      sel.innerHTML = h;
      sel.value = names.indexOf(curGroup || 'PROXY') >= 0 ? (curGroup || 'PROXY') : 'PROXY';
    }

    function loadSubUpdateSettingsUI() {
      MH.api('api/core-settings').then(function (cs) {
        var modeSel = $('subUpdateModeSel');
        if (modeSel) modeSel.value = cs.sub_update_mode || 'auto';
        populateSubUpdateGroups(cs.sub_update_group || 'PROXY');
      }).catch(function () { populateSubUpdateGroups('PROXY'); });
    }

    $('btnOpenSubList').onclick = function () {
      MH.openHostModal('subListModal', '订阅源管理', true);
      var b = $('btnAddSubFromList');
      if (b) b.onclick = function () { openSubModal(-1); };
      var bSave = $('btnSaveSubUpdateMode');
      if (bSave) {
        bSave.onclick = function () {
          var mode = ($('subUpdateModeSel') && $('subUpdateModeSel').value) || 'auto';
          var grp = ($('subUpdateGroupSel') && $('subUpdateGroupSel').value) || 'PROXY';
          bSave.disabled = true; bSave.textContent = '保存中…';
          MH.api('api/core-settings', { sub_update_mode: mode, sub_update_group: grp }).then(function () {
            MH.toast('订阅更新通道已保存（' + (mode === 'direct' ? '仅直连' : mode === 'proxy' ? '仅代理：' + grp : '自动：直连失败走 ' + grp) + '）', 'ok');
          }).catch(function (e) { MH.toast('保存失败：' + e.message, 'err'); }).finally(function () {
            bSave.disabled = false; bSave.textContent = '保存通道';
          });
        };
      }
      loadPool().then(loadSubUpdateSettingsUI);
    };

    $('btnOpenManualList').onclick = function () {
      MH.openHostModal('manualListModal', '手动节点管理（全协议）', true);
      var b = $('btnAddManualFromList');
      if (b) b.onclick = function () { openManualModal(null); };
      loadPool();
    };

    $('btnRefreshAllSubs').onclick = function () {
      if (!state.subItems.length) { MH.toast('当前还没有添加订阅源', 'warn'); return; }
      MH.api('api/providers/update', { id: '' }).then(function (r) {
        MH.toast((r && r.message) || '已开始拉取全部订阅', 'ok');
        setTimeout(loadPool, 3500);
      }).catch(function (e) { MH.toast('拉取失败：' + e.message, 'err'); });
    };

    function runPoolBoundedDelay(names, btn, labelIdle) {
      if (!names.length) { MH.toast('没有可测速的节点', 'warn'); return; }
      btn.disabled = true; btn.textContent = '测速中…';
      MH.api('api/pool/delay', { names: names }).then(function (r) {
        Object.keys(r.delays || {}).forEach(function (k) { state.delayCache[k] = r.delays[k]; });
        // Mark non-returned tested nodes as timeout (0) so sorting puts them at bottom consistently.
        names.forEach(function (n) { if (state.delayCache[n] === undefined) state.delayCache[n] = 0; });
        var sSel = $('poolSortBy');
        if (sSel) sSel.value = 'delay';
        MH.toast('已完成 ' + names.length + ' 个节点限并发测速，已按延迟从低到高自动排序', 'ok');
        renderPoolTable();
      }).catch(function (e) { MH.toast('测速失败：' + e.message, 'err'); }).finally(function () {
        btn.disabled = false; btn.textContent = labelIdle;
      });
    }

    $('btnPoolDelayAll').onclick = function () {
      var names = getFilteredPoolItems().map(function (it) { return it.name; });
      runPoolBoundedDelay(names, $('btnPoolDelayAll'), '全池测速');
    };

    var btnFav = $('btnFavDelay');
    if (btnFav) {
      btnFav.onclick = function () {
        var names = state.poolItems.filter(function (it) { return state.favoritesMap && state.favoritesMap[it.name]; }).map(function (it) { return it.name; });
        if (!names.length) { MH.toast('还没有收藏节点，先点击节点行左侧的 ☆ 收藏几个节点吧', 'warn'); return; }
        runPoolBoundedDelay(names, btnFav, '收藏测速');
      };
    }

    var btnBatchFav = $('btnPoolBatchFav');
    if (btnBatchFav) {
      btnBatchFav.onclick = function () {
        var added = 0;
        state.favoritesMap = state.favoritesMap || {};
        Object.keys(poolChecked).forEach(function (k) {
          if (poolChecked[k] && !state.favoritesMap[k]) { state.favoritesMap[k] = true; added++; }
        });
        saveFavoritesNow().then(function () {
          renderPoolTable();
          MH.toast(added ? ('已将 ' + added + ' 个节点加入收藏 ★') : '勾选的节点均已在收藏夹中', 'ok');
        }).catch(function (e) { MH.toast('收藏失败：' + e.message, 'err'); });
      };
    }

    $('btnReloadPool').onclick = function () {
      MH.ensureGroupNames().then(function () {
        loadPool();
        MH.toast('已刷新代理池', 'ok');
      });
    };

    $('poolSourceFilter').onchange = renderPoolTable;
    $('poolProtoFilter').onchange = renderPoolTable;
    $('poolSortBy').onchange = renderPoolTable;
    $('poolSearch').oninput = renderPoolTable;
    $('poolCheckAll').onchange = function (ev) {
      var on = ev.target.checked;
      getFilteredPoolItems().forEach(function (it) { poolChecked[it.name] = on; });
      renderPoolTable();
    };
    $('btnPoolBatchAdd').onclick = function () { doPoolBatchAssign('add'); };
    $('btnPoolBatchRemove').onclick = function () { doPoolBatchAssign('remove'); };

    $('btnConfirmSubModal').onclick = function () {
      var idx = Number($('subModalEditIdx').value);
      var name = $('subModalName').value.trim();
      var tag = $('subModalTag').value.trim();
      var url = $('subModalUrl').value.trim();
      var interval = Math.max(1, Number($('subModalInterval').value) || 24) * 3600;
      if (!url || url.indexOf('http') !== 0) { MH.toast('请输入有效的 http(s) 订阅链接', 'err'); return; }
      name = name || tag || ('订阅 ' + (state.subItems.length + 1));
      tag = tag || name;
      if (idx >= 0) {
        state.subItems[idx].name = name;
        state.subItems[idx].tag = tag;
        state.subItems[idx].url = url;
        state.subItems[idx].interval_sec = interval;
      } else {
        state.subItems.push({
          id: 'sub-' + Math.random().toString(36).slice(2, 8),
          name: name, tag: tag, url: url, enabled: true, interval_sec: interval
        });
      }
      MH.closeHostModal('subModal');
      saveSubsList(false).then(function () {
        MH.toast('订阅源已保存（标签：' + tag + '），正在后台拉取线路…', 'ok');
      });
    };

    $('btnConfirmManualModal').onclick = function () {
      var oldName = $('manualModalOldName').value;
      var links = $('manualModalLinks').value.trim();
      if (!links) { MH.toast('请粘贴至少一条节点分享链接', 'err'); return; }
      var checkedGroups = [];
      var mBox = $('manualModalGroups');
      if (mBox) {
        Array.prototype.forEach.call(mBox.querySelectorAll('.m-g-check:checked'), function (cb) {
          checkedGroups.push(cb.value);
        });
      }
      var ng = $('manualModalNewGroup').value.trim();
      var btn = $('btnConfirmManualModal');
      btn.disabled = true; btn.textContent = '保存中…';
      var reqP = oldName
        ? MH.api('api/pool/manual/upsert', { old_name: oldName, links: links, name: $('manualModalNewName').value.trim() || oldName, groups: checkedGroups, new_group: ng })
        : MH.api('api/pool/manual/add', { links: links, groups: checkedGroups, new_group: ng });

      reqP.then(function (res) {
        MH.closeHostModal('manualModal');
        MH.toast((res && res.message) || (oldName ? '手动节点已更新并热生效' : '手动节点已添加并生效'), 'ok');
        MH.ensureGroupNames().then(loadPool);
        if (MH.refreshOverview) MH.refreshOverview();
      }).catch(function (e) { MH.toast('保存失败：' + e.message, 'err'); }).finally(function () {
        btn.disabled = false; btn.textContent = '保存节点';
      });
    };
  }

  MH.loadPool = loadPool;
  MH.openManualModal = openManualModal;
  MH.initNodesTab = initNodesTab;
})();
