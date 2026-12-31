/* Unified Full-Browser Native <dialog> Stack & ZTEPlus 1:1 Custom Select Engine */
(function () {
  'use strict';
  var MH = window.MH;
  var d = MH.d;
  var esc = MH.esc;
  var getHostDoc = MH.getHostDoc;

  var chevronSVG = '<svg class="select-chevron" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m6 9 6 6 6-6"/></svg>';
  var checkSVG = '<span class="select-check"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round"><path d="M20 6 9 17l-5-5"/></svg></span>';

  function dialogCssHref() {
    var base = (MH.base || '/api/v1/rpkg-ui/mihomo').replace(/\/+$/, '');
    try {
      return new URL(base + '/dialog.css?v=93', window.location.origin).href;
    } catch (_) {
      return base + '/dialog.css?v=93';
    }
  }

  function ensureHostDialogStyles() {
    var hd = getHostDoc();
    var oldIds = [
      'mihomo-dialog-css', 'mihomo-dialog-css-v2', 'mihomo-dialog-css-v3', 'mihomo-dialog-css-v4',
      'mihomo-dialog-css-v5', 'mihomo-dialog-css-v6', 'mihomo-dialog-css-v7', 'mihomo-dialog-css-v8',
      'mihomo-dialog-css-v9'
    ];
    oldIds.forEach(function (id) {
      var old = hd.getElementById(id);
      if (old && old.parentNode) old.parentNode.removeChild(old);
    });
    var link = hd.getElementById('mihomo-dialog-css-link');
    var href = dialogCssHref();
    if (link && link.getAttribute('href') === href) return;
    if (link && link.parentNode) link.parentNode.removeChild(link);
    link = hd.createElement('link');
    link.id = 'mihomo-dialog-css-link';
    link.rel = 'stylesheet';
    link.href = href;
    hd.head.appendChild(link);
  }
  function autoResizeTextarea(ta) {
    if (!ta) return;
    var minH = Number(ta.getAttribute('data-min-h')) || 68;
    ta.style.height = 'auto';
    var maxH = Number(ta.getAttribute('data-max-h')) || 320;
    var need = Math.max(minH, ta.scrollHeight + 4);
    if (need > maxH) {
      ta.style.height = maxH + 'px';
      ta.classList.add('mh-ta-scroll');
    } else {
      ta.style.height = need + 'px';
      ta.classList.remove('mh-ta-scroll');
    }
  }

  // ---- Custom select dropdown (works both inside iframe and inside host <dialog>) ----
  var openWidget = null;
  var hostOpenSelect = null;

  function closeOpenWidget() {
    if (!openWidget) return;
    var w = openWidget;
    var m = w.querySelector('.select-menu') || (w._mhMenu && w._mhMenu.parentNode ? w._mhMenu : null);
    if (m && m.parentNode) m.parentNode.removeChild(m);
    w._mhMenu = null;
    w.classList.remove('open');
    var b = w.querySelector('.select-trigger');
    if (b) b.setAttribute('aria-expanded', 'false');
    if (w._mhCleanup) { try { w._mhCleanup(); } catch (_) {} w._mhCleanup = null; }
    openWidget = null;
  }

  function closeHostOpenSelect() {
    if (!hostOpenSelect) return;
    var h = hostOpenSelect;
    hostOpenSelect = null;
    try { if (h.menu.parentNode) h.menu.parentNode.removeChild(h.menu); } catch (_) {}
    try { h.wrap.classList.remove('open'); } catch (_) {}
    var b = h.wrap.querySelector('.select-trigger');
    if (b) b.setAttribute('aria-expanded', 'false');
    try { h.doc.removeEventListener('mousedown', h.onDocDown, true); } catch (_) {}
    try { h.doc.removeEventListener('touchstart', h.onDocDown, true); } catch (_) {}
    try { h.doc.removeEventListener('keydown', h.onDocKey, true); } catch (_) {}
    try { h.doc.removeEventListener('scroll', h.onScroll, true); } catch (_) {}
    try { window.removeEventListener('resize', h.onReposition); } catch (_) {}
    try { window.parent.removeEventListener('resize', h.onReposition); } catch (_) {}
  }

  function positionMenu(wrap, menu, menuDoc) {
    var btn = wrap.querySelector('.select-trigger');
    if (!btn) return;
    var isInDialog = !!(menuDoc && menuDoc !== d) || !!(menu.parentNode && menu.parentNode.tagName === 'DIALOG');
    var winForVp = window;
    if (isInDialog && window.parent && window.parent !== window) {
      try { if (window.parent.innerWidth) winForVp = window.parent; } catch (_) {}
    }
    var vw = winForVp.innerWidth || window.innerWidth;
    var vh = winForVp.innerHeight || window.innerHeight;
    var r = btn.getBoundingClientRect();
    if (isInDialog && winForVp !== window) {
      // Convert iframe-relative trigger rect into top-frame client coordinates.
      try {
        var fr = window.frameElement.getBoundingClientRect();
        r = { left: r.left + fr.left, right: r.right + fr.left, top: r.top + fr.top, bottom: r.bottom + fr.top, width: r.width };
      } catch (_) {}
    }
    var menuW = Math.min(Math.max(r.width, Math.min(160, vw - 16)), vw - 16);
    var availBelow = vh - r.bottom - 8;
    var availAbove = r.top - 8;
    var openUp = availBelow < 200 && availAbove > availBelow;
    var maxH = Math.max(120, Math.min(280, (openUp ? availAbove : availBelow) - 6));
    menu.style.left = Math.max(8, Math.min(r.left, vw - menuW - 8)) + 'px';
    menu.style.width = menuW + 'px';
    menu.style.minWidth = menuW + 'px';
    menu.style.maxHeight = maxH + 'px';
    menu.style.bottom = '';
    if (openUp) {
      menu.style.top = 'auto';
      menu.style.bottom = Math.max(8, vh - r.top + 6) + 'px';
    } else {
      menu.style.top = Math.max(8, Math.min(r.bottom + 6, vh - 120)) + 'px';
    }
  }

  function syncTriggerLabel(sel, wrap) {
    if (!wrap || !wrap.parentNode) return;
    var lbl = wrap.querySelector('.zp-label');
    if (!lbl) return;
    var found = null;
    for (var i = 0; i < sel.options.length; i++) {
      if (sel.options[i].value === sel.value) { found = sel.options[i]; break; }
    }
    if (!found && sel.options.length) found = sel.options[0];
    var nextText = found ? found.textContent : (sel.value || '请选择');
    if (lbl.textContent !== nextText) lbl.textContent = nextText;
  }

  // allowDialog=true is explicitly passed when mounting a form inside a host <dialog>.
  function enhanceSelect(sel, allowDialog) {
    if (!sel || sel.dataset.zpDone === '1') return;
    if (sel.closest && sel.closest('[id^="src-"]')) return;
    var inDialog = !!(sel.closest && sel.closest('dialog'));
    if (inDialog && !allowDialog) return;

    sel.dataset.zpDone = '1';
    sel.classList.add('zp-native-hidden');
    sel.style.display = 'none';
    sel.setAttribute('tabindex', '-1');

    var docForSel = sel.ownerDocument || d;
    var wrap = docForSel.createElement('div');
    var isMini = sel.getAttribute('data-mini') === '1';
    wrap.className = 'select-wrap zp-enhanced' + (isMini ? ' mini-sel' : '');
    // Propagate preferred width via CSS custom property so media queries can still flex it.
    var inlineW = sel.style && sel.style.getPropertyValue('--sel-w');
    if (!inlineW && sel.style && sel.style.width && sel.style.width !== 'auto') inlineW = sel.style.width;
    if (inlineW) wrap.style.setProperty('--sel-w', inlineW);
    if (inDialog) {
      if (isMini) wrap.classList.add('mini-sel');
      else wrap.setAttribute('data-full', '1');
    }
    wrap.innerHTML = '<button type="button" class="select-trigger" role="combobox" aria-expanded="false" aria-haspopup="listbox"><span class="truncate zp-label"></span>' + chevronSVG + '</button>';
    if (sel.parentNode) sel.parentNode.insertBefore(wrap, sel.nextSibling);

    var btn = wrap.querySelector('.select-trigger');
    btn.addEventListener('click', function (ev) {
      ev.preventDefault();
      ev.stopPropagation();
      if (inDialog) {
        if (hostOpenSelect && hostOpenSelect.wrap === wrap) { closeHostOpenSelect(); return; }
        closeHostOpenSelect();
        closeOpenWidget();
        ensureHostDialogStyles();

        var menu = docForSel.createElement('div');
        menu.className = 'select-menu';
        menu.setAttribute('role', 'listbox');
        var curVal = sel.value;
        Array.prototype.forEach.call(sel.options, function (opt) {
          var item = docForSel.createElement('button');
          item.type = 'button';
          item.className = 'select-option' + (opt.value === curVal ? ' selected' : '');
          item.setAttribute('role', 'option');
          item.innerHTML = '<span class="truncate">' + esc(opt.textContent) + '</span>' + (opt.value === curVal ? checkSVG : '');
          item.onclick = function (e) {
            e.preventDefault();
            e.stopPropagation();
            closeHostOpenSelect();
            sel.value = opt.value;
            syncTriggerLabel(sel, wrap);
            try { sel.dispatchEvent(new Event('change', { bubbles: false })); } catch (_) {}
          };
          menu.appendChild(item);
        });
        var dlg = sel.closest('dialog') || docForSel.body;
        dlg.appendChild(menu);
        positionMenu(wrap, menu, docForSel);
        wrap.classList.add('open');
        btn.setAttribute('aria-expanded', 'true');

        var onDocDown = function (e) {
          if (!wrap.contains(e.target) && !menu.contains(e.target)) closeHostOpenSelect();
        };
        var onDocKey = function (e) {
          if (e.key === 'Escape') { e.stopPropagation(); closeHostOpenSelect(); }
        };
        var onRepo = function () {
          if (!menu.parentNode) return;
          var br = btn.getBoundingClientRect();
          // Close when trigger scrolled completely out of the dialog viewport.
          if (br.bottom < 0 || br.top > (winForDialogHeight())) { closeHostOpenSelect(); return; }
          positionMenu(wrap, menu, docForSel);
        };
        setTimeout(function () {
          docForSel.addEventListener('mousedown', onDocDown, true);
          docForSel.addEventListener('touchstart', onDocDown, true);
          docForSel.addEventListener('keydown', onDocKey, true);
          docForSel.addEventListener('scroll', onRepo, true);
          window.addEventListener('resize', onRepo);
          try { window.parent.addEventListener('resize', onRepo); } catch (_) {}
        }, 0);
        hostOpenSelect = { wrap: wrap, menu: menu, sel: sel, doc: docForSel, onDocDown: onDocDown, onDocKey: onDocKey, onScroll: onRepo, onReposition: onRepo };
        return;
      }

      if (wrap.classList.contains('open')) { closeOpenWidget(); return; }
      closeOpenWidget();

      var menu2 = d.createElement('div');
      menu2.className = 'select-menu';
      menu2.setAttribute('role', 'listbox');
      menu2.addEventListener('click', function (e) { e.stopPropagation(); });

      var curVal2 = sel.value;
      Array.prototype.forEach.call(sel.options, function (opt) {
        var item = d.createElement('button');
        item.type = 'button';
        item.className = 'select-option' + (opt.value === curVal2 ? ' selected' : '');
        item.innerHTML = '<span class="truncate">' + esc(opt.textContent) + '</span>' + (opt.value === curVal2 ? checkSVG : '');
        item.onclick = function (e) {
          e.stopPropagation();
          closeOpenWidget();
          sel.value = opt.value;
          if (wrap.parentNode) syncTriggerLabel(sel, wrap);
          try { sel.dispatchEvent(new Event('change', { bubbles: false })); } catch (_) {}
        };
        menu2.appendChild(item);
      });
      // Mount on body with fixed positioning so parent overflow/scroll never clips it.
      d.body.appendChild(menu2);
      wrap._mhMenu = menu2;
      positionMenu(wrap, menu2, d);
      wrap.classList.add('open');
      btn.setAttribute('aria-expanded', 'true');
      openWidget = wrap;

      var onWinScroll = function (e) {
        if (menu2.contains(e.target)) return;
        closeOpenWidget();
      };
      setTimeout(function () {
        window.addEventListener('scroll', onWinScroll, true);
      }, 0);
      wrap._mhCleanup = function () {
        window.removeEventListener('scroll', onWinScroll, true);
      };
    });

    syncTriggerLabel(sel, wrap);
  }

  function winForDialogHeight() {
    if (window.parent && window.parent !== window) {
      try { if (window.parent.innerHeight) return window.parent.innerHeight; } catch (_) {}
    }
    return window.innerHeight || 800;
  }

  function refreshAllCustomSelects(root, allowDialog) {
    var list = (root || d).querySelectorAll('select');
    Array.prototype.forEach.call(list, function (sel) {
      var wrap = sel.nextElementSibling;
      var hasWrap = wrap && wrap.classList && wrap.classList.contains('select-wrap');
      if (sel.dataset.zpDone !== '1' || !hasWrap) {
        sel.dataset.zpDone = '';
        enhanceSelect(sel, !!allowDialog);
      } else if (!wrap.classList.contains('open')) {
        syncTriggerLabel(sel, wrap);
      }
    });
  }

  function syncDialogSelects() {
    hostModalStack.forEach(function (rec) {
      if (rec && rec.dlg) refreshAllCustomSelects(rec.dlg, true);
    });
  }

  // ---- Stacked Full-Browser Native <dialog> Manager (single clean implementation) ----
  var hostModalStack = [];

  function cleanupHostDialogRecord(rec) {
    if (!rec || rec.closed) return;
    rec.closed = true;
    closeHostOpenSelect();
    var idx = hostModalStack.indexOf(rec);
    if (idx >= 0) hostModalStack.splice(idx, 1);
    var dlg = rec.dlg;
    var srcKey = rec.srcKey;
    if (srcKey) {
      var wrap = dlg.querySelector('[data-modal-form="1"]');
      var srcBox = d.getElementById('src-' + srcKey);
      if (wrap) {
        Array.prototype.forEach.call(wrap.querySelectorAll('.select-wrap.zp-enhanced'), function (w) {
          if (w.parentNode) w.parentNode.removeChild(w);
        });
        Array.prototype.forEach.call(wrap.querySelectorAll('select'), function (sel) {
          sel.dataset.zpDone = '';
          sel.classList.remove('zp-native-hidden');
          sel.style.display = '';
        });
      }
      if (wrap && srcBox) srcBox.appendChild(wrap);
    }
    try { dlg.close(); } catch (_) {}
    if (dlg.parentNode) dlg.parentNode.removeChild(dlg);
  }

  function closeHostModal(srcKey) {
    if (srcKey) {
      // Only close dialogs matching srcKey; NEVER fall through to closing the top stack item.
      for (var i = hostModalStack.length - 1; i >= 0; i--) {
        if (hostModalStack[i] && hostModalStack[i].srcKey === srcKey) {
          cleanupHostDialogRecord(hostModalStack[i]);
        }
      }
      return;
    }
    if (hostModalStack.length) {
      cleanupHostDialogRecord(hostModalStack[hostModalStack.length - 1]);
    }
  }

  function closeAllHostModals() {
    while (hostModalStack.length) closeHostModal();
  }

  // getHostModalEl finds an element strictly inside the currently open dialog for srcKey
  // (never inside hidden #src-* templates, and never inside another modal).
  function getHostModalEl(srcKey, id) {
    for (var i = hostModalStack.length - 1; i >= 0; i--) {
      var rec = hostModalStack[i];
      if (rec && !rec.closed && rec.srcKey === srcKey && rec.dlg) {
        return rec.dlg.querySelector('#' + id) || rec.dlg.querySelector('[data-modal-id="' + id + '"]') || findByIdInRoot(rec.dlg, id);
      }
    }
    return null;
  }

  function findByIdInRoot(root, id) {
    if (!root || !root.querySelectorAll) return null;
    var all = root.querySelectorAll('[id]');
    for (var i = 0; i < all.length; i++) {
      if (all[i].id === id) return all[i];
    }
    return null;
  }

  function openHostModal(srcKey, title, wide) {
    ensureHostDialogStyles();
    // If same modal is already open, close previous instance first so form returns to srcBox cleanly.
    for (var i = hostModalStack.length - 1; i >= 0; i--) {
      if (hostModalStack[i].srcKey === srcKey) {
        cleanupHostDialogRecord(hostModalStack[i]);
      }
    }
    var srcBox = d.getElementById('src-' + srcKey);
    if (!srcBox || !srcBox.firstElementChild) return null;
    var formWrap = srcBox.firstElementChild;
    formWrap.setAttribute('data-modal-form', '1');
    Array.prototype.forEach.call(formWrap.querySelectorAll('.select-wrap.zp-enhanced'), function (w) {
      if (w.parentNode) w.parentNode.removeChild(w);
    });
    Array.prototype.forEach.call(formWrap.querySelectorAll('select'), function (sel) {
      sel.dataset.zpDone = '';
      sel.classList.remove('zp-native-hidden');
      sel.style.display = '';
    });

    var hd = getHostDoc();
    var dlg = hd.createElement('dialog');
    dlg.className = 'mihomo-dlg' + (wide ? ' wide-modal mihomo-wide' : '');
    dlg.setAttribute('aria-label', title);

    var inner = hd.createElement('div');
    inner.className = 'modal-inner';
    var head = hd.createElement('div');
    head.className = 'card-head modal-head';
    var h2 = hd.createElement('h2');
    h2.textContent = title;
    var closeBtn = hd.createElement('button');
    closeBtn.type = 'button';
    closeBtn.className = 'btn ghost square';
    closeBtn.setAttribute('aria-label', '关闭');
    closeBtn.textContent = '✕';

    var rec = { dlg: dlg, srcKey: srcKey, closed: false };
    closeBtn.onclick = function () { cleanupHostDialogRecord(rec); };
    head.appendChild(h2);
    head.appendChild(closeBtn);

    var body = hd.createElement('div');
    body.className = 'modal-body';
    body.appendChild(formWrap);
    inner.appendChild(head);
    inner.appendChild(body);
    dlg.appendChild(inner);

    // Only explicit close button / cancel / Esc closes dialogs — never close on backdrop click.
    dlg.addEventListener('cancel', function (ev) { ev.preventDefault(); cleanupHostDialogRecord(rec); });

    hd.body.appendChild(dlg);
    hostModalStack.push(rec);
    try { dlg.showModal(); } catch (_) {}

    Array.prototype.forEach.call(body.querySelectorAll('select'), function (sel) {
      sel.dataset.zpDone = '';
      enhanceSelect(sel, true);
    });
    Array.prototype.forEach.call(body.querySelectorAll('textarea'), function (ta) {
      autoResizeTextarea(ta);
      ta.oninput = function () { autoResizeTextarea(ta); };
    });
    Array.prototype.forEach.call(body.querySelectorAll('[data-dlg-cancel]'), function (b) {
      b.onclick = function () { cleanupHostDialogRecord(rec); };
    });
    return dlg;
  }

  function askConfirm(opts) {
    closeHostOpenSelect();
    ensureHostDialogStyles();
    var hd = getHostDoc();
    var dlg = hd.createElement('dialog');
    dlg.className = 'mihomo-dlg mihomo-confirm';
    dlg.setAttribute('aria-label', opts.title || '确认操作');

    var inner = hd.createElement('div');
    inner.className = 'modal-inner';
    var head = hd.createElement('div');
    head.className = 'card-head modal-head';
    var h2 = hd.createElement('h2');
    h2.textContent = opts.title || '确认操作';
    var closeBtn = hd.createElement('button');
    closeBtn.type = 'button';
    closeBtn.className = 'btn ghost square';
    closeBtn.setAttribute('aria-label', '关闭');
    closeBtn.textContent = '✕';

    var body = hd.createElement('div');
    body.className = 'modal-body';
    var msg = hd.createElement('p');
    msg.style.cssText = 'margin:0;line-height:1.65;white-space:pre-line;color:var(--text)';
    msg.textContent = opts.message || '';

    var actions = hd.createElement('div');
    actions.className = 'actions';
    actions.style.marginTop = '14px';
    var cancelBtn = hd.createElement('button');
    cancelBtn.type = 'button';
    cancelBtn.className = 'btn';
    cancelBtn.textContent = '取消';
    var okBtn = hd.createElement('button');
    okBtn.type = 'button';
    okBtn.className = 'btn ' + (opts.danger ? 'danger' : 'primary');
    okBtn.textContent = opts.okText || '确定';

    function closeDialog() {
      try { dlg.close(); } catch (_) {}
      if (dlg.parentNode) dlg.parentNode.removeChild(dlg);
    }
    closeBtn.onclick = closeDialog;
    cancelBtn.onclick = closeDialog;
    okBtn.onclick = function () {
      closeDialog();
      if (typeof opts.onConfirm === 'function') opts.onConfirm();
    };

    head.appendChild(h2);
    head.appendChild(closeBtn);
    actions.appendChild(cancelBtn);
    actions.appendChild(okBtn);
    body.appendChild(msg);
    body.appendChild(actions);
    inner.appendChild(head);
    inner.appendChild(body);
    dlg.appendChild(inner);

    dlg.addEventListener('cancel', function (ev) { ev.preventDefault(); closeDialog(); });

    hd.body.appendChild(dlg);
    try { dlg.showModal(); } catch (_) {}
  }

  function initAllCustomSelects() {
    refreshAllCustomSelects(d, false);
    var pending = false;
    var mo = new MutationObserver(function (muts) {
      var onlyOwn = muts.every(function (m) {
        var t = m.target && m.parentElement ? m.target.parentElement : m.target;
        return t && t.closest && t.closest('.select-menu');
      });
      if (onlyOwn || pending) return;
      pending = true;
      requestAnimationFrame(function () { pending = false; refreshAllCustomSelects(d, false); });
    });
    mo.observe(d.body, { childList: true, subtree: true });
    setInterval(function () {
      Array.prototype.forEach.call(d.querySelectorAll('select[data-zp-done="1"]'), function (sel) {
        var wrap = sel.nextElementSibling;
        if (wrap && wrap.classList && wrap.classList.contains('select-wrap') && !wrap.classList.contains('open')) {
          syncTriggerLabel(sel, wrap);
        }
      });
    }, 1000);
  }

  d.addEventListener('mousedown', function (ev) {
    if (!openWidget) return;
    var m = openWidget._mhMenu;
    if (openWidget.contains(ev.target) || (m && m.contains(ev.target))) return;
    closeOpenWidget();
  });
  d.addEventListener('touchstart', function (ev) {
    if (!openWidget) return;
    var m = openWidget._mhMenu;
    if (openWidget.contains(ev.target) || (m && m.contains(ev.target))) return;
    closeOpenWidget();
  }, { passive: true });
  d.addEventListener('keydown', function (e) { if (e.key === 'Escape') closeOpenWidget(); });
  window.addEventListener('resize', closeOpenWidget);
  window.addEventListener('pagehide', closeAllHostModals);

  MH.openHostModal = openHostModal;
  MH.closeHostModal = closeHostModal;
  MH.closeAllHostModals = closeAllHostModals;
  MH.getHostModalEl = getHostModalEl;
  MH.askConfirm = askConfirm;
  MH.enhanceSelect = enhanceSelect;
  MH.refreshAllCustomSelects = refreshAllCustomSelects;
  MH.syncDialogSelects = syncDialogSelects;
  MH.initAllCustomSelects = initAllCustomSelects;
  MH.chevronSVG = chevronSVG;
})();
