/* Tab: 内核设置（接管状态 + 局域网共享代理 + 分流识别参数 + 内核热升级）
   告警开关已迁至 tab-alert.js，备份导入已迁至 tab-backup.js */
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

  function renderFakeIpFilter(customList, builtinList) {
    var box = $('builtinFakeIpTags');
    if (box && Array.isArray(builtinList)) {
      box.innerHTML = builtinList.map(function (item) {
        return '<span class="badge muted mono">' + MH.esc(item) + '</span>';
      }).join('');
    }
    var arr = Array.isArray(customList) ? customList : [];
    var ta = $('txtFakeIpFilter');
    if (ta) ta.value = arr.join('\n');
    var badge = $('ffCountBadge');
    if (badge) {
      badge.className = 'badge ' + (arr.length ? 'blue' : 'muted');
      badge.textContent = arr.length + ' 条自定义';
    }
  }

  function loadSettingsTab() {
    loadSystemStatus();
    MH.api('api/core-settings').then(function (cs) {
      $('swSniffer').checked = !!cs.sniffer_enabled;
      $('swQuic').checked = !!cs.reject_quic;
      $('swTcpConcurrent').checked = cs.tcp_concurrent !== false;
      $('swUnifiedDelay').checked = cs.unified_delay !== false;
      if ($('swIPv6')) $('swIPv6').checked = !!cs.ipv6_enabled;
      $('inpDelayTestUrl').value = cs.delay_test_url || 'https://www.gstatic.com/generate_204';
      $('inpCoreMirror').value = cs.core_mirror_url || '';
      renderFakeIpFilter(cs.fake_ip_filter || [], cs.builtin_fake_ip_filter || []);
      if ($('swWhitelistMode')) $('swWhitelistMode').checked = !!cs.whitelist_mode;
      if ($('txtDirectOverrides')) $('txtDirectOverrides').value = (cs.direct_overrides || []).join('\n');
      if ($('directOverrideCountBadge')) $('directOverrideCountBadge').textContent = (cs.direct_overrides || []).length + ' 条';

      var nb2 = $('coreSaveBadge');
      if (nb2) { nb2.className = 'badge muted'; nb2.textContent = '自动保存'; }
      MH.sync();
    });
    loadCoreVersion();

  }

  function saveCoreSettings(payload, okMsg) {
    var badge = $('coreSaveBadge');
    badge.className = 'badge blue'; badge.textContent = '正在保存…';
    return MH.api('api/core-settings', payload).then(function () {
      badge.className = 'badge green'; badge.textContent = '已保存生效';
      MH.toast(okMsg || '内核设置已保存', 'ok');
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
          unified_delay: $('swUnifiedDelay').checked,
          ipv6_enabled: $('swIPv6') ? $('swIPv6').checked : false
        }, '内核参数已热生效');
      };
    });

    if ($('btnSaveFakeIpFilter')) {
      $('btnSaveFakeIpFilter').onclick = function () {
        var raw = ($('txtFakeIpFilter') && $('txtFakeIpFilter').value) || '';
        var lines = raw.split(/\r?\n/).map(function (s) { return s.trim(); }).filter(function (s) { return s && s.indexOf('#') !== 0; });
        var btn = $('btnSaveFakeIpFilter');
        MH.setBtnLoading(btn, true, '保存中');
        saveCoreSettings({ fake_ip_filter: lines }, 'Fake-IP 跳过清单已保存并清理缓存').then(function () {
          return MH.api('api/core-settings').then(function (cs) {
            renderFakeIpFilter(cs.fake_ip_filter || [], cs.builtin_fake_ip_filter || []);
      if ($('swWhitelistMode')) $('swWhitelistMode').checked = !!cs.whitelist_mode;
      if ($('txtDirectOverrides')) $('txtDirectOverrides').value = (cs.direct_overrides || []).join('\n');
      if ($('directOverrideCountBadge')) $('directOverrideCountBadge').textContent = (cs.direct_overrides || []).length + ' 条';
          });
        }).finally(function () {
          MH.setBtnLoading(btn, false);
        });
      };
    }

    if ($('btnClearFakeIpFilter')) {
      $('btnClearFakeIpFilter').onclick = function () {
        if ($('txtFakeIpFilter')) $('txtFakeIpFilter').value = '';
        saveCoreSettings({ fake_ip_filter: [] }, '已清空自定义 Fake-IP 跳过清单').then(function () {
          renderFakeIpFilter([], null);
        });
      };
    }

    if ($('swWhitelistMode')) {
      $('swWhitelistMode').onchange = function () {
        var on = $('swWhitelistMode').checked;
        saveCoreSettings({ whitelist_mode: on }, on ? '已开启白名单模式（仅命中代理规则的域名走代理）' : '已关闭白名单模式，恢复默认分流').then(function () {
          return MH.api('api/core-settings').then(function (cs) {
            if ($('swWhitelistMode')) $('swWhitelistMode').checked = !!cs.whitelist_mode;
          });
        });
      };
    }

    if ($('btnSaveDirectOverrides')) {
      $('btnSaveDirectOverrides').onclick = function () {
        var raw = ($('txtDirectOverrides') && $('txtDirectOverrides').value) || '';
        var lines = raw.split(/\r?\n/).map(function (s) { return s.trim(); }).filter(function (s) { return s && s.indexOf('#') !== 0; });
        var btn = $('btnSaveDirectOverrides');
        MH.setBtnLoading(btn, true, '保存中');
        saveCoreSettings({ direct_overrides: lines }, '优先直连名单已保存并清理缓存').then(function () {
          return MH.api('api/core-settings').then(function (cs) {
            if ($('txtDirectOverrides')) $('txtDirectOverrides').value = (cs.direct_overrides || []).join('\n');
            if ($('directOverrideCountBadge')) $('directOverrideCountBadge').textContent = (cs.direct_overrides || []).length + ' 条';
          });
        }).finally(function () {
          MH.setBtnLoading(btn, false);
        });
      };
    }

    if ($('btnClearDirectOverrides')) {
      $('btnClearDirectOverrides').onclick = function () {
        if ($('txtDirectOverrides')) $('txtDirectOverrides').value = '';
        saveCoreSettings({ direct_overrides: [] }, '已清空优先直连名单').then(function () {
          if ($('directOverrideCountBadge')) $('directOverrideCountBadge').textContent = '0 条';
        });
      };
    }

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

  }

  MH.loadSettingsTab = loadSettingsTab;
  MH.initSettingsTab = initSettingsTab;
})();
