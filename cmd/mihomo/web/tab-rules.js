/* Tab: 分流规则（优先级链路 + 兜底策略 + 设备/自定义/场景/MRS 长条列表 + 折叠分页） */
(function () {
  'use strict';
  var MH = window.MH;
  var $ = MH.$;
  var esc = MH.esc;
  var state = MH.state;

  var TYPE_NAMES = {
    suffix: '域名后缀',
    domain: '精确域名',
    keyword: '域名关键词',
    wildcard: '通配符',
    ipc: '目标 IP/CIDR',
    'src-ipc': '来源设备'
  };

  var DEV_MODE_META = {
    direct: { label: '整机直连·豁免', cls: 'green', desc: '该设备所有流量免代理、免 QUIC 拦截，保持原厂 FFE 硬件直通。' },
    oversea: { label: '海外代理·国内直连', cls: 'violet', desc: '自动接管 HTTPS 并开启 SNI 防污染重写，优先按「中国大陆域名直连」放行国内站点，其余走指定分组。' },
    global: { label: '整机全代理', cls: 'blue', desc: '除局域网内网外，该设备全部外网流量走指定分组（自动开启 SNI 防污染重写与 QUIC 回退）。' }
  };

  var HEAD_COUNT = 3;   // 折叠状态默认露出的条数
  var PAGE_SIZE = 10;   // 展开后每页条数

  // 每个区块独立的折叠 / 分页状态
  var view = {
    rules: { collapsed: true, page: 0 },
    devices: { collapsed: true, page: 0 },
    scenes: { collapsed: true, page: 0 },
    rp: { collapsed: true, page: 0 }
  };

  var dragSrcIdx = -1;

  function saveRulesQuiet(showMsg) {
    return MH.api('api/rules/save', { rules: state.rules, default_target: state.defaultTarget }).then(function () {
      renderRulesTable();
      if (MH.refreshRuleConflicts) MH.refreshRuleConflicts();
      if (MH.refreshOverview) MH.refreshOverview();
      if (showMsg) MH.toast('分流规则已保存并热生效', 'ok');
    }).catch(function (e) { MH.toast('保存失败：' + e.message, 'err'); });
  }

  // ---------------------------------------------------------------- 通用长条分页
  /**
   * 渲染一个「长条列表 + 折叠 + 分页」区块。
   * rows 为 [{ idx, html }]，idx 是原始数组下标，保证排序/编辑命中正确元素。
   */
  function renderBlock(listSel, pagerSel, v, rows, emptyHtml) {
    var listEl = $(listSel);
    var pagerEl = $(pagerSel);
    if (!listEl) return;

    // 展开时一次性显示全部条目（不再分页），折叠时仅显示前 HEAD_COUNT 条
    var shown = v.collapsed ? rows.slice(0, HEAD_COUNT) : rows;

    listEl.innerHTML = shown.map(function (r) { return r.html; }).join('') ||
      '<div class="empty">' + (emptyHtml || '暂无内容') + '</div>';

    if (!pagerEl) return;
    if (rows.length <= HEAD_COUNT) {
      pagerEl.innerHTML = '';
      return;
    }

    var chevronDownSVG = '<svg class="expand-chevron" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><polyline points="6 9 12 15 18 9"></polyline></svg>';
    var chevronUpSVG = '<svg class="expand-chevron" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><polyline points="18 15 12 9 6 15"></polyline></svg>';

    if (v.collapsed) {
      pagerEl.innerHTML = '<button type="button" class="expand-btn" data-act="expand" title="展开显示全部条目">' +
        chevronDownSVG + '<span class="expand-label">展开其余 ' + (rows.length - HEAD_COUNT) + ' 项（共 ' + rows.length + ' 项）</span></button>';
    } else {
      pagerEl.innerHTML = '<button type="button" class="expand-btn collapse-btn" data-act="collapse" title="收起列表，仅显示前 ' + HEAD_COUNT + ' 项">' +
        chevronUpSVG + '<span class="expand-label">收起列表（仅显示前 ' + HEAD_COUNT + ' 项，共 ' + rows.length + ' 项）</span></button>';
    }

    Array.prototype.forEach.call(pagerEl.querySelectorAll('[data-act]'), function (b) {
      b.onclick = function () {
        var act = b.getAttribute('data-act');
        if (act === 'expand') { v.collapsed = false; v.page = 0; }
        else if (act === 'collapse') { v.collapsed = true; v.page = 0; }
        rerender();
      };
    });
  }

  // 折叠/翻页只重绘，不重新请求后端
  function rerender() {
    renderRulesTable();
    renderDevicePolicies();
    renderSceneRules();
    renderRuleProviders();
  }

  // ---------------------------------------------------------------- 走向标签
  // 需求：走向不用下拉框，改为可点击标签，点击后在弹窗里选。
  function targetPill(kind, idx, target) {
    var label = MH.targetLabel(target || 'DIRECT');
    var cls = target === 'DIRECT' ? 'direct' : (target === 'REJECT' ? 'reject' : 'proxy');
    var caretSvg = '<svg class="tp-caret-svg" viewBox="0 0 24 24" width="13" height="13" fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true"><polyline points="6 9 12 15 18 9"></polyline></svg>';
    return '<button type="button" class="target-pill ' + cls + '" data-tpk="' + kind + '" data-tpi="' + idx + '" title="点击修改流量走向">' +
      '<span class="tp-dot"></span><span class="tp-text">' + esc(label) + '</span><span class="tp-caret">' + caretSvg + '</span></button>';
  }

  function openTargetPicker(kind, idx) {
    var current = '';
    var subjectName = '';
    if (kind === 'rule') {
      current = (state.rules[idx] || {}).target;
      subjectName = (state.rules[idx] || {}).value || '';
    } else if (kind === 'scene') {
      current = (state.sceneRules[idx] || {}).target;
      subjectName = (state.sceneRules[idx] || {}).name || '';
    } else if (kind === 'rp') {
      current = (state.ruleProviders[idx] || {}).target;
      subjectName = (state.ruleProviders[idx] || {}).name || '';
    } else if (kind === 'device') {
      current = (state.devicePolicies[idx] || {}).target;
      subjectName = (state.devicePolicies[idx] || {}).name || (state.devicePolicies[idx] || {}).ip || '';
    }

    var specialOpts = [
      { v: 'DIRECT', label: '直连（DIRECT）', desc: '不走代理，保留原厂 FFE 硬件加速', cls: 'direct', tag: '直连' },
      { v: 'REJECT', label: '拦截（REJECT）', desc: '直接阻断该请求，不消耗任何带宽', cls: 'reject', tag: '拦截' }
    ];
    var groupOpts = (state.groupNames || []).map(function (g) {
      return { v: g, label: g, desc: '走「' + g + '」代理分组出口', cls: 'proxy', tag: '代理分组' };
    });

    function renderCards(list) {
      return list.map(function (o) {
        var isOn = (o.v === current) || (!current && o.v === 'DIRECT');
        return '<button type="button" class="tp-card ' + o.cls + (isOn ? ' on' : '') + '" data-tv="' + esc(o.v) + '">' +
          '<span class="tp-card-dot"></span>' +
          '<span class="tp-card-body">' +
            '<span class="tp-card-title">' + esc(o.label) + '</span>' +
            '<span class="tp-card-sub">' + esc(o.desc) + '</span>' +
          '</span>' +
          (isOn ? '<span class="tp-card-check">当前</span>' : '<span class="tp-card-arrow">→</span>') +
        '</button>';
      }).join('');
    }

    var html =
      (subjectName ? '<div class="tp-subject">当前规则：<b>' + esc(subjectName) + '</b>（当前走向：' + esc(MH.targetLabel(current || 'DIRECT')) + '）</div>' : '') +
      '<div class="tp-section"><div class="tp-section-title">直连与拦截策略</div><div class="tp-card-list">' + renderCards(specialOpts) + '</div></div>' +
      '<div class="tp-section"><div class="tp-section-title">代理分组（共 ' + groupOpts.length + ' 个）</div><div class="tp-card-grid">' + renderCards(groupOpts) + '</div></div>';

    $('tpList').innerHTML = html;
    var dlgDoc = ($('tpList').ownerDocument || document);
    Array.prototype.forEach.call(dlgDoc.querySelectorAll('#tpList [data-tv]'), function (b) {
      b.onclick = function () {
        var val = b.getAttribute('data-tv');
        MH.closeHostModal('targetPickerModal');
        applyTarget(kind, idx, val);
      };
    });
    MH.openHostModal('targetPickerModal', '选择流量走向', true);
  }

  function applyTarget(kind, idx, val) {
    if (kind === 'rule') {
      if (!state.rules[idx]) return;
      state.rules[idx].target = val;
      saveRulesQuiet(false);
    } else if (kind === 'scene') {
      var sc = state.sceneRules[idx];
      if (!sc) return;
      sc.target = val;
      sc.enabled = true;
      saveSceneRules(true);
    } else if (kind === 'rp') {
      var rp = state.ruleProviders[idx];
      if (!rp) return;
      saveRuleProviderFields(rp.id, { target: val, enabled: true });
    } else if (kind === 'device') {
      var dp = state.devicePolicies[idx];
      if (!dp) return;
      dp.target = val;
      saveDevicePolicies(true);
    }
  }

  // ---------------------------------------------------------------- 保存
  function saveDevicePolicies(showMsg) {
    return MH.api('api/device-policies/save', { device_policies: state.devicePolicies }).then(function () {
      renderDevicePolicies();
      if (MH.refreshOverview) MH.refreshOverview();
      if (showMsg !== false) MH.toast('按设备分流策略已保存并热生效', 'ok');
    }).catch(function (e) { MH.toast('保存设备策略失败：' + e.message, 'err'); });
  }

  function saveRuleProviders(showMsg) {
    return MH.api('api/rule-providers/save', { providers: state.ruleProviders }).then(function () {
      renderDevicePolicies();
      renderRuleProviders();
      if (MH.refreshOverview) MH.refreshOverview();
      if (showMsg !== false) MH.toast('规则库配置已保存并热生效', 'ok');
      setTimeout(function () { if (state.currentTab === 'rules') loadRules(); }, 2500);
    }).catch(function (e) { MH.toast('保存失败：' + e.message, 'err'); });
  }

  // 单条规则集局部改动：走后端 edit，避免整表覆盖
  function saveRuleProviderFields(id, patch, okMsg) {
    return MH.api('api/rule-provider/edit', { id: id, name: patch.name, url: patch.url,
      behavior: patch.behavior, target: patch.target, download_via: patch.download_via,
      description: patch.description, enabled: patch.enabled }).then(function (res) {
      for (var i = 0; i < state.ruleProviders.length; i++) {
        if (state.ruleProviders[i].id === id) {
          Object.keys(patch).forEach(function (k) { state.ruleProviders[i][k] = patch[k]; });
          break;
        }
      }
      renderRuleProviders();
      renderDevicePolicies();
      if (MH.refreshOverview) MH.refreshOverview();
      MH.toast((res && res.message) || okMsg || '规则集已更新', 'ok');
      // 启用/更新后内核需要时间下载，延迟静默刷新以回填真实条目数
      setTimeout(function () { if (state.currentTab === 'rules') loadRules(); }, 2500);
    }).catch(function (e) { MH.toast('保存失败：' + e.message, 'err'); renderRuleProviders(); });
  }

  function hasEnabledCNRuleSet() {
    return state.ruleProviders.some(function (rp) {
      return rp.enabled && rp.target === 'DIRECT' && (rp.id === 'rs-cn' || String(rp.id || '').indexOf('cn') >= 0);
    });
  }

  // ---------------------------------------------------------------- 按设备分流
  function renderDevicePolicies() {
    var list = state.devicePolicies || [];
    var cnt = $('devPolicyCount');
    if (cnt) cnt.textContent = list.length + ' 台';

    var hasOversea = list.some(function (dp) { return dp.enabled && dp.mode === 'oversea'; });
    var hintBox = $('devPolicyHint');
    if (hintBox) {
      if (hasOversea && !hasEnabledCNRuleSet()) {
        hintBox.style.display = '';
        hintBox.innerHTML = '<b>提示：</b>你启用了「海外代理·国内直连」设备策略，但下方远程规则库尚未开启 <code>中国大陆域名直连 (CN)</code>，当前该设备未命中的国内域名也会走代理。' +
          ' <button type="button" class="btn primary mini-btn" id="btnQuickEnableCN" style="margin-left:6px">一键开启国内直连规则集</button>';
        var qb = $('btnQuickEnableCN');
        if (qb) qb.onclick = function () {
          var changed = false;
          state.ruleProviders.forEach(function (rp) {
            if (rp.id === 'rs-cn' || rp.id === 'rs-bank-cn') { rp.enabled = true; rp.target = 'DIRECT'; changed = true; }
          });
          if (changed) saveRuleProviders(true);
        };
      } else {
        hintBox.style.display = 'none';
        hintBox.innerHTML = '';
      }
    }

    var rows = list.map(function (dp, i) {
      var meta = DEV_MODE_META[dp.mode] || DEV_MODE_META.direct;
      var liveDev = state.deviceMap[dp.ip];
      var dispName = dp.name || (liveDev && liveDev.name) || ('设备 ' + dp.ip);
      var dis = dp.enabled === false;
      var html = '<div class="bar dev-bar' + (dis ? ' off' : '') + '" data-di="' + i + '">' +
        '<div class="bar-idx">' + (i + 1) + '</div>' +
        '<div class="bar-main">' +
          '<div class="bar-title" title="' + esc(dispName) + '">' + esc(dispName) + '</div>' +
          '<div class="bar-meta"><span class="mono">' + esc(dp.ip) + '</span>' +
            '<span class="mode-pill ' + meta.cls + '">' + esc(meta.label) + '</span></div>' +
        '</div>' +
        '<div class="bar-target">' + (dp.mode === 'direct'
          ? '<span class="target-pill direct static"><span class="tp-dot"></span><span class="tp-text">直连 (DIRECT)</span></span>'
          : targetPill('device', i, dp.target)) + '</div>' +
        '<div class="bar-ops">' +
          '<button type="button" class="btn ghost mini-btn dp-edit" data-i="' + i + '">编辑</button>' +
          '<button type="button" class="btn ghost mini-btn dp-del" data-i="' + i + '">删除</button>' +
          '<input type="checkbox" class="toggle dp-en" data-i="' + i + '" ' + (dis ? '' : 'checked') + ' title="启用/停用">' +
        '</div>' +
        '</div>';
      return { idx: i, html: html };
    });

    renderBlock('devPolicyList', 'devPolicyPager', view.devices, rows,
      '暂未配置单设备策略（全部局域网设备默认按下方规则分流）');

    var wrap = $('devPolicyList');
    Array.prototype.forEach.call(wrap.querySelectorAll('.bar[data-di]'), function (el) {
      var idx = Number(el.getAttribute('data-di'));
      var ed = el.querySelector('.dp-edit');
      if (ed) ed.onclick = function () { openDevPolicyModal(idx); };
      var dl = el.querySelector('.dp-del');
      if (dl) dl.onclick = function () {
        var dp = state.devicePolicies[idx];
        MH.askConfirm({
          title: '删除设备分流策略',
          message: '确定移除设备「' + (dp.name || dp.ip) + ' (' + dp.ip + ')」的专属策略？移除后将恢复按全局规则分流。',
          okText: '删除',
          danger: true,
          onConfirm: function () { state.devicePolicies.splice(idx, 1); saveDevicePolicies(true); }
        });
      };
      var en = el.querySelector('.dp-en');
      if (en) en.onchange = function (e) { state.devicePolicies[idx].enabled = e.target.checked; saveDevicePolicies(false); };
      var tp = el.querySelector('[data-tpk="device"]');
      if (tp) tp.onclick = function () { openTargetPicker('device', idx); };
    });
    MH.sync();
  }

  function updateDevPolicyModalFields() {
    var mode = $('dpModalMode').value;
    var wrap = $('dpModalTargetWrap');
    if (wrap) wrap.style.display = mode === 'direct' ? 'none' : '';
    var exp = $('dpModalExplain');
    if (exp && DEV_MODE_META[mode]) exp.textContent = DEV_MODE_META[mode].desc;
  }

  function openDevPolicyModal(idx) {
    Promise.all([MH.ensureGroupNames(), MH.refreshDeviceMap(true)]).then(function () {
      var isEdit = idx >= 0;
      var dp = isEdit ? state.devicePolicies[idx] : null;
      $('dpModalIdx').value = isEdit ? String(idx) : '-1';

      var devSel = $('dpModalDevice');
      var opts = '<option value="">-- 选择局域网在线/已知设备，或手动填 IP --</option>';
      state.deviceList.forEach(function (dv) {
        opts += '<option value="' + esc(dv.ip) + '">' + esc(dv.name) + ' (' + esc(dv.ip) + ')</option>';
      });
      devSel.innerHTML = opts;
      devSel.value = dp ? dp.ip : '';
      devSel.onchange = function () {
        if (devSel.value) {
          $('dpModalIp').value = devSel.value;
          var dv = state.deviceMap[devSel.value];
          if (dv && dv.name) $('dpModalName').value = dv.name;
        }
      };

      $('dpModalIp').value = dp ? dp.ip : '';
      $('dpModalName').value = dp ? (dp.name || '') : '';
      $('dpModalMode').value = dp ? (dp.mode || 'oversea') : 'oversea';
      fillProxyGroupsOnly($('dpModalTarget'), dp ? dp.target : 'PROXY');
      updateDevPolicyModalFields();

      MH.openHostModal('devPolicyModal', isEdit ? ('编辑设备策略：' + (dp.name || dp.ip)) : '添加按设备分流策略', false);
    });
  }

  function fillProxyGroupsOnly(sel, cur) {
    if (!sel) return;
    var html = '';
    state.groupNames.forEach(function (g) {
      html += '<option value="' + esc(g) + '">' + esc(g) + '</option>';
    });
    sel.innerHTML = html || '<option value="PROXY">PROXY</option>';
    sel.value = cur && state.groupNames.indexOf(cur) >= 0 ? cur : (state.groupNames[0] || 'PROXY');
  }

  // ---------------------------------------------------------------- 自定义规则
  function renderRulesTable() {
    var cnt = $('customRuleCount');
    if (cnt) cnt.textContent = state.rules.length + ' 条';
    var searchEl = $('ruleSearch');
    var q = ((searchEl && searchEl.value) || '').trim().toLowerCase();
    var canDrag = !q;

    var dupCount = {};
    state.rules.forEach(function (r) {
      var k = (r.type || 'suffix') + '|' + String(r.value || '').toLowerCase();
      dupCount[k] = (dupCount[k] || 0) + 1;
    });

    var rows = [];
    state.rules.forEach(function (r, i) {
      var devHint = '';
      if (r.type === 'src-ipc') {
        var ipBare = String(r.value || '').replace(/\/32$/, '');
        if (state.deviceMap[ipBare]) devHint = state.deviceMap[ipBare].name;
      }
      if (q) {
        var hay = (r.value + ' ' + (r.label || '') + ' ' + r.target + ' ' + devHint).toLowerCase();
        if (hay.indexOf(q) < 0) return;
      }
      var dis = r.enabled === false;
      var k = (r.type || 'suffix') + '|' + String(r.value || '').toLowerCase();
      var dupBadge = dupCount[k] > 1 ? '<span class="badge amber">重复</span>' : '';
      var subText = [devHint, r.label].filter(Boolean).join(' · ');

      var html = '<div class="bar rule-bar' + (dis ? ' off' : '') + '" data-idx="' + i + '"' + (canDrag ? ' draggable="true"' : '') + '>' +
        (canDrag ? '<span class="drag-handle" title="拖动调整优先级">⋮⋮</span>' : '<span class="drag-handle ghost">⋮⋮</span>') +
        '<div class="bar-idx">' + (i + 1) + '</div>' +
        '<div class="bar-main">' +
          '<div class="bar-title mono" title="' + esc(r.value) + '">' + esc(r.value) + dupBadge + '</div>' +
          '<div class="bar-meta">' +
            '<span class="rule-type-pill">' + esc(TYPE_NAMES[r.type] || r.type) + '</span>' +
            (subText ? '<span class="bar-note" title="' + esc(subText) + '">' + esc(subText) + '</span>' : '') +
          '</div>' +
        '</div>' +
        '<div class="bar-target">' + targetPill('rule', i, r.target) + '</div>' +
        '<div class="bar-ops">' +
          '<div class="row-actions">' +
            '<button type="button" class="btn ghost mini-btn rt-top" data-i="' + i + '" ' + (i === 0 ? 'disabled' : '') + ' title="置顶到最高优先级">⤒</button>' +
            '<button type="button" class="btn ghost mini-btn rt-up" data-i="' + i + '" ' + (i === 0 ? 'disabled' : '') + ' title="上移">↑</button>' +
            '<button type="button" class="btn ghost mini-btn rt-down" data-i="' + i + '" ' + (i === state.rules.length - 1 ? 'disabled' : '') + ' title="下移">↓</button>' +
          '</div>' +
          '<div class="row-actions">' +
            '<button type="button" class="btn ghost mini-btn rt-edit" data-i="' + i + '">编辑</button>' +
            '<button type="button" class="btn ghost mini-btn rt-del" data-i="' + i + '">删除</button>' +
            '<input type="checkbox" class="toggle rt-en" data-i="' + i + '" ' + (dis ? '' : 'checked') + ' title="启用/停用">' +
          '</div>' +
        '</div>' +
        '</div>';
      rows.push({ idx: i, html: html });
    });

    renderBlock('rulesList', 'rulesPager', view.rules, rows,
      state.rules.length ? '没有符合筛选条件的规则' : '暂无自定义规则，点击右上角「+ 添加规则」新增或批量粘贴 Clash 规则');

    var wrap = $('rulesList');
    Array.prototype.forEach.call(wrap.querySelectorAll('.bar[data-idx]'), function (el) {
      var idx = Number(el.getAttribute('data-idx'));
      var top = el.querySelector('.rt-top');
      if (top) top.onclick = function () {
        if (idx > 0) { var it = state.rules.splice(idx, 1)[0]; state.rules.unshift(it); saveRulesQuiet(true); }
      };
      var up = el.querySelector('.rt-up');
      if (up) up.onclick = function () { moveRule(idx, idx - 1); };
      var dn = el.querySelector('.rt-down');
      if (dn) dn.onclick = function () { moveRule(idx, idx + 1); };
      var ed = el.querySelector('.rt-edit');
      if (ed) ed.onclick = function () { openRuleModal(idx); };
      var dl = el.querySelector('.rt-del');
      if (dl) dl.onclick = function () {
        MH.askConfirm({
          title: '删除自定义规则',
          message: '确定删除规则「' + state.rules[idx].value + '」？删除后将按下方场景分流或规则库重新匹配。',
          okText: '删除',
          danger: true,
          onConfirm: function () { state.rules.splice(idx, 1); saveRulesQuiet(true); }
        });
      };
      var en = el.querySelector('.rt-en');
      if (en) en.onchange = function (e) { state.rules[idx].enabled = e.target.checked; saveRulesQuiet(false); };
      var tp = el.querySelector('[data-tpk="rule"]');
      if (tp) tp.onclick = function () { openTargetPicker('rule', idx); };

      if (canDrag) {
        el.addEventListener('dragstart', function (ev) {
          dragSrcIdx = idx;
          el.classList.add('dragging');
          try { ev.dataTransfer.effectAllowed = 'move'; ev.dataTransfer.setData('text/plain', String(idx)); } catch (_) {}
        });
        el.addEventListener('dragend', function () {
          dragSrcIdx = -1;
          el.classList.remove('dragging');
          Array.prototype.forEach.call(wrap.querySelectorAll('.drag-over'), function (x) { x.classList.remove('drag-over'); });
        });
        el.addEventListener('dragover', function (ev) {
          ev.preventDefault();
          if (dragSrcIdx >= 0 && dragSrcIdx !== idx) el.classList.add('drag-over');
        });
        el.addEventListener('dragleave', function () { el.classList.remove('drag-over'); });
        el.addEventListener('drop', function (ev) {
          ev.preventDefault();
          el.classList.remove('drag-over');
          if (dragSrcIdx < 0 || dragSrcIdx === idx) return;
          var moved = state.rules.splice(dragSrcIdx, 1)[0];
          state.rules.splice(idx, 0, moved);
          dragSrcIdx = -1;
          saveRulesQuiet(true);
        });
      }
    });
    MH.sync();
  }

  function moveRule(from, to) {
    if (to < 0 || to >= state.rules.length || from === to) return;
    var item = state.rules.splice(from, 1)[0];
    state.rules.splice(to, 0, item);
    saveRulesQuiet(false);
  }

  function updateRuleModalFields() {
    var idx = Number($('ruleModalIdx').value);
    var isEdit = idx >= 0;
    var t = $('ruleModalType').value;
    var isSrcDev = (t === 'src-ipc');
    $('ruleDeviceWrap').style.display = isSrcDev ? '' : 'none';
    $('ruleSingleWrap').style.display = (isEdit || isSrcDev) ? '' : 'none';
    $('ruleBatchWrap').style.display = (!isEdit && !isSrcDev) ? '' : 'none';
    if (isSrcDev) $('ruleModalValue').placeholder = '设备 IP，例如 10.10.0.17/32';
    else if (t === 'ipc') $('ruleModalValue').placeholder = '公网 IP 或 CIDR，例如 8.8.8.8/32';
    else if (t === 'keyword') $('ruleModalValue').placeholder = '域名关键词，例如 openai';
    else $('ruleModalValue').placeholder = '例如 googlevideo.com';
  }

  function populateRuleDeviceSelect(curVal) {
    var sel = $('ruleModalDevice');
    if (!sel) return;
    var html = '<option value="">-- 手动填写下方 IP 或从已发现设备选择 --</option>';
    state.deviceList.forEach(function (dv) {
      var cidr = dv.ip + '/32';
      html += '<option value="' + esc(cidr) + '">' + esc(dv.name) + ' (' + esc(dv.ip) + ')</option>';
    });
    sel.innerHTML = html;
    sel.value = curVal || '';
    sel.onchange = function () {
      if (sel.value) {
        $('ruleModalValue').value = sel.value;
        var ipBare = sel.value.replace(/\/32$/, '');
        if (!$('ruleModalLabel').value.trim() && state.deviceMap[ipBare]) {
          $('ruleModalLabel').value = '设备：' + state.deviceMap[ipBare].name;
        }
      }
    };
  }

  function openRuleModal(idx) {
    Promise.all([MH.ensureGroupNames(), MH.refreshDeviceMap(false)]).then(function () {
      var isEdit = idx >= 0;
      $('ruleModalIdx').value = isEdit ? String(idx) : '-1';
      MH.fillTargets($('ruleModalTarget'), isEdit ? state.rules[idx].target : 'PROXY', true);
      $('ruleModalType').value = isEdit ? (state.rules[idx].type || 'suffix') : 'suffix';
      $('ruleModalValue').value = isEdit ? state.rules[idx].value : '';
      $('ruleModalBatch').value = '';
      $('ruleModalLabel').value = isEdit ? (state.rules[idx].label || '') : '';
      populateRuleDeviceSelect(isEdit && state.rules[idx].type === 'src-ipc' ? state.rules[idx].value : '');
      updateRuleModalFields();
      MH.openHostModal('ruleModal', isEdit ? '编辑自定义规则' : '添加 / 批量导入自定义规则', false);
    });
  }

  // ---------------------------------------------------------------- 场景分流
  function checkSceneConflicts() {
    var seen = {};
    var conflicts = [];
    state.sceneRules.forEach(function (sc) {
      if (!sc.enabled) return;
      (sc.domains || []).forEach(function (dom) {
        var dlow = String(dom || '').toLowerCase();
        if (!dlow) return;
        if (seen[dlow] && seen[dlow].target !== sc.target) {
          conflicts.push('<code>' + esc(dlow) + '</code> 同时出现在「' + esc(seen[dlow].name) + '」与「' + esc(sc.name) + '」中，排在前面的场景会优先生效。');
        } else if (!seen[dlow]) {
          seen[dlow] = sc;
        }
      });
    });
    var box = $('sceneConflictHint');
    if (!box) return;
    if (conflicts.length) {
      box.style.display = '';
      box.innerHTML = '<b>域名重叠提示：</b>' + conflicts.join(' ');
    } else {
      box.style.display = 'none';
      box.innerHTML = '';
    }
  }

  function moveScene(from, to) {
    if (to < 0 || to >= state.sceneRules.length || from === to) return;
    var it = state.sceneRules.splice(from, 1)[0];
    state.sceneRules.splice(to, 0, it);
    saveSceneRules(false);
  }

  function renderSceneRules() {
    checkSceneConflicts();
    var rows = state.sceneRules.map(function (sc, i) {
      var n = (sc.domains || []).length;
      var html = '<div class="bar scene-bar' + (sc.enabled ? '' : ' off') + '" data-si="' + i + '">' +
        '<div class="bar-idx">' + (i + 1) + '</div>' +
        '<div class="bar-main">' +
          '<div class="bar-title">' + esc(sc.name) + '</div>' +
          '<div class="bar-meta">' +
            (sc.custom ? '<span class="src-pill">自定义</span>' : '') +
            (sc.description ? '<span class="bar-note">' + esc(sc.description) + '</span>' : '') +
            '<button type="button" class="dom-count-btn" data-sv="' + i + '">含 ' + n + ' 个域名 · 查看</button>' +
          '</div>' +
        '</div>' +
        '<div class="bar-target">' + targetPill('scene', i, sc.target) + '</div>' +
        '<div class="bar-ops">' +
          '<div class="row-actions">' +
            '<button type="button" class="btn ghost mini-btn sc-up" data-i="' + i + '" ' + (i === 0 ? 'disabled' : '') + ' title="上移">↑</button>' +
            '<button type="button" class="btn ghost mini-btn sc-down" data-i="' + i + '" ' + (i === state.sceneRules.length - 1 ? 'disabled' : '') + ' title="下移">↓</button>' +
          '</div>' +
          '<div class="row-actions">' +
            '<button type="button" class="btn ghost mini-btn sc-edit" data-i="' + i + '">编辑</button>' +
            (sc.custom ? '<button type="button" class="btn ghost mini-btn sc-del" data-i="' + i + '">删除</button>' : '') +
            '<input type="checkbox" class="toggle sc-en" data-i="' + i + '" ' + (sc.enabled ? 'checked' : '') + ' title="启用/停用">' +
          '</div>' +
        '</div>' +
        '</div>';
      return { idx: i, html: html };
    });

    renderBlock('sceneRulesList', 'sceneRulesPager', view.scenes, rows, '暂无场景分流');

    var wrap = $('sceneRulesList');
    Array.prototype.forEach.call(wrap.querySelectorAll('.bar[data-si]'), function (el) {
      var i = Number(el.getAttribute('data-si'));
      var up = el.querySelector('.sc-up');
      if (up) up.onclick = function () { moveScene(i, i - 1); };
      var dn = el.querySelector('.sc-down');
      if (dn) dn.onclick = function () { moveScene(i, i + 1); };
      var ed = el.querySelector('.sc-edit');
      if (ed) ed.onclick = function () { openSceneModal(i); };
      var dl = el.querySelector('.sc-del');
      if (dl) dl.onclick = function () {
        MH.askConfirm({
          title: '删除自定义场景',
          message: '确定删除场景「' + state.sceneRules[i].name + '」？',
          okText: '删除',
          danger: true,
          onConfirm: function () { state.sceneRules.splice(i, 1); saveSceneRules(true); }
        });
      };
      var en = el.querySelector('.sc-en');
      if (en) en.onchange = function (e) { state.sceneRules[i].enabled = e.target.checked; saveSceneRules(false); };
      var tp = el.querySelector('[data-tpk="scene"]');
      if (tp) tp.onclick = function () { openTargetPicker('scene', i); };
      var vc = el.querySelector('[data-sv]');
      if (vc) vc.onclick = function () { openSceneView(i); };
    });
    MH.sync();
  }

  function openSceneModal(idx) {
    MH.ensureGroupNames().then(function () {
      var isEdit = idx >= 0;
      var sc = isEdit ? state.sceneRules[idx] : null;
      $('sceneModalIdx').value = isEdit ? String(idx) : '-1';
      $('sceneModalName').value = sc ? sc.name : '';
      $('sceneModalDesc').value = sc ? (sc.description || '') : '';
      MH.fillTargets($('sceneModalTarget'), sc ? sc.target : 'PROXY', true);
      $('sceneModalDomains').value = sc ? (sc.domains || []).join('\n') : '';
      MH.openHostModal('sceneModal', isEdit ? ('编辑场景：' + sc.name) : '新建自定义场景分流', false);
    });
  }

  // 场景详情：域名清单在弹窗里看，不再挤在长条里
  function openSceneView(idx) {
    var sc = state.sceneRules[idx];
    if (!sc) return;
    $('svIndex').value = String(idx);
    var doms = sc.domains || [];
    $('svSummary').innerHTML =
      '<div class="rv-name">' + esc(sc.name) + '</div>' +
      '<div class="rv-tags">' +
        '<span class="badge ' + (sc.enabled ? 'green' : 'muted') + '">' + (sc.enabled ? '已启用' : '已停用') + '</span>' +
        '<span class="badge blue">走向 ' + esc(MH.targetLabel(sc.target)) + '</span>' +
        '<span class="badge muted">' + doms.length + ' 个域名</span>' +
      '</div>' +
      (sc.description ? '<div class="mini-muted" style="margin-top:6px">' + esc(sc.description) + '</div>' : '');
    $('svSearch').value = '';
    renderSceneDomains('');
    $('svBtnEdit').onclick = function () { MH.closeHostModal('sceneViewModal'); openSceneModal(idx); };
    $('svBtnCopy').onclick = function () { copyText(doms.join('\n'), doms.length + ' 个域名已复制'); };
    $('svSearch').oninput = function () { renderSceneDomains($('svSearch').value.trim().toLowerCase()); };
    MH.openHostModal('sceneViewModal', '场景域名详情', true);
  }

  function renderSceneDomains(q) {
    var idx = Number($('svIndex').value);
    var sc = state.sceneRules[idx];
    if (!sc) return;
    var allDoms = sc.domains || [];
    var doms = allDoms.filter(function (dd) {
      return !q || String(dd).toLowerCase().indexOf(q) >= 0;
    });
    var cntEl = $('svCountText');
    if (cntEl) cntEl.textContent = q ? ('筛选出 ' + doms.length + ' / ' + allDoms.length + ' 个域名') : ('共 ' + allDoms.length + ' 个域名（全部列出）');
    var html = doms.map(function (dd, k) {
      return '<div class="sv-dom-row"><span class="sv-dom-idx">' + (k + 1) + '</span><code class="sv-dom-name">' + esc(dd) + '</code></div>';
    }).join('');
    $('svList').innerHTML = html || '<div class="sv-dom-empty">没有匹配的域名</div>';
  }

  function saveSceneRules(msg) {
    return MH.api('api/scene-rules/save', { scene_rules: state.sceneRules }).then(function () {
      renderSceneRules();
      if (MH.refreshRuleConflicts) MH.refreshRuleConflicts();
      if (MH.refreshOverview) MH.refreshOverview();
      if (msg !== false) MH.toast('场景分流已保存并热生效', 'ok');
    }).catch(function (e) { MH.toast('保存失败：' + e.message, 'err'); });
  }

  function copyText(text, okMsg) {
    if (navigator.clipboard && navigator.clipboard.writeText) {
      navigator.clipboard.writeText(text).then(function () { MH.toast(okMsg || '已复制', 'ok'); })
        .catch(function () { MH.toast('复制失败，请手动选择文本', 'err'); });
      return;
    }
    var ta = document.createElement('textarea');
    ta.value = text;
    document.body.appendChild(ta);
    ta.select();
    try { document.execCommand('copy'); MH.toast(okMsg || '已复制', 'ok'); } catch (_) { MH.toast('复制失败', 'err'); }
    document.body.removeChild(ta);
  }

  // ---------------------------------------------------------------- 远程规则库
  function moveRP(from, to) {
    if (to < 0 || to >= state.ruleProviders.length || from === to) return;
    var it = state.ruleProviders.splice(from, 1)[0];
    state.ruleProviders.splice(to, 0, it);
    saveRuleProviders(true);
  }

  function renderRuleProviders() {
    var active = state.ruleProviders.filter(function (rp) { return rp.enabled; }).length;
    var ac = $('rpActiveCount');
    if (ac) ac.textContent = active + ' 启用';

    var rows = state.ruleProviders.map(function (rp, idx) {
      var st = state.rpProviderState[rp.id] || {};
      var info = rp.meta || {};
      var meta = [];
      if (st.count !== undefined && st.count > 0) meta.push('<span class="badge green">' + st.count.toLocaleString() + ' 条已加载</span>');
      else meta.push('<span class="badge muted">' + (rp.enabled ? '待加载' : '未启用') + '</span>');
      if (rp.custom) meta.push('<span class="src-pill">自定义</span>');
      meta.push('<span class="rule-type-pill">' + (rp.behavior === 'ipcidr' ? 'IP 网段' : '域名') + '</span>');
      if (info.viewable === false) meta.push('<span class="badge amber">无明文源</span>');
      if (st.updated_at && String(st.updated_at).indexOf('001-') !== 0) {
        var dt = new Date(st.updated_at);
        if (!isNaN(dt.getTime())) meta.push('<span class="bar-note">更新于 ' + dt.toLocaleTimeString() + '</span>');
      }

      var html = '<div class="bar rp-bar' + (rp.enabled ? ' active' : '') + '" data-ri="' + idx + '">' +
        '<div class="bar-idx">' + (idx + 1) + '</div>' +
        '<div class="bar-main">' +
          '<div class="bar-title">' + esc(rp.name) + '</div>' +
          '<div class="bar-meta">' + meta.join('') + '</div>' +
          (rp.description ? '<div class="bar-desc" title="' + esc(rp.description) + '">' + esc(rp.description) + '</div>' : '') +
        '</div>' +
        '<div class="bar-target">' + targetPill('rp', idx, rp.target) + '</div>' +
        '<div class="bar-ops">' +
          '<div class="row-actions">' +
            '<button type="button" class="btn ghost mini-btn rp-up" data-i="' + idx + '" ' + (idx === 0 ? 'disabled' : '') + ' title="上移">↑</button>' +
            '<button type="button" class="btn ghost mini-btn rp-down" data-i="' + idx + '" ' + (idx === state.ruleProviders.length - 1 ? 'disabled' : '') + ' title="下移">↓</button>' +
          '</div>' +
          '<div class="row-actions">' +
            '<button type="button" class="btn mini-btn rp-view" data-i="' + idx + '">查看规则</button>' +
            '<button type="button" class="btn ghost mini-btn rp-edit" data-i="' + idx + '">编辑</button>' +
            '<button type="button" class="btn ghost mini-btn rp-update" data-i="' + idx + '" title="仅重新下载这一条规则集">更新</button>' +
            (info.restorable ? '<button type="button" class="btn ghost mini-btn rp-reset" data-i="' + idx + '">还原默认</button>' : '') +
            (rp.custom ? '<button type="button" class="btn ghost mini-btn rp-del" data-i="' + idx + '">删除</button>' : '') +
            '<input type="checkbox" class="toggle rp-en" data-i="' + idx + '" ' + (rp.enabled ? 'checked' : '') + ' title="启用/停用">' +
          '</div>' +
        '</div>' +
        '</div>';
      return { idx: idx, html: html };
    });

    renderBlock('rpGrid', 'rpPager', view.rp, rows, '尚未启用任何远程规则集');

    var wrap = $('rpGrid');
    Array.prototype.forEach.call(wrap.querySelectorAll('.bar[data-ri]'), function (el) {
      var idx = Number(el.getAttribute('data-ri'));
      var rp = state.ruleProviders[idx];
      if (!rp) return;
      var up = el.querySelector('.rp-up');
      if (up) up.onclick = function () { moveRP(idx, idx - 1); };
      var dn = el.querySelector('.rp-down');
      if (dn) dn.onclick = function () { moveRP(idx, idx + 1); };
      var en = el.querySelector('.rp-en');
      if (en) en.onchange = function (e) {
        var on = e.target.checked;
        el.classList.toggle('active', on);
        saveRuleProviderFields(rp.id, { enabled: on }, on ? '规则集已启用' : '规则集已停用');
      };
      var tp = el.querySelector('[data-tpk="rp"]');
      if (tp) tp.onclick = function () { openTargetPicker('rp', idx); };
      var vw = el.querySelector('.rp-view');
      if (vw) vw.onclick = function () { openRPView(idx); };
      var ed = el.querySelector('.rp-edit');
      if (ed) ed.onclick = function () { openRPEditModal(idx); };
      var ud = el.querySelector('.rp-update');
      if (ud) ud.onclick = function () {
        MH.setBtnLoading(ud, true, '更新中');
        MH.api('api/rule-provider/update', { id: rp.id }).then(function (res) {
          MH.toast((res && res.message) || '规则集已重新下载', 'ok');
          setTimeout(function () { if (state.currentTab === 'rules') loadRules(); }, 2500);
        }).catch(function (e) { MH.toast('更新失败：' + e.message, 'err'); })
          .finally(function () { ud.disabled = false; ud.textContent = '更新'; });
      };
      var rs = el.querySelector('.rp-reset');
      if (rs) rs.onclick = function () {
        MH.askConfirm({
          title: '还原规则集默认',
          message: '将把「' + rp.name + '」的数据源链接、规则类型与说明恢复为插件内置的官方默认值。\n' +
            '你设置的走向分组与启用状态会保留，并立即重新下载该规则集。确定继续？',
          okText: '还原默认',
          onConfirm: function () {
            MH.api('api/rule-providers/reset', { id: rp.id }).then(function (res) {
              MH.toast((res && res.message) || '已还原默认设置', 'ok');
              loadRules();
            }).catch(function (e) { MH.toast('还原失败：' + e.message, 'err'); });
          }
        });
      };
      var dl = el.querySelector('.rp-del');
      if (dl) dl.onclick = function () {
        MH.askConfirm({
          title: '删除自定义规则集',
          message: '确定删除远程规则集「' + rp.name + '」？',
          okText: '删除',
          danger: true,
          onConfirm: function () { state.ruleProviders.splice(idx, 1); saveRuleProviders(true); }
        });
      };
    });

    var dsel = $('rpDefaultTarget');
    if (dsel) {
      MH.fillTargets(dsel, state.defaultTarget, false);
      dsel.onchange = function (e) {
        state.defaultTarget = e.target.value;
        saveRulesQuiet(false).then(function () {
          MH.api('api/cache/fakeip/flush', {}).catch(function () {});
          MH.toast('兜底策略已切换为 ' + MH.targetLabel(state.defaultTarget) + '（已同步清理 Fake-IP 缓存）', 'ok');
        });
      };
    }
    MH.sync();
  }

  function openRPEditModal(idx) {
    var rp = state.ruleProviders[idx];
    if (!rp) return;
    MH.ensureGroupNames().then(function () {
      $('reId').value = rp.id;
      $('reName').value = rp.name || '';
      $('reDesc').value = rp.description || '';
      $('reUrl').value = rp.url || '';
      $('reBehavior').value = rp.behavior === 'ipcidr' ? 'ipcidr' : 'domain';
      $('reVia').value = rp.download_via === 'DIRECT' ? 'DIRECT' : 'PROXY';
      MH.fillTargets($('reTarget'), rp.target || 'PROXY', true);
      MH.openHostModal('rpEditModal', '编辑规则集：' + rp.name, false);
    });
  }

  // ---- 规则明细查看（上游明文清单，服务端分页） ----
  var rv = { id: '', offset: 0, limit: 200, q: '', total: 0, busy: false };

  function openRPView(idx) {
    var rp = state.ruleProviders[idx];
    if (!rp) return;
    rv.id = rp.id;
    rv.offset = 0;
    rv.q = '';
    var searchEl = $('rvSearch');
    if (searchEl) searchEl.value = '';
    $('rvHint').innerHTML = '正在读取「' + esc(rp.name) + '」的规则清单，首次需从上游拉取明文，可能耗时几秒…';
    $('rvList').innerHTML = '<div class="empty">加载中…</div>';
    $('rvPager').innerHTML = '';
    $('rvFoot').textContent = '';
    $('rvSummary').innerHTML = '<div class="rv-name">' + esc(rp.name) + '</div><div class="rv-tags"><span class="badge muted">读取中…</span></div>';
    MH.openHostModal('rpViewModal', '规则集明细：' + rp.name, true);
    loadRPEntries(false);
  }

  function loadRPEntries(refresh) {
    if (rv.busy) return;
    rv.busy = true;
    var btn = $('rvBtnReload');
    if (btn) { btn.disabled = true; btn.textContent = refresh ? '拉取中…' : '重新拉取'; }
    var url = 'api/rule-provider/entries?id=' + encodeURIComponent(rv.id) +
      '&offset=' + rv.offset + '&limit=' + rv.limit +
      (rv.q ? '&q=' + encodeURIComponent(rv.q) : '') + (refresh ? '&refresh=1' : '');

    MH.api(url).then(function (res) {
      rv.busy = false;
      var p = res.provider || {};
      rv.total = res.total || 0;
      var diff = res.live_count && res.total && Math.abs(res.live_count - res.total) > Math.max(20, res.total * 0.05);
      $('rvSummary').innerHTML =
        '<div class="rv-name">' + esc(p.name || '') + '</div>' +
        '<div class="rv-tags">' +
          '<span class="badge blue">明文清单 ' + (res.total || 0).toLocaleString() + ' 条</span>' +
          '<span class="badge ' + (res.live_count ? 'green' : 'muted') + '">内核生效 ' + (res.live_count || 0).toLocaleString() + ' 条</span>' +
          '<span class="badge muted">' + (p.behavior === 'ipcidr' ? 'IP 网段' : '域名') + '</span>' +
          '<span class="badge ' + (p.target === 'DIRECT' ? 'green' : 'violet') + '">走向 ' + esc(MH.targetLabel(p.target)) + '</span>' +
        '</div>' +
        '<div class="mini-muted rv-src" title="' + esc(p.list_url || '') + '">明文源：' + esc(p.list_url || '') + '</div>';

      $('rvHint').innerHTML = diff
        ? '<span class="badge amber">清单与内核生效条数有差异</span> 上游明文是归一化后的紧凑集合（合并子域、去重），内核按前缀树计数口径不同，属正常现象。'
        : '清单来自上游明文（与 .mrs 同源），已缓存到内存盘，二次打开秒开。';

      var items = res.items || [];
      if (!items.length) {
        $('rvList').innerHTML = '<div class="empty">' + (rv.q ? '没有匹配「' + esc(rv.q) + '」的条目' : '该规则集暂无可展示的条目') + '</div>';
      } else {
        var html = '';
        items.forEach(function (it, k) {
          var kind = entryKind(it);
          html += '<div class="rv-row"><span class="rv-no">' + (rv.offset + k + 1) + '</span>' +
            '<span class="rv-kind ' + kind.cls + '">' + kind.label + '</span>' +
            '<span class="rv-val mono">' + esc(it) + '</span>' +
            '<button type="button" class="btn ghost mini-btn rv-add" data-v="' + esc(it) + '" title="为该条目加一条更高优先级的自定义规则">加规则</button></div>';
        });
        $('rvList').innerHTML = html;
        Array.prototype.forEach.call($('rvList').querySelectorAll('.rv-add'), function (b) {
          b.onclick = function () { quickAddFromEntry(b.getAttribute('data-v'), p.target); };
        });
      }
      renderRVPager(res);
      $('rvFoot').textContent = '第 ' + (rv.offset + 1) + ' – ' + (rv.offset + items.length) + ' 条 / 共 ' + rv.total.toLocaleString() + ' 条';
      MH.sync();
    }).catch(function (e) {
      rv.busy = false;
      $('rvList').innerHTML = '<div class="empty">读取失败：' + esc(e.message) + '</div>';
      $('rvHint').innerHTML = '该规则集的数据源可能不是可解析的文本格式，或当前网络无法访问上游。';
    }).finally(function () {
      if (btn) { btn.disabled = false; btn.textContent = '重新拉取'; }
    });
  }

  function entryKind(v) {
    var s = String(v || '');
    if (s.indexOf('+.') === 0) return { cls: 'suffix', label: '后缀' };
    if (s.indexOf('*.') === 0) return { cls: 'wild', label: '通配' };
    if (s.indexOf('/') > 0) return { cls: 'cidr', label: '网段' };
    if (s.indexOf('.') > 0) return { cls: 'exact', label: '精确' };
    return { cls: 'other', label: '条目' };
  }

  function renderRVPager(res) {
    var pages = Math.max(1, Math.ceil((res.total || 0) / rv.limit));
    var cur = Math.floor(rv.offset / rv.limit);
    var el = $('rvPager');
    if (!el) return;
    if (pages <= 1) { el.innerHTML = ''; return; }
    el.innerHTML = '<span class="pager-info">第 ' + (cur + 1) + ' / ' + pages + ' 页</span>' +
      '<span class="pager-nav">' +
      '<button type="button" class="pg-btn" data-rvp="' + (cur - 1) + '" ' + (cur === 0 ? 'disabled' : '') + '>‹</button>' +
      pageNumbersRV(cur, pages) +
      '<button type="button" class="pg-btn" data-rvp="' + (cur + 1) + '" ' + (cur >= pages - 1 ? 'disabled' : '') + '>›</button>' +
      '</span>';
    Array.prototype.forEach.call(el.querySelectorAll('[data-rvp]'), function (b) {
      b.onclick = function () {
        var n = Number(b.getAttribute('data-rvp'));
        if (n < 0) return;
        rv.offset = n * rv.limit;
        loadRPEntries(false);
      };
    });
  }

  function pageNumbersRV(cur, pages) {
    var keep = {};
    [0, 1, cur - 1, cur, cur + 1, pages - 2, pages - 1].forEach(function (n) {
      if (n >= 0 && n < pages) keep[n] = 1;
    });
    var keys = Object.keys(keep).map(Number).sort(function (a, b) { return a - b; });
    var out = '', prev = -2;
    keys.forEach(function (n) {
      if (n - prev > 1) out += '<span class="pg-gap">…</span>';
      out += '<button type="button" class="pg-num' + (n === cur ? ' on' : '') + '" data-rvp="' + n + '">' + (n + 1) + '</button>';
      prev = n;
    });
    return out;
  }

  // 上游 .mrs 本身不可改写，用更高优先级的自定义规则覆盖单条
  function quickAddFromEntry(raw, rpTarget) {
    var value = String(raw || '').trim();
    var type = 'domain';
    if (value.indexOf('+.') === 0) { value = value.slice(2); type = 'suffix'; }
    else if (value.indexOf('*.') === 0) { value = value.slice(2); type = 'suffix'; }
    else if (value.indexOf('/') > 0) { type = 'ipc'; }

    var suggest = rpTarget === 'DIRECT' ? 'PROXY' : 'DIRECT';
    MH.askConfirm({
      title: '为该条目添加覆盖规则',
      message: '远程规则集的条目由上游维护，不能直接改写。\n' +
        '可以新增一条优先级更高的自定义规则来覆盖它：\n\n' +
        '· 匹配方式：' + (TYPE_NAMES[type] || type) + '\n' +
        '· 内容：' + value + '\n' +
        '· 建议走向：' + MH.targetLabel(suggest) + '（与当前规则集走向相反）\n\n' +
        '确定加入「① 自定义规则」顶部并立即生效？',
      okText: '加入规则',
      onConfirm: function () {
        MH.api('api/rules/add', {
          type: type, value: value, target: suggest, label: '覆盖规则集条目'
        }).then(function () {
          MH.toast('已置顶新增覆盖规则并热生效', 'ok');
          view.rules.collapsed = false;
          loadRules();
          if (MH.refreshOverview) MH.refreshOverview();
        }).catch(function (e) { MH.toast('添加失败：' + e.message, 'err'); });
      }
    });
  }

  // ---------------------------------------------------------------- 加载
  function loadRules() {
    return Promise.all([
      MH.api('api/rule-providers'),
      MH.api('api/rule-providers/list').catch(function () { return null; }),
      MH.api('api/rules'),
      MH.api('api/scene-rules'),
      MH.api('api/device-policies'),
      MH.refreshDeviceMap(false),
      MH.api('api/core-settings').catch(function () { return {}; }),
      MH.api('api/overview').catch(function () { return {}; })
    ]).then(function (res) {
      renderRulePolicyModule(res[6] || {}, res[7] || {});
      state.ruleProviders = res[0].rule_providers || [];
      state.rpProviderState = res[0].provider_state || {};
      var meta = {};
      ((res[1] && res[1].providers) || []).forEach(function (p) { meta[p.id] = p; });
      state.ruleProviders.forEach(function (rp) { rp.meta = meta[rp.id] || {}; });

      state.rules = (res[2].rules || []).map(function (r) { if (r.enabled === undefined) r.enabled = true; return r; });
      state.defaultTarget = res[2].default_target || 'DIRECT';
      state.sceneRules = res[3].scene_rules || [];
      state.devicePolicies = (res[4].device_policies || []).map(function (dp) { if (dp.enabled === undefined) dp.enabled = true; return dp; });
      renderRuleProviders();
      renderDevicePolicies();
      renderRulesTable();
      renderSceneRules();
      if (MH.refreshRuleConflicts) MH.refreshRuleConflicts();
    }).catch(function (e) { MH.toast(e.message, 'err'); });
  }

  // ---------------------------------------------------------------- 分流模式与自定义域名规则模块
  var lastRulePolicyState = {
    mode: 'custom', whitelist: false, target: 'DIRECT', coreMode: 'rule',
    ruleProxyTarget: 'PROXY', directOverrides: [], proxyOverrides: [],
    directGames: false, communityBuiltinOff: false
  };
  // In-memory draft for the open main policy modal.
  var rpDraft = { directList: [], proxyList: [], communitySources: [] };
  var csSourcesCache = [];
  var csStateCache = {};
  var csBuiltinCount = 0;

  function proxyGroupNames() {
    var gs = (state.groupNames || []).filter(function (g) {
      return g && g !== 'DIRECT' && g !== 'REJECT' && g !== 'GLOBAL';
    });
    if (!gs.length) gs = ['PROXY'];
    return gs;
  }

  function isValidOverrideDomain(d) {
    if (!d || d.length < 3 || d.length > 253 || d.indexOf('.') < 0) return false;
    if (/^[0-9.]+$/.test(d)) return false;
    return /^(?:[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/.test(d);
  }

  function parseOverrideText(raw) {
    var out = [];
    var seen = {};
    var invalid = [];
    function pushTok(exact, tok) {
      tok = String(tok || '').trim().toLowerCase();
      tok = tok.replace(/^\+\./, '').replace(/^\*\./, '').replace(/^\./, '').replace(/\.$/, '');
      if (!isValidOverrideDomain(tok)) { invalid.push(tok || '(空)'); return; }
      var key = (exact ? '=' : '') + tok;
      if (!seen[key]) { seen[key] = true; out.push(key); }
    }
    String(raw || '').split(/\r?\n/).forEach(function (line) {
      line = line.trim();
      if (!line || line.charAt(0) === '#') return;
      var hi = line.indexOf(' #');
      if (hi >= 0) line = line.slice(0, hi).trim();
      var comma = line.indexOf(',');
      if (comma > 0) {
        var head = line.slice(0, comma).trim().toUpperCase();
        if (head === 'DOMAIN' || head === 'DOMAIN-SUFFIX') {
          var rest = line.slice(comma + 1).trim();
          var next = rest.indexOf(',');
          if (next >= 0) rest = rest.slice(0, next).trim();
          pushTok(head === 'DOMAIN', rest);
          return;
        }
      }
      line.split(/[\s,，]+/).forEach(function (tok) {
        tok = tok.trim().toLowerCase();
        if (!tok || tok.charAt(0) === '#') return;
        var exact = false;
        if (tok.indexOf('=') === 0) { exact = true; tok = tok.slice(1); }
        pushTok(exact, tok);
      });
    });
    return { list: out, invalid: invalid };
  }

  function parseRuleFileText(text) {
    var added = [];
    var skipped = 0;
    String(text || '').split(/\r?\n/).forEach(function (raw) {
      raw = raw.trim();
      if (!raw || /^#/.test(raw) || /^payload:/i.test(raw)) return;
      raw = raw.replace(/^-\s+/, '').replace(/^['"]|['"]$/g, '').trim();
      if (!raw) return;
      var parts = raw.split(',').map(function (v) { return v.trim(); });
      var type = '', dom = '';
      if (parts.length >= 2) {
        type = parts[0].toUpperCase();
        if (type !== 'DOMAIN' && type !== 'DOMAIN-SUFFIX') { skipped++; return; }
        dom = parts[1];
      } else {
        if (/^\+?\./.test(dom = parts[0])) {
          // e.g. +.example.com domain-pattern shorthand
          dom = dom.replace(/^\+?\./, '');
          if (isValidOverrideDomain(dom)) { added.push(dom); } else { skipped++; }
          return;
        }
        dom = parts[0];
      }
      dom = String(dom || '').toLowerCase().replace(/^(?:\+|\*)\./, '').replace(/^\./, '').replace(/\.$/, '');
      if (!isValidOverrideDomain(dom)) { skipped++; return; }
      added.push((type === 'DOMAIN' ? '=' : '') + dom);
    });
    return { added: added, skipped: skipped };
  }

  function policyModeRadios() {
    var list = [];
    Array.prototype.forEach.call(document.querySelectorAll('input[name="rpPolicyMode"]'), function (r) { list.push(r); });
    var hd = MH.getHostDoc ? MH.getHostDoc() : null;
    if (hd && hd !== document) {
      Array.prototype.forEach.call(hd.querySelectorAll('input[name="rpPolicyMode"]'), function (r) { if (list.indexOf(r) < 0) list.push(r); });
    }
    return list;
  }

  function buildTargetOptions(includeDirect, includeReject) {
    var html = '';
    if (includeDirect) html += '<option value="DIRECT">直连 (DIRECT)</option>';
    proxyGroupNames().forEach(function (g) {
      html += '<option value="' + esc(g) + '">' + esc(g) + '</option>';
    });
    if (includeReject) html += '<option value="REJECT">拦截 (REJECT)</option>';
    return html;
  }

  function renderTagsPreview(containerId, list, maxShow) {
    var box = $(containerId);
    if (!box) return;
    var items = list || [];
    if (!items.length) {
      box.innerHTML = '<span class="rp-empty-tip">暂未配置域名，点击右上角「管理列表」添加</span>';
      return;
    }
    var cap = maxShow || 6;
    var html = '';
    items.slice(0, cap).forEach(function (item) {
      var exact = item.indexOf('=') === 0;
      var dom = exact ? item.slice(1) : item;
      html += '<span class="rp-tag' + (exact ? ' exact' : '') + '" title="' + esc(item) + '">' + (exact ? '=' : '') + esc(dom) + '</span>';
    });
    if (items.length > cap) html += '<span class="rp-tag">+' + (items.length - cap) + ' 更多</span>';
    box.innerHTML = html;
  }

  function renderRulePolicyModule(cs, ov) {
    var coreMode = (ov && ov.core_mode) || 'rule';
    var target = (cs && cs.default_target) || state.defaultTarget || 'DIRECT';
    var mode = (cs && cs.rule_policy_mode) || '';
    var wl = !!(cs && cs.whitelist_mode) && coreMode === 'rule';
    if (wl) mode = 'whitelist';
    if (!mode) mode = (target !== 'DIRECT' && target !== 'REJECT') ? 'outside' : 'custom';
    var overs = (cs && cs.direct_overrides) || [];
    var povers = (cs && cs.proxy_overrides) || [];
    var dg = !!(cs && cs.direct_games);
    var builtinOff = !!(cs && cs.community_builtin_off);
    var rpt = (cs && cs.rule_proxy_target) || 'PROXY';
    var csSources = (cs && cs.community_sources) || [];
    var csEnabled = csSources.filter(function (s) { return s.enabled; }).length;
    lastRulePolicyState = {
      mode: mode, whitelist: wl, target: target, coreMode: coreMode,
      ruleProxyTarget: rpt, directOverrides: overs.slice(), proxyOverrides: povers.slice(),
      directGames: dg, communityBuiltinOff: builtinOff
    };

    var badge = $('rulePolicyModeBadge');
    var desc = $('rulePolicyModeDesc');
    if (coreMode === 'global') {
      if (badge) badge.textContent = '全局代理模式（内核总开关）';
      if (desc) desc.textContent = '当前处于全局代理模式（顶部已切换为全局），直连例外仍会保留直连；切换回规则分流后可使用分流模式。';
    } else if (coreMode === 'direct') {
      if (badge) badge.textContent = '直连模式（分流已关闭）';
      if (desc) desc.textContent = '当前处于直连模式（代理总开关已关闭），保存分流设置时会自动切回规则分流。';
    } else if (mode === 'whitelist') {
      if (badge) badge.textContent = '社区代理列表，其他直连';
      if (desc) desc.textContent = '命中代理规则库与社区代理源的目标走代理（出口 ' + rpt + '），其余未命中一律真实 IP 直连，保留住宅 IP 与 FFE 满速。';
    } else if (mode === 'outside') {
      if (badge) badge.textContent = '国内域名直连，其他代理';
      if (desc) desc.textContent = '命中直连例外、国内域名库与内置国内直连保护的目标直连，其余未命中目标默认走兜底「' + target + '」。';
    } else {
      if (badge) badge.textContent = '默认规则分流，保留直连例外';
      if (desc) desc.textContent = '按自定义规则、场景与规则库逐条匹配，未命中走兜底「' + target + '」；直连例外与额外代理始终优先生效。';
    }
    var bBadge = $('rulePolicyBuiltinBadge');
    if (bBadge) {
      if (mode === 'whitelist') {
        bBadge.style.display = '';
        var parts = [];
        if (!builtinOff) parts.push('内置社区列表');
        if (csEnabled > 0) parts.push('在线规则源 ' + csEnabled + ' 个');
        bBadge.textContent = parts.length ? '代理来源：' + parts.join(' + ') : '未启用社区代理源';
      } else {
        bBadge.style.display = 'none';
      }
    }
    var gBadge = $('rulePolicyGamesBadge');
    if (gBadge) {
      if (dg) { gBadge.style.display = ''; gBadge.textContent = '游戏平台直连'; }
      else { gBadge.style.display = 'none'; }
    }
    if ($('rulePolicyExceptCount')) $('rulePolicyExceptCount').textContent = String(overs.length);
    if ($('rulePolicyProxyCount')) $('rulePolicyProxyCount').textContent = String(povers.length);
    if ($('rulePolicyExceptPreview')) {
      $('rulePolicyExceptPreview').textContent = overs.length ? '直连：' + overs.slice(0, 5).join('、') + (overs.length > 5 ? ' …' : '') : '未配置例外域名';
    }
    if ($('rulePolicyProxyPreview')) {
      $('rulePolicyProxyPreview').textContent = povers.length ? '额外代理：' + povers.slice(0, 5).join('、') + (povers.length > 5 ? ' …' : '') : '';
    }
  }

  function currentRpMode() {
    var m = 'custom';
    policyModeRadios().forEach(function (r) { if (r.checked) m = r.value; });
    return m;
  }

  function selectPolicyModeCard(mode) {
    policyModeRadios().forEach(function (r) { r.checked = (r.value === mode); });
    updatePolicyModalFields();
  }

  function updatePolicyModalFields() {
    var mode = currentRpMode();
    var cards = Array.prototype.slice.call(document.querySelectorAll('[data-rp-choice]'));
    var hd = MH.getHostDoc ? MH.getHostDoc() : null;
    if (hd && hd !== document) {
      Array.prototype.forEach.call(hd.querySelectorAll('[data-rp-choice]'), function (c) {
        if (Array.prototype.indexOf.call(cards, c) < 0) cards.push(c);
      });
    }
    Array.prototype.forEach.call(cards, function (card) {
      var on = card.getAttribute('data-rp-choice') === mode;
      card.classList.toggle('rp-active', on);
      card.setAttribute('aria-checked', on ? 'true' : 'false');
    });

    var csRow = $('rpCommunityOptRow');
    if (csRow) csRow.style.display = (mode === 'whitelist') ? '' : 'none';

    var sel = $('rpPolicyDefaultSel');
    var lbl = $('rpPolicyTargetLabel');
    if (sel && lbl) {
      var groups = proxyGroupNames();
      var cur = '';
      if (mode === 'whitelist') {
        lbl.textContent = '命中代理分组';
        sel.innerHTML = buildTargetOptions(false, false);
        cur = lastRulePolicyState.ruleProxyTarget || 'PROXY';
        if (groups.indexOf(cur) < 0) cur = groups[0];
      } else if (mode === 'outside') {
        lbl.textContent = '兜底代理分组';
        sel.innerHTML = buildTargetOptions(false, false);
        cur = lastRulePolicyState.target;
        if (!cur || cur === 'DIRECT' || cur === 'REJECT' || groups.indexOf(cur) < 0) cur = lastRulePolicyState.ruleProxyTarget || 'PROXY';
        if (groups.indexOf(cur) < 0) cur = groups[0];
      } else {
        lbl.textContent = '未命中兜底';
        sel.innerHTML = buildTargetOptions(true, true);
        cur = lastRulePolicyState.target || 'DIRECT';
        if (cur !== 'DIRECT' && cur !== 'REJECT' && groups.indexOf(cur) < 0) cur = 'DIRECT';
      }
      sel.value = cur;
      if (MH.syncDialogSelects) MH.syncDialogSelects();
    }
  }

  function updateMainDraftPreviews() {
    if ($('rpProxyCountBadge')) $('rpProxyCountBadge').textContent = String(rpDraft.proxyList.length);
    if ($('rpDirectCountBadge')) $('rpDirectCountBadge').textContent = String(rpDraft.directList.length);
    renderTagsPreview('rpProxyTagsPreview', rpDraft.proxyList, 6);
    renderTagsPreview('rpDirectTagsPreview', rpDraft.directList, 6);
  }

  function renderCommunitySummaryInMainModal() {
    var cb = $('rpCommunityBuiltin');
    var builtinOn = cb ? cb.checked : !lastRulePolicyState.communityBuiltinOff;
    var list = rpDraft.communitySources || [];
    var enabledSources = list.filter(function (s) { return s.enabled; });
    if ($('rpCsEnabledBadge')) {
      $('rpCsEnabledBadge').textContent = enabledSources.length + ' 个在线源';
    }
    if ($('rpCsSummaryText')) {
      var parts = [];
      if (builtinOn) parts.push('内置离线列表 ' + (csBuiltinCount || 152) + ' 条');
      if (enabledSources.length) parts.push(enabledSources.length + ' 个在线源：' + enabledSources.slice(0, 3).map(function (s) { return s.name; }).join('、') + (enabledSources.length > 3 ? ' 等' : ''));
      if (!parts.length) parts.push('未启用任何社区代理列表源（仅自定义规则与规则库生效）');
      $('rpCsSummaryText').textContent = parts.join(' + ');
    }
  }

  function collectRulePolicyForm(validate) {
    var chosen = currentRpMode();
    if (validate) {
      // Validate current draft directly since lists are edited via structured modal.
      var directSet = {};
      var directParsed = [];
      rpDraft.directList.forEach(function (it) {
        var dom = it.replace(/^=/, '');
        if (!isValidOverrideDomain(dom)) return;
        var k = (it.charAt(0) === '=' ? '=' : '') + dom;
        if (!directSet[k]) { directSet[k] = true; directParsed.push(k); }
      });
      var proxySet = {};
      var proxyParsed = [];
      rpDraft.proxyList.forEach(function (it) {
        var dom = it.replace(/^=/, '');
        if (!isValidOverrideDomain(dom)) return;
        var k = (it.charAt(0) === '=' ? '=' : '') + dom;
        if (!proxySet[k] && !directSet[k]) { proxySet[k] = true; proxyParsed.push(k); }
      });
      rpDraft.directList = directParsed;
      rpDraft.proxyList = proxyParsed;
    }
    var selVal = ($('rpPolicyDefaultSel') && $('rpPolicyDefaultSel').value) || '';
    var groups = proxyGroupNames();
    var defaultTarget = selVal;
    var ruleProxyTarget = lastRulePolicyState.ruleProxyTarget || 'PROXY';
    if (chosen === 'whitelist') {
      defaultTarget = 'DIRECT';
      ruleProxyTarget = (selVal && groups.indexOf(selVal) >= 0) ? selVal : (groups.indexOf('PROXY') >= 0 ? 'PROXY' : groups[0]);
    } else if (chosen === 'outside') {
      if (!defaultTarget || defaultTarget === 'DIRECT' || defaultTarget === 'REJECT' || groups.indexOf(defaultTarget) < 0) {
        defaultTarget = groups.indexOf('PROXY') >= 0 ? 'PROXY' : groups[0];
      }
      ruleProxyTarget = defaultTarget;
    } else {
      if (!defaultTarget) defaultTarget = 'DIRECT';
      if (defaultTarget !== 'DIRECT' && defaultTarget !== 'REJECT' && groups.indexOf(defaultTarget) >= 0) ruleProxyTarget = defaultTarget;
      else ruleProxyTarget = groups.indexOf('PROXY') >= 0 ? 'PROXY' : groups[0];
    }
    var cb = $('rpCommunityBuiltin');
    var dg = $('rpDirectGames');
    var draft = {
      rule_policy_mode: chosen,
      whitelist_mode: chosen === 'whitelist',
      default_target: defaultTarget,
      rule_proxy_target: ruleProxyTarget,
      direct_overrides: rpDraft.directList.slice(),
      proxy_overrides: rpDraft.proxyList.slice(),
      direct_games: !!(dg && dg.checked),
      community_builtin_off: !(cb && cb.checked),
      community_sources: (rpDraft.communitySources || []).map(function (x) {
        return Object.assign({}, x, { enabled: !!x.enabled });
      })
    };
    return { draft: draft, mode: chosen, defaultTarget: defaultTarget, ruleProxyTarget: ruleProxyTarget };
  }

  // ---------------------------------------------------------------- 域名列表管理子弹窗
  var dlState = { kind: 'proxy', items: [], search: '', filter: 'all', editIdx: -1 };

  function syncDomainListToDraft() {
    var cleaned = [];
    var seen = {};
    dlState.items.forEach(function (it) {
      it = String(it || '').trim().toLowerCase();
      var exact = it.charAt(0) === '=';
      var dom = exact ? it.slice(1) : it;
      if (!isValidOverrideDomain(dom)) return;
      var key = (exact ? '=' : '') + dom;
      if (seen[key]) return;
      seen[key] = true;
      cleaned.push(key);
    });
    dlState.items = cleaned;
    if (dlState.kind === 'direct') {
      rpDraft.directList = cleaned.slice();
      var dSet = {};
      cleaned.forEach(function (x) { dSet[x] = true; });
      rpDraft.proxyList = rpDraft.proxyList.filter(function (x) { return !dSet[x]; });
    } else {
      rpDraft.proxyList = cleaned.slice();
      var dSet2 = {};
      rpDraft.directList.forEach(function (x) { dSet2[x] = true; });
      rpDraft.proxyList = rpDraft.proxyList.filter(function (x) { return !dSet2[x]; });
    }
    updateMainDraftPreviews();
  }

  function renderDomainListModal() {
    var body = $('dlTableBody');
    if (!body) return;
    if ($('dlDescText')) {
      $('dlDescText').textContent = dlState.kind === 'direct'
        ? '指定直连域名：优先级最高，强制直连并返回真实 IP，压过设备策略与所有代理规则。'
        : '额外代理域名：在白名单/规则分流下强制走代理，压过国内直连规则与直连规则库。';
    }
    var q = (dlState.search || '').toLowerCase();
    var filteredCount = 0;
    var rows = [];
    dlState.items.forEach(function (item, idx) {
      var exact = item.indexOf('=') === 0;
      var dom = exact ? item.slice(1) : item;
      if (dlState.filter === 'exact' && !exact) return;
      if (dlState.filter === 'suffix' && exact) return;
      if (q && dom.toLowerCase().indexOf(q) < 0) return;
      filteredCount++;
      rows.push('<tr>' +
        '<td class="mini-muted">' + filteredCount + '</td>' +
        '<td class="rp-td-domain" title="' + esc(dom) + '">' + esc(dom) + '</td>' +
        '<td><span class="dl-kind' + (exact ? ' exact' : '') + '">' + (exact ? '精确' : '后缀') + '</span></td>' +
        '<td class="rp-td-ops">' +
          '<button type="button" class="btn ghost mini-btn dl-edit-btn" data-dl-idx="' + idx + '">编辑</button>' +
          '<button type="button" class="btn ghost mini-btn dl-del-btn" data-dl-idx="' + idx + '">删除</button>' +
        '</td>' +
      '</tr>');
    });
    if ($('dlFilterSummary')) {
      $('dlFilterSummary').textContent = q || dlState.filter !== 'all'
        ? '共 ' + dlState.items.length + ' 条规则 · 当前筛选出 ' + filteredCount + ' 条'
        : '共 ' + dlState.items.length + ' 条规则';
    }
    body.innerHTML = rows.length ? rows.join('') :
      '<tr><td colspan="4" class="rp-td-empty">' +
      (dlState.items.length ? '没有符合当前筛选条件的域名，可清空搜索框或切换类型筛选' : '列表为空，可在上方输入框快速添加，或点击「+ 批量添加」「导入文件」') +
      '</td></tr>';

    Array.prototype.forEach.call(body.querySelectorAll('.dl-edit-btn'), function (b) {
      b.onclick = function (ev) {
        if (ev) ev.stopPropagation();
        var idx = Number(b.getAttribute('data-dl-idx'));
        var item = dlState.items[idx];
        if (item === undefined) return;
        dlState.editIdx = idx;
        var panel = $('dlInlineEdit');
        if (panel) panel.style.display = '';
        if ($('dlInlineEditTitle')) $('dlInlineEditTitle').textContent = '正在编辑：' + item.replace(/^=/, '');
        if ($('dlEditDomain')) $('dlEditDomain').value = item.replace(/^=/, '');
        if ($('dlEditKind')) $('dlEditKind').value = item.charAt(0) === '=' ? 'exact' : 'suffix';
        if ($('dlBatchPanel')) $('dlBatchPanel').style.display = 'none';
        if ($('dlEditDomain')) $('dlEditDomain').focus();
      };
    });
    Array.prototype.forEach.call(body.querySelectorAll('.dl-del-btn'), function (b) {
      b.onclick = function (ev) {
        if (ev) ev.stopPropagation();
        var idx = Number(b.getAttribute('data-dl-idx'));
        if (idx >= 0 && idx < dlState.items.length) {
          var removed = dlState.items[idx];
          dlState.items.splice(idx, 1);
          syncDomainListToDraft();
          renderDomainListModal();
        }
      };
    });
  }

  function openDomainListModal(kind) {
    dlState = {
      kind: kind === 'direct' ? 'direct' : 'proxy',
      items: (dlState.kind === 'direct' ? rpDraft.directList : rpDraft.proxyList).slice(),
      search: '', filter: 'all', editIdx: -1
    };
    if ($('dlSearchInput')) $('dlSearchInput').value = '';
    if ($('dlFilterKind')) $('dlFilterKind').value = 'all';
    if ($('dlQuickInput')) $('dlQuickInput').value = '';
    if ($('dlBatchPanel')) $('dlBatchPanel').style.display = 'none';
    if ($('dlInlineEdit')) $('dlInlineEdit').style.display = 'none';
    if ($('dlBatchText')) $('dlBatchText').value = '';
    renderDomainListModal();
    MH.openHostModal('ruleDomainListModal', dlState.kind === 'direct' ? '指定直连域名列表' : '额外代理域名列表', true);
  }

  function mergeIntoDomainList(target, items) {
    var seen = {};
    target.forEach(function (x) { seen[x] = true; });
    var added = 0;
    items.forEach(function (x) {
      if (!seen[x]) { seen[x] = true; target.push(x); added++; }
    });
    return added;
  }

  // ---------------------------------------------------------------- 社区代理规则源管理子弹窗（草稿模式）
  var csEditingIdx = -1;
  var csDraftSavedSnapshot = null; // for knowing which saved sources can be batch-updated right now

  function renderCommunitySourcesModal() {
    var box = $('csSourceList');
    if (!box) return;
    var rows = [];
    var builtinCb = $('rpCommunityBuiltin');
    var builtinOn = builtinCb ? builtinCb.checked : !lastRulePolicyState.communityBuiltinOff;
    var dirty = csDraftSavedSnapshot !== null &&
      JSON.stringify(rpDraft.communitySources) !== JSON.stringify(csDraftSavedSnapshot);

    rows.push('<div class="cs-row" style="background:var(--field)">' +
      '<div class="cs-main">' +
        '<div class="cs-name">内置离线社区列表 <span class="badge muted">离线内置</span><span class="badge blue">' + (csBuiltinCount || 152) + ' 条</span></div>' +
        '<div class="cs-url">随插件打包更新，无需网络下载，包含常用海外网站与基础服务域名</div>' +
      '</div>' +
      '<div class="cs-ops"><label class="row" style="gap:6px;font-size:12.5px;cursor:pointer;margin:0"><input type="checkbox" class="toggle" id="csModalBuiltinToggle" ' + (builtinOn ? 'checked' : '') + '><span>启用</span></label></div>' +
    '</div>');

    var list = rpDraft.communitySources || [];
    if (!list.length) {
      rows.push('<div class="empty">尚未添加在线社区规则源，点击右上角「+ 推荐源」一键添加常用列表，或「+ 添加规则源」填入自定义导入地址。</div>');
    }
    list.forEach(function (s, i) {
      var st = csStateCache[s.id] || {};
      var countTxt = s.enabled ? (st.count !== undefined ? st.count + ' 条已加载' : '保存后拉取') : '已停用';
      rows.push('<div class="cs-row">' +
        '<div class="cs-main">' +
          '<div class="cs-name">' + esc(s.name) + ' ' +
            '<span class="badge muted">' + esc((s.format || inferFormatFromUrl(s.url)).toUpperCase()) + '</span>' +
            '<span class="badge ' + (s.enabled ? 'blue' : 'muted') + '">' + esc(countTxt) + '</span>' +
          '</div>' +
          '<div class="cs-url" title="' + esc(s.url) + '">' + esc(s.url) + '</div>' +
        '</div>' +
        '<div class="cs-ops">' +
          '<button type="button" class="btn mini-btn cs-edit" data-cs-i="' + i + '">编辑</button>' +
          '<button type="button" class="btn mini-btn cs-del" data-cs-i="' + i + '">删除</button>' +
          '<input type="checkbox" class="toggle cs-toggle" data-cs-i="' + i + '" ' + (s.enabled ? 'checked' : '') + ' title="启用/停用">' +
        '</div>' +
      '</div>');
    });
    box.innerHTML = rows.join('');

    var btnBatch = $('btnCsBatchUpdate');
    if (btnBatch) btnBatch.title = dirty ? '列表有未保存改动，点主弹窗「保存并应用」后，此处可批量更新已生效源' : '立即更新所有已启用的在线规则源';

    var builtinToggle = $('csModalBuiltinToggle');
    if (builtinToggle) {
      builtinToggle.onchange = function () {
        var mcb = $('rpCommunityBuiltin');
        if (mcb) mcb.checked = builtinToggle.checked;
        renderCommunitySummaryInMainModal();
        renderCommunitySourcesModal();
      };
    }

    Array.prototype.forEach.call(box.querySelectorAll('.cs-toggle'), function (t) {
      t.onchange = function () {
        var i = Number(t.getAttribute('data-cs-i'));
        if (list[i]) {
          list[i].enabled = t.checked;
          renderCommunitySourcesModal();
          renderCommunitySummaryInMainModal();
        }
      };
    });
    Array.prototype.forEach.call(box.querySelectorAll('.cs-edit'), function (b) {
      b.onclick = function () { openCommunitySourceEditModal(Number(b.getAttribute('data-cs-i'))); };
    });
    Array.prototype.forEach.call(box.querySelectorAll('.cs-del'), function (b) {
      b.onclick = function () {
        var i = Number(b.getAttribute('data-cs-i'));
        if (list[i]) {
          list.splice(i, 1);
          renderCommunitySourcesModal();
          renderCommunitySummaryInMainModal();
        }
      };
    });
  }

  function openCommunitySourcesModal() {
    csDraftSavedSnapshot = JSON.parse(JSON.stringify(rpDraft.communitySources || []));
    var panel = $('csPresetsPanel');
    if (panel) panel.style.display = 'none';
    if ($('csBatchStatus')) $('csBatchStatus').textContent = '';
    renderCommunitySourcesModal();
    MH.openHostModal('communitySourcesModal', '社区代理列表源管理', true);
    MH.api('api/community-sources').then(function (res) {
      csStateCache = res.state || {};
      csBuiltinCount = res.builtin_count || csBuiltinCount || 152;
      renderCommunitySourcesModal();
      renderCommunitySummaryInMainModal();
    }).catch(function () {});
  }

  function openCommunitySourceEditModal(idx) {
    csEditingIdx = typeof idx === 'number' ? idx : -1;
    var item = csEditingIdx >= 0 ? (rpDraft.communitySources || [])[csEditingIdx] : null;
    if ($('csEditName')) $('csEditName').value = item ? item.name : '';
    if ($('csEditUrl')) $('csEditUrl').value = item ? item.url : '';
    if ($('csEditVia')) $('csEditVia').value = item && item.download_via === 'PROXY' ? 'PROXY' : 'DIRECT';
    if ($('csEditEnabled')) $('csEditEnabled').value = item ? (item.enabled ? '1' : '0') : '1';
    if ($('csFetchCheckResult')) $('csFetchCheckResult').textContent = '';
    var confirmBtn = $('btnCsConfirmEdit');
    if (confirmBtn) confirmBtn.textContent = item ? '保存修改' : '确定添加';
    MH.openHostModal('communitySourceEditModal', item ? '编辑社区规则源' : '添加社区规则源', false);
  }

  function saveCommunitySourceEdit() {
    var name = ($('csEditName') && $('csEditName').value || '').trim();
    var url = ($('csEditUrl') && $('csEditUrl').value || '').trim();
    var via = ($('csEditVia') && $('csEditVia').value) || 'DIRECT';
    var en = ($('csEditEnabled') && $('csEditEnabled').value) === '1';
    if (!url || (!/^https?:\/\//i.test(url))) {
      MH.toast('请填写以 http:// 或 https:// 开头的有效导入地址', 'err');
      return;
    }
    if (!name) {
      try { name = url.split('/').pop().replace(/\.(list|txt|yaml|yml|mrs)$/i, '') || url; } catch (_) { name = '社区规则源'; }
    }
    var next = (rpDraft.communitySources || []).map(function (x) { return Object.assign({}, x); });
    if (csEditingIdx >= 0 && next[csEditingIdx]) {
      next[csEditingIdx] = Object.assign({}, next[csEditingIdx], { name: name, url: url, download_via: via, enabled: en });
    } else {
      var dup = next.some(function (x) { return x.url === url; });
      if (dup) { MH.toast('该导入地址已在规则源列表中', 'warn'); return; }
      next.push({ id: 'cs-u' + Math.random().toString(36).slice(2, 8), name: name, url: url, format: inferFormatFromUrl(url), behavior: 'domain', enabled: en, download_via: via });
    }
    rpDraft.communitySources = next;
    MH.closeHostModal('communitySourceEditModal');
    renderCommunitySourcesModal();
    renderCommunitySummaryInMainModal();
    MH.toast('已加入规则源草稿，点主弹窗「保存并应用」生效', 'ok');
  }

  function inferFormatFromUrl(url) {
    var u = url.toLowerCase().split('?')[0];
    if (/\.mrs$/.test(u)) return 'mrs';
    if (/\.ya?ml$/.test(u)) return 'yaml';
    return 'text';
  }

  // Translate low-level fetch/network/HTTP errors into clear Chinese guidance.
  function friendlyRuleSourceError(e) {
    var msg = (e && e.message) ? String(e.message).trim() : String(e || '').trim();
    if (!msg || msg === 'undefined' || msg === '[object Object]') {
      return '网络请求未完成，可能是网络波动或连接中断导致';
    }
    // Strip redundant leading wrapper text from backend if any.
    if (msg.indexOf('拉取失败：') === 0) msg = msg.slice(5);
    // If message already contains Chinese (e.g. backend-provided friendly reason), trust it directly.
    if (/[一-龥]/.test(msg) && !/^\s*(?:Get|Post|dial tcp|fetch failed)\b/i.test(msg)) {
      return msg.length > 140 ? msg.slice(0, 140) + '…' : msg;
    }
    if (/Failed to fetch|NetworkError|Load failed|network error|ECONNREFUSED/i.test(msg)) {
      return '网络连接异常，无法连接到服务（请检查网络连接或稍后重试）';
    }
    if (/timeout|timed out|aborted|AbortError|deadline exceeded/i.test(msg)) {
      return '请求超时，服务器响应较慢或网络繁忙，请稍后重试';
    }
    if (/^HTTP\s+401\b/i.test(msg) || /unauthorized/i.test(msg)) {
      return '登录状态已过期，请刷新页面重新登录后再试';
    }
    if (/^HTTP\s+404\b/i.test(msg)) {
      return '请求的接口地址不存在，请刷新插件页面后重试';
    }
    if (/^HTTP\s+5\d\d\b/i.test(msg)) {
      return '插件后台服务暂时异常（' + msg + '），请稍后重试';
    }
    if (/HTTP\s+\d+/i.test(msg)) {
      return '请求未完成（' + msg + '），请稍后重试';
    }
    return msg.length > 120 ? msg.slice(0, 120) + '…' : msg;
  }

  // fetchJsonWithTimeout adds AbortController timeout + friendly error mapping (uses plugin API base).
  function fetchPresetsWithTimeout(timeoutMs) {
    var url = (MH.base || '/api/v1/rpkg-ui/mihomo') + '/api/community-sources/presets';
    if (typeof AbortController === 'undefined') return MH.api('api/community-sources/presets');
    var ctrl = new AbortController();
    var timer = setTimeout(function () { ctrl.abort(); }, timeoutMs || 8000);
    return fetch(url, { credentials: 'same-origin', signal: ctrl.signal }).then(function (res) {
      if (!res.ok) throw new Error('HTTP ' + res.status);
      return res.json();
    }).finally(function () { clearTimeout(timer); });
  }

  // Local static fallback presets mirror backend defaults so presets stay usable even offline/local UI reads.
  var LOCAL_FALLBACK_PRESETS = [
    { id: 'gfw', name: 'GFW 翻墙名单', desc: '经典被墙域名列表，体量小、命中精准', url: 'https://raw.githubusercontent.com/MetaCubeX/meta-rules-dat/meta/geo/geosite/gfw.list', format: 'text' },
    { id: 'geolocation-!cn', name: '非中国大陆域名大全', desc: '覆盖海外常见网站与流媒体的完整清单', url: 'https://raw.githubusercontent.com/MetaCubeX/meta-rules-dat/meta/geo/geosite/geolocation-!cn.list', format: 'text' },
    { id: 'google', name: 'Google 全家桶', desc: 'Google 搜索、Gmail、Drive、Android 等', url: 'https://raw.githubusercontent.com/MetaCubeX/meta-rules-dat/meta/geo/geosite/google.list', format: 'text' },
    { id: 'youtube', name: 'YouTube 视频', desc: 'YouTube 主站、CDN 与 API 域名', url: 'https://raw.githubusercontent.com/MetaCubeX/meta-rules-dat/meta/geo/geosite/youtube.list', format: 'text' },
    { id: 'ai', name: '海外 AI 工具合集', desc: 'ChatGPT、Claude、Gemini、Perplexity 等', url: 'https://raw.githubusercontent.com/MetaCubeX/meta-rules-dat/meta/geo/geosite/category-ai-!cn.list', format: 'text' },
    { id: 'github', name: 'GitHub 开发服务', desc: 'GitHub 代码托管与开发资源域名', url: 'https://raw.githubusercontent.com/MetaCubeX/meta-rules-dat/meta/geo/geosite/github.list', format: 'text' },
    { id: 'telegram', name: 'Telegram 电报', desc: 'Telegram 消息、推送与媒体域名', url: 'https://raw.githubusercontent.com/MetaCubeX/meta-rules-dat/meta/geo/geosite/telegram.list', format: 'text' },
    { id: 'netflix', name: 'Netflix 流媒体', desc: 'Netflix 主站、CDN 与静态资源', url: 'https://raw.githubusercontent.com/MetaCubeX/meta-rules-dat/meta/geo/geosite/netflix.list', format: 'text' }
  ];
  var cachedPresets = null;

  function renderPresetGrid(presets, noticeHtml) {
    var grid = $('csPresetGrid');
    if (!grid) return;
    grid.innerHTML = '';
    if (noticeHtml) {
      var notice = document.createElement('div');
      notice.className = 'hint amber mb12';
      notice.style.cssText = 'grid-column:1 / -1;margin:0 0 10px;padding:10px 12px;border-radius:10px;font-size:12.5px;line-height:1.55';
      notice.innerHTML = noticeHtml;
      grid.appendChild(notice);
    }
    var curUrls = {};
    (rpDraft.communitySources || []).forEach(function (x) { curUrls[x.url] = true; });
    (presets || []).forEach(function (p) {
      var exists = !!curUrls[p.url];
      var item = document.createElement('div');
      item.className = 'cs-preset-item';
      item.innerHTML = '<div style="min-width:0"><b style="font-size:12.5px;display:block">' + esc(p.name) + '</b><span class="mini-muted">' + esc(p.desc) + '</span></div>' +
        '<button type="button" class="btn mini-btn ' + (exists ? 'ghost' : 'primary') + '">' + (exists ? '已添加' : '+ 添加') + '</button>';
      var btn = item.querySelector('button');
      if (exists) btn.disabled = true;
      btn.onclick = function () {
        if (!rpDraft.communitySources) rpDraft.communitySources = [];
        if (rpDraft.communitySources.some(function (x) { return x.url === p.url; })) {
          btn.disabled = true; btn.textContent = '已添加'; btn.className = 'btn mini-btn ghost';
          return;
        }
        rpDraft.communitySources.push({
          id: 'cs-' + String(p.id || 'src').replace(/[^a-z0-9-]/gi, '-').toLowerCase() + '-' + Math.random().toString(36).slice(2, 5),
          name: p.name, url: p.url, format: p.format || inferFormatFromUrl(p.url), behavior: 'domain', enabled: true, download_via: 'DIRECT'
        });
        btn.disabled = true;
        btn.textContent = '已添加';
        btn.className = 'btn mini-btn ghost';
        renderCommunitySourcesModal();
        renderCommunitySummaryInMainModal();
        MH.toast('已将「' + p.name + '」加入规则源草稿，记得点主弹窗保存', 'ok');
      };
      grid.appendChild(item);
    });
  }

  // Toggle open/close when user clicks the "+ 推荐源" toolbar button.
  function togglePresetsPanel() {
    var panel = $('csPresetsPanel');
    if (!panel) return;
    if (panel.style.display !== 'none') {
      panel.style.display = 'none';
      return;
    }
    panel.style.display = '';
    if (cachedPresets && cachedPresets.length) {
      renderPresetGrid(cachedPresets, '');
      return;
    }
    fetchAndRenderPresets();
  }

  // Always fetches presets and renders inside the panel (used for initial load and retry — never collapses).
  var presetsInFlight = false;

  function fetchAndRenderPresets() {
    var panel = $('csPresetsPanel');
    var grid = $('csPresetGrid');
    var btnPresets = $('btnCsPresets');
    if (!panel || !grid) return;
    if (presetsInFlight) return;
    presetsInFlight = true;
    if (panel.style.display === 'none') panel.style.display = '';

    grid.innerHTML = '<div class="mini-muted" style="grid-column:1 / -1;padding:14px;text-align:center">正在加载推荐源列表…</div>';
    if (btnPresets) btnPresets.disabled = true;

    fetchPresetsWithTimeout(8000).then(function (res) {
      var list = (res && res.presets) || [];
      if (list.length) {
        cachedPresets = list;
        renderPresetGrid(list, '');
      } else {
        renderPresetGrid(LOCAL_FALLBACK_PRESETS, '服务端暂未返回推荐源，已为你展示内置常用推荐列表。');
      }
    }).catch(function (e) {
      var reason = friendlyRuleSourceError(e);
      grid.innerHTML = '<div style="grid-column:1 / -1;padding:14px 14px 12px;border:1px solid var(--border);border-radius:11px;background:var(--panel);text-align:center">' +
        '<div style="font-size:13px;font-weight:600;color:var(--text);margin-bottom:6px">推荐源列表加载失败</div>' +
        '<div class="mini-muted" style="margin-bottom:10px">原因：' + esc(reason) + '。<br>你可以直接重试，或点击下方按钮手动添加任意规则源地址（推荐源只是快捷预设，不影响手动添加）。</div>' +
        '<div class="row" style="justify-content:center;gap:8px;flex-wrap:wrap">' +
          '<button type="button" class="btn mini-btn primary" id="btnCsRetryPresets">重新加载</button>' +
          '<button type="button" class="btn mini-btn" id="btnCsUseFallbackPresets">使用内置推荐</button>' +
          '<button type="button" class="btn mini-btn" id="btnCsManualAddFromFail">手动添加规则源</button>' +
        '</div>' +
      '</div>';

      var retryBtn = $('btnCsRetryPresets');
      if (retryBtn) {
        retryBtn.onclick = function (ev) {
          if (ev) { ev.preventDefault(); ev.stopPropagation(); }
          if (retryBtn.disabled) return;
          retryBtn.disabled = true;
          retryBtn.textContent = '正在重试…';
          fetchAndRenderPresets();
        };
      }
      var fbBtn = $('btnCsUseFallbackPresets');
      if (fbBtn) fbBtn.onclick = function (ev) {
        if (ev) { ev.preventDefault(); ev.stopPropagation(); }
        renderPresetGrid(LOCAL_FALLBACK_PRESETS, '当前展示内置推荐列表（推荐源地址加入草稿后，会在你点「保存并应用」时自动拉取，无需依赖此列表接口）。');
      };
      var manualBtn = $('btnCsManualAddFromFail');
      if (manualBtn) manualBtn.onclick = function (ev) {
        if (ev) { ev.preventDefault(); ev.stopPropagation(); }
        openCommunitySourceEditModal(-1);
      };
    }).finally(function () {
      presetsInFlight = false;
      if (btnPresets) btnPresets.disabled = false;
    });
  }

  function openRulePolicyModal() {
    Promise.all([
      MH.api('api/core-settings'),
      MH.ensureGroupNames ? MH.ensureGroupNames() : Promise.resolve(),
      MH.api('api/overview').catch(function () { return null; }),
      MH.api('api/community-sources').catch(function () { return null; })
    ]).then(function (res) {
      var cs = res[0] || {};
      var ov = res[2] || {};
      var csRes = res[3] || null;
      if (csRes) {
        csSourcesCache = csRes.sources || [];
        csStateCache = csRes.state || {};
        csBuiltinCount = csRes.builtin_count || csBuiltinCount || 0;
      }
      var coreMode = (ov && ov.core_mode) || lastRulePolicyState.coreMode || 'rule';
      var mode = cs.rule_policy_mode || '';
      if (cs.whitelist_mode) mode = 'whitelist';
      if (!mode) mode = (cs.default_target && cs.default_target !== 'DIRECT' && cs.default_target !== 'REJECT') ? 'outside' : 'custom';
      lastRulePolicyState = {
        mode: mode,
        whitelist: mode === 'whitelist',
        target: cs.default_target || state.defaultTarget || 'DIRECT',
        coreMode: coreMode,
        ruleProxyTarget: cs.rule_proxy_target || 'PROXY',
        directOverrides: (cs.direct_overrides || []).slice(),
        proxyOverrides: (cs.proxy_overrides || []).slice(),
        directGames: !!cs.direct_games,
        communityBuiltinOff: !!cs.community_builtin_off
      };
      rpDraft.directList = lastRulePolicyState.directOverrides.slice();
      rpDraft.proxyList = lastRulePolicyState.proxyOverrides.slice();
      rpDraft.communitySources = (cs.community_sources || []).map(function (x) { return Object.assign({}, x); });

      policyModeRadios().forEach(function (r) { r.checked = (r.value === mode); });
      if ($('rpCommunityBuiltin')) $('rpCommunityBuiltin').checked = !lastRulePolicyState.communityBuiltinOff;
      if ($('rpDirectGames')) $('rpDirectGames').checked = lastRulePolicyState.directGames;
      if ($('rulePolicyTestResult')) $('rulePolicyTestResult').innerHTML = '';
      if ($('rulePolicyTestInput')) $('rulePolicyTestInput').value = '';
      updatePolicyModalFields();
      updateMainDraftPreviews();
      renderCommunitySummaryInMainModal();
      var cb = $('rpCommunityBuiltin');
      if (cb) cb.onchange = renderCommunitySummaryInMainModal;
      MH.openHostModal('rulePolicyModal', '规则模式与优先直连例外设置', true);
    }).catch(function (e) { MH.toast('读取分流模式失败：' + e.message, 'err'); });
  }

  function bindOnce(el, fn) {
    if (!el || el.dataset.rpBound === '1') return;
    el.dataset.rpBound = '1';
    el.onclick = fn;
  }

  function bindRulePolicyModule() {
    bindOnce($('btnOpenRulePolicyModal'), openRulePolicyModal);
    bindOnce($('btnCancelRulePolicy'), function () { MH.closeHostModal('rulePolicyModal'); });

    // Delegated click listener handles mode cards both inside iframe src template and host-mounted dialog.
    function handleModeCardClick(doc) {
      doc.addEventListener('click', function (ev) {
        var target = ev.target;
        while (target && target !== doc && target !== doc.body) {
          if (target.getAttribute && target.getAttribute('data-rp-choice')) {
            selectPolicyModeCard(target.getAttribute('data-rp-choice'));
            return;
          }
          target = target.parentNode;
        }
      });
    }
    if (!window.__rpModeCardBoundDoc) { window.__rpModeCardBoundDoc = true; handleModeCardClick(document); }
    var hdDoc = MH.getHostDoc ? MH.getHostDoc() : null;
    if (hdDoc && hdDoc !== document) {
      try {
        if (!hdDoc.__rpModeCardBoundDoc) { hdDoc.__rpModeCardBoundDoc = true; handleModeCardClick(hdDoc); }
      } catch (_) {}
    }

    bindOnce($('btnManageProxyList'), function () { openDomainListModal('proxy'); });
    bindOnce($('btnManageDirectList'), function () { openDomainListModal('direct'); });

    // Domain list sub-modal bindings.
    var dlSearch = $('dlSearchInput');
    if (dlSearch) dlSearch.oninput = function () { dlState.search = dlSearch.value || ''; renderDomainListModal(); };
    var dlFilter = $('dlFilterKind');
    if (dlFilter) dlFilter.onchange = function () { dlState.filter = dlFilter.value || 'all'; renderDomainListModal(); };

    function commitSingleDomain(rawDom, kindSel) {
      var item = String(rawDom || '').trim().toLowerCase();
      if (!item) return false;
      var exact = kindSel === 'exact';
      if (item.charAt(0) === '=') { exact = true; item = item.slice(1); }
      else if (item.indexOf('domain,') === 0) { exact = true; item = item.slice(7); }
      else if (item.indexOf('domain-suffix,') === 0) { item = item.slice(14); }
      item = item.replace(/^\+?\./, '').replace(/^\*\./, '').replace(/^\./, '').replace(/\.$/, '');
      if (!isValidOverrideDomain(item)) { MH.toast('域名格式不正确：' + item, 'err'); return false; }
      var val = (exact ? '=' : '') + item;
      var existsIdx = dlState.items.indexOf(val);
      if (dlState.editIdx >= 0 && dlState.editIdx < dlState.items.length) {
        if (existsIdx >= 0 && existsIdx !== dlState.editIdx) {
          dlState.items.splice(dlState.editIdx, 1);
        } else {
          dlState.items[dlState.editIdx] = val;
        }
      } else {
        if (existsIdx >= 0) { MH.toast('该域名已存在于列表中', 'warn'); return false; }
        dlState.items.unshift(val);
      }
      dlState.editIdx = -1;
      syncDomainListToDraft();
      renderDomainListModal();
      return true;
    }

    bindOnce($('btnDlQuickAdd'), function () {
      var inp = $('dlQuickInput');
      var raw = (inp && inp.value) || '';
      if (dlState.editIdx >= 0) {
        // If inline edit panel open, use its fields instead
        var ok = commitSingleDomain($('dlEditDomain') ? $('dlEditDomain').value : '', $('dlEditKind') ? $('dlEditKind').value : 'suffix');
        if (ok) { if ($('dlInlineEdit')) $('dlInlineEdit').style.display = 'none'; if (inp) inp.value = ''; }
        return;
      }
      if (raw.indexOf('\n') >= 0 || raw.indexOf(' ') >= 0 || raw.indexOf('，') >= 0) {
        var parsed = parseOverrideText(raw);
        if (!parsed.list.length) { MH.toast('未解析到有效域名', 'err'); return; }
        dlState.items = parsed.list.concat(dlState.items);
        syncDomainListToDraft();
        renderDomainListModal();
        if (inp) inp.value = '';
        MH.toast('已添加 ' + parsed.list.length + ' 条域名', 'ok');
        return;
      }
      var exact = raw.trim().indexOf('=') === 0;
      if (commitSingleDomain(raw, exact ? 'exact' : 'suffix')) {
        if (inp) { inp.value = ''; inp.focus(); }
      }
    });
    if ($('dlQuickInput')) {
      $('dlQuickInput').onkeydown = function (ev) {
        if (ev.key === 'Enter') { ev.preventDefault(); var b = $('btnDlQuickAdd'); if (b) b.click(); }
      };
    }

    bindOnce($('btnDlAddBatch'), function () {
      if ($('dlInlineEdit')) $('dlInlineEdit').style.display = 'none';
      var panel = $('dlBatchPanel');
      if (panel) {
        panel.style.display = panel.style.display === 'none' ? '' : 'none';
        if (panel.style.display !== 'none' && $('dlBatchText')) {
          $('dlBatchText').focus();
          panel.scrollIntoView({ block: 'nearest' });
        }
      }
    });
    bindOnce($('btnDlCancelBatch'), function () { if ($('dlBatchPanel')) $('dlBatchPanel').style.display = 'none'; });
    bindOnce($('btnDlConfirmBatch'), function () {
      var raw = ($('dlBatchText') && $('dlBatchText').value) || '';
      var parsed = parseOverrideText(raw);
      if (parsed.invalid.length && !parsed.list.length) {
        MH.toast('未解析到有效域名：' + parsed.invalid.slice(0, 3).join('、'), 'err');
        return;
      }
      var added = mergeIntoDomainList(dlState.items, parsed.list);
      if ($('dlBatchText')) $('dlBatchText').value = '';
      if ($('dlBatchPanel')) $('dlBatchPanel').style.display = 'none';
      syncDomainListToDraft();
      renderDomainListModal();
      MH.toast('已添加 ' + added + ' 条新域名' + (parsed.invalid.length ? '（忽略 ' + parsed.invalid.length + ' 个无效项）' : ''), 'ok');
    });
    bindOnce($('btnDlCancelEdit'), function () {
      dlState.editIdx = -1;
      if ($('dlInlineEdit')) $('dlInlineEdit').style.display = 'none';
    });
    bindOnce($('btnDlSaveEdit'), function () {
      if (dlState.editIdx < 0) { if ($('dlInlineEdit')) $('dlInlineEdit').style.display = 'none'; return; }
      var ok = commitSingleDomain($('dlEditDomain') ? $('dlEditDomain').value : '', $('dlEditKind') ? $('dlEditKind').value : 'suffix');
      if (ok && $('dlInlineEdit')) $('dlInlineEdit').style.display = 'none';
    });
    if ($('dlEditDomain')) {
      $('dlEditDomain').onkeydown = function (ev) { if (ev.key === 'Enter') { ev.preventDefault(); var b = $('btnDlSaveEdit'); if (b) b.click(); } };
    }
    bindOnce($('btnDlImportFile'), function () { if ($('dlFileInput')) $('dlFileInput').click(); });
    var dlFile = $('dlFileInput');
    if (dlFile) {
      dlFile.onchange = function () {
        var f = dlFile.files && dlFile.files[0];
        if (!f) return;
        if (f.size > 512 * 1024) { MH.toast('规则文件超过 512 KiB', 'err'); dlFile.value = ''; return; }
        var reader = new FileReader();
        reader.onload = function () {
          var parsed = parseRuleFileText(String(reader.result || ''));
          var added = mergeIntoDomainList(dlState.items, parsed.added);
          syncDomainListToDraft();
          renderDomainListModal();
          MH.toast('文件导入完成：新增 ' + added + ' 条，跳过 ' + parsed.skipped + ' 条（记得点主弹窗保存）', 'ok');
          dlFile.value = '';
        };
        reader.readAsText(f);
      };
    }
    bindOnce($('btnDlDone'), function () {
      syncDomainListToDraft();
      MH.closeHostModal('ruleDomainListModal');
    });

    // Community sources sub-modal bindings.
    bindOnce($('btnOpenCommunitySources'), openCommunitySourcesModal);
    bindOnce($('btnCsDone'), function () { MH.closeHostModal('communitySourcesModal'); });
    bindOnce($('btnCsAddNew'), function () { openCommunitySourceEditModal(-1); });
    bindOnce($('btnCsCancelEdit'), function () { MH.closeHostModal('communitySourceEditModal'); });
    bindOnce($('btnCsConfirmEdit'), saveCommunitySourceEdit);
bindOnce($('btnCsTestFetch'), function () {
      var btn = $('btnCsTestFetch');
      var url = ($('csEditUrl') && $('csEditUrl').value || '').trim();
      var via = ($('csEditVia') && $('csEditVia').value) || 'DIRECT';
      if (!url || !/^https?:\/\//i.test(url)) { MH.toast('请先填写以 http:// 或 https:// 开头的导入地址', 'warn'); return; }
      MH.setBtnLoading(btn, true, '拉取中');
      var box = $('csFetchCheckResult');
      if (box) box.textContent = '正在尝试连接并下载规则源，请稍候（最长约 25 秒）…';
      MH.api('api/community-sources/test-fetch', { url: url, download_via: via }).then(function (r) {
        if (box) box.textContent = '✓ ' + (r.message || '测试拉取成功，地址可用');
      }).catch(function (e) {
        if (box) box.textContent = '测试拉取未成功：' + friendlyRuleSourceError(e) + '。您仍可先保存该地址（保存后会自动通过镜像/后台任务拉取），或检查 URL 是否正确、是否需切换下载通道。';
      }).finally(function () { MH.setBtnLoading(btn, false); });
    });
    bindOnce($('btnCsBatchUpdate'), function () {
      var dirty = csDraftSavedSnapshot !== null &&
        JSON.stringify(rpDraft.communitySources) !== JSON.stringify(csDraftSavedSnapshot);
      if (dirty) {
        MH.toast('列表有未保存的改动，请先点主弹窗「保存并应用」后再执行批量更新', 'warn');
        return;
      }
      var btn = $('btnCsBatchUpdate');
      if ($('csBatchStatus')) $('csBatchStatus').textContent = '正在批量并发更新已启用的社区规则源…';
      MH.setBtnLoading(btn, true, '更新中');
      MH.api('api/community-sources/batch-update', {}).then(function (r) {
        if ($('csBatchStatus')) $('csBatchStatus').textContent = r.message || '批量更新完成';
        MH.toast(r.message || '批量更新完成', r.ok ? 'ok' : 'warn');
        return MH.api('api/community-sources');
      }).then(function (res) {
        csStateCache = (res && res.state) || csStateCache;
        csBuiltinCount = (res && res.builtin_count) || csBuiltinCount;
        renderCommunitySourcesModal();
      }).catch(function (e) {
        if ($('csBatchStatus')) $('csBatchStatus').textContent = '批量更新失败：' + e.message;
        MH.toast('批量更新失败：' + e.message, 'err');
      }).finally(function () {
        MH.setBtnLoading(btn, false);
      });
    });
    bindOnce($('btnCsPresets'), togglePresetsPanel);
    bindOnce($('btnCsClosePresets'), function () { if ($('csPresetsPanel')) $('csPresetsPanel').style.display = 'none'; });

    var btnTest = $('btnRulePolicyTest');
    if (btnTest) {
      btnTest.onclick = function () {
        var input = ($('rulePolicyTestInput') && $('rulePolicyTestInput').value || '').trim();
        if (!input) { MH.toast('请输入要测试的域名或 IP', 'warn'); return; }
        var form = collectRulePolicyForm(false);
        var resBox = $('rulePolicyTestResult');
        if (resBox) resBox.textContent = '正在测试…';
        MH.setBtnLoading(btnTest, true, '测试中');
        MH.api('api/diagnose', { input: input, draft: form.draft }).then(function (r) {
          if (!resBox) return;
          var badge = r.rejected
            ? '<b>拦截 (REJECT)</b>'
            : (r.proxied ? '<b>走代理 → ' + esc(r.target || '') + '</b>' : '<b style="color:var(--green)">直连 (DIRECT)</b>');
          resBox.innerHTML = badge + ' · 命中：' + esc(r.rule || '');
        }).catch(function (e) {
          if (resBox) resBox.textContent = '测试失败：' + e.message;
        }).finally(function () { MH.setBtnLoading(btnTest, false); });
      };
    }

    var btnSave = $('btnSaveRulePolicy');
    if (btnSave) {
      btnSave.onclick = function () {
        var form = collectRulePolicyForm(true);
        MH.setBtnLoading(btnSave, true, '应用中');
        var chain = Promise.resolve();
        if (lastRulePolicyState.coreMode && lastRulePolicyState.coreMode !== 'rule') {
          chain = chain.then(function () { return MH.api('api/mode', { mode: 'rule' }); });
        }
        chain = chain.then(function () {
          return MH.api('api/core-settings', form.draft);
        }).then(function () {
          if (form.mode === 'outside' && !hasEnabledCNRuleSet() && state.ruleProviders &&
              state.ruleProviders.some(function (rp) { return rp.id === 'rs-cn'; })) {
            return MH.api('api/rule-provider/edit', { id: 'rs-cn', enabled: true, target: 'DIRECT' }).catch(function () { return null; });
          }
          return null;
        }).then(function () {
          state.defaultTarget = form.defaultTarget;
          MH.closeHostModal('rulePolicyModal');
          MH.toast('分流模式与自定义域名规则已保存并生效', 'ok');
          if (form.mode === 'whitelist' && form.draft.community_builtin_off && state.ruleProviders &&
              !(rpDraft.communitySources || []).some(function (s) { return s.enabled; }) &&
              !state.ruleProviders.some(function (rp) { return rp.enabled && rp.target !== 'DIRECT' && rp.target !== 'REJECT'; })) {
            MH.toast('提示：未启用内置/在线社区代理源且未开启代理规则库，白名单模式下仅自定义规则走代理', 'warn');
          }
          if (MH.refreshOverview) MH.refreshOverview();
          if (MH.loadRules) MH.loadRules();
        }).catch(function (e) {
          MH.toast('保存失败：' + e.message, 'err');
        }).finally(function () {
          MH.setBtnLoading(btnSave, false);
        });
      };
    }
  }

  function initRulesTab() {
    bindRulePolicyModule();
    $('btnFlushFakeIP').onclick = function () {
      var btn = $('btnFlushFakeIP');
      MH.setBtnLoading(btn, true, '清理中');
      MH.api('api/cache/fakeip/flush', { close_connections: false }).then(function (res) {
        MH.toast((res && res.message) || 'Fake-IP 缓存已清理', 'ok');
      }).catch(function (e) { MH.toast('清理失败：' + e.message, 'err'); }).finally(function () {
        btn.disabled = false; btn.textContent = '清 Fake-IP';
      });
    };

    $('btnOpenDevPolicyModal').onclick = function () { openDevPolicyModal(-1); };
    $('dpModalMode').onchange = updateDevPolicyModalFields;
    $('btnConfirmDevPolicy').onclick = function () {
      var idx = Number($('dpModalIdx').value);
      var ip = ($('dpModalIp').value || '').trim().replace(/\/32$/, '');
      var name = ($('dpModalName').value || '').trim();
      var mode = $('dpModalMode').value || 'oversea';
      var target = mode === 'direct' ? 'DIRECT' : ($('dpModalTarget').value || 'PROXY');
      if (!/^\d{1,3}(\.\d{1,3}){3}$/.test(ip)) {
        MH.toast('请输入有效的局域网 IPv4 地址（例如 10.10.0.17）', 'err');
        return;
      }
      if (!name && state.deviceMap[ip]) name = state.deviceMap[ip].name;
      var item = { ip: ip, name: name, mode: mode, target: target, enabled: true };
      if (idx >= 0) {
        item.enabled = state.devicePolicies[idx].enabled !== false;
        state.devicePolicies[idx] = item;
      } else {
        var found = -1;
        state.devicePolicies.forEach(function (x, k) { if (x.ip === ip) found = k; });
        if (found >= 0) state.devicePolicies[found] = item;
        else state.devicePolicies.push(item);
        view.devices.collapsed = false;
      }
      MH.closeHostModal('devPolicyModal');
      saveDevicePolicies(true);
    };

    var searchEl = $('ruleSearch');
    if (searchEl) searchEl.oninput = function () {
      view.rules.collapsed = false;   // 搜索时自动展开，避免结果被折叠藏住
      view.rules.page = 0;
      renderRulesTable();
    };
    $('btnOpenRuleModal').onclick = function () { openRuleModal(-1); };
    $('ruleModalType').onchange = updateRuleModalFields;

    $('btnConfirmRuleModal').onclick = function () {
      var idx = Number($('ruleModalIdx').value);
      var type = $('ruleModalType').value;
      var tgt = $('ruleModalTarget').value;
      var lbl = $('ruleModalLabel').value.trim();

      if (idx >= 0) {
        var v = $('ruleModalValue').value.trim();
        if (!v) { MH.toast('请输入规则内容', 'err'); return; }
        if ((type === 'ipc' || type === 'src-ipc') && v.indexOf('/') < 0) v += '/32';
        state.rules[idx] = { type: type, value: v, target: tgt, enabled: state.rules[idx].enabled !== false, label: lbl };
        MH.closeHostModal('ruleModal');
        saveRulesQuiet(true);
        return;
      }

      if (type === 'src-ipc') {
        var sv = $('ruleModalValue').value.trim();
        if (!sv) { MH.toast('请选择设备或输入设备 IP', 'err'); return; }
        if (sv.indexOf('/') < 0) sv += '/32';
        MH.api('api/rules/add', { type: 'src-ipc', value: sv, target: tgt, label: lbl }).then(function () {
          MH.closeHostModal('ruleModal');
          MH.toast('设备分流规则已置顶生效', 'ok');
          view.rules.collapsed = false;
          loadRules();
          if (MH.refreshOverview) MH.refreshOverview();
        }).catch(function (e) { MH.toast('保存失败：' + e.message, 'err'); });
        return;
      }

      var raw = $('ruleModalBatch').value.trim();
      if (!raw) { MH.toast('请输入至少一条域名或 Clash 规则', 'err'); return; }
      MH.api('api/rules/add', { type: type, lines: raw, target: tgt, label: lbl }).then(function (r) {
        MH.closeHostModal('ruleModal');
        MH.toast('已置顶导入 ' + (r.added || 1) + ' 条规则并热生效', 'ok');
        view.rules.collapsed = false;
        loadRules();
        if (MH.refreshOverview) MH.refreshOverview();
      }).catch(function (e) { MH.toast('保存失败：' + e.message, 'err'); });
    };

    $('btnAddCustomScene').onclick = function () { openSceneModal(-1); };
    $('btnConfirmSceneModal').onclick = function () {
      var idx = Number($('sceneModalIdx').value);
      var name = $('sceneModalName').value.trim();
      var desc = $('sceneModalDesc').value.trim();
      var target = $('sceneModalTarget').value || 'PROXY';
      var domains = $('sceneModalDomains').value.split('\n').map(function (s) { return s.trim(); }).filter(Boolean);
      if (!name) { MH.toast('请填写场景名称', 'err'); return; }
      if (!domains.length) { MH.toast('请至少填写一个域名后缀', 'err'); return; }
      if (idx >= 0) {
        state.sceneRules[idx].name = name;
        state.sceneRules[idx].description = desc;
        state.sceneRules[idx].target = target;
        state.sceneRules[idx].domains = domains;
      } else {
        state.sceneRules.push({
          id: 'scene-' + Math.random().toString(36).slice(2, 8),
          name: name, description: desc, target: target, domains: domains, enabled: true, custom: true
        });
        view.scenes.collapsed = false;
      }
      MH.closeHostModal('sceneModal');
      saveSceneRules(true);
    };

    var btnGame = $('btnSceneGameDirect');
    if (btnGame) {
      btnGame.onclick = function () {
        btnGame.disabled = true;
        MH.api('api/scene-rules/setup', { preset: 'game' }).then(function () {
          MH.toast('已开启「游戏平台直连」场景：Steam / Epic / 战网 / 主机游戏域名直连，保留原厂硬件加速', 'ok');
          loadRules();
          if (MH.refreshOverview) MH.refreshOverview();
        }).catch(function (e) { MH.toast('开启失败：' + e.message, 'err'); }).finally(function () {
          btnGame.disabled = false;
        });
      };
    }

    $('btnSceneSetup').onclick = function () {
      var btn = $('btnSceneSetup');
      MH.setBtnLoading(btn, true, '正在创建分组并启用');
      MH.api('api/scene-rules/setup', {}).then(function () {
        MH.toast('已创建「PLAY-低延迟」与「下载加速」分组并开启 Play 浏览/下载分离！可到「代理分组」挑选下载加速节点。', 'ok');
        MH.ensureGroupNames().then(loadRules);
        if (MH.refreshOverview) MH.refreshOverview();
      }).catch(function (e) { MH.toast('操作失败：' + e.message, 'err'); }).finally(function () {
        btn.disabled = false; btn.textContent = '一键启用 Play 分离';
      });
    };

    $('btnAddCustomRP').onclick = function () {
      MH.ensureGroupNames().then(function () {
        $('rpModalName').value = '';
        $('rpModalUrl').value = '';
        $('rpModalBehavior').value = 'domain';
        MH.fillTargets($('rpModalTarget'), 'PROXY', true);
        MH.openHostModal('rpModal', '添加自定义 MRS 远程规则集', false);
      });
    };
    $('btnConfirmRpModal').onclick = function () {
      var name = $('rpModalName').value.trim();
      var url = $('rpModalUrl').value.trim();
      var beh = $('rpModalBehavior').value || 'domain';
      var tgt = $('rpModalTarget').value || 'PROXY';
      if (!name || !url || url.indexOf('http') !== 0) {
        MH.toast('请填写规则集名称和有效的 http(s) 链接', 'err');
        return;
      }
      state.ruleProviders.push({
        id: 'rs-u' + Math.random().toString(36).slice(2, 7),
        name: name, description: '自定义 MRS 规则集', url: url,
        behavior: beh, target: tgt, enabled: true,
        download_via: tgt === 'DIRECT' ? 'DIRECT' : 'PROXY', custom: true
      });
      view.rp.collapsed = false;
      MH.closeHostModal('rpModal');
      saveRuleProviders(true);
    };

    $('btnConfirmRpEdit').onclick = function () {
      var id = $('reId').value;
      var name = $('reName').value.trim();
      var url = $('reUrl').value.trim();
      if (!name) { MH.toast('请填写规则集名称', 'err'); return; }
      if (!url || url.indexOf('http') !== 0) { MH.toast('数据源链接须以 http(s) 开头', 'err'); return; }
      MH.api('api/rule-provider/edit', {
        id: id, name: name, url: url,
        behavior: $('reBehavior').value,
        target: $('reTarget').value,
        download_via: $('reVia').value,
        description: $('reDesc').value.trim()
      }).then(function (res) {
        MH.closeHostModal('rpEditModal');
        MH.toast((res && res.message) || '规则集设置已保存', 'ok');
        loadRules();
        if (MH.refreshOverview) MH.refreshOverview();
      }).catch(function (e) { MH.toast('保存失败：' + e.message, 'err'); });
    };

    $('rvBtnSearch').onclick = function () {
      rv.q = ($('rvSearch').value || '').trim();
      rv.offset = 0;
      loadRPEntries(false);
    };
    $('rvSearch').onkeydown = function (ev) {
      if (ev.key === 'Enter') { ev.preventDefault(); $('rvBtnSearch').click(); }
    };
    $('rvBtnReload').onclick = function () { rv.offset = 0; loadRPEntries(true); };

    var presetBusy = false;
    function runRPPreset(preset) {
      if (presetBusy) { MH.toast('规则库正在下载中，请稍候', 'warn'); return; }
      presetBusy = true;
      MH.toast('正在应用模板并下载 MRS 规则集…', 'ok');
      MH.api('api/rule-providers/preset', { preset: preset, clear_custom: false }).then(function (res) {
        MH.toast((res && res.message) || '规则库模板已应用', 'ok');
        loadRules();
        if (MH.refreshOverview) MH.refreshOverview();
      }).catch(function (e) { MH.toast('应用失败：' + e.message, 'err'); }).finally(function () {
        presetBusy = false;
      });
    }
    $('btnPresetClassic').onclick = function () {
      MH.askConfirm({
        title: '套用规则库模板',
        message: '将启用「GFW 翻墙名单 + AI 工具 → PROXY」与「CN / 国内银行 → DIRECT」（不会删除你的自定义规则、设备策略和自定义场景）。确定继续？',
        okText: '确认套用',
        onConfirm: function () { runRPPreset('cn-classic'); }
      });
    };
    $('btnPresetBroad').onclick = function () {
      MH.askConfirm({
        title: '套用规则库模板',
        message: '将启用「非中国大陆域名 + AI 工具 → PROXY」与「CN / 国内银行 → DIRECT」（不会删除你的自定义规则、设备策略和自定义场景）。确定继续？',
        okText: '确认套用',
        onConfirm: function () { runRPPreset('cn-broad'); }
      });
    };
    $('btnRefreshRP').onclick = function () {
      MH.api('api/rule-providers/refresh', {}).then(function () {
        MH.toast('已触发内核更新全部已启用的规则集', 'ok');
        setTimeout(function () { if (state.currentTab === 'rules') loadRules(); }, 3500);
      });
    };
  }

  MH.loadRules = loadRules;
  MH.initRulesTab = initRulesTab;
})();
