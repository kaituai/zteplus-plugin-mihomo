/* Entry point: Hero Control Bar, Auto-Reconnecting Traffic Stream, Tab Router & Frame Sizing */
(function () {
  'use strict';
  var MH = window.MH;
  var $ = MH.$;
  var d = MH.d;
  var state = MH.state;

  var masterBusy = false;
  var trafficReconnectTimer = null;

  function renderMasterSwitch(ov) {
    var isOn = ov.core_mode !== 'direct';
    if (ov.core_mode === 'rule' || ov.core_mode === 'global') state.lastWorkMode = ov.core_mode;
    var sw = $('masterSwitch');
    if (sw) sw.checked = isOn;
    $('masterSwitchLabel').textContent = isOn ? '代理已开启' : '已关闭（全直连）';
    $('statusSubline').textContent = isOn
      ? (ov.core_mode === 'global' ? '全局代理模式 · 仅内网直连' : '规则分流 · 直连保留原厂硬件加速')
      : '全部流量直连并恢复原厂 FFE 硬件加速';
    d.querySelectorAll('#modeTabs button').forEach(function (b) {
      b.setAttribute('aria-pressed', b.getAttribute('data-mode') === ov.core_mode ? 'true' : 'false');
      b.disabled = !isOn;
      b.style.opacity = isOn ? '' : '.5';
    });
  }

  function refreshOverview() {
    return MH.api('api/overview').then(function (ov) {
      var ok = !!ov.ok;
      $('status-badge').className = 'badge ' + (ok ? (ov.core_mode === 'direct' ? 'muted' : 'green') : 'amber');
      $('status-badge').textContent = ok
        ? (ov.core_mode === 'direct' ? '直连模式' : (ov.core_mode === 'global' ? '全局代理' : '规则分流中'))
        : '内核启动中';
      renderMasterSwitch(ov);
      $('mExit').textContent = ov.core_mode === 'direct' ? 'DIRECT（直连）' : (ov.effective_node || ov.main_now || '-');
      $('mExit').title = ov.effective_node || '';
      $('mConns').textContent = (ov.proxy_conns || 0) + ' / ' + (ov.direct_conns || 0);
      $('mRules').textContent = (ov.rule_count || 0) + ' 规则 · ' + (ov.group_count || 0) + ' 组 · ' + ((ov.manual_count || 0) + (ov.provider_count || 0)) + ' 来源';
      state.defaultTarget = ov.default_target || 'DIRECT';
      MH.sync();
    }).catch(function () {
      $('status-badge').className = 'badge red';
      $('status-badge').textContent = '连接异常';
      MH.sync();
    });
  }

  // Auto-reconnecting NDJSON traffic stream (renders both download & upload speeds).
  function startTraffic() {
    if (trafficReconnectTimer) { clearTimeout(trafficReconnectTimer); trafficReconnectTimer = null; }
    fetch(MH.base + '/api/traffic', { credentials: 'same-origin' }).then(function (res) {
      if (!res.ok || !res.body) throw new Error('stream closed');
      var reader = res.body.getReader();
      var dec = new TextDecoder(), buf = '';
      function pump() {
        reader.read().then(function (r) {
          if (r.done) {
            trafficReconnectTimer = setTimeout(startTraffic, 1500);
            return;
          }
          buf += dec.decode(r.value, { stream: true });
          var lines = buf.split('\n'); buf = lines.pop();
          lines.forEach(function (l) {
            if (!l.trim()) return;
            try {
              var o = JSON.parse(l);
              $('mSpeed').textContent = MH.fmtSpeed(o.down) + ' ↓ · ' + MH.fmtSpeed(o.up) + ' ↑';
            } catch (_) {}
          });
          pump();
        }).catch(function () {
          trafficReconnectTimer = setTimeout(startTraffic, 3000);
        });
      }
      pump();
    }).catch(function () {
      trafficReconnectTimer = setTimeout(startTraffic, 3000);
    });
  }

  var TAB_HINTS = {
    conns: '实时透视局域网流量 · 一键加规则',
    chain: '前置中转与落地节点组合 · 链式出口管理',
    proxy: '一站式管理分组、成员、切换与测速',
    pool: '管理多格式订阅源与全协议手动节点',
    rules: '自定义置顶 · 支持设备/场景/MRS',
    alert: '告警开关 · 推送通道 · 异常线索',
    lanshare: '局域网 HTTP / SOCKS5 共享代理 · 一键配置',
    corecfg: '接管诊断 · 内核参数与热升级',
    backup: '导出导入 · 迁移与排错'
  };

  function switchTabLoad() {
    if (state.currentTab !== 'conns' && MH.stopLogStream) {
      MH.stopLogStream();
    }
    if (state.currentTab === 'conns') {
      MH.refreshDeviceMap(true);
      MH.loadConns(true);
    } else if (state.currentTab === 'chain') {
      if (MH.loadChains) MH.loadChains();
    } else if (state.currentTab === 'proxy') {
      MH.loadGroups(true);
    } else if (state.currentTab === 'pool') {
      Promise.all([MH.ensureGroupNames(), MH.loadProxiesOnly()]).then(function () { MH.loadPool(); });
    } else if (state.currentTab === 'rules') {
      MH.ensureGroupNames().then(MH.loadRules);
    } else if (state.currentTab === 'alert') {
      if (MH.loadAlertTab) MH.loadAlertTab();
    } else if (state.currentTab === 'lanshare') {
      if (MH.loadLanProxySettings) MH.loadLanProxySettings();
    } else if (state.currentTab === 'corecfg') {
      MH.loadSettingsTab();
    } else if (state.currentTab === 'backup') {
      if (MH.loadBackupTab) MH.loadBackupTab();
    }
    MH.sync();
  }

  function fitFrameToContent() {
    try {
      if (window.parent === window || !window.frameElement) return;
      var frame = window.frameElement;
      try { if (!window.parent.document) return; } catch (_) { return; }
      var isStandaloneView = false;
      try {
        var pLoc = window.parent.location ? window.parent.location.search : '';
        isStandaloneView = pLoc.indexOf('view=standalone') >= 0 || !!(window.parent.document.querySelector && window.parent.document.querySelector('.rpkg-standalone'));
      } catch (_) {}
      frame.style.minHeight = '0px';
      if (isStandaloneView) {
        var r = frame.getBoundingClientRect();
        var avail = (window.parent.innerHeight || 800) - r.top - 16;
        if (avail > 360) {
          var target = Math.round(avail) + 'px';
          if (frame.style.height !== target) frame.style.height = target;
        }
      } else {
        MH.sync();
      }
    } catch (_) {}
  }

  $('masterSwitch').onchange = function (ev) {
    if (masterBusy) return;
    var on = ev.target.checked;
    var targetMode = on ? state.lastWorkMode : 'direct';
    masterBusy = true;
    ev.target.disabled = true;
    MH.api('api/mode', { mode: targetMode }).then(function () {
      MH.toast(on ? ('代理已开启（' + (targetMode === 'global' ? '全局代理' : '规则分流') + '）') : '代理已关闭，全部设备已恢复原厂硬件直连', 'ok');
      refreshOverview();
    }).catch(function (e) {
      MH.toast('切换失败：' + e.message, 'err');
      ev.target.checked = !on;
    }).finally(function () {
      masterBusy = false;
      ev.target.disabled = false;
    });
  };

  d.querySelectorAll('#modeTabs button').forEach(function (b) {
    b.onclick = function () {
      var mode = b.getAttribute('data-mode');
      MH.api('api/mode', { mode: mode }).then(function () {
        state.lastWorkMode = mode;
        refreshOverview();
        MH.toast('已切换为 ' + (mode === 'global' ? '全局代理（非内网全部走隧道）' : '规则分流'), 'ok');
      }).catch(function (e) { MH.toast('切换失败：' + e.message, 'err'); });
    };
  });

  d.querySelectorAll('#mainTabs button').forEach(function (b) {
    b.onclick = function () {
      state.currentTab = b.getAttribute('data-tab');
      d.querySelectorAll('#mainTabs button').forEach(function (x) {
        x.setAttribute('aria-pressed', x === b ? 'true' : 'false');
      });
      Object.keys(TAB_HINTS).forEach(function (t) {
        var el = $('tab-' + t);
        if (el) el.style.display = t === state.currentTab ? '' : 'none';
      });
      $('tabHint').textContent = TAB_HINTS[state.currentTab] || '';
      switchTabLoad();
    };
  });

  $('btnRefreshAll').onclick = function () {
    refreshOverview();
    switchTabLoad();
    MH.toast('已刷新状态', 'ok');
  };

  MH.refreshOverview = refreshOverview;

  MH.initConnsTab();
  MH.initGroupsTab();
  MH.initNodesTab();
  MH.initRulesTab();
  MH.initSettingsTab();
  if (MH.initAlertTab) MH.initAlertTab();
  if (MH.initBackupTab) MH.initBackupTab();
  if (MH.initToolsTab) MH.initToolsTab();
  MH.initAllCustomSelects();
  if (MH.startBuildWatcher) MH.startBuildWatcher();

  fitFrameToContent();
  refreshOverview();
  startTraffic();
  MH.ensureGroupNames();
  MH.loadConns(true);

  setInterval(fitFrameToContent, 3000);
  setInterval(function () {
    refreshOverview();
    if (state.currentTab === 'proxy') { MH.loadGroups(false); }
    if (state.currentTab === 'chain' && MH.loadChains) MH.loadChains();
    if (state.currentTab === 'conns') MH.loadConns(false);
  }, 5000);
})();
