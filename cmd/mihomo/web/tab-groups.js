/* Tab 2: Proxy Groups (All-in-One: Diagnose + Switch + Delay + Group Bandwidth + CRUD + Member Picker) */
(function () {
  'use strict';
  var MH = window.MH;
  var $ = MH.$;
  var d = MH.d;
  var esc = MH.esc;
  var state = MH.state;

  var bwPollTimer = null;
  var exitPollTimer = null;
  var pickChecked = {};
  var groupSortModeGlobal = 'default';
  var groupSortModes = {};

  function runAllDelaysSilent() {
    // Run groups SEQUENTIALLY (never Promise.all across multiple 100+ node groups!) to cap concurrent probes.
    var targets = state.groupsInfo.filter(function (g) { return g.name !== 'PROXY' && (g.type === 'select' || g.type === 'fallback'); }).map(function (g) { return g.name; });
    targets = targets.slice(0, 4);
    targets.push('PROXY');
    var chain = Promise.resolve();
    targets.forEach(function (gn) {
      chain = chain.then(function () {
        return MH.api('api/group/delay', { group: gn }).then(function (r) {
          Object.keys(r.delays || {}).forEach(function (k) { state.delayCache[k] = r.delays[k]; });
        }).catch(function () {});
      });
    });
    chain.then(function () {
      if (state.currentTab === 'proxy') renderGroups();
    });
  }

  function pollBenchmark() {
    if (bwPollTimer) clearTimeout(bwPollTimer);
    MH.api('api/benchmark').then(function (r) {
      var det = r.details || {};
      Object.keys(det).forEach(function (k) { state.speedCache[k] = det[k]; });
      if (state.currentTab === 'proxy') renderGroups();
      if (r.running) {
        bwPollTimer = setTimeout(pollBenchmark, 2000);
      } else {
        MH.toast(r.message || '带宽测速完成', 'ok');
      }
      MH.sync();
    }).catch(function () {
      bwPollTimer = setTimeout(pollBenchmark, 3000);
    });
  }

  function pollExitProbe() {
    if (exitPollTimer) clearTimeout(exitPollTimer);
    MH.api('api/exit-info').then(function (r) {
      var res = r.results || {};
      Object.keys(res).forEach(function (k) { state.exitCache[k] = res[k]; });
      if (state.currentTab === 'proxy') renderGroups();
      if (r.running) {
        exitPollTimer = setTimeout(pollExitProbe, 1800);
      } else if (r.message) {
        MH.toast(r.message, 'ok');
      }
      MH.sync();
    }).catch(function () {
      exitPollTimer = setTimeout(pollExitProbe, 3000);
    });
  }

  function selectInGroup(g, n) {
    MH.api('api/group/select', { group: g, target: n }).then(function () {
      loadGroups(false);
      if (MH.refreshOverview) MH.refreshOverview();
      MH.toast('已切换 ' + g + ' → ' + n, 'ok');
    }).catch(function (e) { MH.toast('切换失败：' + e.message, 'err'); });
  }

  function renderGroups() {
    var html = '';
    var ordered = [];
    state.groupsInfo.forEach(function (g) { if (g.name === 'PROXY') ordered.push(g); });
    state.groupsInfo.forEach(function (g) { if (g.name !== 'PROXY' && g.name !== 'AUTO-DELAY') ordered.push(g); });
    state.groupsInfo.forEach(function (g) { if (g.name === 'AUTO-DELAY') ordered.push(g); });

    ordered.forEach(function (g) {
      var p = state.proxiesMap[g.name] || {};
      var rawAll = (p.all && p.all.length) ? p.all : (g.proxies || []);
      var curSort = groupSortModes[g.name] || groupSortModeGlobal || 'default';
      var all = MH.sortItemsByMode(rawAll, curSort, function (n) { return n; }, function (n) {
        return MH.getDelayFor(n);
      });
      var now = p.now || (g.proxies && g.proxies[0]) || '';
      var isBuiltin = (g.name === 'PROXY' || g.name === 'AUTO-DELAY');
      var isSelect = (g.type === 'select');

      var metaBits = ['当前：<b>' + esc(now || '-') + '</b>', '共 ' + all.length + ' 项'];
      if (g.use && g.use.length) metaBits.push('订阅：' + (g.use.indexOf('all-providers') >= 0 ? '全部启用订阅' : g.use.length + ' 个'));
      if (g.bandwidth_auto) metaBits.push('<span class="badge violet">带宽自动优选已开</span>');
      if (g.filter) metaBits.push('筛选：<code>' + esc(g.filter) + '</code>');
      if (g.exclude_filter) metaBits.push('排除：<code>' + esc(g.exclude_filter) + '</code>');

      html += '<div class="card">';
      html += '<div class="card-head" style="margin-bottom:10px">';
      html += '<div style="min-width:0">';
      html += '<div class="row" style="gap:6px;min-width:0"><h3 class="m0 ell">' + esc(g.name) + '</h3>' +
        '<span class="badge blue">' + esc(MH.groupTypeLabel(g.type)) + '</span>' +
        (isBuiltin ? '<span class="badge muted">内置</span>' : '') + '</div>';
      html += '<div class="group-meta-line">' + metaBits.join('<span>·</span>') + '</div>';
      html += '</div>';

      html += '<div class="head-actions">';
      html += '<select data-mini="1" class="g-sort-sel" data-group="' + esc(g.name) + '" title="本分组节点排序方式" style="--sel-w:122px">' +
        '<option value="default"' + (curSort === 'default' ? ' selected' : '') + '>排序：默认</option>' +
        '<option value="delay"' + (curSort === 'delay' ? ' selected' : '') + '>排序：延迟</option>' +
        '<option value="name"' + (curSort === 'name' ? ' selected' : '') + '>排序：名称</option>' +
        '</select>';
      html += '<button type="button" class="btn mini-btn test-g-btn" data-group="' + esc(g.name) + '">测延迟</button>';
      html += '<div class="g-ops-grid">';
      html += '<button type="button" class="btn mini-btn bw-g-btn" data-group="' + esc(g.name) + '" title="独立测速通道实测本组节点下载带宽，不影响当前选中出口">测带宽</button>';
      html += '<button type="button" class="btn mini-btn exit-g-btn" data-group="' + esc(g.name) + '" title="探测本组节点真实落地出口 IP 与国家/运营商归属">查落地</button>';
      if (isSelect) {
        html += '<button type="button" class="btn ' + (g.bandwidth_auto ? 'primary ' : '') + 'mini-btn bw-auto-btn" data-group="' + esc(g.name) + '" title="按真实下载带宽自动优选最快节点（每 10 分钟检查一次，仅慢于最快节点一半以上才切换，防抖动）">' + (g.bandwidth_auto ? '带宽优选✓' : '带宽优选') + '</button>';
      }
      html += '<button type="button" class="btn mini-btn g-pick-btn" data-group="' + esc(g.name) + '">挑成员</button>';
      html += '<button type="button" class="btn mini-btn btn-edit-blue g-edit-btn" data-group="' + esc(g.name) + '">编辑</button>';
      if (!isBuiltin) {
        html += '<button type="button" class="btn mini-btn btn-del-red g-del-btn" data-group="' + esc(g.name) + '">删除</button>';
      }
      html += '</div></div></div>';

      html += '<div class="node-grid">';
      all.forEach(function (m) {
        var item = state.proxiesMap[m] || {};
        var hist = (item.history && item.history.length) ? item.history[item.history.length - 1].delay : undefined;
        var isSel = (m === now);
        var tLabel = !MH.isConcreteNode(item) ? '策略组' : String(item.type || '').toUpperCase();
        var spd = state.speedCache[m] ? '<div class="n-speed" title="实测下载速率：' + esc(state.speedCache[m]) + '">' + esc(state.speedCache[m]) + '</div>' : '';
        var ex = state.exitCache[m];
        var exHtml = '';
        if (ex) {
          var exLabel = ex.error ? ('落地：' + ex.error) : ((ex.summary || ex.ip) + (ex.ip ? (' · ' + ex.ip) : ''));
          exHtml = '<div class="n-exit' + (ex.error ? ' err' : '') + '" title="' + esc(MH.exitTitleText(ex)) + '">' + esc(exLabel) + '</div>';
        }
        var tileTitle = !isSelect ? '自动优选类分组，由内核按策略自动挑选' : (ex ? MH.exitTitleText(ex) : '');
        html += '<button type="button" class="node-tile' + (isSel ? ' selected' : '') + (!isSelect ? ' readonly-tile' : '') + '" data-g="' + esc(g.name) + '" data-n="' + esc(m) + '" data-sel="' + (isSelect ? '1' : '0') + '"' + (tileTitle ? ' title="' + esc(tileTitle) + '"' : '') + '>' +
          '<div class="n-name">' + esc(m) + '</div>' +
          '<div class="n-meta"><span class="n-type">' + esc(tLabel) + '</span>' + MH.delayTagHtml(m, hist) + '</div>' + spd + exHtml +
          '</button>';
      });
      html += '</div></div>';
    });

    $('groupList').innerHTML = html || '<div class="card"><div class="empty">暂无策略组，点击上方「+ 新建分组」创建</div></div>';

    var gl = $('groupList');
    Array.prototype.forEach.call(gl.querySelectorAll('.node-tile'), function (btn) {
      btn.onclick = function () {
        if (btn.getAttribute('data-sel') !== '1') {
          MH.toast('该分组为自动选优类型，内核会自动切换最快节点；如需手动固定请编辑改为「手动选择」', 'warn');
          return;
        }
        selectInGroup(btn.getAttribute('data-g'), btn.getAttribute('data-n'));
      };
    });
    Array.prototype.forEach.call(gl.querySelectorAll('.g-sort-sel'), function (sel) {
      sel.onchange = function () {
        var gn = sel.getAttribute('data-group');
        var mode = sel.value || 'default';
        groupSortModes[gn] = mode;
        // Keep top global selector in sync if user picked a specific mode uniformly, or leave per-group.
        renderGroups();
      };
    });
    Array.prototype.forEach.call(gl.querySelectorAll('.test-g-btn'), function (btn) {
      btn.onclick = function () {
        var gn = btn.getAttribute('data-group');
        MH.setBtnLoading(btn, true, '测速中');
        MH.api('api/group/delay', { group: gn }).then(function (r) {
          Object.keys(r.delays || {}).forEach(function (k) { state.delayCache[k] = r.delays[k]; });
          groupSortModes[gn] = 'delay';
          MH.toast(gn + ' 延迟测速完成，已按延迟从低到高排列', 'ok');
          loadGroups(false);
        }).catch(function (e) { MH.toast('测速失败：' + e.message, 'err'); loadGroups(false); });
      };
    });
    Array.prototype.forEach.call(gl.querySelectorAll('.bw-g-btn'), function (btn) {
      btn.onclick = function () {
        var gn = btn.getAttribute('data-group');
        MH.setBtnLoading(btn, true, '测带宽中');
        MH.api('api/benchmark', { group: gn }).then(function (res) {
          MH.toast((res && res.message) || ('已开始测试「' + gn + '」节点下载带宽'), 'ok');
          pollBenchmark();
        }).catch(function (e) { MH.toast('带宽测速启动失败：' + e.message, 'err'); loadGroups(false); });
      };
    });
    Array.prototype.forEach.call(gl.querySelectorAll('.exit-g-btn'), function (btn) {
      btn.onclick = function () {
        var gn = btn.getAttribute('data-group');
        MH.setBtnLoading(btn, true, '探测中');
        MH.api('api/exit-info/probe', { group: gn }).then(function (res) {
          MH.toast((res && res.message) || ('已开始探测「' + gn + '」节点落地 IP'), 'ok');
          pollExitProbe();
        }).catch(function (e) { MH.toast('落地探测启动失败：' + e.message, 'err'); loadGroups(false); });
      };
    });
    Array.prototype.forEach.call(gl.querySelectorAll('.bw-auto-btn'), function (btn) {
      btn.onclick = function () {
        var gn = btn.getAttribute('data-group');
        MH.setBtnLoading(btn, true, '测速评估中');
        MH.api('api/group/bandwidth-auto', { group: gn, action: 'toggle' }).then(function () {
          MH.toast('已开始实测「' + gn + '」节点下载带宽并优选最快线路（后台 10 分钟自动巡检）', 'ok');
          setTimeout(function () {
            loadGroups(false);
          }, 1800);
        }).catch(function (e) { MH.toast('触发失败：' + e.message, 'err'); btn.disabled = false; });
      };
    });
    Array.prototype.forEach.call(gl.querySelectorAll('.g-pick-btn'), function (btn) {
      btn.onclick = function () { openGroupPickModal(btn.getAttribute('data-group')); };
    });
    Array.prototype.forEach.call(gl.querySelectorAll('.g-edit-btn'), function (btn) {
      btn.onclick = function () { openGroupModal(btn.getAttribute('data-group')); };
    });
    Array.prototype.forEach.call(gl.querySelectorAll('.g-del-btn'), function (btn) {
      btn.onclick = function () {
        var gn = btn.getAttribute('data-group');
        MH.askConfirm({
          title: '删除代理分组',
          message: '确定删除代理分组「' + gn + '」？\n仅删除分组本身，节点与订阅源会完整保留在代理池中；引用该组的规则将安全回落为直连。',
          okText: '删除分组',
          danger: true,
          onConfirm: function () {
            MH.api('api/groups/delete', { name: gn }).then(function () {
              MH.toast('已删除分组「' + gn + '」', 'ok');
              MH.ensureGroupNames().then(function () {
                loadGroups(false);
                if (MH.refreshOverview) MH.refreshOverview();
              });
            }).catch(function (e) { MH.toast('删除失败：' + e.message, 'err'); });
          }
        });
      };
    });
    MH.sync();
  }


  function runSmallGroupsDelaysQuietly() {
    var targets = [];
    state.groupsInfo.forEach(function (g) {
      var p = state.proxiesMap[g.name] || {};
      var all = p.all || g.proxies || [];
      if (g.name !== 'BENCH-SPEED' && all.length > 0 && all.length <= 30) targets.push(g.name);
    });
    targets = targets.slice(0, 4);
    var chain = Promise.resolve();
    targets.forEach(function (gn) {
      chain = chain.then(function () {
        return MH.api('api/group/delay', { group: gn }).then(function (r) {
          Object.keys(r.delays || {}).forEach(function (k) { state.delayCache[k] = r.delays[k]; });
        }).catch(function () {});
      });
    });
    chain.then(function () {
      if (state.currentTab === 'proxy') renderGroups();
    });
  }

  function loadGroups(autoTest) {
    return Promise.all([MH.loadProxiesOnly(), MH.hydrateProbeCaches()]).then(function (res) {
      var caches = res[1] || {};
      renderGroups();
      if (caches.bench && caches.bench.running) pollBenchmark();
      if (caches.exit && caches.exit.running) pollExitProbe();
      if (autoTest && !state.testedOnce && Object.keys(state.proxiesMap).length) {
        state.testedOnce = true;
        // Delay 3s after first render and keep probes bounded to small groups only (<= 30 members).
        setTimeout(function () { runSmallGroupsDelaysQuietly(); }, 3000);
      }
    }).catch(function () {
      $('groupList').innerHTML = '<div class="card"><div class="empty">正在等待 mihomo 内核就绪…</div></div>';
      MH.sync();
    });
  }

  // ---- Multi-select dropdown for group subscription providers ----
  function renderMultiSelectSubs(curUse) {
    var box = $('groupModalSubs');
    if (!box) return;
    var selected = {};
    (curUse || []).forEach(function (u) { selected[u] = true; });
    var allChecked = !!selected['all-providers'];

    var h = '<button type="button" class="msel-trigger select-trigger" aria-expanded="false">' +
      '<span class="msel-text"></span>' + MH.chevronSVG + '</button>' +
      '<div class="msel-panel select-menu" style="display:none">';
    h += '<label class="msel-opt msel-opt-all"><input type="checkbox" data-val="all-providers" ' + (allChecked ? 'checked' : '') + '><span>全部启用中的订阅源</span></label>';
    if (state.subItems.length) {
      state.subItems.forEach(function (s) {
        h += '<label class="msel-opt"><input type="checkbox" class="msel-sub-cb" data-val="' + esc(s.id) + '" ' + (selected[s.id] ? 'checked' : '') + '><span>' + esc(s.name || s.id) + '</span></label>';
      });
    } else {
      h += '<div class="msel-empty">暂无订阅源（可先到「代理节点 → 订阅源」添加）</div>';
    }
    h += '</div>';
    box.innerHTML = h;

    function updateTriggerText() {
      var lbl = box.querySelector('.msel-text');
      if (!lbl) return;
      var allCb = box.querySelector('input[data-val="all-providers"]');
      if (allCb && allCb.checked) {
        lbl.textContent = '全部启用中的订阅源';
        lbl.classList.remove('muted');
        return;
      }
      var names = [];
      Array.prototype.forEach.call(box.querySelectorAll('input.msel-sub-cb:checked'), function (cb) {
        var sp = cb.nextElementSibling;
        if (sp) names.push(sp.textContent);
      });
      if (names.length) {
        lbl.textContent = names.length <= 2 ? names.join('、') : ('已选 ' + names.length + ' 个订阅源（' + names.slice(0, 2).join('、') + '…）');
        lbl.classList.remove('muted');
      } else {
        lbl.textContent = '不关联订阅源（仅使用显式挑选的成员）';
        lbl.classList.add('muted');
      }
    }

    box.onchange = function (ev) {
      var t = ev.target;
      if (!t || t.tagName !== 'INPUT') return;
      var allCb = box.querySelector('input[data-val="all-providers"]');
      if (t.getAttribute('data-val') === 'all-providers') {
        if (t.checked) {
          Array.prototype.forEach.call(box.querySelectorAll('input.msel-sub-cb'), function (cb) { cb.checked = false; });
        }
      } else if (t.checked && allCb) {
        allCb.checked = false;
      }
      updateTriggerText();
    };
    updateTriggerText();

    var trig = box.querySelector('.msel-trigger');
    var panel = box.querySelector('.msel-panel');
    trig.onclick = function (ev) {
      ev.preventDefault();
      ev.stopPropagation();
      var isOpen = panel.style.display !== 'none';
      var hd = MH.getHostDoc();
      Array.prototype.forEach.call(hd.querySelectorAll('.msel-panel'), function (p) { p.style.display = 'none'; });
      Array.prototype.forEach.call(hd.querySelectorAll('.msel-trigger'), function (t) { t.setAttribute('aria-expanded', 'false'); });
      if (!isOpen) {
        panel.style.display = '';
        trig.setAttribute('aria-expanded', 'true');
      }
    };
    panel.onclick = function (ev) { ev.stopPropagation(); };

    if (!window.__mselOutsideBound) {
      window.__mselOutsideBound = true;
      var closeAllMsel = function (ev) {
        try {
          var hd = MH.getHostDoc();
          Array.prototype.forEach.call(hd.querySelectorAll('.msel-wrap'), function (wrap) {
            if (!wrap.contains(ev.target)) {
              var p = wrap.querySelector('.msel-panel');
              var t = wrap.querySelector('.msel-trigger');
              if (p) p.style.display = 'none';
              if (t) t.setAttribute('aria-expanded', 'false');
            }
          });
        } catch (_) {}
      };
      d.addEventListener('click', closeAllMsel);
      try { MH.getHostDoc().addEventListener('click', closeAllMsel); } catch (_) {}
    }
  }

  function toggleGroupAutoFields() {
    var tSel = $('groupModalType');
    var wrap = $('groupAutoFields');
    if (tSel && wrap) {
      wrap.style.display = tSel.value === 'select' ? 'none' : '';
    }
  }

  function openGroupModal(name) {
    var g = null;
    state.groupsInfo.forEach(function (x) { if (x.name === name) g = x; });
    var isBuiltin = g && (g.name === 'PROXY' || g.name === 'AUTO-DELAY');

    $('groupModalOldName').value = g ? g.name : '';
    $('groupModalName').value = g ? g.name : '';
    $('groupModalName').readOnly = !!isBuiltin;
    $('groupModalType').value = g ? (g.type || 'select') : 'select';
    $('groupModalFilter').value = (g && g.filter) || '';
    $('groupModalExclude').value = (g && g.exclude_filter) || '';
    $('groupModalUrl').value = (g && g.url) || 'https://www.gstatic.com/generate_204';
    $('groupModalInterval').value = (g && g.interval) || 180;
    $('groupModalTolerance').value = (g && g.tolerance !== undefined) ? g.tolerance : 80;
    toggleGroupAutoFields();

    var curUse = (g && g.use) || [];
    renderMultiSelectSubs(curUse);
    MH.openHostModal('groupModal', g ? ('编辑代理分组：' + g.name) : '新建代理分组', false);
    MH.api('api/providers').then(function (r) {
      state.subItems = r.sub_providers || [];
      renderMultiSelectSubs(curUse);
    }).catch(function () {});
  }

  // ---- Group Member Picker Modal (supports concrete nodes + nested sub-groups) ----
  function pickDelayOf(name) {
    var d = MH.getDelayFor(name);
    if (d === undefined) {
      var p = state.proxiesMap[name] || {};
      if (p.history && p.history.length) d = p.history[p.history.length - 1].delay;
    }
    return d;
  }

  function renderGroupPickList() {
    var listEl = $('groupPickList');
    if (!listEl) return;
    var gname = $('groupPickName').value;
    var q = ($('groupPickSearch').value || '').trim().toLowerCase();
    var onlyChecked = !!( $('groupPickOnlyChecked') && $('groupPickOnlyChecked').checked );
    var sortMode = ($('groupPickSortBy') && $('groupPickSortBy').value) || 'default';
    var html = '';

    // Collect group candidates first (sorted by mode; groups have no concrete delay -> appear after measured nodes in delay sort).
    var groupItems = [];
    state.groupsInfo.forEach(function (g, idx) {
      if (g.name === gname) return;
      var ck = !!pickChecked[g.name];
      if (onlyChecked && !ck) return;
      if (q && g.name.toLowerCase().indexOf(q) < 0 && '策略组'.indexOf(q) < 0) return;
      groupItems.push({ name: g.name, type: g.type, isGroup: true, idx: idx });
    });

    var nodeItems = [];
    state.poolItems.forEach(function (it, idx) {
      var ck = !!pickChecked[it.name];
      if (onlyChecked && !ck) return;
      var hay = (it.name + ' ' + it.type + ' ' + it.server + ' ' + (it.tag || '') + ' ' + (it.source_name || '')).toLowerCase();
      if (q && hay.indexOf(q) < 0) return;
      nodeItems.push({ name: it.name, type: it.type, tag: it.tag || it.source_name, isGroup: false, idx: idx });
    });

    var sortedGroups = MH.sortItemsByMode(groupItems, sortMode, function (x) { return x.name; });
    var sortedNodes = MH.sortItemsByMode(nodeItems, sortMode, function (x) { return x.name; }, pickDelayOf);
    // In delay sort, place concrete nodes first (sorted lowest delay -> highest), then strategy groups; in default/name keep groups on top.
    var combined = (sortMode === 'delay') ? sortedNodes.concat(sortedGroups) : sortedGroups.concat(sortedNodes);

    html = combined.map(function (it) {
      var ck = !!pickChecked[it.name];
      var delayHtml = '';
      if (it.isGroup) {
        delayHtml = '<span class="pick-delay muted">策略组</span>';
      } else {
        var d = pickDelayOf(it.name);
        delayHtml = '<span class="pick-delay">' + MH.delayTagHtml(it.name, d) + '</span>';
      }
      return '<label class="pick-item gp-pick-card' + (ck ? ' is-checked' : '') + '">' +
        '<input type="checkbox" class="gp-item-chk" data-n="' + esc(it.name) + '" ' + (ck ? 'checked' : '') + '>' +
        '<span class="gp-pick-body" title="' + esc(it.name) + '"><b>' + esc(it.name) + '</b>' +
          '<small class="muted">' + (it.isGroup ? ('[策略组 · ' + esc(MH.groupTypeLabel(it.type)) + ']') : ('[' + esc(it.type) + ' · ' + esc(it.tag) + ']')) + '</small>' +
        '</span>' + delayHtml + '</label>';
    }).join('');

    listEl.innerHTML = html || '<div class="empty" style="grid-column:1/-1">暂无可挑选的节点或策略组，请先在「代理节点」添加订阅或手动节点</div>';
    updateGroupPickCount();
    Array.prototype.forEach.call(listEl.querySelectorAll('.gp-item-chk'), function (cb) {
      cb.onchange = function () {
        pickChecked[cb.getAttribute('data-n')] = cb.checked;
        if (cb.parentElement) cb.parentElement.classList.toggle('is-checked', cb.checked);
        updateGroupPickCount();
      };
    });
  }

  function updateGroupPickCount() {
    var n = 0;
    Object.keys(pickChecked).forEach(function (k) { if (pickChecked[k]) n++; });
    var el = $('groupPickCount');
    if (el) el.textContent = '已选 ' + n + ' 项';
  }

  function openGroupPickModal(gname) {
    var g = null;
    state.groupsInfo.forEach(function (x) { if (x.name === gname) g = x; });
    if (!g) return;
    Promise.all([MH.api('api/pool'), MH.api('api/providers')]).then(function (rs) {
      var res = rs[0];
      state.poolItems = res.items || [];
      state.groupNames = res.groups || state.groupNames;
      $('groupPickName').value = gname;
      $('groupPickSearch').value = '';
      if ($('groupPickOnlyChecked')) $('groupPickOnlyChecked').checked = false;
      if ($('groupPickSortBy')) $('groupPickSortBy').value = groupSortModes[gname] || groupSortModeGlobal || 'default';
      pickChecked = {};
      // Collect currently effective members from live kernel group (includes filtered `use` members actually in group)
      var liveG = state.proxiesMap[gname] || {};
      var liveAll = liveG.all || [];
      (g.proxies || []).forEach(function (m) { if (m !== 'DIRECT') pickChecked[m] = true; });
      var hasUse = !!(g.use && g.use.length);
      if (hasUse && liveAll.length) {
        // Pre-check currently effective nodes so user sees full picture, and on save lock to explicit selection only.
        liveAll.forEach(function (m) {
          var item = state.proxiesMap[m];
          if (m === 'DIRECT' || m === 'REJECT' || (item && item.type === 'Selector')) return;
          // Only pre-check concrete leaf nodes that exist in pool or explicit groups (avoid 155 hidden surprises: show count clearly).
          pickChecked[m] = true;
        });
      }
      var oc = $('groupPickOnlyChecked');
      MH.openHostModal('groupPickModal', '挑选分组成员：' + gname, true);
      if (oc) oc.onchange = renderGroupPickList;
      var hint = $('groupPickHint');
      if (hint) {
        if (hasUse) {
          hint.innerHTML = '当前分组通过订阅关联包含 <b>' + liveAll.length + '</b> 个节点（已预勾选，勾选「仅看已勾选」可核对）。<b>保存后只保留你勾选的成员</b>并解除整订阅批量关联；若仍需保留订阅批量关联，请点「取消」改用「编辑」。';
          hint.className = 'hint amber mb12';
        } else {
          hint.innerHTML = '勾选保存后，本分组将<b>只包含你勾选的节点与策略组</b>。勾选上方「仅看已勾选」可快速核对已选成员。';
          hint.className = 'hint mb12';
        }
      }
      renderGroupPickList();
    }).catch(function (e) { MH.toast('读取节点池失败：' + e.message, 'err'); });
  }

  function initGroupsTab() {
    $('btnNewGroupTop').onclick = function () { openGroupModal(''); };
    if ($('groupNodesSortBy')) {
      $('groupNodesSortBy').onchange = function () {
        groupSortModeGlobal = $('groupNodesSortBy').value || 'default';
        groupSortModes = {};
        renderGroups();
      };
    }
    if ($('btnGroupPageSortDelay')) {
      $('btnGroupPageSortDelay').onclick = function () {
        var btn = $('btnGroupPageSortDelay');
        MH.setBtnLoading(btn, true, '测延迟中');
        groupSortModeGlobal = 'delay';
        groupSortModes = {};
        var targets = state.groupsInfo.filter(function (g) {
          return g.name !== 'BENCH-SPEED';
        }).map(function (g) { return g.name; });
        targets.sort(function (a, b) { if (a === 'PROXY') return -1; if (b === 'PROXY') return 1; return 0; });
        // Sequential groups (bounded by backend 6-slot pool) to protect memory; update display as each completes.
        var chain = Promise.resolve();
        var doneCount = 0;
        targets.forEach(function (gn) {
          chain = chain.then(function () {
            doneCount++;
            var sp = btn.querySelector('.btn-load-txt');
            if (sp) sp.textContent = '测延迟 ' + doneCount + '/' + targets.length;
            return MH.api('api/group/delay', { group: gn }).then(function (r) {
              Object.keys(r.delays || {}).forEach(function (k) { state.delayCache[k] = r.delays[k]; });
              renderGroups();
            }).catch(function () {});
          });
        });
        chain.then(function () {
          MH.toast('各分组延迟测试完成，已按延迟从低到高排序', 'ok');
        }).finally(function () {
          MH.setBtnLoading(btn, false);
        });
      };
    }
    $('groupModalType').onchange = toggleGroupAutoFields;

    // Diagnose bar
    $('diagForm').onsubmit = function (ev) {
      ev.preventDefault();
      var v = $('diagInput').value.trim();
      if (!v) return;
      MH.api('api/diagnose', { input: v }).then(function (r) {
        var box = $('diagBox');
        box.style.display = '';
        var quickBtn = '<button type="button" class="btn ghost mini-btn" id="btnDiagQuickRule" style="margin-left:8px">为此目标加规则</button>';
        if (r.rejected) {
          box.className = 'hint amber mt10';
          box.innerHTML = '<b>已拦截 (REJECT)</b>' + quickBtn + '<br><small>命中：<code>' + esc(r.rule) + '</code></small>';
        } else if (r.proxied) {
          box.className = 'hint blue mt10';
          box.innerHTML = '<b>走代理</b> → 分组 <code>' + esc(r.target) + '</code>（当前出口：<b>' + esc(r.exit_node) + '</b>）' + quickBtn +
            '<br><small>命中：<code>' + esc(r.rule) + '</code> · ' + (r.fake_ip ? 'Fake-IP 隧道接管' : 'IP 规则接管') + (r.dns_info ? ' · DNS: ' + esc(r.dns_info) : '') + '</small>';
        } else {
          box.className = 'hint mt10';
          box.innerHTML = '<b style="color:var(--green)">直连 (DIRECT)</b> → 走原厂 FFE 硬件加速' + quickBtn +
            '<br><small>命中：<code>' + esc(r.rule) + '</code>' + (r.dns_info ? ' · DNS: ' + esc(r.dns_info) : '') + '</small>';
        }
        var qb = $('btnDiagQuickRule');
        if (qb) qb.onclick = function () {
          var isIp = /^[0-9.:]+$/.test(r.input || v);
          MH.openQuickRuleModal(isIp ? '' : (r.input || v), isIp ? (r.input || v) : '', '', '');
        };
        MH.sync();
      }).catch(function (e) { MH.toast(e.message, 'err'); });
    };

    $('btnConfirmGroupModal').onclick = function () {
      var name = $('groupModalName').value.trim();
      if (!name) { MH.toast('请填写分组名称', 'err'); return; }
      var useList = [];
      var msBox = $('groupModalSubs');
      if (msBox) {
        Array.prototype.forEach.call(msBox.querySelectorAll('input[data-val]:checked'), function (cb) {
          useList.push(cb.getAttribute('data-val'));
        });
      }
      var oldName = $('groupModalOldName').value;
      var oldG = null;
      state.groupsInfo.forEach(function (x) { if (x.name === oldName) oldG = x; });
      var btn = $('btnConfirmGroupModal');
      MH.setBtnLoading(btn, true, '保存中');
      MH.api('api/groups/upsert', {
        old_name: oldName,
        name: name,
        type: $('groupModalType').value,
        proxies: oldG ? (oldG.proxies || []) : [],
        use: useList,
        filter: $('groupModalFilter').value.trim(),
        exclude_filter: $('groupModalExclude').value.trim(),
        url: $('groupModalUrl').value.trim(),
        interval: Number($('groupModalInterval').value) || 180,
        tolerance: Math.max(0, Number($('groupModalTolerance').value) || 0),
        bandwidth_auto: !!(oldG && oldG.bandwidth_auto)
      }).then(function () {
        MH.closeHostModal('groupModal');
        MH.toast('分组「' + name + '」已保存并热生效', 'ok');
        MH.ensureGroupNames().then(function () {
          loadGroups(false);
          if (MH.refreshOverview) MH.refreshOverview();
        });
      }).catch(function (e) { MH.toast('保存失败：' + e.message, 'err'); }).finally(function () {
        MH.setBtnLoading(btn, false);
      });
    };

    $('groupPickSearch').oninput = renderGroupPickList;
    if ($('groupPickSortBy')) $('groupPickSortBy').onchange = renderGroupPickList;
    if ($('btnGroupPickDelayTest')) {
      $('btnGroupPickDelayTest').onclick = function () {
        var names = [];
        Array.prototype.forEach.call($('groupPickList').querySelectorAll('.gp-item-chk'), function (cb) {
          names.push(cb.getAttribute('data-n'));
        });
        if (!names.length) { MH.toast('当前筛选结果为空', 'warn'); return; }
        var btn = $('btnGroupPickDelayTest');
        MH.setBtnLoading(btn, true, '测速中');
        MH.api('api/pool/delay', { names: names }).then(function (r) {
          Object.keys(r.delays || {}).forEach(function (k) { state.delayCache[k] = r.delays[k]; });
          names.forEach(function (n) { if (state.delayCache[n] === undefined) state.delayCache[n] = 0; });
          if ($('groupPickSortBy')) $('groupPickSortBy').value = 'delay';
          renderGroupPickList();
          MH.toast('延迟测速完成，已按延迟从低到高排序', 'ok');
        }).catch(function (e) { MH.toast('测速失败：' + e.message, 'err'); }).finally(function () {
          MH.setBtnLoading(btn, false);
        });
      };
    }
    $('btnGroupPickAll').onclick = function () {
      var listEl = $('groupPickList');
      if (!listEl) return;
      Array.prototype.forEach.call(listEl.querySelectorAll('.gp-item-chk'), function (cb) {
        cb.checked = true;
        pickChecked[cb.getAttribute('data-n')] = true;
      });
      updateGroupPickCount();
    };
    $('btnGroupPickNone').onclick = function () {
      pickChecked = {};
      renderGroupPickList();
    };
    $('btnConfirmGroupPick').onclick = function () {
      var gname = $('groupPickName').value;
      var g = null;
      state.groupsInfo.forEach(function (x) { if (x.name === gname) g = x; });
      if (!g) return;
      var chosen = Object.keys(pickChecked).filter(function (k) { return pickChecked[k]; });
      var btn = $('btnConfirmGroupPick');
      MH.setBtnLoading(btn, true, '保存中');
      MH.api('api/groups/upsert', {
        old_name: g.name,
        name: g.name,
        type: g.type || 'select',
        proxies: chosen,
        use: [],
        clear_use: true,
        filter: g.filter || '',
        exclude_filter: g.exclude_filter || '',
        url: g.url || '',
        interval: g.interval || 180, tolerance: (g.tolerance !== undefined ? g.tolerance : 80), bandwidth_auto: !!g.bandwidth_auto
      }).then(function () {
        MH.closeHostModal('groupPickModal');
        MH.toast('已更新分组「' + gname + '」的 ' + chosen.length + ' 个成员', 'ok');
        MH.ensureGroupNames().then(function () {
          loadGroups(false);
          if (MH.loadPool) MH.loadPool();
          if (MH.refreshOverview) MH.refreshOverview();
        });
      }).catch(function (e) { MH.toast('保存失败：' + e.message, 'err'); }).finally(function () {
        MH.setBtnLoading(btn, false);
      });
    };
  }

  MH.loadGroups = loadGroups;
  MH.openGroupModal = openGroupModal;
  MH.openGroupPickModal = openGroupPickModal;
  MH.initGroupsTab = initGroupsTab;
})();
