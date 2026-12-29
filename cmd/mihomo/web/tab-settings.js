/* Tab 5: Proxy Settings (Runtime Status + Sniffer/QUIC/DelayURL + Notify Prefs + Core Mirror/Upload + Backup) */
(function () {
  'use strict';
  var MH = window.MH;
  var $ = MH.$;
  var d = MH.d;

  var coreUpgPollTimer = null;

  function loadSystemStatus() {
    MH.api('api/system-status').then(function (st) {
      $('sysPorts').textContent = 'DNS :' + (String(st.dns_listen || '').split(':').pop() || '1058') + ' · REDIR :' + st.redir_port;
      $('sysPortsSub').textContent = 'Web ' + (st.web_listen || '127.0.0.1:9119') + '（仅回环）';
      $('sysUpstream').textContent = st.upstream_dns_active ? '已复用宿主加密 DNS' : '内置 DoH 回退';
      $('sysUpstreamSub').textContent = st.upstream_dns_active ? st.upstream_dns : 'Alidns / DNSPod DoH';
      var flashMB = st.flash_free_bytes ? (st.flash_free_bytes / 1048576).toFixed(1) + ' MiB' : '-';
      $('sysFlash').textContent = flashMB;
      $('sysFlashSub').textContent = '安全底线 2.5 MiB · 健康';
      var tmpMB = st.tmp_free_bytes ? (st.tmp_free_bytes / 1048576).toFixed(0) + ' MiB' : '-';
      $('sysTmpNotify').textContent = tmpMB + ' tmpfs';
      $('sysTmpSub').textContent = '宿主通知中心：' + (st.notify_enabled ? '已接通' : '未配置');
    }).catch(function () {});
  }

  function renderCoreVersion(cv) {
    $('coreCurVer').textContent = (cv.current || 'unknown') + (cv.hot_upgraded ? ' (热升级)' : '');
    $('coreBundledVer').textContent = cv.bundled || '内置版';
    var latest = cv.latest || '';
    $('coreLatestVer').textContent = latest || (cv.running ? '检查中…' : '尚未检查');
    var canUpg = !!cv.has_update && !cv.running;
    $('btnUpgradeCore').style.display = canUpg ? '' : 'none';
    $('btnCheckCoreVer').disabled = !!cv.running;
    $('btnUploadCore').disabled = !!cv.running;
    $('btnCheckCoreVer').textContent = cv.running ? '正在处理…' : '检查更新';

    var stageTxt = '就绪';
    var stageColor = '';
    if (cv.running) {
      stageTxt = { checking: '检查中', downloading: '写入中', installing: '替换中', restarting: '重启验证中' }[cv.stage] || '处理中';
      stageColor = 'var(--primary-text)';
    } else if (cv.stage === 'error') {
      stageTxt = '异常';
      stageColor = 'var(--red,#dc2626)';
    } else if (cv.has_update) {
      stageTxt = '发现新版本 ' + latest;
      stageColor = 'var(--amber,#d97706)';
    } else if (latest || cv.stage === 'done') {
      stageTxt = '已是最新';
      stageColor = 'var(--green,#059669)';
    }
    $('coreUpgStage').textContent = stageTxt;
    $('coreUpgStage').style.color = stageColor;
    $('coreUpgMsg').textContent = cv.message || '点击「检查更新」查询 MetaCubeX/mihomo 最新稳定版，或直接点「上传本地内核」。';

    if (cv.running || (cv.progress > 0 && cv.progress < 100)) {
      $('coreUpgPct').style.display = '';
      $('coreUpgPct').textContent = (cv.progress || 0) + '%';
      $('coreUpgBar').style.width = (cv.progress || 0) + '%';
    } else {
      $('coreUpgPct').style.display = 'none';
      $('coreUpgBar').style.width = cv.stage === 'done' ? '100%' : '0%';
    }
  }

  function loadCoreVersion() {
    MH.api('api/core-version').then(function (cv) {
      renderCoreVersion(cv);
      if (cv.running && !coreUpgPollTimer) startCoreUpgPoll();
    }).catch(function () {
      $('coreCurVer').textContent = '-';
    });
  }

  function startCoreUpgPoll() {
    if (coreUpgPollTimer) clearInterval(coreUpgPollTimer);
    coreUpgPollTimer = setInterval(function () {
      MH.api('api/core-version').then(function (cv) {
        renderCoreVersion(cv);
        if (!cv.running) {
          clearInterval(coreUpgPollTimer);
          coreUpgPollTimer = null;
          MH.toast(cv.message || '内核版本操作完成', cv.stage === 'error' ? 'err' : 'ok');
          if (MH.refreshOverview) MH.refreshOverview();
        }
      }).catch(function () {});
    }, 1800);
  }

  function loadSettingsTab() {
    loadSystemStatus();
    MH.api('api/core-settings').then(function (cs) {
      $('swSniffer').checked = !!cs.sniffer_enabled;
      $('swQuic').checked = !!cs.reject_quic;
      $('swTcpConcurrent').checked = cs.tcp_concurrent !== false;
      $('swUnifiedDelay').checked = cs.unified_delay !== false;
      $('inpDelayTestUrl').value = cs.delay_test_url || 'https://www.gstatic.com/generate_204';
      $('inpCoreMirror').value = cs.core_mirror_url || '';

      var np = cs.notify_prefs || {};
      $('swNotifyNode').checked = np.main_node_down !== false;
      $('swNotifyCrash').checked = np.core_crash !== false;
      $('swNotifySub').checked = np.sub_failure !== false;
      $('swNotifyUpg').checked = np.core_upgrade !== false;

      var nb = $('notifyStatusBadge');
      if (nb) {
        nb.className = 'badge ' + (cs.notify_enabled ? 'green' : 'muted');
        nb.textContent = cs.notify_enabled ? '宿主通知已接通' : '宿主未配置通知';
      }
      $('coreSaveBadge').className = 'badge muted';
      $('coreSaveBadge').textContent = '自动保存';
      MH.sync();
    });
    loadCoreVersion();
    if (MH.loadLanProxySettings) MH.loadLanProxySettings();
  }

  function collectNotifyPrefs() {
    return {
      main_node_down: $('swNotifyNode').checked,
      core_crash: $('swNotifyCrash').checked,
      sub_failure: $('swNotifySub').checked,
      core_upgrade: $('swNotifyUpg').checked
    };
  }

  function saveCoreSettings(payload, okMsg) {
    var badge = $('coreSaveBadge');
    badge.className = 'badge blue'; badge.textContent = '正在保存…';
    return MH.api('api/core-settings', payload).then(function () {
      badge.className = 'badge green'; badge.textContent = '已保存生效';
      MH.toast(okMsg || '代理设置已保存', 'ok');
      if (MH.refreshOverview) MH.refreshOverview();
    }).catch(function (e) {
      badge.className = 'badge red'; badge.textContent = '保存失败';
      MH.toast('保存失败：' + e.message, 'err');
    });
  }

  function initSettingsTab() {
    d.querySelectorAll('.core-auto-save').forEach(function (el) {
      el.onchange = function () {
        saveCoreSettings({
          sniffer_enabled: $('swSniffer').checked,
          reject_quic: $('swQuic').checked,
          tcp_concurrent: $('swTcpConcurrent').checked,
          unified_delay: $('swUnifiedDelay').checked
        }, '代理设置已热生效');
      };
    });

    d.querySelectorAll('.notify-auto-save').forEach(function (el) {
      el.onchange = function () {
        saveCoreSettings({ notify_prefs: collectNotifyPrefs() }, '通知告警开关已保存');
      };
    });

    $('btnSaveDelayUrl').onclick = function () {
      var u = $('inpDelayTestUrl').value.trim();
      if (!u || u.indexOf('http') !== 0) { MH.toast('请输入有效的 http(s) 测速 URL', 'err'); return; }
      saveCoreSettings({ delay_test_url: u }, '测速地址已保存并热生效');
    };

    $('btnSaveCoreMirror').onclick = function () {
      var m = $('inpCoreMirror').value.trim();
      if (m && m.indexOf('http://') !== 0 && m.indexOf('https://') !== 0) {
        MH.toast('镜像前缀须以 http:// 或 https:// 开头（留空则恢复默认）', 'err');
        return;
      }
      saveCoreSettings({ core_mirror_url: m }, m ? '已保存自定义下载加速镜像' : '已恢复默认加速源');
    };

    $('btnTestNotify').onclick = function () {
      var btn = $('btnTestNotify');
      btn.disabled = true; btn.textContent = '发送中…';
      MH.api('api/notify/test', {}).then(function (res) {
        MH.toast((res && res.message) || '测试通知已发送', 'ok');
      }).catch(function (e) {
        MH.toast('发送失败：' + e.message, 'err');
      }).finally(function () {
        btn.disabled = false; btn.textContent = '发送测试通知';
      });
    };

    $('btnCheckCoreVer').onclick = function () {
      $('btnCheckCoreVer').disabled = true;
      $('btnCheckCoreVer').textContent = '查询中…';
      MH.api('api/core-version/check', {}).then(function () {
        startCoreUpgPoll();
      }).catch(function (e) { MH.toast('检查更新失败：' + e.message, 'err'); loadCoreVersion(); });
    };

    $('btnUpgradeCore').onclick = function () {
      MH.askConfirm({
        title: '在线热升级 mihomo 内核',
        message: '将自动通过优选通道（含已配置的自定义镜像）下载 Linux ARM64 官方内核到内存盘，校验 ELF 后原子切换并重启（异常自动回滚）。\n注意：路由器整机重启后会恢复插件包内置内核。确定继续？',
        okText: '立即热升级',
        onConfirm: function () {
          MH.api('api/core-version/update', {}).then(function () {
            startCoreUpgPoll();
          }).catch(function (e) { MH.toast('启动升级失败：' + e.message, 'err'); });
        }
      });
    };

    // Local manual core upload (.gz or raw ARM64 ELF)
    $('btnUploadCore').onclick = function () { $('inpCoreFile').click(); };
    $('inpCoreFile').onchange = function (ev) {
      var file = ev.target.files && ev.target.files[0];
      ev.target.value = '';
      if (!file) return;
      MH.askConfirm({
        title: '上传本地内核热替换',
        message: '即将上传「' + file.name + '」（' + MH.fmtBytes(file.size) + '）到内存盘，自动校验 Linux ARM64 ELF 并热重启验证。\n若启动失败会自动回滚到当前内核。确定继续？',
        okText: '开始上传替换',
        onConfirm: function () {
          var fd = new FormData();
          fd.append('file', file, file.name);
          $('btnUploadCore').disabled = true;
          $('btnUploadCore').textContent = '上传替换中…';
          $('btnCheckCoreVer').disabled = true;
          $('coreUpgMsg').textContent = '正在上传并校验本地内核文件「' + file.name + '」…';
          $('coreUpgPct').style.display = '';
          $('coreUpgPct').textContent = '35%';
          $('coreUpgBar').style.width = '35%';
          startCoreUpgPoll();

          fetch(MH.base + '/api/core-version/upload', {
            method: 'POST',
            credentials: 'same-origin',
            body: fd
          }).then(function (r) {
            return r.json().then(function (j) {
              if (!r.ok) throw new Error((j && j.error) || ('HTTP ' + r.status));
              return j;
            });
          }).then(function (res) {
            MH.toast((res && res.message) || '本地内核热替换成功', 'ok');
            loadCoreVersion();
            if (MH.refreshOverview) MH.refreshOverview();
          }).catch(function (e) {
            MH.toast('上传替换失败：' + e.message, 'err');
            loadCoreVersion();
          }).finally(function () {
            $('btnUploadCore').disabled = false;
            $('btnUploadCore').textContent = '上传本地内核';
          });
        }
      });
    };

    // JSON settings export/import links
    $('btnExportSettings').href = MH.base + '/api/settings/export';
    $('btnExportYaml').href = MH.base + '/api/config/export';
    $('btnImportSettings').onclick = function () { $('inpImportFile').click(); };
    $('inpImportFile').onchange = function (ev) {
      var file = ev.target.files && ev.target.files[0];
      ev.target.value = '';
      if (!file) return;
      var reader = new FileReader();
      reader.onload = function () {
        var text = String(reader.result || '');
        MH.askConfirm({
          title: '导入插件配置备份',
          message: '即将用「' + file.name + '」覆盖当前所有代理分组、订阅源、手动节点与分流规则，并立即热重载生效。确定继续？',
          okText: '确认导入',
          danger: true,
          onConfirm: function () {
            fetch(MH.base + '/api/settings/import', {
              method: 'POST', credentials: 'same-origin',
              headers: { 'Content-Type': 'application/json' },
              body: text
            }).then(function (r) {
              return r.json().then(function (j) {
                if (!r.ok) throw new Error((j && j.error) || ('HTTP ' + r.status));
                return j;
              });
            }).then(function (res) {
              MH.toast((res && res.message) || '配置备份已导入并热生效', 'ok');
              MH.ensureGroupNames().then(function () {
                if (MH.refreshOverview) MH.refreshOverview();
                loadSettingsTab();
              });
            }).catch(function (e) { MH.toast('导入失败：' + e.message, 'err'); });
          }
        });
      };
      reader.readAsText(file);
    };
  }

  MH.loadSettingsTab = loadSettingsTab;
  MH.initSettingsTab = initSettingsTab;
})();
