/* Tab: 警告通知（推送通道状态 + 告警项开关 + 最近异常线索） */
(function () {
  'use strict';
  var MH = window.MH;
  var $ = MH.$;
  var esc = MH.esc;

  function collectNotifyPrefs() {
    return {
      main_node_down: $('swNotifyNode').checked,
      core_crash: $('swNotifyCrash').checked,
      sub_failure: $('swNotifySub').checked,
      core_upgrade: $('swNotifyUpg').checked
    };
  }

  function updateOnCount() {
    var n = 0;
    ['swNotifyNode', 'swNotifyCrash', 'swNotifySub', 'swNotifyUpg'].forEach(function (id) {
      var el = $(id);
      if (el && el.checked) n++;
    });
    var badge = $('alertOnCount');
    if (badge) badge.textContent = '已开启 ' + n + ' / 4';
  }

  function saveNotifyPrefs() {
    return MH.api('api/core-settings', { notify_prefs: collectNotifyPrefs() }).then(function () {
      MH.toast('告警开关已保存', 'ok');
    }).catch(function (e) {
      MH.toast('保存失败：' + e.message, 'err');
    });
  }

  function renderChannel(cs) {
    var badge = $('notifyStatusBadge');
    var hint = $('notifyChannelHint');
    var on = !!cs.notify_enabled;
    badge.className = 'badge ' + (on ? 'green' : 'amber');
    badge.textContent = on ? '宿主通知已接通' : '宿主未配置通知';
    if (on) {
      hint.className = 'hint blue';
      hint.innerHTML = '通知由 <b>ZTEPlus 面板统一配置</b>的渠道下发（Bark / Telegram / PushPlus / Server酱 / Webhook）。' +
        '本插件只在<b>真实状态跃迁</b>时推送并自带冷却，不会轮询刷屏；渠道与收件设备请在面板「通知中心」调整。';
    } else {
      hint.className = 'hint amber';
      hint.innerHTML = '尚未检测到宿主通知渠道。请到 <b>ZTEPlus 面板 → 通知中心</b>配置任一推送渠道并<b>重启本插件</b>，' +
        '否则下方开关不会实际发出通知。';
    }
  }

  function loadAlertSettings() {
    return MH.api('api/core-settings').then(function (cs) {
      var np = cs.notify_prefs || {};
      $('swNotifyNode').checked = np.main_node_down !== false;
      $('swNotifyCrash').checked = np.core_crash !== false;
      $('swNotifySub').checked = np.sub_failure !== false;
      $('swNotifyUpg').checked = np.core_upgrade !== false;
      renderChannel(cs);
      updateOnCount();
      MH.sync();
    }).catch(function () {});
  }

  // 最近异常线索：内核日志环里 level>=warning 的记录
  function loadAlertLogs() {
    var box = $('alertLogList');
    if (!box) return;
    MH.api('api/logs?level=warning&limit=60').then(function (r) {
      var items = (r && r.items) || [];
      var badge = $('alertLogCount');
      if (badge) badge.textContent = items.length + ' 条';
      if (!items.length) {
        box.innerHTML = '<div class="alert-log-empty">✓ 日志环中暂无 warning / error 记录，内核运行平稳</div>';
        MH.sync();
        return;
      }
      var html = '';
      items.slice().reverse().forEach(function (it) {
        var lvl = it.level === 'error' ? 'error' : 'warning';
        html += '<div class="alert-log-row ' + lvl + '">' +
          '<span class="alert-log-time mono" style="min-width:146px">' + esc(it.ts_ms ? MH.fmtLocalDateTime(it.ts_ms) : (it.time || '')) + '</span>' +
          '<span class="alert-log-lvl ' + lvl + '">' + (lvl === 'error' ? 'ERROR' : 'WARN') + '</span>' +
          '<span class="alert-log-msg">' + esc(it.message || '') + '</span>' +
          '</div>';
      });
      box.innerHTML = html;
      MH.sync();
    }).catch(function () {
      box.innerHTML = '<div class="alert-log-empty">日志读取失败（内核可能尚未就绪）</div>';
    });
  }

  function loadAlertTab() {
    loadAlertSettings();
    loadAlertLogs();
  }

  function bindAlertEvents() {
    ['swNotifyNode', 'swNotifyCrash', 'swNotifySub', 'swNotifyUpg'].forEach(function (id) {
      var el = $(id);
      if (el) el.onchange = function () { updateOnCount(); saveNotifyPrefs(); };
    });

    var tb = $('btnTestNotify');
    if (tb) tb.onclick = function () {
      MH.setBtnLoading(tb, true, '发送中');
      MH.api('api/notify/test', {}).then(function (res) {
        MH.toast((res && res.message) || '测试通知已发送', 'ok');
      }).catch(function (e) {
        MH.toast('发送失败：' + e.message, 'err');
      }).finally(function () {
        tb.disabled = false; tb.textContent = '发送测试通知';
      });
    };

    var rb = $('btnAlertLogRefresh');
    if (rb) rb.onclick = loadAlertLogs;
    var gb = $('btnAlertGoLogs');
    if (gb) gb.onclick = function () {
      // 跳到「实时连接」页的内核日志子视图
      var btn = document.querySelector('#mainTabs button[data-tab="conns"]');
      if (btn) btn.click();
      setTimeout(function () {
        var sub = document.querySelector('#connSubTabs button[data-sub="logs"]');
        if (sub) sub.click();
      }, 120);
    };
  }

  MH.loadAlertTab = loadAlertTab;
  MH.initAlertTab = function () {
    if (!$('alertLogList')) return;
    bindAlertEvents();
  };
})();
