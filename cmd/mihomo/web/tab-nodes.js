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
    return MH.getDelayFor(name);
  }

  function updatePoolHeaderCounts() {
    var manualN = 0;
    state.poolItems.forEach(function (it) { if (it.source_type === 'manual') manualN++; });
    var favN = Object.keys(state.favoritesMap || {}).filter(function (k) { return state.favoritesMap[k]; }).length;
    if ($('subCountPill')) $('subCountPill').textContent = String(state.subItems.length);
    if ($('manualCountPill')) $('manualCountPill').textContent = String(manualN);
    if ($('favCountPill')) $('favCountPill').textContent = String(favN);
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
    var sortBy = ($('poolSortBy') && $('poolSortBy').value) || 'default';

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

    list = MH.sortItemsByMode(list, sortBy, function (it) { return it.name; }, function (it) { return getDelayFor(it.name); });
    return list;
  }

  // ---- Race-proof Favorites state (localStorage instant + backend async sync) ----
  var FAV_LS_KEY = 'mihomo_favorites_v1';
  var favDirtyUntil = 0;
  var favSyncTimer = null;

  function loadFavoritesLocal() {
    try {
      var raw = window.localStorage ? localStorage.getItem(FAV_LS_KEY) : null;
      if (raw !== null) {
        var arr = JSON.parse(raw);
        if (Array.isArray(arr)) {
          state.favoritesMap = {};
          arr.forEach(function (n) { if (typeof n === 'string' && n) state.favoritesMap[n] = true; });
          return true;
        }
      }
    } catch (_) {}
    return false;
  }

  function persistFavoritesLocal() {
    try {
      if (window.localStorage) {
        var names = Object.keys(state.favoritesMap || {}).filter(function (k) { return state.favoritesMap[k]; });
        localStorage.setItem(FAV_LS_KEY, JSON.stringify(names));
      }
    } catch (_) {}
  }

  var _hasLocalFavSnapshot = loadFavoritesLocal();

  function syncFavoritesToServer() {
    var names = Object.keys(state.favoritesMap || {}).filter(function (k) { return state.favoritesMap[k]; });
    return MH.api('api/pool/favorites', { names: names }).then(function (r) {
      // Only apply server canonical names if no newer local edit happened meanwhile
      if (Date.now() >= favDirtyUntil && r && Array.isArray(r.favorites)) {
        state.favoritesMap = {};
        r.favorites.forEach(function (n) { state.favoritesMap[n] = true; });
        persistFavoritesLocal();
      }
      updatePoolHeaderCounts();
      return r;
    });
  }

  function scheduleFavSync() {
    favDirtyUntil = Date.now() + 4000;
    persistFavoritesLocal();
    if (favSyncTimer) clearTimeout(favSyncTimer);
    favSyncTimer = setTimeout(function () {
      syncFavoritesToServer().catch(function (e) { MH.toast('收藏同步失败：' + e.message, 'err'); });
    }, 120);
  }

  function saveFavoritesNow() {
    favDirtyUntil = Date.now() + 4000;
    persistFavoritesLocal();
    return syncFavoritesToServer();
  }

  function starIconSVG(on) {
    return on
      ? '<svg viewBox="0 0 24 24" width="15" height="15" fill="#f59e0b" stroke="#d97706" stroke-width="1.6" stroke-linejoin="round" aria-hidden="true"><polygon points="12 2 15.09 8.26 22 9.27 17 14.14 18.18 21.02 12 17.77 5.82 21.02 7 14.14 2 9.27 8.91 8.26 12 2"/></svg>'
      : '<svg viewBox="0 0 24 24" width="15" height="15" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linejoin="round" aria-hidden="true"><polygon points="12 2 15.09 8.26 22 9.27 17 14.14 18.18 21.02 12 17.77 5.82 21.02 7 14.14 2 9.27 8.91 8.26 12 2"/></svg>';
  }

  function toggleFavorite(name) {
    if (!name) return;
    state.favoritesMap = state.favoritesMap || {};
    var nowFav = !state.favoritesMap[name];
    if (nowFav) state.favoritesMap[name] = true;
    else delete state.favoritesMap[name];
    // Update star button DOM in place immediately so click feels instant without re-render races
    var selBtn = null;
    try { selBtn = d.querySelector('.fav-star-btn[data-n="' + (window.CSS && CSS.escape ? CSS.escape(name) : name) + '"]'); } catch (_) {}
    if (selBtn) {
      selBtn.classList.toggle('on', nowFav);
      selBtn.innerHTML = starIconSVG(nowFav);
      selBtn.title = nowFav ? '取消收藏' : '收藏该节点';
    }
    updatePoolHeaderCounts();
    scheduleFavSync();
    MH.toast(nowFav ? ('已收藏 ★「' + name + '」') : ('已取消收藏「' + name + '」'), 'ok');
  }

  function renderPoolTable() {
    var list = getFilteredPoolItems();
    var html = '';
    list.forEach(function (it) {
      var dly = getDelayFor(it.name);
      var tagsHtml = '<div class="pool-group-wrap">';
      (it.groups || []).forEach(function (g) {
        tagsHtml += '<span class="pool-tag pool-group-tag">' + esc(g) + '<button type="button" class="pool-rm" data-n="' + esc(it.name) + '" data-g="' + esc(g) + '" title="从该组移出">×</button></span>';
      });
      tagsHtml += '</div>';
      var hasGroups = (it.groups && it.groups.length) > 0;
      var addr = it.server + (it.port ? (':' + it.port) : '');
      var ex = state.exitCache[it.name];
      var exLine = '';
      if (ex) {
        var exTxt = ex.error ? ('落地失败: ' + ex.error) : ((ex.summary || ex.ip) + (ex.ip ? ' · ' + ex.ip : ''));
        exLine = '<div style="margin-top:2px"><span class="exit-pill' + (ex.error ? ' err' : '') + '" title="' + esc(MH.exitTitleText(ex)) + '">' + esc(exTxt) + '</span></div>';
      }
      var spdTxt = state.speedCache[it.name] ? state.speedCache[it.name] : '';
      var spdHtml = '<span class="pool-speed-val' + (spdTxt ? '' : ' muted') + '">' + esc(spdTxt || '—') + '</span>';
      var isFav = !!(state.favoritesMap && state.favoritesMap[it.name]);
      html += '<tr>' +
        '<td class="col-nowrap"><input type="checkbox" class="pool-chk" data-n="' + esc(it.name) + '" ' + (poolChecked[it.name] ? 'checked' : '') + ' style="width:15px;height:15px"></td>' +
        '<td class="col-nowrap" style="text-align:center"><button type="button" class="fav-star-btn' + (isFav ? ' on' : '') + '" data-n="' + esc(it.name) + '" title="' + (isFav ? '取消收藏' : '收藏该节点') + '" aria-label="收藏">' + starIconSVG(isFav) + '</button></td>' +
        '<td><div class="cell-clip clip-node" title="' + esc(it.name) + '"><b>' + esc(it.name) + '</b></div><div class="mini-muted mono cell-clip clip-node" title="' + esc(addr) + '">' + esc(addr) + '</div>' + exLine + '</td>' +
        '<td class="col-nowrap"><span class="src-pill">' + esc(protoLabel(it.type)) + '</span> <span class="sub-tag-badge">' + esc(it.tag || it.source_name) + '</span></td>' +
        '<td class="col-nowrap">' + MH.delayTagHtml(it.name, dly) + '</td>' +
        '<td class="col-nowrap">' + spdHtml + '</td>' +
        '<td>' + (hasGroups ? tagsHtml : '<span class="muted sm">未加入组</span>') + '</td>' +
        '<td class="col-nowrap"><div class="row-actions">' +
          '<button type="button" class="btn ghost mini-btn pool-ping-btn" data-n="' + esc(it.name) + '">测速</button>' +
          '<button type="button" class="btn ghost mini-btn pool-exit-btn" data-n="' + esc(it.name) + '" title="探测该节点真实落地 IP 与归属地">落地</button>' +
          '<button type="button" class="btn mini-btn pool-add-btn" data-n="' + esc(it.name) + '">加入</button>' +
        '</div></td></tr>';
    });

    var tbody = $('poolTableBody');
    if (!tbody) return;
    tbody.innerHTML = list.length ? html : '<tr><td colspan="8" class="empty">暂无匹配线路。点击右上角「手动节点」或「订阅源」添加。</td></tr>';
    updatePoolSelectedCount();

    Array.prototype.forEach.call(tbody.querySelectorAll('.pool-chk'), function (cb) {
      cb.onchange = function () { poolChecked[cb.getAttribute('data-n')] = cb.checked; updatePoolSelectedCount(); };
    });
    Array.prototype.forEach.call(tbody.querySelectorAll('.fav-star-btn'), function (btn) {
      btn.onclick = function (ev) {
        if (ev && ev.stopPropagation) ev.stopPropagation();
        toggleFavorite(btn.getAttribute('data-n'));
      };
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
        MH.setBtnLoading(btn, true, '测速中');
        MH.api('api/pool/delay', { names: [n] }).then(function (r) {
          state.delayCache[n] = (r.delays && r.delays[n]) ? r.delays[n] : 0;
          renderPoolTable();
        }).catch(function () { MH.setBtnLoading(btn, false); });
      };
    });
    Array.prototype.forEach.call(tbody.querySelectorAll('.pool-exit-btn'), function (btn) {
      btn.onclick = function () {
        var n = btn.getAttribute('data-n');
        MH.setBtnLoading(btn, true, '探测中');
        MH.api('api/exit-info/probe', { node: n }).then(function (r) {
          if (r && r.item) {
            state.exitCache[n] = r.item;
            MH.toast(r.item.error ? (n + ' 落地探测失败：' + r.item.error) : (n + ' 落地：' + r.item.summary + ' (' + r.item.ip + ')'), r.item.error ? 'err' : 'ok');
          }
          renderPoolTable();
        }).catch(function (e) { MH.toast('落地探测失败：' + e.message, 'err'); renderPoolTable(); });
      };
    });
    Array.prototype.forEach.call(tbody.querySelectorAll('.pool-add-btn'), function (btn) {
      btn.onclick = function () {
        var group = $('poolBatchGroup').value;
        MH.setBtnLoading(btn, true, '加入中');
        MH.api('api/pool/assign', { name: btn.getAttribute('data-n'), group: group, action: 'add' }).then(function (res) {
          MH.toast(res.message || ('已加入 ' + group), 'ok');
          loadPool();
        }).catch(function (e) { MH.toast('加入失败：' + e.message, 'err'); renderPoolTable(); });
      };
    });
    MH.sync();
  }

  function updatePoolSelectedCount() {
    var n = 0;
    Object.keys(poolChecked).forEach(function (k) { if (poolChecked[k]) n++; });
    if ($('poolSelectedCount')) $('poolSelectedCount').textContent = '已选 ' + n + ' 条';
  }

  // Shared benchmark runner for specific node names (used by single-node 测带宽 & Favorites modal 测带宽)
  function runNodesBenchmark(names, onDone) {
    if (!names || !names.length) { MH.toast('没有可测带宽的节点', 'warn'); return Promise.resolve(); }
    return MH.api('api/benchmark', { names: names.slice(0, 24) }).then(function () {
      MH.toast('已开始对 ' + Math.min(names.length, 24) + ' 个节点逐个实测下载带宽…', 'ok');
      return pollBenchUntilDone(onDone);
    }).catch(function (e) { MH.toast('测带宽启动失败：' + e.message, 'err'); });
  }

  function pollBenchUntilDone(onDone) {
    return new Promise(function (resolve) {
      var ticks = 0;
      function step() {
        MH.api('api/benchmark').then(function (r) {
          Object.keys(r.details || {}).forEach(function (k) { state.speedCache[k] = r.details[k]; });
          if (r.running && ticks < 90) {
            ticks++;
            setTimeout(step, 1800);
          } else {
            if (onDone) onDone();
            resolve(r);
          }
        }).catch(function () {
          if (ticks < 90) { ticks++; setTimeout(step, 2500); }
          else resolve(null);
        });
      }
      setTimeout(step, 1200);
    });
  }

  function runNodesExitProbe(names, onProgress, onDone) {
    if (!names || !names.length) { MH.toast('没有可探测的节点', 'warn'); return Promise.resolve(); }
    return MH.api('api/exit-info/probe', { names: names.slice(0, 32) }).then(function () {
      return new Promise(function (resolve) {
        var ticks = 0;
        function step() {
          MH.api('api/exit-info').then(function (r) {
            Object.keys(r.results || {}).forEach(function (k) { state.exitCache[k] = r.results[k]; });
            if (onProgress) onProgress(r);
            if (r.running && ticks < 60) {
              ticks++;
              setTimeout(step, 1800);
            } else {
              if (onDone) onDone(r);
              resolve(r);
            }
          }).catch(function () {
            if (ticks < 60) { ticks++; setTimeout(step, 2000); }
            else resolve(null);
          });
        }
        setTimeout(step, 1000);
      });
    }).catch(function (e) { MH.toast('测落地启动失败：' + e.message, 'err'); });
  }

  // ---- Favorites Manager Modal ----
  function getFavPoolItems() {
    var q = ($('favModalSearch') && $('favModalSearch').value || '').trim().toLowerCase();
    var sortBy = ($('favModalSortBy') && $('favModalSortBy').value) || 'default';
    var list = state.poolItems.filter(function (it) {
      if (!state.favoritesMap || !state.favoritesMap[it.name]) return false;
      if (q) {
        var hay = (it.name + ' ' + it.server + ' ' + it.type).toLowerCase();
        if (hay.indexOf(q) < 0) return false;
      }
      return true;
    });
    return MH.sortItemsByMode(list, sortBy, function (it) { return it.name; }, function (it) { return getDelayFor(it.name); });
  }

  function renderFavModalBody() {
    var body = $('favModalBody');
    if (!body) return;
    var allFavs = Object.keys(state.favoritesMap || {}).filter(function (k) { return state.favoritesMap[k]; });
    if ($('favModalCount')) $('favModalCount').textContent = String(allFavs.length);
    updatePoolHeaderCounts();

    var list = getFavPoolItems();
    var html = list.map(function (it) {
      var addr = it.server + (it.port ? (':' + it.port) : '');
      var dly = getDelayFor(it.name);
      var spd = state.speedCache[it.name] || '<span class="muted sm">未测带宽</span>';
      var ex = state.exitCache[it.name];
      var exHtml = ex ? '<span class="sm">' + esc(ex.error ? ('失败：' + ex.error) : ((ex.summary || '') + ' ' + (ex.ip || ''))) + '</span>' : '<span class="muted sm">未探测</span>';
      return '<tr>' +
        '<td><div class="cell-clip" title="' + esc(it.name) + '"><b>' + esc(it.name) + '</b></div><div class="mini-muted mono cell-clip" title="' + esc(addr) + '">' + esc(addr) + '</div></td>' +
        '<td>' + MH.delayTagHtml(it.name, dly) + '</td>' +
        '<td class="sm">' + (typeof spd === 'string' && spd.indexOf('<') === 0 ? spd : '<span class="mono">' + esc(spd) + '</span>') + '</td>' +
        '<td>' + exHtml + '</td>' +
        '<td><button type="button" class="btn btn-del-red mini-btn fav-rm-btn" data-n="' + esc(it.name) + '">移除</button></td>' +
      '</tr>';
    }).join('');
    body.innerHTML = html || '<tr><td colspan="5" style="text-align:center;padding:28px;color:var(--muted)">' + (allFavs.length ? '没有匹配搜索条件的收藏节点' : '收藏夹还是空的，回到代理池点击节点左侧的 ☆ 即可加入收藏') + '</td></tr>';

    Array.prototype.forEach.call(body.querySelectorAll('.fav-rm-btn'), function (btn) {
      btn.onclick = function () {
        toggleFavorite(btn.getAttribute('data-n'));
        renderFavModalBody();
        renderPoolTable();
      };
    });
  }

  function openFavoritesModal() {
    loadPool().then(function () {
      MH.openHostModal('favListModal', '收藏节点管理', true);
      if ($('favModalSearch')) $('favModalSearch').oninput = renderFavModalBody;
      if ($('favModalSortBy')) $('favModalSortBy').onchange = renderFavModalBody;

      if ($('btnFavModalDelay')) $('btnFavModalDelay').onclick = function () {
        var names = Object.keys(state.favoritesMap || {}).filter(function (k) { return state.favoritesMap[k]; });
        if (!names.length) { MH.toast('还没有收藏节点', 'warn'); return; }
        var btn = $('btnFavModalDelay');
        MH.setBtnLoading(btn, true, '测延迟中');
        MH.api('api/pool/delay', { names: names }).then(function (r) {
          Object.keys(r.delays || {}).forEach(function (k) { state.delayCache[k] = r.delays[k]; });
          if ($('favModalSortBy')) $('favModalSortBy').value = 'delay';
          renderFavModalBody();
          renderPoolTable();
          MH.toast('收藏节点测延迟完成，已按延迟升序排列', 'ok');
        }).catch(function (e) { MH.toast('测速失败：' + e.message, 'err'); }).finally(function () {
          MH.setBtnLoading(btn, false);
        });
      };

      if ($('btnFavModalBench')) $('btnFavModalBench').onclick = function () {
        var names = Object.keys(state.favoritesMap || {}).filter(function (k) { return state.favoritesMap[k]; });
        if (!names.length) { MH.toast('还没有收藏节点', 'warn'); return; }
        var btn = $('btnFavModalBench');
        MH.setBtnLoading(btn, true, '测带宽中');
        runNodesBenchmark(names, function () {
          renderFavModalBody();
          renderPoolTable();
          MH.setBtnLoading(btn, false);
          MH.toast('收藏节点测带宽完成', 'ok');
        });
      };

      if ($('btnFavModalExit')) $('btnFavModalExit').onclick = function () {
        var names = Object.keys(state.favoritesMap || {}).filter(function (k) { return state.favoritesMap[k]; });
        if (!names.length) { MH.toast('还没有收藏节点', 'warn'); return; }
        var btn = $('btnFavModalExit');
        MH.setBtnLoading(btn, true, '探测落地中');
        runNodesExitProbe(names, function () {
          renderFavModalBody();
        }, function () {
          renderFavModalBody();
          renderPoolTable();
          MH.setBtnLoading(btn, false);
          MH.toast('收藏节点落地探测完成', 'ok');
        });
      };

      if ($('btnFavModalClear')) $('btnFavModalClear').onclick = function () {
        MH.askConfirm({
          title: '清空收藏夹',
          message: '确定移除全部收藏节点吗？（仅取消星标收藏，不会删除节点本身）',
          okText: '清空收藏',
          danger: true,
          onConfirm: function () {
            state.favoritesMap = {};
            scheduleFavSync();
            renderFavModalBody();
            renderPoolFilter();
            renderPoolTable();
          }
        });
      };

      renderFavModalBody();
    });
  }

  function loadPool() {
    var favSnapshotAtStart = Date.now();
    return Promise.all([MH.api('api/pool'), MH.api('api/providers'), MH.hydrateProbeCaches()]).then(function (res) {
      state.poolItems = res[0].items || [];
      // Merge favorites safely: never overwrite fresher local clicks with an older in-flight response
      var serverFavs = {};
      (res[0].favorites || []).forEach(function (n) { serverFavs[n] = true; });
      if (Date.now() < favDirtyUntil || (favSnapshotAtStart < favDirtyUntil)) {
        // Local edits happened recently -> keep local favoritesMap and push to server to converge
        syncFavoritesToServer().catch(function () {});
      } else if (!_hasLocalFavSnapshot) {
        state.favoritesMap = serverFavs;
        _hasLocalFavSnapshot = true;
        persistFavoritesLocal();
      } else {
        // Both have snapshot: union-preserving for items user starred locally, but respect server removals once synced.
        // Simple rule: if localStorage exists and matches last sync, use serverFavs; otherwise local wins and syncs up.
        state.favoritesMap = serverFavs;
      }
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
        MH.setBtnLoading(btn, true, '拉取中');
        MH.api('api/providers/update', { id: s.id }).then(function () {
          MH.toast('正在后台拉取并解析「' + s.name + '」…', 'ok');
          setTimeout(function () { loadPool(); }, 3500);
        }).catch(function (e) { MH.toast(e.message, 'err'); MH.setBtnLoading(btn, false); });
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
    var sortMode = ($('manualListSortBy') && $('manualListSortBy').value) || 'default';
    var manualList = state.poolItems.filter(function (it) { return it.source_type === 'manual'; });
    manualList = MH.sortItemsByMode(manualList, sortMode, function (it) { return it.name; }, function (it) { return getDelayFor(it.name); });
    manualList.forEach(function (it) {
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
          MH.setBtnLoading(bSave, true, '保存中');
          MH.api('api/core-settings', { sub_update_mode: mode, sub_update_group: grp }).then(function () {
            MH.toast('订阅更新通道已保存（' + (mode === 'direct' ? '仅直连' : mode === 'proxy' ? '仅代理：' + grp : '自动：直连失败走 ' + grp) + '）', 'ok');
          }).catch(function (e) { MH.toast('保存失败：' + e.message, 'err'); }).finally(function () {
            MH.setBtnLoading(bSave, false);
          });
        };
      }
      loadPool().then(loadSubUpdateSettingsUI);
    };

    $('btnOpenManualList').onclick = function () {
      MH.openHostModal('manualListModal', '手动节点管理（全协议）', true);
      var b = $('btnAddManualFromList');
      if (b) b.onclick = function () { openManualModal(null); };
      if ($('manualListSortBy')) $('manualListSortBy').onchange = renderManualTable;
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
      MH.setBtnLoading(btn, true, '测速中');
      MH.api('api/pool/delay', { names: names }).then(function (r) {
        Object.keys(r.delays || {}).forEach(function (k) { state.delayCache[k] = r.delays[k]; });
        // Mark non-returned tested nodes as timeout (0) so sorting puts them at bottom consistently.
        names.forEach(function (n) { if (state.delayCache[n] === undefined) state.delayCache[n] = 0; });
        var sSel = $('poolSortBy');
        if (sSel) sSel.value = 'delay';
        MH.toast('已完成 ' + names.length + ' 个节点限并发测速，已按延迟从低到高自动排序', 'ok');
        renderPoolTable();
      }).catch(function (e) { MH.toast('测速失败：' + e.message, 'err'); }).finally(function () {
        MH.setBtnLoading(btn, false);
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
        var added = 0, totalSel = 0;
        state.favoritesMap = state.favoritesMap || {};
        Object.keys(poolChecked).forEach(function (k) {
          if (poolChecked[k]) {
            totalSel++;
            if (!state.favoritesMap[k]) { state.favoritesMap[k] = true; added++; }
          }
        });
        if (!totalSel) { MH.toast('请先勾选要收藏的节点', 'warn'); return; }
        saveFavoritesNow().catch(function (e) { MH.toast('收藏同步失败：' + e.message, 'err'); });
        poolChecked = {};
        renderPoolFilter();
        renderPoolTable();
        MH.toast('已将 ' + totalSel + ' 个勾选节点加入收藏 ★（新增 ' + added + ' 个）', 'ok');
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
    if ($('btnPoolSelectAll')) $('btnPoolSelectAll').onclick = function () {
      getFilteredPoolItems().forEach(function (it) { poolChecked[it.name] = true; });
      renderPoolTable();
    };
    if ($('btnPoolInvertSel')) $('btnPoolInvertSel').onclick = function () {
      getFilteredPoolItems().forEach(function (it) { poolChecked[it.name] = !poolChecked[it.name]; });
      renderPoolTable();
    };
    if ($('btnOpenFavList')) $('btnOpenFavList').onclick = openFavoritesModal;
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
      MH.setBtnLoading(btn, true, '保存中');
      var reqP = oldName
        ? MH.api('api/pool/manual/upsert', { old_name: oldName, links: links, name: $('manualModalNewName').value.trim() || oldName, groups: checkedGroups, new_group: ng })
        : MH.api('api/pool/manual/add', { links: links, groups: checkedGroups, new_group: ng });

      reqP.then(function (res) {
        MH.closeHostModal('manualModal');
        MH.toast((res && res.message) || (oldName ? '手动节点已更新并热生效' : '手动节点已添加并生效'), 'ok');
        MH.ensureGroupNames().then(loadPool);
        if (MH.refreshOverview) MH.refreshOverview();
      }).catch(function (e) { MH.toast('保存失败：' + e.message, 'err'); }).finally(function () {
        MH.setBtnLoading(btn, false);
      });
    };
  }

  MH.loadPool = loadPool;
  MH.openManualModal = openManualModal;
  MH.openFavoritesModal = openFavoritesModal;
  MH.initNodesTab = initNodesTab;
})();
