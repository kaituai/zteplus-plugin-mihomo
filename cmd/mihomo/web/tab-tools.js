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
    MH.api('api/build-id').then(function (data) {
      var bid = (data && data.build_id) || '';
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

  function copyTextSafe(text, okMsg) {
    if (navigator.clipboard && navigator.clipboard.writeText) {
      navigator.clipboard.writeText(text).then(function () { MH.toast(okMsg || '已复制到剪贴板', 'ok'); }).catch(function () { fallbackCopy(text, okMsg); });
    } else {
      fallbackCopy(text, okMsg);
    }
  }
  function fallbackCopy(text, okMsg) {
    try {
      var ta = document.createElement('textarea');
      ta.value = text;
      ta.style.position = 'fixed'; ta.style.opacity = '0';
      document.body.appendChild(ta); ta.select();
      document.execCommand('copy');
      document.body.removeChild(ta);
      MH.toast(okMsg || '已复制到剪贴板', 'ok');
    } catch (_) { MH.toast('复制失败，请手动复制：' + text, 'warn'); }
  }

  // ---- LAN Shared Proxy (Settings tab) ----
  var lastLanBaseUrl = 'http://10.10.0.1:7890';

  function renderLanProxyState(cs) {
    var sw = $('swLanProxy');
    if (!sw) return;
    var ip = cs.lan_ip || '10.10.0.1';
    var port = cs.lan_proxy_port || 7890;
    var url = 'http://' + ip + ':' + port;
    var surl = 'socks5://' + ip + ':' + port;
    lastLanBaseUrl = url;
    sw.checked = !!cs.lan_proxy_enabled;
    if ($('lanProxySwitchLabel')) $('lanProxySwitchLabel').textContent = cs.lan_proxy_enabled ? '已开启' : '开启共享';
    if ($('inpLanProxyPort')) $('inpLanProxyPort').value = port;
    if ($('inpLanProxyUser')) $('inpLanProxyUser').value = cs.lan_proxy_user || '';
    if ($('inpLanProxyPass')) {
      $('inpLanProxyPass').value = '';
      $('inpLanProxyPass').placeholder = cs.lan_proxy_has_pass ? '已设置密码（留空保持不变）' : '留空则不启用密码认证';
    }
    if ($('lanProxyUrlText')) $('lanProxyUrlText').textContent = url;
    if ($('lanProxySocksText')) $('lanProxySocksText').textContent = surl;
    var statusB = $('lanProxyStatusBadge');
    if (statusB) {
      statusB.className = 'badge ' + (cs.lan_proxy_enabled ? 'green' : 'muted');
      statusB.textContent = cs.lan_proxy_enabled ? '已开启 · 仅内网可达' : '当前已关闭';
    }
    if ($('lanProxyExamples')) {
      var authPart = (cs.lan_proxy_user && cs.lan_proxy_has_pass) ? (cs.lan_proxy_user + ':***@') : '';
      var authUrl = 'http://' + authPart + ip + ':' + port;
      $('lanProxyExamples').textContent =
        'export HTTP_PROXY=' + authUrl + '\n' +
        'export HTTPS_PROXY=' + authUrl + '\n' +
        'git config --global http.proxy ' + authUrl;
    }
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
    MH.setBtnLoading(btn, true, '保存应用中');
    MH.api('api/core-settings', payload).then(function () {
      return MH.api('api/core-settings');
    }).then(function (cs) {
      renderLanProxyState(cs);
      MH.toast(cs.lan_proxy_enabled ? ('局域网共享代理已开启：http://' + cs.lan_ip + ':' + cs.lan_proxy_port) : '局域网共享代理已关闭', 'ok');
    }).catch(function (e) {
      MH.toast('保存失败：' + e.message, 'err');
      loadLanProxySettings();
    }).finally(function () {
      MH.setBtnLoading(btn, false);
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
    if ($('chainCountBadge')) $('chainCountBadge').textContent = list.length + ' 条';

    if (!list.length) {
      box.innerHTML = '<div class="card chain-empty-card">' +
        '<div class="chain-empty-icon">⇄</div>' +
        '<div class="chain-empty-title">还没有配置链式代理</div>' +
        '<p class="chain-empty-desc">组合「前置中转」与「落地节点」，让流量先经中转接力，再从目标落地节点出口。</p>' +
        '<button type="button" class="btn primary chain-empty-action" id="btnEmptyNewChain">+ 新建链式代理</button>' +
        '</div>';
      var emptyBtn = $('btnEmptyNewChain');
      if (emptyBtn) emptyBtn.onclick = function () { openChainModal(-1); };
      MH.sync();
      return;
    }

    var html = list.map(function (cs, idx) {
      var gTags = '';
      (cs.groups || []).forEach(function (g) { gTags += '<span class="pool-tag pool-group-tag">' + esc(g) + '</span>'; });
      return '<div class="card chain-item-card' + (cs.enabled ? '' : ' off') + '">' +
        '<div class="chain-card-head">' +
          '<div class="chain-card-title-wrap">' +
            '<span class="chain-card-name" title="' + esc(cs.name) + '">' + esc(cs.name) + '</span>' +
            '<span class="badge ' + (cs.enabled ? 'green' : 'muted') + '">' + (cs.enabled ? '已启用' : '已停用') + '</span>' +
          '</div>' +
          '<input type="checkbox" class="toggle ch-en" data-i="' + idx + '" ' + (cs.enabled ? 'checked' : '') + ' title="启用/停用此链式节点">' +
        '</div>' +

        '<div class="chain-path-visual">' +
          '<div class="chain-node-chip front" title="前置中转：' + esc(cs.front) + '">' +
            '<small>前置中转</small><b>' + esc(cs.front) + '</b>' +
          '</div>' +
          '<div class="chain-arrow-svg">' + MH.chevronSVG + '</div>' +
          '<div class="chain-node-chip land" title="落地节点：' + esc(cs.landing) + '">' +
            '<small>落地出口</small><b>' + esc(cs.landing) + '</b>' +
          '</div>' +
        '</div>' +

        '<div class="chain-groups-row">' +
          '<span class="mini-muted">已挂载分组：</span>' +
          '<div class="pool-group-wrap">' + (gTags || '<span class="muted sm">未挂载（可编辑选择分组）</span>') + '</div>' +
        '</div>' +

        '<div class="chain-card-actions">' +
          '<button type="button" class="btn mini-btn btn-edit-blue ch-edit" data-i="' + idx + '">编辑</button>' +
          '<button type="button" class="btn mini-btn btn-del-red ch-del" data-i="' + idx + '">删除</button>' +
        '</div>' +
      '</div>';
    }).join('');
    // Use a right-pointing arrow instead of downward chevron in chain-path-visual: replace chevron path with horizontal arrow
    html = html.split(MH.chevronSVG).join('<svg viewBox="0 0 24 24" width="20" height="20" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"><path d="M5 12h14M13 6l6 6-6 6"/></svg>');
    box.innerHTML = html || '<div class="card"><div class="empty">暂无链式节点</div></div>';

    Array.prototype.forEach.call(box.querySelectorAll('.ch-en'), function (cb) {
      cb.onchange = function () {
        var cs = chainCache.chains[Number(cb.getAttribute('data-i'))];
        MH.api('api/chain-proxies/upsert', { id: cs.id, name: cs.name, front: cs.front, landing: cs.landing, groups: cs.groups || [], enabled: cb.checked })
          .then(function () { loadChains(); MH.toast('链式节点「' + cs.name + '」已' + (cb.checked ? '启用' : '停用'), 'ok'); })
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
          title: '删除链式代理',
          message: '确定删除链式虚拟节点「' + cs.name + '」？前置与落地节点本身不受影响，将同步从挂载的分组中移除。',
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

  var lastHealthAt = '-';

  function renderHealthModal(r, showIntro) {
    if (r) {
      healthData.entries = r.entries || [];
      healthData.tested_all = !!r.tested_all;
      if (r.at_ms) lastHealthAt = MH.fmtLocalDateTime(r.at_ms);
      else if (r.at) lastHealthAt = r.at;
      if ($('phSummaryText')) $('phSummaryText').textContent = r.running ? (r.message || '正在体检中…') : (r.message || '');
    }
    var isRunning = !!(r && r.running);

    // Intro vs Report panels: show intro when user just opened modal and explicitly requested intro OR no prior report & not running.
    var hasReport = (healthData.entries && healthData.entries.length > 0) && (healthData.tested_all || healthFilter !== 'flagged');
    if (showIntro || (!healthData.tested_all && !isRunning && !healthData._startedSession)) {
      if ($('phIntroPanel')) $('phIntroPanel').style.display = '';
      if ($('phReportPanel')) $('phReportPanel').style.display = 'none';
      var btnRun = $('btnRunPoolHealth');
      if (btnRun) {
        if (isRunning) MH.setBtnLoading(btnRun, true, '正在体检中');
        else MH.setBtnLoading(btnRun, false);
      }
      MH.sync();
      return;
    }

    if ($('phIntroPanel')) $('phIntroPanel').style.display = 'none';
    if ($('phReportPanel')) $('phReportPanel').style.display = '';

    var all = poolCheckedHealth();
    var di = dupInfo(all);
    var dupNames = Object.keys(di.dup);
    var deadNames = healthData.tested_all ? all.filter(function (it) { return it.tested && it.delay <= 0; }).map(function (it) { return it.name; }) : [];

    // Stats: total, dup count, dead count, median delay
    if ($('phStatTotal')) $('phStatTotal').textContent = String(all.length);
    if ($('phStatDup')) $('phStatDup').textContent = String(dupNames.length);
    if ($('phStatDead')) $('phStatDead').textContent = healthData.tested_all ? String(deadNames.length) : '未测';
    var okDelays = all.filter(function (it) { return it.tested && it.delay > 0; }).map(function (it) { return it.delay; }).sort(function (a, b) { return a - b; });
    var median = '-';
    if (okDelays.length) {
      var mid = Math.floor(okDelays.length / 2);
      median = (okDelays.length % 2 ? okDelays[mid] : Math.round((okDelays[mid - 1] + okDelays[mid]) / 2)) + 'ms';
    }
    if ($('phStatMedian')) $('phStatMedian').textContent = median;
    if ($('phAtBadge')) $('phAtBadge').textContent = (isRunning ? '正在体检中 · ' : '体检时间：') + (lastHealthAt || '-');

    var btnRe = $('btnRunPoolHealthAgain');
    if (btnRe) {
      if (isRunning) MH.setBtnLoading(btnRe, true, '体检中');
      else MH.setBtnLoading(btnRe, false);
    }

    if ($('phCleanDups')) $('phCleanDups').disabled = isRunning || dupNames.length === 0;
    if ($('phCleanDead')) $('phCleanDead').disabled = isRunning || !healthData.tested_all || deadNames.length === 0;

    var shown = all.filter(function (it) {
      if (healthFilter === 'dup') return !!di.dup[it.name];
      if (healthFilter === 'dead') return it.tested && it.delay <= 0;
      if (healthFilter === 'all') return true;
      return !!di.dup[it.name] || (it.tested && it.delay <= 0);
    });
    if (false) {
      // Show top healthy ones as preview? Better show clean empty box! User asked clean report.
    }

    var hSort = ($('phSortBy') && $('phSortBy').value) || 'default';
    shown = MH.sortItemsByMode(shown, hSort, function (it) { return it.name; }, function (it) {
      return (it.tested && it.delay > 0) ? it.delay : MH.getDelayFor(it.name);
    });

    // Keep preview limited to 150 rows for snappy DOM rendering (full list exported in downloaded report)
    var renderList = shown.slice(0, 150);
    var html = renderList.map(function (it) {
      var isDup = !!di.dup[it.name];
      var badge = isDup
        ? '<span class="badge amber" title="与「' + esc(di.dup[it.name]) + '」相同">重复</span>'
        : '';
      var dly = !it.tested ? '<span class="badge muted">未测</span>'
        : (it.delay > 0 ? MH.delayTagHtml(it.name, it.delay) : '<span class="badge red">超时</span>');
      var srcLbl = it.source_type === 'manual' ? '<span class="badge blue">手动</span>' : '<span class="src-pill">' + esc(it.source_name || '订阅') + '</span>';
      var gTxt = (it.groups || []).join('、') || '未加分组';
      return '<tr>' +
        '<td><input type="checkbox" class="ph-pick" value="' + esc(it.name) + '" style="width:15px;height:15px"></td>' +
        '<td><div class="cell-clip ell-cell" style="font-weight:600" title="' + esc(it.name) + (isDup ? ('（与 ' + esc(di.dup[it.name]) + ' 重复）') : '') + '">' + esc(it.name) + '</div><div class="mini-muted mono ell-cell" title="' + esc(it.server + ':' + it.port) + '">' + esc(it.server + ':' + it.port) + ' ' + (isDup ? '· 重复' : '') + '</div></td>' +
        '<td>' + srcLbl + '</td>' +
        '<td>' + dly + '</td>' +
        '<td><div class="ell-cell sm muted" title="' + esc(gTxt) + '">' + esc(gTxt) + '</div></td>' +
      '</tr>';
    }).join('');

    $('phTableBody').innerHTML = html;
    if ($('phEmptyBox')) {
      $('phEmptyBox').style.display = shown.length ? 'none' : '';
      $('phEmptyBox').textContent = (healthFilter === 'flagged' && healthData.tested_all && !dupNames.length && !deadNames.length)
        ? '✓ 体检结果良好：未发现重复冗余节点或超时失效节点！可切换上方「全部线路」查看所有节点。'
        : '当前筛选条件下没有匹配线路。';
    }
    if ($('phTableWrap')) $('phTableWrap').style.display = shown.length ? '' : 'none';

    var dlgRoot = ($('phTableBody') && $('phTableBody').closest('dialog')) || d;
    Array.prototype.forEach.call(dlgRoot.querySelectorAll('#phFilterTabs button'), function (b) {
      b.setAttribute('aria-pressed', b.getAttribute('data-phf') === healthFilter ? 'true' : 'false');
    });
    MH.sync();

    if (isRunning) {
      if (healthPollTimer) clearTimeout(healthPollTimer);
      healthPollTimer = setTimeout(pollHealth, 1500);
    }
  }

  function downloadHealthReport() {
    var all = poolCheckedHealth();
    if (!all.length) { MH.toast('当前还没有体检数据可下载，请先点击开始体检', 'warn'); return; }
    var di = dupInfo(all);
    var dupNames = Object.keys(di.dup);
    var deadList = healthData.tested_all ? all.filter(function (it) { return it.tested && it.delay <= 0; }) : [];
    var okDelays = all.filter(function (it) { return it.tested && it.delay > 0; }).map(function (it) { return it.delay; }).sort(function (a, b) { return a - b; });
    var avg = okDelays.length ? Math.round(okDelays.reduce(function (a, b) { return a + b; }, 0) / okDelays.length) : 0;
    var minD = okDelays.length ? okDelays[0] : 0;
    var maxD = okDelays.length ? okDelays[okDelays.length - 1] : 0;

    var md = '# mihomo 代理节点体检报告\n\n';
    md += '- 生成时间：' + MH.fmtLocalDateTime(Date.now()) + '\n';
    md += '- 体检完成时间：' + (lastHealthAt || '-') + '\n';
    md += '- 线路总数：' + all.length + ' 条\n';
    md += '- 测通可用：' + (healthData.tested_all ? okDelays.length : '未测试') + ' 条\n';
    md += '- 重复冗余：' + dupNames.length + ' 条\n';
    md += '- 超时失效：' + (healthData.tested_all ? deadList.length : '未测试') + ' 个\n';
    if (okDelays.length) {
      md += '- 延迟统计：最低 ' + minD + ' ms · 平均 ' + avg + ' ms · 最高 ' + maxD + ' ms\n';
    }
    md += '\n## 一、重复冗余节点清单\n\n';
    if (dupNames.length) {
      md += '| 重复节点 | 建议保留的同名线路 | 来源 |\n|---|---|---|\n';
      all.forEach(function (it) {
        if (di.dup[it.name]) md += '| ' + it.name + ' | ' + di.dup[it.name] + ' | ' + (it.source_name || it.source_type) + ' |\n';
      });
    } else {
      md += '无重复冗余节点。\n';
    }
    md += '\n## 二、超时失效节点清单\n\n';
    if (healthData.tested_all && deadList.length) {
      md += '| 节点名称 | 地址 | 来源 | 已加入分组 |\n|---|---|---|---|\n';
      deadList.forEach(function (it) {
        md += '| ' + it.name + ' | ' + it.server + ':' + it.port + ' | ' + (it.source_name || it.source_type) + ' | ' + ((it.groups || []).join('、') || '-') + ' |\n';
      });
    } else {
      md += healthData.tested_all ? '无超时失效节点。' : '本次未执行延迟测试。';
    }
    md += '\n## 三、全部节点延迟明细\n\n';
    md += '| 节点名称 | 类型 | 延迟 (ms) | 来源 | 已加入分组 |\n|---|---|---|---|---|\n';
    MH.sortItemsByMode(all, 'delay', function (it) { return it.name; }, function (it) { return it.delay; }).forEach(function (it) {
      md += '| ' + it.name + ' | ' + it.type + ' | ' + (it.tested ? (it.delay > 0 ? it.delay : '超时') : '未测') + ' | ' + (it.source_name || it.source_type) + ' | ' + ((it.groups || []).join('、') || '-') + ' |\n';
    });

    var blob = new Blob([md], { type: 'text/markdown;charset=utf-8' });
    var a = document.createElement('a');
    a.href = URL.createObjectURL(blob);
    a.download = 'mihomo-node-health-report-' + new Date().toISOString().slice(0, 10) + '.md';
    document.body.appendChild(a);
    a.click();
    setTimeout(function () { URL.revokeObjectURL(a.href); if (a.parentNode) a.parentNode.removeChild(a); }, 1000);
    MH.toast('体检报告已开始下载', 'ok');
  }

  function pollHealth() {
    return MH.api('api/pool/health').then(function (r) { renderHealthModal(r); }).catch(function () {});
  }

  function openPoolHealthModal() {
    healthFilter = 'flagged';
    MH.openHostModal('poolHealthModal', '节点体检与诊断报告', true);
    // Load cached result silently: if a completed report already exists show it, otherwise show clean intro card.
    MH.api('api/pool/health').then(function (r) {
      if (r && r.running) {
        healthData._startedSession = true;
        renderHealthModal(r);
      } else if (r && r.tested_all && r.entries && r.entries.length) {
        healthData._startedSession = true;
        renderHealthModal(r);
      } else {
        renderHealthModal(r, true);
      }
      // Bind filter tabs inside host dialog via delegated ownerDocument
      if ($('phSortBy')) $('phSortBy').onchange = function () { renderHealthModal(); };
      var dlg = ($('phTableBody') && $('phTableBody').closest('dialog')) || d;
      Array.prototype.forEach.call(dlg.querySelectorAll('#phFilterTabs button'), function (b) {
        b.onclick = function () { healthFilter = b.getAttribute('data-phf'); renderHealthModal(); };
      });
    }).catch(function () { renderHealthModal(null, true); });
  }

  function startHealthRun(testDelays) {
    healthData._startedSession = true;
    healthFilter = 'all';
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
    if ($('btnCopyLanSocks')) $('btnCopyLanSocks').onclick = function () {
      var surl = $('lanProxySocksText') ? $('lanProxySocksText').textContent : lastLanBaseUrl.replace('http://', 'socks5://');
      copyTextSafe(surl, '已复制 SOCKS5 地址：' + surl);
    };
    var btnRunAgain = $('btnRunPoolHealthAgain');
    if (btnRunAgain) btnRunAgain.onclick = function () { startHealthRun(true); };
    var btnDlRep = $('btnDownloadHealthReport');
    if (btnDlRep) btnDlRep.onclick = downloadHealthReport;
    if ($('btnClearLanAuth')) $('btnClearLanAuth').onclick = function () {
      saveLanProxySettings({ clear_lan_proxy_auth: true, lan_proxy_user: '' });
    };
    if ($('btnCopyLanUrl')) $('btnCopyLanUrl').onclick = function () { copyTextSafe($('lanProxyUrlText').textContent, '已复制 HTTP 代理地址'); };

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
        MH.setBtnLoading(btn, true, '保存中');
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
          .finally(function () { MH.setBtnLoading(btn, false); });
      };
    }

    // Pool health modal buttons
    if ($('btnPoolHealth')) $('btnPoolHealth').onclick = openPoolHealthModal;
    if ($('phSortBy')) $('phSortBy').onchange = function () { renderHealthModal(); };
    setTimeout(function () { if ($('phSortBy')) $('phSortBy').onchange = function () { renderHealthModal(); }; }, 1000);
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
