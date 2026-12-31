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

  function showInfo(title, text) {
    var body = String(text || '').trim() || '暂无详细说明';
    MH.askConfirm({
      title: title || '功能说明',
      message: body,
      infoOnly: true,
      okText: '知道了'
    });
  }

  // Collapse verbose card/setting descriptions into a right-aligned "!" button on the title row (PC & H5).
  function ensureTitleFlexWrap(h) {
    var p = h.parentElement;
    if (!p) return h;
    if (p.classList.contains('title-row-flex')) return p;
    // If h already sits inside a horizontal .row (e.g. h2 + badges), use that row and keep badges next to title
    if (p.tagName === 'DIV' && p.classList.contains('row') && p.querySelectorAll('h2, h3').length === 1) {
      p.classList.add('title-row-flex');
      return p;
    }
    var wrap = d.createElement('div');
    wrap.className = 'title-row-flex';
    p.insertBefore(wrap, h);
    wrap.appendChild(h);
    return wrap;
  }

  function bindInfoButtonToDescs(titleRowEl, descEls, headingText) {
    if (!titleRowEl || !descEls || !descEls.length) return;
    var btn = titleRowEl.querySelector('.h5-info-btn');
    if (!btn) {
      btn = d.createElement('button');
      btn.type = 'button';
      btn.className = 'h5-info-btn';
      btn.setAttribute('aria-label', '查看说明');
      btn.title = '查看说明';
      btn.textContent = '!';
      titleRowEl.appendChild(btn);
    }
    var refs = (btn._mhInfoEls || []).slice();
    descEls.forEach(function (el) {
      if (refs.indexOf(el) < 0) refs.push(el);
      el.classList.add('h5-collapsed-desc');
      el.removeAttribute('data-h5-info');
    });
    btn._mhInfoTitle = headingText || btn._mhInfoTitle || '功能说明';
    btn._mhInfoEls = refs;
  }

  function collectP2m(root) {
    return Array.prototype.slice.call(root.querySelectorAll('p.muted, p.muted.sm')).filter(function (p) {
      return !p.id || p.id !== 'connSummary';
    });
  }

  function setupH5InfoButtons() {
    var cards = d.querySelectorAll('main section .card');
    Array.prototype.forEach.call(cards, function (card) {
      if (card.closest('[id^="src-"]')) return;
      // Never touch nested group cards dynamically generated inside groupList (no muted desc there anyway)
      var head = card.querySelector(':scope > .card-head');
      if (head) {
        var h = head.querySelector('h2, h3');
        var descs = collectP2m(head);
        var extras = [];
        var notifyHint = card.querySelector(':scope > #notifyChannelHint');
        if (notifyHint) extras.push(notifyHint);
        var merged = descs.concat(extras);
        if (merged.length && h) {
          var titleRow = ensureTitleFlexWrap(h);
          bindInfoButtonToDescs(titleRow, merged, h.textContent.trim());
        }
        return;
      }

      // Cards without .card-head: find top-level h2.m0 / h3.m0 (prefer first), look for description <p> under same card section
      var hs = card.querySelectorAll('h2.m0, h3.m0');
      var usedTitleRows = [];
      for (var i = 0; i < hs.length; i++) {
        var h = hs[i];
        if (h.closest('.card-head')) continue;
        // Find nearest wrapper containing h (or its .row parent) and following p.muted inside the same card root
        var rowEl = ensureTitleFlexWrap(h);
        if (usedTitleRows.indexOf(rowEl) >= 0) continue;
        usedTitleRows.push(rowEl);

        var descs = [];
        // 1) p.muted inside the same text container (parent of rowEl), or direct siblings in card
        var textHost = rowEl.parentElement && rowEl.parentElement !== card ? rowEl.parentElement : card;
        Array.prototype.forEach.call(textHost.querySelectorAll(':scope > p.muted'), function (p) { descs.push(p); });
        // 2) For hero-top cards (lanshare, chain), also collect any extra p.muted under .lanshare-hero-top > div:first-child
        if (!descs.length) {
          var topWrap = card.querySelector('.lanshare-hero-top, .chain-hero-top');
          if (topWrap && topWrap.contains(h)) {
            Array.prototype.forEach.call(topWrap.querySelectorAll('p.muted'), function (p) { if (!p.closest('.chain-flow-banner')) descs.push(p); });
          }
        }
        if (descs.length) {
          bindInfoButtonToDescs(rowEl, descs, h.textContent.trim());
        }
      }

      // 兜底策略 specific setting-row inside card (has h2.m0 + p.muted under .setting-row-text)
      var stRows = card.querySelectorAll('.setting-row-text');
      Array.prototype.forEach.call(stRows, function (st) {
        if (st.closest('.setting-row')) {
          // Only cards with h2 (like 兜底策略) if not already bound
          var h = st.querySelector('h2');
          var pDescs = collectP2m(st);
          if (h && pDescs.length) {
            bindInfoButtonToDescs(ensureTitleFlexWrap(h), pDescs, h.textContent.trim());
          }
        }
      });
    });

    // Sub-setting rows (Sniffer / QUIC / TCP concurrent / IPv6): collapse explanation into title-row "!"
    var subTexts = d.querySelectorAll('main section .setting-row-text');
    Array.prototype.forEach.call(subTexts, function (st) {
      var hDiv = st.querySelector(':scope > div:first-child');
      var ps = st.querySelectorAll(':scope > p.muted');
      if (!hDiv || !ps.length) return;
      var headingText = (hDiv.textContent || '').replace(/\s+/g, ' ').trim();
      hDiv.classList.add('title-row-flex');
      bindInfoButtonToDescs(hDiv, Array.prototype.slice.call(ps), headingText);
    });
  }

  d.addEventListener('click', function (ev) {
    var btn = ev.target && ev.target.closest ? ev.target.closest('.h5-info-btn') : null;
    if (!btn) return;
    ev.preventDefault();
    ev.stopPropagation();
    var els = btn._mhInfoEls || [];
    var parts = [];
    els.forEach(function (el) {
      var t = (el.textContent || '').replace(/\s+/g, ' ').trim();
      if (t && parts.indexOf(t) < 0) parts.push(t);
    });
    showInfo(btn._mhInfoTitle || '功能说明', parts.join('\n\n'));
  }, true);
  // Native #mainTabs self-pinning via transform: no duplicate bar, no layout shift, never overflows border.
  var navPinned = false;
  var navNaturalDocTop = 0;
  var navRaf = 0;

  function hostViewportInfo() {
    var vw = window.innerWidth || 0, vh = window.innerHeight || 0;
    var frTop = 0, hostWin = window, hasHost = false;
    try {
      if (window.frameElement) {
        var fr = window.frameElement.getBoundingClientRect();
        frTop = fr.top;
      }
      if (window.parent && window.parent !== window) {
        hostWin = window.parent;
        hasHost = true;
        vw = hostWin.innerWidth || vw;
        vh = hostWin.innerHeight || vh;
      }
    } catch (_) { hasHost = false; }
    return { vw: vw, vh: vh, frTop: frTop, hasHost: hasHost, hostWin: hostWin };
  }

  function topInsetInHost(hostWin, hasHost) {
    var inset = 8;
    if (!hasHost) return inset;
    try {
      var hd = hostWin.document;
      if (!hd) return inset;
      // Detect a fixed top bar on host (e.g. sticky status header) and sit right below it.
      var candidates = hd.querySelectorAll('header, .topbar, .m-head, [class*="fixed"]');
      for (var i = 0; i < candidates.length; i++) {
        var el = candidates[i];
        var cs = hostWin.getComputedStyle(el);
        if (cs.position !== 'fixed' && cs.position !== 'sticky') continue;
        var r = el.getBoundingClientRect();
        if (r.width > 0 && r.top >= -2 && r.top < 40 && r.height > 20 && r.height < 90 && r.bottom < 120) {
          inset = Math.max(inset, r.bottom + 4);
        }
      }
    } catch (_) {}
    return inset;
  }

  function updateMainTabsPin() {
    var nav = d.querySelector('.nav-bar');
    var mainTabs = $('mainTabs');
    if (!nav || !mainTabs) return;
    var info = hostViewportInfo();
    if (info.vw > 720) {
      if (navPinned) { nav.classList.remove('is-stuck'); nav.style.transform = ''; navPinned = false; }
      return;
    }
    var hostScrollY = 0;
    try { hostScrollY = info.hostWin.scrollY || info.hostWin.pageYOffset || 0; } catch (_) {}
    var inset = topInsetInHost(info.hostWin, info.hasHost);

    // Natural screen Y of nav (unpinned): fr.top (screen-relative) + nav local top in iframe document (untransformed).
    var localTop = nav.getBoundingClientRect().top - (nav._pinDelta || 0);
    var naturalScreenY = info.frTop + localTop;

    var isDialogOpen = false;
    try {
      if (info.hasHost && info.hostWin.document.querySelector('dialog[open]')) isDialogOpen = true;
    } catch (_) {}

    if (!isDialogOpen && naturalScreenY < inset) {
      var delta = Math.round(inset - naturalScreenY);
      nav._pinDelta = delta;
      nav.style.transform = 'translate3d(0,' + delta + 'px,0)';
      if (!navPinned) { nav.classList.add('is-stuck'); navPinned = true; }
    } else if (navPinned) {
      nav.classList.remove('is-stuck');
      nav.style.transform = '';
      nav._pinDelta = 0;
      navPinned = false;
    }
  }

  function schedulePinNav() {
    if (navRaf) return;
    navRaf = setTimeout(function () { navRaf = 0; updateMainTabsPin(); }, 16);
  }

  function bindFloatNav() {
    // Remove any legacy floating nav DOM if present
    var legacy = d.getElementById('mhFloatNav');
    if (legacy && legacy.parentNode) legacy.parentNode.removeChild(legacy);
    window.addEventListener('scroll', schedulePinNav, { passive: true });
    window.addEventListener('resize', schedulePinNav);
    try {
      if (window.parent && window.parent !== window) {
        window.parent.addEventListener('scroll', schedulePinNav, { passive: true });
        window.parent.addEventListener('resize', schedulePinNav);
      }
    } catch (_) {}
    setupH5InfoButtons();
    updateMainTabsPin();
  }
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
      updateMainTabsPin();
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
  bindFloatNav();
  MH.showInfo = showInfo;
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
