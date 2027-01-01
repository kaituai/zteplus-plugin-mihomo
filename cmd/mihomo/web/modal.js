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
      return new URL(base + '/dialog.css?v=105', window.location.origin).href;
    } catch (_) {
      return base + '/dialog.css?v=105';
    }
  }

  function ensureHostDialogStyles() {
    var hd = getHostDoc();
    var oldIds = [
      'mihomo-dialog-css', 'mihomo-dialog-css-v2', 'mihomo-dialog-css-v3', 'mihomo-dialog-css-v4',
      'mihomo-dialog-css-v5', 'mihomo-dialog-css-v6', 'mihomo-dialog-css-v7', 'mihomo-dialog-css-v8',
      'mihomo-dialog-css-v10'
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
    try { if (h.win) h.win.removeEventListener('keydown', h.onDocKey, true); } catch (_) {}
    try { h.doc.removeEventListener('scroll', h.onScroll, true); } catch (_) {}
    try { window.removeEventListener('resize', h.onReposition); } catch (_) {}
    try { window.parent.removeEventListener('resize', h.onReposition); } catch (_) {}
  }

  function positionMenu(wrap, menu, menuDoc) {
    var btn = wrap.querySelector('.select-trigger');
    if (!btn) return;
    var parentDlg = menu.parentNode && menu.parentNode.tagName === 'DIALOG' ? menu.parentNode : null;

    if (parentDlg) {
      // parentDlg has transform: translateY(-50%), so it IS the containing block for position:fixed descendants.
      // Compute offsets relative to parentDlg's padding box and keep menu fully inside parentDlg's visible area.
      var dr = parentDlg.getBoundingClientRect();
      var rIn = btn.getBoundingClientRect();
      var cw = parentDlg.clientWidth || dr.width;
      var ch = parentDlg.clientHeight || dr.height;
      var padLeft = parseFloat(getComputedStyle(parentDlg).paddingLeft || '0') || 0;

      var menuW = Math.max(120, Math.min(rIn.width || 240, cw - 24));
      menu.style.width = menuW + 'px';
      menu.style.minWidth = menuW + 'px';
      menu.style.position = 'fixed';
      menu.style.zIndex = '2147483000';
      menu.style.left = Math.max(8, Math.min(rIn.left - dr.left, cw - menuW - 8)) + 'px';
      menu.style.bottom = 'auto';

      var maxH = 280;
      menu.style.maxHeight = maxH + 'px';
      var mh = Math.min(menu.scrollHeight || maxH, maxH);
      if (mh > maxH) mh = maxH;
      var relTop = rIn.bottom - dr.top + 6;
      var availBelow = ch - relTop - 10;
      if (availBelow < 140 && (rIn.top - dr.top - 14) > availBelow) {
        // Open upward inside dialog body
        relTop = Math.max(8, (rIn.top - dr.top) - mh - 6);
        menu.style.maxHeight = Math.max(110, Math.min(maxH, rIn.top - dr.top - 16)) + 'px';
      } else {
        // Clamp height so it never extends beyond bottom of dialog (prevents overflow:hidden clipping)
        menu.style.maxHeight = Math.max(120, Math.min(maxH, availBelow)) + 'px';
      }
      menu.style.top = relTop + 'px';
      return;
    }

    // Non-dialog fallback: mount on document body with viewport coordinates.
    var vw = window.innerWidth || 1024;
    var vh = window.innerHeight || 768;
    var r = btn.getBoundingClientRect();
    var menuW2 = Math.min(Math.max(r.width, 160), vw - 16);
    var maxH2 = Math.min(280, Math.max(120, vh - r.bottom - 20));
    menu.style.position = 'fixed';
    menu.style.zIndex = '2147483000';
    menu.style.width = menuW2 + 'px';
    menu.style.minWidth = menuW2 + 'px';
    menu.style.maxHeight = maxH2 + 'px';
    menu.style.bottom = 'auto';
    menu.style.left = Math.max(8, Math.min(r.left, vw - menuW2 - 8)) + 'px';
    var mh2 = menu.offsetHeight || maxH2;
    var top2 = r.bottom + 6 + mh2 > vh - 8 ? Math.max(8, r.top - mh2 - 6) : r.bottom + 6;
    menu.style.top = top2 + 'px';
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
      // Guard against synthetic/native click fired by Enter key default action right after picking an option.
      if (Date.now() - (wrap._lastPickedAt || 0) < 450) return;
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
            if (e) { e.preventDefault(); e.stopPropagation(); }
            // Close dropdown BEFORE mutating value/dispatching change so focus/mousedown handlers never reopen it.
            closeHostOpenSelect();
            wrap._lastPickedAt = Date.now();
            sel.value = opt.value;
            syncTriggerLabel(sel, wrap);
            try { sel.dispatchEvent(new Event('change', { bubbles: false })); } catch (_) {}
          };
          menu.appendChild(item);
        });
        // Must live INSIDE the open <dialog> so it shares the browser's Top Layer (a menu on body can never
        // rise above a showModal() dialog regardless of z-index). Position is computed relative to dlg's rect
        // and clamped inside dlg so both transform offset and overflow:hidden clipping are avoided.
        var hostDlg = sel.closest('dialog') || docForSel.body;
        hostDlg.appendChild(menu);
        positionMenu(wrap, menu, docForSel);
        wrap.classList.add('open');
        btn.setAttribute('aria-expanded', 'true');

        var kbIdx = -1;
        var options = Array.prototype.slice.call(menu.querySelectorAll('.select-option'));
        for (var oi = 0; oi < options.length; oi++) {
          if (options[oi].classList.contains('selected')) { kbIdx = oi; break; }
        }
        function highlightKb(idx) {
          if (!options.length) return;
          kbIdx = (idx + options.length) % options.length;
          options.forEach(function (o, i) {
            o.classList.toggle('kb-focus', i === kbIdx);
            o.setAttribute('aria-selected', i === kbIdx ? 'true' : 'false');
          });
          if (kbIdx >= 0) btn.setAttribute('aria-activedescendant', 'opt-' + kbIdx);
          var cur = options[kbIdx];
          if (cur && cur.scrollIntoView) {
            try { cur.scrollIntoView({ block: 'nearest' }); } catch (_) {}
          }
        }
        options.forEach(function (o, i) {
          if (!o.id) o.id = 'opt-' + i;
          o.addEventListener('mouseenter', function () {
            options.forEach(function (x) { x.classList.remove('kb-focus'); });
            o.classList.add('kb-focus');
            kbIdx = i;
          });
        });
        if (kbIdx >= 0) highlightKb(kbIdx);

        var onDocDown = function (e) {
          if (!wrap.contains(e.target) && !menu.contains(e.target)) closeHostOpenSelect();
        };
        var kbBusy = false;
        var onDocKey = function (e) {
          if (kbBusy) return;
          if (e.key === 'Escape') {
            kbBusy = true;
            e.stopPropagation(); e.preventDefault();
            closeHostOpenSelect();
            kbBusy = false;
          } else if (e.key === 'ArrowDown' || e.key === 'Down') {
            e.stopPropagation(); e.preventDefault();
            highlightKb(kbIdx + 1);
          } else if (e.key === 'ArrowUp' || e.key === 'Up') {
            e.stopPropagation(); e.preventDefault();
            highlightKb(kbIdx - 1);
          } else if (e.key === 'Enter') {
            kbBusy = true;
            e.stopPropagation(); e.preventDefault();
            var pickOpt = (kbIdx >= 0 && options[kbIdx]) ? options[kbIdx] : null;
            closeHostOpenSelect();
            wrap._lastPickedAt = Date.now();
            if (pickOpt) {
              var optIdx = options.indexOf(pickOpt);
              if (optIdx >= 0 && sel.options[optIdx]) {
                sel.value = sel.options[optIdx].value;
                syncTriggerLabel(sel, wrap);
                try { sel.dispatchEvent(new Event('change', { bubbles: false })); } catch (_) {}
              }
            }
            kbBusy = false;
          }
        };
        var onRepo = function () {
          if (!menu.parentNode) return;
          var br = btn.getBoundingClientRect();
          // Close when trigger scrolled completely out of the dialog viewport.
          if (br.bottom < 0 || br.top > (winForDialogHeight())) { closeHostOpenSelect(); return; }
          positionMenu(wrap, menu, docForSel);
        };
        var menuDoc = menu.ownerDocument || docForSel;
        var menuWin = (menuDoc.defaultView || window);
        // Register on the dialog's actual ownerDocument + window capture so host-page default button Enter behavior is intercepted.
        menuDoc.addEventListener('mousedown', onDocDown, true);
        menuDoc.addEventListener('touchstart', onDocDown, true);
        menuDoc.addEventListener('keydown', onDocKey, true);
        menuWin.addEventListener('keydown', onDocKey, true);
        menuDoc.addEventListener('scroll', onRepo, true);
        menuWin.addEventListener('resize', onRepo);
        try { window.parent.addEventListener('resize', onRepo); } catch (_) {}


        hostOpenSelect = { wrap: wrap, menu: menu, sel: sel, doc: menuDoc, onDocDown: onDocDown, onDocKey: onDocKey, onScroll: onRepo, onReposition: onRepo, win: menuWin };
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
        try {
          if (window.parent && window.parent !== window) window.parent.addEventListener('scroll', onWinScroll, true);
        } catch (_) {}
      }, 0);
      wrap._mhCleanup = function () {
        window.removeEventListener('scroll', onWinScroll, true);
        try {
          if (window.parent && window.parent !== window) window.parent.removeEventListener('scroll', onWinScroll, true);
        } catch (_) {}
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
      // Restore footer buttons & hints back into the form template before returning it to hidden #src-*
      var foot = dlg.querySelector('.modal-foot');
      if (wrap && foot) {
        var btnRow = foot.querySelector('.modal-foot-btns');
        var origActions = foot._mhActionsEl;
        if (btnRow && origActions) {
          while (btnRow.firstChild) origActions.appendChild(btnRow.firstChild);
          var origParent = foot._mhActionsParent;
          if (origParent && origParent.parentNode !== null || origParent === wrap || (origParent && origParent.closest && origParent.closest('#src-'))) {
            var nextSib = foot._mhActionsNextSib;
            if (nextSib && nextSib.parentNode === origParent) origParent.insertBefore(origActions, nextSib);
            else origParent.appendChild(origActions);
          } else {
            wrap.appendChild(origActions);
          }
        } else if (btnRow && !origActions) {
          btnRow.className = 'actions' + (btnRow.classList.contains('between') ? ' between' : '');
          wrap.appendChild(btnRow);
        }
        var hintBox = foot.querySelector('.modal-foot-hints');
        if (hintBox) {
          Array.prototype.slice.call(hintBox.children).forEach(function (hn) {
            var hp = hn._mhHintOrigParent || origActions || wrap;
            var hnext = hn._mhHintNext;
            hn.classList.remove('modal-foot-hint-line', 'modal-foot-top-desc');
            if (hp) {
              if (hnext && hnext.parentNode === hp) hp.insertBefore(hn, hnext);
              else if (hn.classList.contains('modal-foot-top-desc') || hp === origActions) hp.insertBefore(hn, origActions && origActions.parentNode === hp ? origActions : null);
              else hp.appendChild(hn);
            }
          });
        }
      }
      if (wrap) { Array.prototype.forEach.call(wrap.querySelectorAll('.mh-hidden-empty-row'), function (el) { el.classList.remove('mh-hidden-empty-row'); }); }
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

  function formInnerInsertHint(wrap, hn, btnRow) {
    if (btnRow && btnRow.parentNode) btnRow.parentNode.insertBefore(hn, btnRow);
    else wrap.appendChild(hn);
  }

  // Build a dedicated non-scrolling footer bar holding operation buttons (and hint text above buttons).
  function attachModalFooter(inner, body, formWrap, fallbackClose) {
    var actions = null;
    if (formWrap) {
      var list = formWrap.querySelectorAll('.actions');
      if (list.length) actions = list[list.length - 1];
    }
    var doc = inner.ownerDocument || document;
    var foot = doc.createElement('footer');
    foot.className = 'modal-foot';
    var hintBox = doc.createElement('div');
    hintBox.className = 'modal-foot-hints';
    var hintsAdded = 0;

    if (actions) {
      foot._mhActionsParent = actions.parentNode;
      foot._mhActionsNextSib = actions.nextSibling;
      // Move non-button hint spans (e.g. .mini-muted, .muted) above the buttons inside footer
      var hintNodes = [];
      Array.prototype.slice.call(actions.children).forEach(function (ch) {
        if (ch.classList && (ch.classList.contains('mini-muted') || ch.classList.contains('muted') || ch.classList.contains('hint'))) {
          hintNodes.push(ch);
        }
      });
      hintNodes.forEach(function (n) {
        n._mhHintParent = n._mhHintWasDirectChildOfActions ? actions : (n.parentNode || n._mhHintParent);
        n._mhHintOrigParent = n.parentNode;
        n._mhHintNext = n.nextSibling;
        if (n.parentNode) n.parentNode.removeChild(n);
        n.classList.add('modal-foot-hint-line');
        hintBox.appendChild(n);
        hintsAdded++;
      });
      foot.appendChild(hintBox);
      var btnRow = doc.createElement('div');
      btnRow.className = 'modal-foot-btns';
      if (actions.classList.contains('between')) btnRow.classList.add('between');
      while (actions.firstChild) btnRow.appendChild(actions.firstChild);
      foot.appendChild(btnRow);
      foot._mhActionsEl = actions;
      // If footer buttons contain ONLY a single "关闭" button (top-right X already closes), hide it.
      var allBtns = btnRow.querySelectorAll('button');
      if (allBtns.length === 1) {
        var onlyTxt = (allBtns[0].textContent || '').replace(/\s+/g, '').trim();
        if (onlyTxt === '关闭' || allBtns[0].hasAttribute('data-dlg-cancel')) {
          btnRow.classList.add('mh-btns-hidden');
        }
      }
    } else {
      foot.classList.add('mh-foot-hidden');
    }

    // Extract trailing static hint paragraph directly above the footer (e.g. #groupPickHint or #dlLiveHint)
    var formInner = formWrap && formWrap.firstElementChild ? formWrap.firstElementChild : formWrap;
    if (formInner && formInner.children && formInner.children.length > 1) {
      var lastEl = formInner.lastElementChild;
      // Scan last 2 elements before footer for standalone muted notes (.mini-muted with id, or .hint)
      var cand = formInner.children[formInner.children.length - 2];
      [lastEl, cand].forEach(function (el) {
        if (!el || el.nodeType !== 1) return;
        if (el.classList.contains('actions') || el.classList.contains('m-table-wrap') || el.classList.contains('sub-grid-2') || el.classList.contains('list-stack')) return;
        if (el.tagName === 'P' && (el.classList.contains('hint') || el.classList.contains('mini-muted')) && !hintsAdded) {
          // Leave scrollable .hint blue long instructions in body if helpful, only move short 1-line mini-muted footnotes
          if (el.classList.contains('mini-muted') && (el.id || (el.textContent || '').length < 70)) {
            if (el.parentNode) el.parentNode.removeChild(el);
            hintBox.insertBefore(el, hintBox.firstChild);
            hintsAdded++;
          }
        }
      });
    }

    // Move long descriptive paragraphs from the top of list-type modals down above the close button in footer.
    if (formWrap) {
      var extraSelectors = [
        '.sub-list-head .sub-list-desc',
        '.sub-update-bar > .mini-muted',
        '.row.wrap.between > .mini-muted'
      ];
      var movedTops = [];
      extraSelectors.forEach(function (sel) {
        Array.prototype.slice.call(formWrap.querySelectorAll(sel)).forEach(function (el) {
          if (movedTops.indexOf(el) >= 0) return;
          var txt = (el.textContent || '').replace(/\s+/g, '');
          if (txt.length < 25) return;
          // Only move if its parent row is a top header bar (contains buttons) or it's inside .sub-list-head / .sub-update-bar
          movedTops.push(el);
        });
      });
      movedTops.forEach(function (el) {
        el._mhHintOrigParent = el.parentNode;
        el._mhHintNext = el.nextSibling;
        if (el.parentNode) el.parentNode.removeChild(el);
        el.classList.add('modal-foot-hint-line', 'modal-foot-top-desc');
        hintBox.appendChild(el);
        hintsAdded++;
      });
      // If a header row became empty after removing its desc text, remove that empty wrapper from layout (keep for restore via class)
      Array.prototype.slice.call(formWrap.querySelectorAll('.row.between, .sub-list-head')).forEach(function (rw) {
        if (rw.children.length === 0 && !rw.textContent.trim()) {
          rw.classList.add('mh-hidden-empty-row');
        }
      });
      var hasVisibleHint = false;
      Array.prototype.slice.call(hintBox.children).forEach(function (c) {
        if ((c.textContent || '').trim()) hasVisibleHint = true;
      });
      var hasVisibleBtn = btnRow && !btnRow.classList.contains('mh-btns-hidden') && btnRow.children.length > 0;
      if (!hasVisibleHint && !hasVisibleBtn) foot.classList.add('mh-foot-hidden');
    }

    // Wire fallback cancel/close buttons that came from fallback generation
    if (fallbackClose && actions && !foot.querySelector('[data-dlg-cancel]')) {
      var closeB = document.createElement('button');
      closeB.type = 'button';
      closeB.className = 'btn';
      closeB.textContent = '关闭';
      closeB.setAttribute('data-dlg-cancel', '');
      foot.classList.remove('mh-foot-hidden');
      foot.querySelector('.modal-foot-btns').classList.remove('mh-btns-hidden');
      foot.querySelector('.modal-foot-btns').insertBefore(closeB, foot.querySelector('.modal-foot-btns').firstChild);
    }

    inner.appendChild(foot);
    return foot;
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
    attachModalFooter(inner, body, formWrap, false);
    dlg.appendChild(inner);

    // Only explicit close button / cancel / Esc closes dialogs — never close on backdrop click.
    dlg.addEventListener('cancel', function (ev) { ev.preventDefault(); cleanupHostDialogRecord(rec); });

    hd.body.appendChild(dlg);
    hostModalStack.push(rec);
    try { dlg.showModal(); } catch (_) {}
    setTimeout(function () { try { if (d.activeElement === closeBtn || hd.activeElement === closeBtn) closeBtn.blur(); } catch (_) {} }, 0);

    Array.prototype.forEach.call(dlg.querySelectorAll('select'), function (sel) {
      sel.dataset.zpDone = '';
      enhanceSelect(sel, true);
    });
    Array.prototype.forEach.call(dlg.querySelectorAll('textarea'), function (ta) {
      autoResizeTextarea(ta);
      ta.oninput = function () { autoResizeTextarea(ta); };
    });
    Array.prototype.forEach.call(dlg.querySelectorAll('[data-dlg-cancel]'), function (b) {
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
    if (!opts.infoOnly) actions.appendChild(cancelBtn);
    actions.appendChild(okBtn);
    if (opts.infoOnly) actions.classList.add('info-actions');
    body.appendChild(msg);

    var foot = hd.createElement('footer');
    foot.className = 'modal-foot';
    var footBtns = hd.createElement('div');
    footBtns.className = 'modal-foot-btns' + (opts.infoOnly ? ' info-actions' : '');
    while (actions.firstChild) footBtns.appendChild(actions.firstChild);
    foot.appendChild(footBtns);

    inner.appendChild(head);
    inner.appendChild(body);
    inner.appendChild(foot);
    dlg.appendChild(inner);

    dlg.addEventListener('cancel', function (ev) { ev.preventDefault(); closeDialog(); });

    hd.body.appendChild(dlg);
    try { dlg.showModal(); } catch (_) {}
    setTimeout(function () { try { if (d.activeElement === closeBtn || hd.activeElement === closeBtn) closeBtn.blur(); } catch (_) {} }, 0);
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
