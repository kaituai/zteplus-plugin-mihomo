/* Entry point: Hero Control Bar, Auto-Reconnecting Traffic Stream, Tab Router & Frame Sizing */
(function () {
  'use strict';
  var MH = window.MH;
  var $ = MH.$;
  var d = MH.d;
  var state = MH.state;

  var masterBusy = false;
  var trafficReconnectTimer = null;
  var trafficAbortCtrl = null;
  var overviewInFlight = false;
  var tabPollInFlight = false;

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
    if (overviewInFlight) return Promise.resolve();
    overviewInFlight = true;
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
    }).finally(function () {
      overviewInFlight = false;
    });
  }

  function stopTraffic() {
    if (trafficReconnectTimer) { clearTimeout(trafficReconnectTimer); trafficReconnectTimer = null; }
    if (trafficAbortCtrl) {
      try { trafficAbortCtrl.abort(); } catch (_) {}
      trafficAbortCtrl = null;
    }
  }

  // Auto-reconnecting NDJSON traffic stream (pauses when tab is hidden to save router CPU/RAM).
  function startTraffic() {
    stopTraffic();
    if (d.hidden) return;
    var ctrl = (typeof AbortController === 'function') ? new AbortController() : null;
    trafficAbortCtrl = ctrl;
    var opts = { credentials: 'same-origin' };
    if (ctrl) opts.signal = ctrl.signal;
    fetch(MH.base + '/api/traffic', opts).then(function (res) {
      if (!res.ok || !res.body) throw new Error('stream closed');
      var reader = res.body.getReader();
      var dec = new TextDecoder(), buf = '';
      function pump() {
        reader.read().then(function (r) {
          if (r.done) {
            if (!d.hidden && trafficAbortCtrl === ctrl) {
              trafficReconnectTimer = setTimeout(startTraffic, 1500);
            }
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
          if (!d.hidden && trafficAbortCtrl === ctrl) {
            trafficReconnectTimer = setTimeout(startTraffic, 3000);
          }
        });
      }
      pump();
    }).catch(function () {
      if (!d.hidden && trafficAbortCtrl === ctrl) {
        trafficReconnectTimer = setTimeout(startTraffic, 3000);
      }
    });
  }

  var TAB_HINTS = {
    conns: '实时连接与日志',
    chain: '链式中转与落地',
    proxy: '分组策略与选优',
    pool: '节点池与收藏',
    rules: '精细分流规则',
    alert: '告警与异常线索',
    lanshare: '内网共享代理',
    corecfg: '内核参数与升级',
    backup: '配置备份与恢复',
    trouble: '故障排查与反馈'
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
      var tabsBox = $('mainTabs');
      if (tabsBox && tabsBox.scrollWidth > tabsBox.clientWidth) {
        var activeBtn = tabsBox.querySelector('button[data-tab="' + state.currentTab + '"]');
        if (activeBtn) {
          var targetLeft = activeBtn.offsetLeft - (tabsBox.clientWidth - activeBtn.offsetWidth) / 2;
          tabsBox.scrollTo({ left: Math.max(0, targetLeft), behavior: 'smooth' });
        }
      }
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

  function pollCurrentTab() {
    if (d.hidden || tabPollInFlight) return;
    var p = null;
    if (state.currentTab === 'proxy') p = MH.loadGroups(false);
    else if (state.currentTab === 'chain' && MH.loadChains) p = MH.loadChains();
    else if (state.currentTab === 'conns') p = MH.loadConns(false);
    if (p && typeof p.finally === 'function') {
      tabPollInFlight = true;
      p.finally(function () { tabPollInFlight = false; });
    }
  }

  d.addEventListener('visibilitychange', function () {
    if (d.hidden) {
      stopTraffic();
      if (MH.stopLogStream) MH.stopLogStream();
    } else {
      fitFrameToContent();
      refreshOverview();
      startTraffic();
      pollCurrentTab();
    }
  });

  setInterval(function () {
    if (!d.hidden) fitFrameToContent();
  }, 3000);
  setInterval(function () {
    if (d.hidden) return;
    refreshOverview();
    pollCurrentTab();
  }, 5000);
})();
