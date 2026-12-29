/* Tab 4: Routing Rules (Fake-IP Flush + Per-Device Policies + Drag/Pin Custom Rules + Clash Batch Import + Scenes + MRS) */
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

  var dragSrcIdx = -1;

  function saveRulesQuiet(showMsg) {
    return MH.api('api/rules/save', { rules: state.rules, default_target: state.defaultTarget }).then(function () {
      renderRulesTable();
      if (MH.refreshRuleConflicts) MH.refreshRuleConflicts();
      if (MH.refreshOverview) MH.refreshOverview();
      if (showMsg) MH.toast('分流规则已保存并热生效', 'ok');
    }).catch(function (e) { MH.toast('保存失败：' + e.message, 'err'); });
  }

  // ---- Per-Device Policies ----
  function saveDevicePolicies(showMsg) {
    return MH.api('api/device-policies/save', { device_policies: state.devicePolicies }).then(function () {
      renderDevicePolicies();
      if (MH.refreshOverview) MH.refreshOverview();
      if (showMsg !== false) MH.toast('按设备分流策略已保存并热生效', 'ok');
    }).catch(function (e) { MH.toast('保存设备策略失败：' + e.message, 'err'); });
  }

  function hasEnabledCNRuleSet() {
    return state.ruleProviders.some(function (rp) {
      return rp.enabled && rp.target === 'DIRECT' && (rp.id === 'rs-cn' || String(rp.id || '').indexOf('cn') >= 0);
    });
  }

  function renderDevicePolicies() {
    var list = state.devicePolicies || [];
    $('devPolicyCount').textContent = list.length + ' 台';

    // Contextual hint when an `oversea` device policy is enabled without `rs-cn` direct rule-set.
    var hasOversea = list.some(function (dp) { return dp.enabled && dp.mode === 'oversea'; });
    var hintBox = $('devPolicyHint');
    if (hasOversea && !hasEnabledCNRuleSet()) {
      hintBox.style.display = '';
      hintBox.innerHTML = '<b>提示：</b>你启用了「海外代理·国内直连」设备策略，但下方远程规则库尚未开启 <code>中国大陆域名直连 (CN)</code>，当前该设备未命中的国内域名也会走代理。' +
        ' <button type="button" class="btn primary mini-btn" id="btnQuickEnableCN" style="margin-left:6px">一键开启国内直连规则集</button>';
      var qb = $('btnQuickEnableCN');
      if (qb) qb.onclick = function () {
        var changed = false;
        state.ruleProviders.forEach(function (rp) {
          if (rp.id === 'rs-cn' || rp.id === 'rs-bank-cn') {
            rp.enabled = true; rp.target = 'DIRECT'; changed = true;
          }
        });
        if (changed) saveRuleProviders(true);
      };
    } else {
      hintBox.style.display = 'none';
      hintBox.innerHTML = '';
    }

    var html = '';
    list.forEach(function (dp, i) {
      var meta = DEV_MODE_META[dp.mode] || DEV_MODE_META.direct;
      var liveDev = state.deviceMap[dp.ip];
      var dispName = dp.name || (liveDev && liveDev.name) || ('设备 ' + dp.ip);
      var dis = dp.enabled === false;
      html += '<tr data-di="' + i + '" style="' + (dis ? 'opacity:.5' : '') + '">' +
        '<td class="col-nowrap"><input type="checkbox" class="toggle dp-en" data-i="' + i + '" ' + (dis ? '' : 'checked') + '></td>' +
        '<td><div class="cell-clip clip-dev" title="' + esc(dispName) + '"><b>' + esc(dispName) + '</b></div><div class="mini-muted mono col-nowrap">' + esc(dp.ip) + '</div></td>' +
        '<td class="col-nowrap"><span class="badge ' + meta.cls + '">' + esc(meta.label) + '</span></td>' +
        '<td class="col-nowrap">' + (dp.mode === 'direct'
          ? '<span class="badge green">直连 DIRECT</span>'
          : '<select class="dp-tg" data-mini="1" data-i="' + i + '" style="width:142px"></select>') + '</td>' +
        '<td class="col-nowrap"><div class="row-actions">' +
          '<button type="button" class="btn ghost mini-btn dp-edit" data-i="' + i + '">编辑</button>' +
          '<button type="button" class="btn ghost mini-btn dp-del" data-i="' + i + '">删除</button>' +
        '</div></td></tr>';
    });

    var tbody = $('devPoliciesBody');
    tbody.innerHTML = html || '<tr><td colspan="5" class="empty">暂未配置单设备策略（全部局域网设备默认按下方规则分流）</td></tr>';

    Array.prototype.forEach.call(tbody.querySelectorAll('tr[data-di]'), function (tr) {
      var idx = Number(tr.getAttribute('data-di'));
      var sel = tr.querySelector('.dp-tg');
      if (sel) {
        fillProxyGroupsOnly(sel, state.devicePolicies[idx].target);
        sel.onchange = function (e) { state.devicePolicies[idx].target = e.target.value; saveDevicePolicies(true); };
      }
      var en = tr.querySelector('.dp-en');
      if (en) en.onchange = function (e) { state.devicePolicies[idx].enabled = e.target.checked; saveDevicePolicies(false); };
      var ed = tr.querySelector('.dp-edit');
      if (ed) ed.onclick = function () { openDevPolicyModal(idx); };
      var dl = tr.querySelector('.dp-del');
      if (dl) dl.onclick = function () {
        var dp = state.devicePolicies[idx];
        MH.askConfirm({
          title: '删除设备分流策略',
          message: '确定移除设备「' + (dp.name || dp.ip) + ' (' + dp.ip + ')」的专属策略？移除后将恢复按全局规则分流。',
          okText: '删除',
          danger: true,
          onConfirm: function () {
            state.devicePolicies.splice(idx, 1);
            saveDevicePolicies(true);
          }
        });
      };
    });
    MH.sync();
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

  // ---- Custom Rules (with Drag-and-Drop Reorder + Pin-to-Top) ----
  function renderRulesTable() {
    $('customRuleCount').textContent = state.rules.length + ' 条';
    var q = ($('ruleSearch').value || '').trim().toLowerCase();
    var canDrag = !q;

    var dupCount = {};
    state.rules.forEach(function (r) {
      var k = (r.type || 'suffix') + '|' + String(r.value || '').toLowerCase();
      dupCount[k] = (dupCount[k] || 0) + 1;
    });

    var html = '';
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
      var dupBadge = dupCount[k] > 1 ? ' <span class="badge amber">重复</span>' : '';
      var subText = [devHint, r.label].filter(Boolean).join(' · ');

      html += '<tr data-idx="' + i + '"' + (canDrag ? ' draggable="true"' : '') + ' style="' + (dis ? 'opacity:.5' : '') + '">' +
        '<td class="col-nowrap"><div class="row-actions">' +
          (canDrag ? '<span class="drag-handle" title="拖动调整优先级">⋮⋮</span>' : '') +
          '<input type="checkbox" class="toggle rt-en" data-i="' + i + '" ' + (dis ? '' : 'checked') + '>' +
        '</div></td>' +
        '<td class="col-nowrap"><span class="rule-type-pill">' + esc(TYPE_NAMES[r.type] || r.type) + '</span></td>' +
        '<td><div class="mono cell-clip clip-val" title="' + esc(r.value) + '"><b>' + esc(r.value) + '</b>' + dupBadge + '</div>' + (subText ? '<div class="mini-muted cell-clip clip-val" title="' + esc(subText) + '">' + esc(subText) + '</div>' : '') + '</td>' +
        '<td class="col-nowrap"><select class="rt-tg" data-mini="1" data-i="' + i + '" style="width:142px"></select></td>' +
        '<td class="col-nowrap"><div class="row-actions">' +
          '<button type="button" class="btn ghost mini-btn rt-top" data-i="' + i + '" ' + (i === 0 ? 'disabled' : '') + ' title="一键置顶到最高优先级">⤒</button>' +
          '<button type="button" class="btn ghost mini-btn rt-up" data-i="' + i + '" ' + (i === 0 ? 'disabled' : '') + ' title="上移">↑</button>' +
          '<button type="button" class="btn ghost mini-btn rt-down" data-i="' + i + '" ' + (i === state.rules.length - 1 ? 'disabled' : '') + ' title="下移">↓</button>' +
        '</div></td>' +
        '<td class="col-nowrap"><div class="row-actions">' +
          '<button type="button" class="btn ghost mini-btn rt-edit" data-i="' + i + '">编辑</button>' +
          '<button type="button" class="btn ghost mini-btn rt-del" data-i="' + i + '">删除</button>' +
        '</div></td></tr>';
    });

    var tbody = $('rulesTableBody');
    tbody.innerHTML = html || '<tr><td colspan="6" class="empty">' + (state.rules.length ? '没有符合筛选条件的规则' : '暂无自定义规则，点击右上角「+ 添加规则」新增或批量粘贴 Clash 规则') + '</td></tr>';

    Array.prototype.forEach.call(tbody.querySelectorAll('tr[data-idx]'), function (tr) {
      var idx = Number(tr.getAttribute('data-idx'));
      var sel = tr.querySelector('.rt-tg');
      if (sel) {
        MH.fillTargets(sel, state.rules[idx].target, true);
        sel.onchange = function (e) { state.rules[idx].target = e.target.value; saveRulesQuiet(false); };
      }
      var en = tr.querySelector('.rt-en');
      if (en) en.onchange = function (e) { state.rules[idx].enabled = e.target.checked; saveRulesQuiet(false); };
      var topBtn = tr.querySelector('.rt-top');
      if (topBtn) topBtn.onclick = function () {
        if (idx > 0) {
          var item = state.rules.splice(idx, 1)[0];
          state.rules.unshift(item);
          saveRulesQuiet(true);
        }
      };
      var up = tr.querySelector('.rt-up');
      if (up) up.onclick = function () {
        if (idx > 0) { var t = state.rules[idx - 1]; state.rules[idx - 1] = state.rules[idx]; state.rules[idx] = t; saveRulesQuiet(false); }
      };
      var dn = tr.querySelector('.rt-down');
      if (dn) dn.onclick = function () {
        if (idx < state.rules.length - 1) { var t = state.rules[idx + 1]; state.rules[idx + 1] = state.rules[idx]; state.rules[idx] = t; saveRulesQuiet(false); }
      };
      var ed = tr.querySelector('.rt-edit');
      if (ed) ed.onclick = function () { openRuleModal(idx); };
      var dl = tr.querySelector('.rt-del');
      if (dl) dl.onclick = function () {
        MH.askConfirm({
          title: '删除自定义规则',
          message: '确定删除规则「' + state.rules[idx].value + '」？删除后将按下方场景分流或规则库重新匹配。',
          okText: '删除',
          danger: true,
          onConfirm: function () {
            state.rules.splice(idx, 1);
            saveRulesQuiet(true);
          }
        });
      };

      if (canDrag) {
        tr.addEventListener('dragstart', function (ev) {
          dragSrcIdx = idx;
          tr.classList.add('dragging');
          try { ev.dataTransfer.effectAllowed = 'move'; ev.dataTransfer.setData('text/plain', String(idx)); } catch (_) {}
        });
        tr.addEventListener('dragend', function () {
          dragSrcIdx = -1;
          tr.classList.remove('dragging');
          Array.prototype.forEach.call(tbody.querySelectorAll('tr.drag-over'), function (x) { x.classList.remove('drag-over'); });
        });
        tr.addEventListener('dragover', function (ev) {
          ev.preventDefault();
          if (dragSrcIdx >= 0 && dragSrcIdx !== idx) tr.classList.add('drag-over');
        });
        tr.addEventListener('dragleave', function () { tr.classList.remove('drag-over'); });
        tr.addEventListener('drop', function (ev) {
          ev.preventDefault();
          tr.classList.remove('drag-over');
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

  // ---- Scene Rules ----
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
    if (conflicts.length) {
      box.style.display = '';
      box.innerHTML = '<b>域名重叠提示：</b>' + conflicts.join(' ');
    } else {
      box.style.display = 'none';
      box.innerHTML = '';
    }
  }

  function renderSceneRules() {
    checkSceneConflicts();
    var grid = $('sceneRulesGrid');
    var html = '';
    state.sceneRules.forEach(function (sc, i) {
      html += '<div class="sub-card' + (sc.enabled ? '' : ' off') + '">' +
        '<div class="sub-card-head"><span class="sub-card-title">' + esc(sc.name) + '</span>' +
          '<input type="checkbox" class="toggle sc-en" data-i="' + i + '" ' + (sc.enabled ? 'checked' : '') + '></div>' +
        '<div class="mini-muted">' + esc(sc.description || sc.desc || '') + '</div>' +
        '<div class="sc-row-ctl"><span class="sm muted">走向分组：</span><select class="sc-tg" data-mini="1" data-i="' + i + '" style="width:150px"></select></div>' +
        '<div class="sc-dom-list">包含 ' + (sc.domains || []).length + ' 个域名：' + esc((sc.domains || []).join(', ')) + '</div>' +
        '<div class="mgr-actions">' +
          '<button type="button" class="btn ghost mini-btn sc-edit" data-i="' + i + '">编辑场景与域名</button>' +
          (sc.custom ? '<button type="button" class="btn ghost mini-btn sc-del" data-i="' + i + '">删除</button>' : '') +
        '</div></div>';
    });
    grid.innerHTML = html || '<div class="empty">暂无场景分流</div>';

    state.sceneRules.forEach(function (sc, i) {
      var sel = grid.querySelector('.sc-tg[data-i="' + i + '"]');
      if (sel) {
        MH.fillTargets(sel, sc.target, true);
        sel.onchange = function (e) { sc.target = e.target.value; sc.enabled = true; saveSceneRules(true); };
      }
    });
    Array.prototype.forEach.call(grid.querySelectorAll('.sc-en'), function (cb) {
      cb.onchange = function () {
        state.sceneRules[Number(cb.getAttribute('data-i'))].enabled = cb.checked;
        saveSceneRules(false);
      };
    });
    Array.prototype.forEach.call(grid.querySelectorAll('.sc-edit'), function (b) {
      b.onclick = function () { openSceneModal(Number(b.getAttribute('data-i'))); };
    });
    Array.prototype.forEach.call(grid.querySelectorAll('.sc-del'), function (b) {
      b.onclick = function () {
        var idx = Number(b.getAttribute('data-i'));
        MH.askConfirm({
          title: '删除自定义场景',
          message: '确定删除场景「' + state.sceneRules[idx].name + '」？',
          okText: '删除',
          danger: true,
          onConfirm: function () {
            state.sceneRules.splice(idx, 1);
            saveSceneRules(true);
          }
        });
      };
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

  function saveSceneRules(msg) {
    return MH.api('api/scene-rules/save', { scene_rules: state.sceneRules }).then(function () {
      renderSceneRules();
      if (MH.refreshRuleConflicts) MH.refreshRuleConflicts();
      if (MH.refreshOverview) MH.refreshOverview();
      if (msg !== false) MH.toast('场景分流已保存并热生效', 'ok');
    }).catch(function (e) { MH.toast('保存失败：' + e.message, 'err'); });
  }

  // ---- Remote MRS Rule Providers ----
  function saveRuleProviders(showMsg) {
    MH.api('api/rule-providers/save', { providers: state.ruleProviders }).then(function () {
      renderDevicePolicies();
      if (MH.refreshOverview) MH.refreshOverview();
      if (showMsg !== false) MH.toast('规则库配置已保存并热生效', 'ok');
      setTimeout(function () { if (state.currentTab === 'rules') loadRules(); }, 2500);
    }).catch(function (e) { MH.toast('保存失败：' + e.message, 'err'); });
  }

  function renderRuleProviders() {
    var html = '';
    state.ruleProviders.forEach(function (rp, idx) {
      var st = state.rpProviderState[rp.id] || {};
      var statusBits = [];
      if (st.count !== undefined && st.count > 0) statusBits.push('已加载 ' + st.count + ' 条');
      else statusBits.push(rp.enabled ? '正在加载或待更新' : '未启用');
      if (st.updated_at && String(st.updated_at).indexOf('0001-') !== 0) {
        var dt = new Date(st.updated_at);
        if (!isNaN(dt.getTime())) statusBits.push('更新于 ' + dt.toLocaleTimeString());
      }
      html += '<div class="rp-tile' + (rp.enabled ? ' active' : '') + '">' +
        '<div class="rp-top"><span class="rp-name">' + esc(rp.name) + (rp.custom ? ' <span class="src-pill">自定义</span>' : '') + '</span>' +
          '<input type="checkbox" class="toggle rp-en" data-i="' + idx + '" ' + (rp.enabled ? 'checked' : '') + '></div>' +
        '<div class="rp-desc">' + esc(rp.description || rp.url || '') + '<br><span style="font-size:11px">' + esc(statusBits.join(' · ')) + '</span></div>' +
        '<div class="rp-ctl"><span class="muted sm">走向：</span>' +
          '<div class="row-actions"><select class="rp-tg" data-i="' + idx + '" data-mini="1" style="width:130px"></select>' +
          (rp.custom ? '<button type="button" class="btn ghost mini-btn rp-del" data-i="' + idx + '">删</button>' : '') +
        '</div></div></div>';
    });

    var grid = $('rpGrid');
    grid.innerHTML = html;
    Array.prototype.forEach.call(grid.querySelectorAll('.rp-tile'), function (el, idx) {
      var sel = el.querySelector('.rp-tg');
      MH.fillTargets(sel, state.ruleProviders[idx].target, true);
      el.querySelector('.rp-en').onchange = function (e) {
        state.ruleProviders[idx].enabled = e.target.checked;
        el.classList.toggle('active', e.target.checked);
        saveRuleProviders(true);
      };
      sel.onchange = function (e) {
        state.ruleProviders[idx].target = e.target.value;
        state.ruleProviders[idx].enabled = true;
        el.classList.add('active');
        var en = el.querySelector('.rp-en');
        if (en) en.checked = true;
        saveRuleProviders(true);
      };
      var dl = el.querySelector('.rp-del');
      if (dl) dl.onclick = function () {
        MH.askConfirm({
          title: '删除自定义规则集',
          message: '确定删除远程规则集「' + state.ruleProviders[idx].name + '」？',
          okText: '删除',
          danger: true,
          onConfirm: function () {
            state.ruleProviders.splice(idx, 1);
            saveRuleProviders(true);
          }
        });
      };
    });

    var dsel = $('rpDefaultTarget');
    MH.fillTargets(dsel, state.defaultTarget, false);
    dsel.onchange = function (e) {
      state.defaultTarget = e.target.value;
      saveRulesQuiet(false).then(function () {
        MH.api('api/cache/fakeip/flush', {}).catch(function () {});
        MH.toast('兜底策略已切换为 ' + MH.targetLabel(state.defaultTarget) + '（已同步清理 Fake-IP 缓存）', 'ok');
      });
    };
    MH.sync();
  }

  function loadRules() {
    return Promise.all([
      MH.api('api/rule-providers'),
      MH.api('api/rules'),
      MH.api('api/scene-rules'),
      MH.api('api/device-policies'),
      MH.refreshDeviceMap(false)
    ]).then(function (res) {
      state.ruleProviders = res[0].rule_providers || [];
      state.rpProviderState = res[0].provider_state || {};
      state.rules = (res[1].rules || []).map(function (r) { if (r.enabled === undefined) r.enabled = true; return r; });
      state.defaultTarget = res[1].default_target || 'DIRECT';
      state.sceneRules = res[2].scene_rules || [];
      state.devicePolicies = (res[3].device_policies || []).map(function (dp) { if (dp.enabled === undefined) dp.enabled = true; return dp; });
      renderRuleProviders();
      renderDevicePolicies();
      renderRulesTable();
      renderSceneRules();
      if (MH.refreshRuleConflicts) MH.refreshRuleConflicts();
    }).catch(function (e) { MH.toast(e.message, 'err'); });
  }

  function initRulesTab() {
    $('btnFlushFakeIP').onclick = function () {
      var btn = $('btnFlushFakeIP');
      btn.disabled = true; btn.textContent = '清理中…';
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
        // Update existing entry for same IP if present.
        var found = -1;
        state.devicePolicies.forEach(function (x, k) { if (x.ip === ip) found = k; });
        if (found >= 0) state.devicePolicies[found] = item;
        else state.devicePolicies.push(item);
      }
      MH.closeHostModal('devPolicyModal');
      saveDevicePolicies(true);
    };

    $('ruleSearch').oninput = renderRulesTable;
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
      }
      MH.closeHostModal('sceneModal');
      saveSceneRules(true);
    };

    $('btnSceneSetup').onclick = function () {
      var btn = $('btnSceneSetup');
      btn.disabled = true; btn.textContent = '正在创建分组并启用…';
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
      MH.closeHostModal('rpModal');
      saveRuleProviders(true);
    };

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
