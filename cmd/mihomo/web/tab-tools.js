/* Tab Tools: LAN Shared Proxy, Chain Proxies (dialer-proxy), Pool Health Check & Rule Conflict Checker */
(function () {
  'use strict';
  var MH = window.MH;
  var $ = MH.$;
  var d = MH.d;
  var esc = MH.esc;
  var state = MH.state;

  // ---- Build-ID Auto Reload (eliminates stale open iframe after plugin upgrade) ----
  var bootBuildId = '';
  var reloadTriggered = false;
  function checkBuildId() {
    if (reloadTriggered) return;
    MH.api('api/core-settings').then(function (cs) {
      var bid = (cs && cs.build_id) || '';
      if (!bid) return;
      try {
        var prev = sessionStorage.getItem('mh_build_id') || '';
        if (!prev) {
          sessionStorage.setItem('mh_build_id', bid);
          bootBuildId = bid;
          return;
        }
        if (prev !== bid && !reloadTriggered) {
          reloadTriggered = true;
          sessionStorage.setItem('mh_build_id', bid);
          if (MH.closeAllHostModals) MH.closeAllHostModals();
          setTimeout(function () { location.reload(); }, 250);
        }
      } catch (_) {
        if (!bootBuildId) bootBuildId = bid;
        else if (bootBuildId !== bid && !reloadTriggered) { reloadTriggered = true; location.reload(); }
      }
    }).catch(function () {});
  }
  MH.startBuildWatcher = function () {
    checkBuildId();
    setInterval(checkBuildId, 4000);
  };

  // ---- LAN Shared Proxy (Settings tab) ----
  function renderLanProxyState(cs) {
    var sw = $('swLanProxy');
    if (!sw) return;
    sw.checked = !!cs.lan_proxy_enabled;
    $('inpLanProxyPort').value = cs.lan_proxy_port || 7890;
    $('inpLanProxyUser').value = cs.lan_proxy_user || '';
    $('inpLanProxyPass').value = '';
    $('inpLanProxyPass').placeholder = cs.lan_proxy_has_pass ? '已设置密码（留空保持不变）' : '留空则不启用密码认证';
    var url = 'http://' + (cs.lan_ip || '10.10.0.1') + ':' + (cs.lan_proxy_port || 7890);
    $('lanProxyUrlText').textContent = url;
    var statusB = $('lanProxyStatusBadge');
    statusB.className = 'badge ' + (cs.lan_proxy_enabled ? 'green' : 'muted');
    statusB.textContent = cs.lan_proxy_enabled ? '已开启 · 仅监听 ' + (cs.lan_ip || 'LAN IP') : '默认关闭';
    $('lanProxyExamples').textContent =
      'git config --global http.proxy ' + url + '\n' +
      'export HTTP_PROXY=' + url + ' HTTPS_PROXY=' + url;
  }

  function loadLanProxySettings() {
    if (!$('swLanProxy')) return;
    MH.api('api/core-settings').then(renderLanProxyState).catch(function () {});
  }

  function saveLanProxySettings(extra) {
    var port = Number($('inpLanProxyPort').value) || 7890;
    var payload = {
      lan_proxy_enabled: $('swLanProxy').checked,
      lan_proxy_port: port,
      lan_proxy_user: ($('inpLanProxyUser').value || '').trim()
    };
    var pass = ($('inpLanProxyPass').value || '').trim();
    if (pass) payload.lan_proxy_pass = pass;
    if (extra) Object.keys(extra).forEach(function (k) { payload[k] = extra[k]; });
    var btn = $('btnSaveLanProxy');
    btn.disabled = true; btn.textContent = '正在应用…';
    MH.api('api/core-settings', payload).then(function () {
      return MH.api('api/core-settings');
    }).then(function (cs) {
      renderLanProxyState(cs);
      MH.toast(cs.lan_proxy_enabled ? ('局域网共享代理已开启：http://' + cs.lan_ip + ':' + cs.lan_proxy_port) : '局域网共享代理已关闭', 'ok');
    }).catch(function (e) {
      MH.toast('保存失败：' + e.message, 'err');
      loadLanProxySettings();
    }).finally(function () {
      btn.disabled = false; btn.textContent = '保存共享代理设置';
    });
  }

  // ---- Chain Proxies ----
  var chainCache = { chains: [], pool_nodes: [], groups: [] };

  function loadChains() {
    if (!$('chainProxyList')) return Promise.resolve();
    return MH.api('api/chain-proxies').then(function (r) {
      chainCache = {
        chains: r.chains || [],
        pool_nodes: r.pool_nodes || [],
        groups: r.groups || []
      };
      renderChains();
    }).catch(function () {});
  }

  function renderChains() {
    var box = $('chainProxyList');
    if (!box) return;
    var list = chainCache.chains || [];
    var badge = $('chainCountBadge');
    if (badge) badge.textContent = list.length + ' 条';
    if (!list.length) {
      box.innerHTML = '<div class="empty" style="padding:14px 8px">尚未配置链式节点。可将「干净落地节点」套在「高速中转节点/分组」后面使用（例如前置走 台湾-1，落地走 香港-HW）。</div>';
      MH.sync();
      return;
    }
    var html = '';
    list.forEach(function (cs, idx) {
      var gTags = (cs.groups || []).map(function (g) { return '<span class="pool-tag">' + esc(g) + '</span>'; }).join(' ');
      html += '<div class="inset" style="padding:11px 14px;display:flex;align-items:center;justify-content:space-between;flex-wrap:wrap;gap:10px">' +
        '<div style="min-width:0;flex:1 1 260px">' +
          '<div class="row wrap" style="gap:8px">' +
            '<b style="font-size:13.5px">' + esc(cs.name) + '</b>' +
            '<span class="badge ' + (cs.enabled ? 'green' : 'muted') + '">' + (cs.enabled ? '已启用' : '已停用') + '</span>' +
            '<span class="mini-muted">前置中转 → 落地</span>' +
          '</div>' +
          '<div class="mono" style="margin-top:5px;font-size:12.5px;word-break:break-all"><b>' + esc(cs.front) + '</b> <span class="muted">──▶</span> <b>' + esc(cs.landing) + '</b></div>' +
          (gTags ? '<div style="margin-top:5px">' + gTags + '</div>' : '<div class="mini-muted" style="margin-top:4px">未挂载到分组（可手动编辑挂载）</div>') +
        '</div>' +
        '<div class="row-actions">' +
          '<input type="checkbox" class="toggle ch-en" data-i="' + idx + '" ' + (cs.enabled ? 'checked' : '') + ' title="启用/停用">' +
          '<button type="button" class="btn ghost mini-btn ch-edit" data-i="' + idx + '">编辑</button>' +
          '<button type="button" class="btn ghost mini-btn ch-del" data-i="' + idx + '">删除</button>' +
        '</div>' +
      '</div>';
    });
    box.innerHTML = '<div class="stack" style="gap:8px">' + html + '</div>';

    Array.prototype.forEach.call(box.querySelectorAll('.ch-en'), function (cb) {
      cb.onchange = function () {
        var cs = chainCache.chains[Number(cb.getAttribute('data-i'))];
        MH.api('api/chain-proxies/upsert', { id: cs.id, name: cs.name, front: cs.front, landing: cs.landing, groups: cs.groups || [], enabled: cb.checked })
          .then(function () { loadChains(); MH.toast('链式节点状态已更新', 'ok'); })
          .catch(function (e) { MH.toast(e.message, 'err'); loadChains(); });
      };
    });
    Array.prototype.forEach.call(box.querySelectorAll('.ch-edit'), function (b) {
      b.onclick = function () { openChainModal(Number(b.getAttribute('data-i'))); };
    });
    Array.prototype.forEach.call(box.querySelectorAll('.ch-del'), function (b) {
      b.onclick = function () {
        var cs = chainCache.chains[Number(b.getAttribute('data-i'))];
        MH.askConfirm({
          title: '删除链式节点',
          message: '确定删除链式虚拟节点「' + cs.name + '」？原始前置与落地节点不受影响，将同步从所挂载分组中移除。',
          okText: '删除',
          danger: true,
          onConfirm: function () {
            MH.api('api/chain-proxies/delete', { id: cs.id, name: cs.name }).then(function () {
              MH.toast('已删除链式节点', 'ok');
              loadChains();
              if (MH.refreshOverview) MH.refreshOverview();
            }).catch(function (e) { MH.toast(e.message, 'err'); });
          }
        });
      };
    });
    MH.sync();
  }

  function openChainModal(idx) {
    MH.api('api/chain-proxies').then(function (r) {
      chainCache = { chains: r.chains || [], pool_nodes: r.pool_nodes || [], groups: r.groups || [] };
      var isEdit = idx >= 0;
      var cs = isEdit ? chainCache.chains[idx] : null;
      $('chainModalId').value = cs ? (cs.id || '') : '';
      $('chainModalOldName').value = cs ? cs.name : '';
      $('chainModalName').value = cs ? cs.name : '';

      // Order chain candidate nodes naturally by name (shows delay suffix when available); group list first.
      var sortedPool = MH.sortItemsByMode(chainCache.pool_nodes || [], 'name', function (n) { return n; });
      var frontHtml = '<optgroup label="前置中转 · 策略分组">';
      chainCache.groups.forEach(function (g) {
        frontHtml += '<option value="' + esc(g) + '">[策略组] ' + esc(g) + '</option>';
      });
      frontHtml += '</optgroup><optgroup label="前置中转 · 具体节点">';
      sortedPool.forEach(function (n) {
        var d = MH.getDelayFor(n);
        frontHtml += '<option value="' + esc(n) + '">' + esc(n) + ((d && d > 0) ? (' · ' + d + 'ms') : '') + '</option>';
      });
      frontHtml += '</optgroup>';
      $('chainModalFront').innerHTML = frontHtml;
      $('chainModalFront').value = cs ? cs.front : (chainCache.groups.indexOf('AUTO-DELAY') >= 0 ? 'AUTO-DELAY' : (chainCache.groups[0] || 'PROXY'));

      var landHtml = '';
      sortedPool.forEach(function (n) {
        var d = MH.getDelayFor(n);
        landHtml += '<option value="' + esc(n) + '">' + esc(n) + ((d && d > 0) ? (' · ' + d + 'ms') : '') + '</option>';
      });
      $('chainModalLanding').innerHTML = landHtml;
      $('chainModalLanding').value = cs ? cs.landing : (chainCache.pool_nodes[0] || '');

      var selectedG = {};
      (cs ? (cs.groups || []) : ['PROXY']).forEach(function (g) { selectedG[g] = true; });
      var gh = '';
      chainCache.groups.forEach(function (g) {
        gh += '<label><input type="checkbox" class="chm-g" value="' + esc(g) + '" ' + (selectedG[g] ? 'checked' : '') + '><span>' + esc(g) + '</span></label>';
      });
      $('chainModalGroups').innerHTML = gh || '<span class="mini-muted">暂无分组</span>';
      MH.openHostModal('chainModal', isEdit ? ('编辑链式节点：' + cs.name) : '新建链式代理节点', false);
    }).catch(function (e) { MH.toast(e.message, 'err'); });
  }

  // ---- Pool Health Check Modal ----
  var healthPollTimer = null;
  var healthData = { entries: [], tested_all: false };
  var healthFilter = 'flagged';

  function poolCheckedHealth() {
    return healthData.entries || [];
  }

  function dupInfo(entries) {
    var byFp = {};
    entries.forEach(function (it) {
      if (!byFp[it.fp]) byFp[it.fp] = [];
      byFp[it.fp].push(it);
    });
    var keepMap = {}, dupMap = {};
    Object.keys(byFp).forEach(function (fp) {
      var arr = byFp[fp];
      if (arr.length < 2) return;
      // Prefer keeping manual node first, then lowest delay.
      arr.sort(function (a, b) {
        if (a.source_type !== b.source_type) return a.source_type === 'manual' ? -1 : 1;
        var da = a.delay > 0 ? a.delay : 999999, db = b.delay > 0 ? b.delay : 999999;
        return da - db;
      });
      keepMap[arr[0].name] = true;
      for (var i = 1; i < arr.length; i++) dupMap[arr[i].name] = arr[0].name;
    });
    return { keep: keepMap, dup: dupMap };
  }

  function renderHealthModal(r) {
    if (r) {
      healthData.entries = r.entries || [];
      healthData.tested_all = !!r.tested_all;
      $('phSummaryText').textContent = r.message || '点击「开始全池体检」测试延迟并扫描重复节点';
    }
    var btnRun = $('btnRunPoolHealth');
    if (btnRun) { btnRun.disabled = !!r && !!r.running; btnRun.textContent = (r && r.running) ? '正在体检中…' : '开始全池体检（含延迟）'; }

    var all = poolCheckedHealth();
    var di = dupInfo(all);
    var dupNames = Object.keys(di.dup);
    var deadNames = healthData.tested_all ? all.filter(function (it) { return it.tested && it.delay <= 0; }).map(function (it) { return it.name; }) : [];

    $('phStatDup').textContent = dupNames.length + ' 条';
    $('phStatDead').textContent = healthData.tested_all ? (deadNames.length + ' 个') : '未测';
    $('phCleanDups').disabled = dupNames.length === 0;
    $('phCleanDead').disabled = !healthData.tested_all || deadNames.length === 0;

    var shown = all.filter(function (it) {
      if (healthFilter === 'dup') return !!di.dup[it.name];
      if (healthFilter === 'dead') return it.tested && it.delay <= 0;
      if (healthFilter === 'all') return true;
      // flagged: dup OR dead (or all when neither found so user sees pool)
      return !!di.dup[it.name] || (it.tested && it.delay <= 0);
    });
    if (healthFilter === 'flagged' && !shown.length) shown = all.slice(0, 40);
    var hSort = ($('phSortBy') && $('phSortBy').value) || 'default';
    shown = MH.sortItemsByMode(shown, hSort, function (it) { return it.name; }, function (it) {
      return (it.tested && it.delay > 0) ? it.delay : MH.getDelayFor(it.name);
    });

    var html = shown.map(function (it) {
      var isDup = !!di.dup[it.name];
      var badge = isDup
        ? '<span class="badge amber" title="与「' + esc(di.dup[it.name]) + '」协议/地址/账号相同">重复（建议留「' + esc(di.dup[it.name]) + '」）</span>'
        : (di.keep[it.name] && dupNames.length ? '<span class="badge green">保留主项</span>' : '');
      var dly = !it.tested ? '<span class="badge muted">未测延迟</span>'
        : (it.delay > 0 ? MH.delayTagHtml(it.name, it.delay) : '<span class="badge red">超时</span>');
      var srcLbl = it.source_type === 'manual' ? '<span class="badge blue">手动</span>' : '<span class="src-pill">' + esc(it.source_name || '订阅') + '</span>';
      return '<tr>' +
        '<td><input type="checkbox" class="ph-pick" value="' + esc(it.name) + '" style="width:15px;height:15px"></td>' +
        '<td><div class="cell-clip" style="max-width:260px"><b>' + esc(it.name) + '</b> ' + badge + '</div><div class="mini-muted mono">' + esc(it.server + ':' + it.port) + '</div></td>' +
        '<td class="col-nowrap">' + srcLbl + '</td>' +
        '<td class="col-nowrap">' + dly + '</td>' +
        '<td class="sm muted">' + esc((it.groups || []).join('、') || '未加分组') + '</td>' +
      '</tr>';
    }).join('');
    $('phTableBody').innerHTML = html || '<tr><td colspan="5" class="empty" style="padding:22px">没有需要清理的问题节点（或列表为空）</td></tr>';

    Array.prototype.forEach.call(d.querySelectorAll('#phFilterTabs button'), function (b) {
      b.setAttribute('aria-pressed', b.getAttribute('data-phf') === healthFilter ? 'true' : 'false');
    });
    MH.sync();

    if (r && r.running) {
      if (healthPollTimer) clearTimeout(healthPollTimer);
      healthPollTimer = setTimeout(pollHealth, 1500);
    }
  }

  function pollHealth() {
    return MH.api('api/pool/health').then(function (r) { renderHealthModal(r); }).catch(function () {});
  }

  function openPoolHealthModal() {
    healthFilter = 'flagged';
    MH.openHostModal('poolHealthModal', '节点体检 · 查重与失效线路清理', true);
    pollHealth().then(function () {
      MH.api('api/pool/health').then(function (r) {
        if (!r.at && !r.running) startHealthRun(true);
        else if (r.running) pollHealth();
      }).catch(function () {});
    });
  }

  function startHealthRun(testDelays) {
    MH.api('api/pool/health/run', { test_delays: testDelays !== false }).then(function () {
      pollHealth();
    }).catch(function (e) { MH.toast('体检启动失败：' + e.message, 'err'); });
  }

  function runHealthClean(names, actionLabel) {
    if (!names.length) { MH.toast('没有可清理的目标节点', 'warn'); return; }
    var delManual = !!($('phDeleteManual') && $('phDeleteManual').checked);
    var manualInSel = names.filter(function (n) {
      var found = healthData.entries.filter(function (e) { return e.name === n; })[0];
      return found && found.source_type === 'manual';
    }).length;
    MH.askConfirm({
      title: actionLabel || '清理节点',
      message: '即将处理选中的 ' + names.length + ' 条线路：\n' +
        '• 订阅节点：从当前已加入的代理分组中移出（保留订阅源本身，后续刷新订阅以服务商最新线路为准）。\n' +
        '• 手动节点（本次包含 ' + manualInSel + ' 个）：' + (delManual ? '已从「手动节点」中彻底删除。' : '仅从分组移出（勾选下方选项可连根删除手动节点）。') + '\n确定继续？',
      okText: '确认清理',
      danger: true,
      onConfirm: function () {
        MH.api('api/pool/health/clean', { names: names, delete_manual: delManual }).then(function (res) {
          MH.toast((res && res.message) || '清理完成', 'ok');
          healthData.tested_all = false;
          pollHealth();
          MH.loadPool && MH.loadPool();
          MH.ensureGroupNames && MH.ensureGroupNames();
          MH.refreshOverview && MH.refreshOverview();
        }).catch(function (e) { MH.toast('清理失败：' + e.message, 'err'); });
      }
    });
  }

  // ---- Rule Conflict Checker ----
  function renderRuleConflicts(rep) {
    var summary = $('ruleConflictSummary');
    var listBox = $('ruleConflictList');
    if (!summary || !listBox) return;
    if (rep.mode_note) {
      summary.innerHTML = '<span class="badge amber">模式提示</span> <span class="sm muted">' + esc(rep.mode_note) + '</span>';
    } else {
      var allOk = (rep.shadowed + rep.conflict + rep.overlap) === 0;
      summary.innerHTML =
        (allOk ? '<span class="badge green">未发现规则遮蔽或冲突</span>' :
          ('<span class="badge red">被高优规则遮蔽 ' + rep.shadowed + '</span> ' +
           '<span class="badge amber">部分重叠冲突 ' + rep.conflict + '</span> ' +
           '<span class="badge muted">同向冗余 ' + rep.overlap + '</span>'));
    }
    var items = rep.items || [];
    if (!items.length) {
      listBox.style.display = 'none';
      listBox.innerHTML = '';
      return;
    }
    listBox.style.display = '';
    listBox.innerHTML = items.map(function (it) {
      var b = it.level === 'shadowed' ? '<span class="badge red">永不生效</span>'
        : (it.level === 'conflict' ? '<span class="badge amber">部分冲突</span>' : '<span class="badge muted">同向冗余</span>');
      return '<div class="inset" style="padding:8px 11px;margin-bottom:6px;font-size:12px;line-height:1.5">' + b + ' <span>' + esc(it.message) + '</span></div>';
    }).join('');
    MH.sync();
  }

  function refreshRuleConflicts() {
    if (!$('ruleConflictSummary')) return;
    MH.api('api/rules/conflicts').then(renderRuleConflicts).catch(function () {});
  }

  function initToolsTab() {
    // LAN proxy
    if ($('btnSaveLanProxy')) $('btnSaveLanProxy').onclick = function () { saveLanProxySettings(); };
    if ($('swLanProxy')) $('swLanProxy').onchange = function () { saveLanProxySettings(); };
    if ($('btnClearLanAuth')) $('btnClearLanAuth').onclick = function () {
      saveLanProxySettings({ clear_lan_proxy_auth: true, lan_proxy_user: '' });
    };
    if ($('btnCopyLanUrl')) $('btnCopyLanUrl').onclick = function () {
      var t = $('lanProxyUrlText').textContent || '';
      if (navigator.clipboard && navigator.clipboard.writeText) {
        navigator.clipboard.writeText(t).then(function () { MH.toast('已复制代理地址 ' + t, 'ok'); });
      } else {
        MH.toast('代理地址：' + t, 'ok');
      }
    };

    // Chain proxies
    if ($('btnNewChain')) $('btnNewChain').onclick = function () { openChainModal(-1); };
    if ($('btnRefreshChains')) $('btnRefreshChains').onclick = function () { loadChains().then(function () { MH.toast('已刷新链式节点列表', 'ok'); }); };
    if ($('btnConfirmChainModal')) {
      $('btnConfirmChainModal').onclick = function () {
        var name = $('chainModalName').value.trim();
        var front = $('chainModalFront').value;
        var landing = $('chainModalLanding').value;
        if (!name || !front || !landing) { MH.toast('请完整填写链式名称、前置中转与落地节点', 'err'); return; }
        var gs = [];
        Array.prototype.forEach.call(d.querySelectorAll('#chainModalGroups .chm-g:checked'), function (cb) { gs.push(cb.value); });
        var btn = $('btnConfirmChainModal');
        btn.disabled = true; btn.textContent = '保存中…';
        MH.api('api/chain-proxies/upsert', {
          id: $('chainModalId').value || '',
          name: name, front: front, landing: landing, groups: gs, enabled: true
        }).then(function () {
          MH.closeHostModal('chainModal');
          MH.toast('链式节点「' + name + '」已生效', 'ok');
          loadChains();
          if (state.currentTab === 'proxy' && MH.loadGroups) MH.loadGroups(false);
          if (MH.refreshOverview) MH.refreshOverview();
        }).catch(function (e) { MH.toast('保存失败：' + e.message, 'err'); })
          .finally(function () { btn.disabled = false; btn.textContent = '保存链式节点'; });
      };
    }

    // Pool health modal buttons
    if ($('btnPoolHealth')) $('btnPoolHealth').onclick = openPoolHealthModal;
    if ($('phSortBy')) $('phSortBy').onchange = function () { renderHealthModal(); };
    if ($('btnRunPoolHealth')) $('btnRunPoolHealth').onclick = function () { startHealthRun(true); };
    if ($('phCleanDups')) $('phCleanDups').onclick = function () {
      var di = dupInfo(healthData.entries || []);
      runHealthClean(Object.keys(di.dup), '一键移除重复节点');
    };
    if ($('phCleanDead')) $('phCleanDead').onclick = function () {
      var dead = (healthData.entries || []).filter(function (it) { return it.tested && it.delay <= 0; }).map(function (it) { return it.name; });
      runHealthClean(dead, '一键清理超时节点');
    };
    if ($('phCleanSelected')) $('phCleanSelected').onclick = function () {
      var names = [];
      Array.prototype.forEach.call(d.querySelectorAll('#phTableBody .ph-pick:checked'), function (cb) { names.push(cb.value); });
      runHealthClean(names, '清理勾选节点');
    };
    Array.prototype.forEach.call(d.querySelectorAll('#phFilterTabs button'), function (b) {
      b.onclick = function () { healthFilter = b.getAttribute('data-phf'); renderHealthModal(); };
    });

    // Rule conflict checker
    if ($('btnRuleConflicts')) {
      $('btnRuleConflicts').onclick = function () {
        var box = $('ruleConflictBox');
        if (box.style.display === 'none') {
          box.style.display = '';
          refreshRuleConflicts();
        } else {
          box.style.display = 'none';
        }
      };
    }
  }

  MH.initToolsTab = initToolsTab;
  MH.loadLanProxySettings = loadLanProxySettings;
  MH.loadChains = loadChains;
  MH.refreshRuleConflicts = refreshRuleConflicts;
})();
