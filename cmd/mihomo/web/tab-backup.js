/* Tab: 配置备份（配置概览 + 导出导入 + 快速排错） */
(function () {
  'use strict';
  var MH = window.MH;
  var $ = MH.$;
  var esc = MH.esc;

  var STAT_LABELS = [
    { key: 'groups', label: '代理分组', unit: '个' },
    { key: 'sub_providers', label: '订阅源', unit: '个' },
    { key: 'manual_nodes', label: '手动节点', unit: '条' },
    { key: 'chain_proxies', label: '链式节点', unit: '条' },
    { key: 'rules', label: '自定义规则', unit: '条', enabledKey: 'rules' },
    { key: 'scene_rules', label: '场景分流', unit: '个', enabledKey: 'scene_rules' },
    { key: 'device_policies', label: '设备策略', unit: '台', enabledKey: 'device_policies' },
    { key: 'rule_providers', label: '远程规则集', unit: '个', enabledKey: 'rule_providers' }
  ];

  function renderStats(ov) {
    var box = $('backupStats');
    var counts = ov.counts || {};
    var enabled = ov.enabled || {};
    var html = '';
    STAT_LABELS.forEach(function (s) {
      var n = counts[s.key] || 0;
      var sub;
      if (n === 0) {
        sub = '未配置';
      } else if (s.enabledKey) {
        sub = '启用 ' + (enabled[s.enabledKey] || 0) + ' / ' + n;
      } else {
        sub = '已配置';
      }
      html += '<div class="backup-stat' + (n ? '' : ' zero') + '">' +
        '<div class="backup-stat-label">' + esc(s.label) + '</div>' +
        '<div class="backup-stat-value">' + n + '<span>' + s.unit + '</span></div>' +
        '<div class="backup-stat-sub">' + esc(sub) + '</div>' +
        '</div>';
    });
    box.innerHTML = html;

    var badge = $('backupSizeBadge');
    if (badge) {
      badge.className = 'badge ' + (ov.settings_bytes ? 'green' : 'muted');
      badge.textContent = ov.settings_bytes
        ? ('备份体积 ' + MH.fmtBytes(ov.settings_bytes))
        : '尚无落盘配置';
    }

    var hint = $('backupFlashHint');
    if (hint) {
      var free = Number(ov.flash_free_bytes || 0);
      if (free && free < 4 * 1048576) {
        hint.style.display = '';
        hint.className = 'hint amber mt12';
        hint.innerHTML = '<b>闪存余量偏低：</b>/Plugin 仅剩 ' + MH.fmtBytes(free) +
          '，导入大备份前建议先清理不用的订阅缓存。';
      } else {
        hint.style.display = 'none';
      }
    }
    MH.sync();
  }

  function loadBackupTab() {
    MH.api('api/backup/overview').then(renderStats).catch(function (e) {
      var box = $('backupStats');
      if (box) box.innerHTML = '<div class="empty">统计失败：' + esc(e.message) + '</div>';
    });
  }

  function doImport(file) {
    var reader = new FileReader();
    reader.onload = function () {
      var text = String(reader.result || '');
      var j;
      try {
        j = JSON.parse(text);
      } catch (_) {
        MH.toast('文件不是合法 JSON，无法导入', 'err');
        return;
      }
      MH.askConfirm({
        title: '导入配置备份',
        message: '文件「' + file.name + '」（' + MH.fmtBytes(file.size) + '）包含：\n' +
          '· 代理分组 ' + ((j.groups || []).length) + ' 个\n' +
          '· 订阅源 ' + ((j.sub_providers || []).length) + ' 个\n' +
          '· 手动节点 ' + ((j.manual_nodes || []).length) + ' 条\n' +
          '· 自定义规则 ' + ((j.rules || []).length) + ' 条\n\n' +
          '导入会覆盖当前全部配置并立即热重载。确定继续？',
        okText: '确认导入',
        danger: true,
        onConfirm: function () {
          fetch(MH.base + '/api/settings/import', {
            method: 'POST', credentials: 'same-origin',
            headers: { 'Content-Type': 'application/json' },
            body: text
          }).then(function (r) {
            return r.json().then(function (res) {
              if (!r.ok) throw new Error((res && res.error) || ('HTTP ' + r.status));
              return res;
            });
          }).then(function (res) {
            MH.toast((res && res.message) || '配置备份已导入并热生效', 'ok');
            if (MH.ensureGroupNames) MH.ensureGroupNames();
            if (MH.refreshOverview) MH.refreshOverview();
            loadBackupTab();
          }).catch(function (e) { MH.toast('导入失败：' + e.message, 'err'); });
        }
      });
    };
    reader.readAsText(file);
  }

  function initBackupTab() {
    if (!$('backupStats')) return;

    $('btnBackupRefresh').onclick = loadBackupTab;
    $('btnExportSettings').href = MH.base + '/api/settings/export';
    $('btnExportYaml').href = MH.base + '/api/config/export';

    $('btnImportSettings').onclick = function () { $('inpImportFile').click(); };
    $('inpImportFile').onchange = function (ev) {
      var file = ev.target.files && ev.target.files[0];
      ev.target.value = '';
      if (file) doImport(file);
    };

    $('btnBackupDiagnose').onclick = function () {
      var btn = document.querySelector('#mainTabs button[data-tab="proxy"]');
      if (btn) btn.click();
      setTimeout(function () {
        var inp = $('diagInput');
        if (inp) { inp.focus(); inp.scrollIntoView({ block: 'center', behavior: 'smooth' }); }
      }, 150);
    };

    $('btnBackupFlushFakeIP').onclick = function () {
      var btn = $('btnBackupFlushFakeIP');
      btn.disabled = true; btn.textContent = '清理中…';
      MH.api('api/cache/fakeip/flush', { close_connections: false }).then(function (res) {
        MH.toast((res && res.message) || 'Fake-IP 缓存已清理', 'ok');
      }).catch(function (e) { MH.toast('清理失败：' + e.message, 'err'); })
        .finally(function () { btn.disabled = false; btn.textContent = '立即清理'; });
    };

    $('btnBackupGoLogs').onclick = function () {
      var btn = document.querySelector('#mainTabs button[data-tab="conns"]');
      if (btn) btn.click();
      setTimeout(function () {
        var sub = document.querySelector('#connSubTabs button[data-sub="logs"]');
        if (sub) sub.click();
      }, 120);
    };

    $('btnFactoryReset').onclick = function () {
      MH.askConfirm({
        title: '重置为出厂配置',
        message: '将清空全部代理分组、订阅源、手动节点、链式节点、分流规则、场景分流与设备策略，' +
          '回到刚安装插件时的状态（告警开关会保留）。\n\n' +
          '此操作不可撤销，建议先点上方「导出备份」。确定继续？',
        okText: '我已导出，确认重置',
        danger: true,
        onConfirm: function () {
          MH.api('api/settings/reset', { confirm: 'RESET-ALL-CONFIG' }).then(function (res) {
            MH.toast((res && res.message) || '配置已重置为出厂默认', 'ok');
            if (MH.refreshOverview) MH.refreshOverview();
            if (MH.ensureGroupNames) MH.ensureGroupNames();
            loadBackupTab();
          }).catch(function (e) { MH.toast('重置失败：' + e.message, 'err'); });
        }
      });
    };
  }

  MH.loadBackupTab = loadBackupTab;
  MH.initBackupTab = initBackupTab;
})();
