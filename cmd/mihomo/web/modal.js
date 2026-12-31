/* Unified Full-Browser Native <dialog> Stack & ZTEPlus 1:1 Custom Select Engine */
(function () {
  'use strict';
  var MH = window.MH;
  var d = MH.d;
  var esc = MH.esc;
  var getHostDoc = MH.getHostDoc;

  var chevronSVG = '<svg class="select-chevron" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="m6 9 6 6 6-6"/></svg>';
  var checkSVG = '<span class="select-check"><svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round"><path d="M20 6 9 17l-5-5"/></svg></span>';

  function ensureHostDialogStyles() {
    var hd = getHostDoc();
    var existing = hd.getElementById('mihomo-dialog-css-v9');
    if (existing) return;
    ['mihomo-dialog-css', 'mihomo-dialog-css-v2', 'mihomo-dialog-css-v3', 'mihomo-dialog-css-v4', 'mihomo-dialog-css-v5', 'mihomo-dialog-css-v6', 'mihomo-dialog-css-v7', 'mihomo-dialog-css-v8'].forEach(function (id) {
      var old = hd.getElementById(id);
      if (old && old.parentNode) old.parentNode.removeChild(old);
    });

    var st = hd.createElement('style');
    st.id = 'mihomo-dialog-css-v9';
    st.textContent = [
      'dialog.mihomo-dlg{width:min(680px,calc(100vw - 32px))!important;max-width:none!important}',
      'dialog.mihomo-dlg.mihomo-wide{width:min(960px,calc(100vw - 32px))!important}',
      'dialog.mihomo-dlg.mihomo-confirm{width:min(460px,calc(100vw - 32px))!important}',
      'dialog.mihomo-dlg .modal-head{padding:14px 22px!important;flex-shrink:0!important;border-bottom:1px solid var(--border)}',,
      'dialog.mihomo-dlg .modal-body{padding:16px 22px 20px!important;gap:0!important;overflow-x:hidden!important;flex:1 1 auto;min-height:0;overscroll-behavior:contain}',,
      'dialog.mihomo-dlg .btn{white-space:nowrap;word-break:keep-all;flex-shrink:0}',
      'dialog.mihomo-dlg .truncate{display:block;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;min-width:0;flex:1}',
      'dialog.mihomo-dlg .fld{display:flex;flex-direction:column;gap:6px;width:100%;margin:0 0 12px;font-size:13px;font-weight:500;color:var(--text)}',
      'dialog.mihomo-dlg .fld .fld-head{display:flex;flex-direction:row;align-items:center;gap:10px;flex-wrap:nowrap;width:100%}',
      'dialog.mihomo-dlg .fld .fld-head small{font-weight:400;white-space:nowrap;font-size:12px;color:var(--muted)}',
      'dialog.mihomo-dlg .fld input:not([type="checkbox"]),dialog.mihomo-dlg .fld textarea{width:100%;box-sizing:border-box;font-size:13px!important;line-height:1.5!important}',
      'dialog.mihomo-dlg .fld textarea{min-height:68px!important;padding:10px 12px!important;word-break:break-all;overflow-wrap:anywhere;resize:none;overflow-y:hidden}',
      'dialog.mihomo-dlg .fld textarea.mh-ta-scroll{overflow-y:auto}',
      'dialog.mihomo-dlg .grid-2-form{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:12px;width:100%}',
      'dialog.mihomo-dlg .flex-2-form{display:flex;gap:12px;width:100%}',
      'dialog.mihomo-dlg .flex-2-form > .fld{flex:1 1 0;min-width:0}',
      'dialog.mihomo-dlg .mh-check-chips{display:flex;flex-wrap:wrap;gap:8px;width:100%;padding:0;margin:0;border:0;background:transparent;overflow:visible;max-height:none;box-sizing:border-box}',
      'dialog.mihomo-dlg .mh-check-chips label{display:inline-flex!important;flex-direction:row!important;align-items:center;gap:7px;padding:7px 12px;border-radius:10px;border:1px solid var(--border);background:var(--field);font-size:13px;font-weight:500;line-height:1.35;margin:0;color:var(--text);cursor:pointer;white-space:nowrap;transition:border-color .14s,background .14s}',
      'dialog.mihomo-dlg .mh-check-chips label:hover{border-color:var(--border-strong)}',
      'dialog.mihomo-dlg .mh-check-chips label:has(input:checked){border-color:var(--primary);background:var(--primary-soft);color:var(--primary-text)}',
      'dialog.mihomo-dlg .msel-wrap{position:relative;width:100%;box-sizing:border-box}',
      'dialog.mihomo-dlg .msel-trigger.select-trigger{width:100%;min-height:39px;box-sizing:border-box;display:flex;align-items:center;justify-content:space-between;gap:8px;padding:9px 11px 9px 12px;border:1px solid var(--border);border-radius:10px;background:var(--field);color:var(--text);font-size:13px;font-weight:450;line-height:1.45;text-align:left;cursor:pointer}',
      'dialog.mihomo-dlg .msel-trigger:hover{border-color:var(--border-strong)}',
      'dialog.mihomo-dlg .msel-trigger[aria-expanded="true"]{border-color:var(--primary);box-shadow:0 0 0 3px rgba(22,99,237,.15)}',
      'dialog.mihomo-dlg .msel-trigger .msel-text{flex:1;min-width:0;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;font-weight:450}',
      'dialog.mihomo-dlg .msel-trigger .msel-text.muted{color:var(--muted);font-weight:400}',
      'dialog.mihomo-dlg .msel-panel.select-menu{position:absolute!important;left:0!important;right:0!important;top:calc(100% + 6px)!important;bottom:auto!important;width:100%!important;min-width:0!important;z-index:120!important;background:var(--panel);border:1px solid var(--border);border-radius:14px;box-shadow:0 12px 32px rgba(15,23,42,.18),0 2px 8px rgba(15,23,42,.08);padding:5px;display:grid;gap:2px;max-height:240px;overflow-y:auto;box-sizing:border-box}',
      'dialog.mihomo-dlg .msel-opt{display:flex!important;flex-direction:row!important;align-items:center;gap:10px;padding:8px 10px;border-radius:8px;font-size:13px;font-weight:450;line-height:1.4;color:var(--text);cursor:pointer;margin:0;width:100%;box-sizing:border-box;background:transparent}',
      'dialog.mihomo-dlg .msel-opt:hover{background:var(--inset)}',
      'dialog.mihomo-dlg .msel-opt.msel-opt-all{border-bottom:1px solid var(--line,var(--border));border-radius:8px 8px 0 0;margin-bottom:3px;font-weight:600}',
      'dialog.mihomo-dlg input[type="checkbox"]:not(.toggle){appearance:auto;-webkit-appearance:checkbox;width:15px!important;height:15px!important;min-height:0!important;max-height:15px!important;padding:0!important;margin:0!important;flex:0 0 15px!important;display:inline-block!important;box-shadow:none!important}',
      'dialog.mihomo-dlg input[type="radio"]{appearance:auto;-webkit-appearance:radio;width:15px!important;height:15px!important;min-height:0!important;max-height:15px!important;padding:0!important;margin:0!important;flex:0 0 15px!important;display:inline-block!important;box-shadow:none!important}',
      'dialog.mihomo-dlg .rp-modes{display:grid;grid-template-columns:repeat(3,minmax(0,1fr));gap:10px;margin-bottom:14px}',
      'dialog.mihomo-dlg .rp-mode-card{position:relative;display:flex!important;flex-direction:column!important;align-items:stretch!important;gap:8px!important;padding:14px 15px 13px!important;border:1.5px solid var(--border)!important;border-radius:13px!important;background:var(--field)!important;cursor:pointer;transition:border-color .15s,background .15s,box-shadow .15s;margin:0!important;user-select:none}',
      'dialog.mihomo-dlg .rp-mode-card:hover{border-color:var(--border-strong)!important;background:var(--inset)!important}',
      'dialog.mihomo-dlg .rp-mode-card.rp-active{border-color:var(--primary)!important;background:var(--primary-soft)!important;box-shadow:0 0 0 3px rgba(22,99,237,.08)!important}',
      'dialog.mihomo-dlg .rp-mode-top{display:flex;align-items:center;gap:8px;width:100%}',
      'dialog.mihomo-dlg .rp-mode-dot{width:18px;height:18px;min-width:18px;border-radius:50%;border:2px solid #cbd5e1;box-sizing:border-box;display:inline-flex;align-items:center;justify-content:center;flex:none;background:var(--panel)}',
      'dialog.mihomo-dlg .rp-mode-card.rp-active .rp-mode-dot{border-color:var(--primary)}',
      'dialog.mihomo-dlg .rp-mode-card.rp-active .rp-mode-dot::after{content:"";width:8px;height:8px;border-radius:50%;background:var(--primary);display:block}',
      'dialog.mihomo-dlg .rp-mode-title{font-size:13.5px;font-weight:650;color:var(--text);line-height:1.35}',
      'dialog.mihomo-dlg .rp-mode-badge{margin-left:auto;font-size:10.5px;font-weight:600;padding:1px 7px;border-radius:99px;background:var(--panel);color:var(--primary-text);display:none}',
      'dialog.mihomo-dlg .rp-mode-card.rp-active .rp-mode-badge{display:inline-block}',
      'dialog.mihomo-dlg .rp-mode-desc{font-size:12px;color:var(--muted);line-height:1.55}',
      'dialog.mihomo-dlg .rp-opt-row{display:flex;align-items:center;justify-content:space-between;gap:12px;flex-wrap:wrap;padding:11px 13px;border:1px solid var(--border);border-radius:11px;background:var(--field);margin-bottom:10px}',
      'dialog.mihomo-dlg .rp-opt-left{display:flex;align-items:center;gap:9px;font-size:13px;color:var(--text);font-weight:500}',
      'dialog.mihomo-dlg .rp-list-cards{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:10px;margin-bottom:12px}',
      'dialog.mihomo-dlg .rp-list-card{border:1px solid var(--border);border-radius:12px;background:var(--field);padding:12px 13px;display:flex;flex-direction:column;gap:9px;min-width:0}',
      'dialog.mihomo-dlg .rp-list-head{display:flex;align-items:center;justify-content:space-between;gap:8px}',
      'dialog.mihomo-dlg .rp-list-title{font-size:13px;font-weight:600;color:var(--text)}',
      'dialog.mihomo-dlg .rp-tags{display:flex;flex-wrap:wrap;gap:5px;min-height:46px;align-content:flex-start}',
      'dialog.mihomo-dlg .rp-tag{display:inline-block;font-family:ui-monospace,SFMono-Regular,Menlo,Consolas,monospace;font-size:11.5px;padding:2px 7px;border-radius:6px;background:var(--panel);border:1px solid var(--line);color:var(--text);max-width:100%;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}',
      'dialog.mihomo-dlg .rp-tag.exact{border-color:var(--primary);color:var(--primary-text);background:var(--primary-soft)}',
      'dialog.mihomo-dlg .rp-empty-tip{font-size:11.5px;color:var(--muted);padding:8px 0;line-height:1.5}',
      'dialog.mihomo-dlg .rp-sec-title{font-size:12.5px;font-weight:600;color:var(--text);margin:14px 0 8px;display:flex;align-items:center;justify-content:space-between;gap:8px}',
      'dialog.mihomo-dlg .dl-row{display:flex;align-items:center;gap:9px;padding:7px 11px;border-bottom:1px solid var(--line);background:var(--panel);font-size:12.5px}',
      'dialog.mihomo-dlg .dl-row:last-child{border-bottom:0}',
      'dialog.mihomo-dlg .dl-kind{font-size:10.5px;font-weight:600;padding:1px 6px;border-radius:5px;background:var(--inset);color:var(--muted);flex:none}',
      'dialog.mihomo-dlg .dl-kind.exact{background:var(--primary-soft);color:var(--primary-text)}',
      'dialog.mihomo-dlg .cs-row{display:flex;align-items:center;justify-content:space-between;gap:12px;padding:11px 13px;border:1px solid var(--border);border-radius:11px;background:var(--panel);margin-bottom:8px;flex-wrap:wrap}',
      'dialog.mihomo-dlg .cs-main{flex:1 1 260px;min-width:0;display:flex;flex-direction:column;gap:3px}',
      'dialog.mihomo-dlg .cs-name{font-size:13px;font-weight:600;color:var(--text);display:flex;align-items:center;gap:7px;flex-wrap:wrap}',
      'dialog.mihomo-dlg .cs-url{font-size:11.5px;color:var(--muted);font-family:ui-monospace,SFMono-Regular,Menlo,Consolas,monospace;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}',
      'dialog.mihomo-dlg .cs-ops{display:flex;align-items:center;gap:7px;flex-wrap:nowrap}',
      'dialog.mihomo-dlg .cs-preset-grid{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:8px;margin:8px 0 12px}',
      'dialog.mihomo-dlg .cs-preset-item{display:flex;align-items:center;justify-content:space-between;gap:10px;padding:10px 12px;border:1px solid var(--border);border-radius:10px;background:var(--field)}',
      '@media(max-width:700px){dialog.mihomo-dlg .rp-modes{grid-template-columns:1fr}dialog.mihomo-dlg .rp-list-cards{grid-template-columns:1fr}dialog.mihomo-dlg .cs-preset-grid{grid-template-columns:1fr}}',
      'dialog.mihomo-dlg .msel-opt span{flex:1;min-width:0;line-height:1.45;color:var(--text)}',
      'dialog.mihomo-dlg .msel-empty{padding:10px;font-size:12px;color:var(--muted);text-align:center}',
      'dialog.mihomo-dlg .hint{padding:10px 12px;border-radius:11px;background:var(--inset);color:var(--soft);font-size:12.5px;line-height:1.55;margin:4px 0 12px}',
      'dialog.mihomo-dlg .hint.blue{background:var(--blue-soft,rgba(22,99,237,.08));color:var(--primary-text)}',
      'dialog.mihomo-dlg .mt10{margin-top:10px}dialog.mihomo-dlg .mt12{margin-top:12px}dialog.mihomo-dlg .mb12{margin-bottom:12px}dialog.mihomo-dlg .grow{flex:1;min-width:160px}',
      'dialog.mihomo-dlg .row{display:flex;align-items:center;gap:8px;min-width:0}dialog.mihomo-dlg .row.wrap{flex-wrap:wrap}dialog.mihomo-dlg .row.between{justify-content:space-between}',
      'dialog.mihomo-dlg .select-wrap.zp-enhanced{max-width:none!important;width:100%!important;margin:0}',
      'dialog.mihomo-dlg .select-menu{position:fixed;z-index:1000;background:var(--panel);border:1px solid var(--border);border-radius:14px;padding:5px;box-shadow:0 12px 32px rgba(15,23,42,.18),0 2px 8px rgba(15,23,42,.08);overflow-y:auto;display:grid;gap:2px;max-height:280px;box-sizing:border-box}',
      'dialog.mihomo-dlg .select-trigger{width:100%;display:flex;align-items:center;justify-content:space-between;gap:8px;border:1px solid var(--border);background:var(--field);padding:8px 11px 8px 12px;border-radius:10px;font-size:13px;font-weight:450;color:var(--text);text-align:left;min-height:38px;cursor:pointer;box-sizing:border-box}',
      'dialog.mihomo-dlg .select-option{width:100%;display:flex;align-items:center;justify-content:space-between;gap:8px;padding:8px 10px;border-radius:9px;border:0;background:transparent;font-size:13px;font-weight:450;color:var(--text);text-align:left;min-height:34px;cursor:pointer}',
      'dialog.mihomo-dlg .select-option:hover{background:var(--inset)}',
      'dialog.mihomo-dlg .select-option.selected{background:var(--primary-soft);color:var(--primary-text);font-weight:560}',
      'dialog.mihomo-dlg .select-chevron{width:14px;height:14px;color:var(--muted);flex:none;transition:transform .18s;display:inline-flex}',
      'dialog.mihomo-dlg .select-wrap.open .select-chevron{transform:rotate(180deg);color:var(--primary)}',
      'dialog.mihomo-dlg .select-check{width:14px;height:14px;flex:none;color:var(--primary);display:inline-flex}',
      'dialog.mihomo-dlg .mono{font-family:ui-monospace,SFMono-Regular,Menlo,Consolas,monospace;font-size:12.5px!important}',
      'dialog.mihomo-dlg .muted{color:var(--muted)}dialog.mihomo-dlg .sm{font-size:12px}',
      'dialog.mihomo-dlg .actions{display:flex;flex-wrap:wrap;align-items:center;justify-content:flex-end;gap:10px;margin-top:14px}',
      'dialog.mihomo-dlg .actions.between{justify-content:space-between}',
      'dialog.mihomo-dlg .actions .btn{min-height:36px;padding:7px 16px;font-size:13px;flex:0 0 auto}',
      'dialog.mihomo-dlg .pick-list{max-height:420px;overflow-y:auto;border:1px solid var(--border);border-radius:11px;padding:8px;display:grid;grid-template-columns:repeat(3,minmax(0,1fr));gap:6px;width:100%;box-sizing:border-box}',
      'dialog.mihomo-dlg .pick-item{display:flex!important;flex-direction:row!important;align-items:center;gap:8px;padding:7px 9px;border-radius:8px;background:var(--field);font-size:12.5px;cursor:pointer;min-width:0;margin:0}',
      'dialog.mihomo-dlg .pick-item span{min-width:0}',
      'dialog.mihomo-dlg .m-table-wrap{width:100%;overflow-x:auto;border:1px solid var(--border);border-radius:12px;box-sizing:border-box}',
      'dialog.mihomo-dlg .m-table{width:100%;border-collapse:collapse;font-size:13px;background:var(--panel)}',
      'dialog.mihomo-dlg .m-table th{text-align:left;padding:10px 12px;font-size:12px;color:var(--muted);font-weight:600;border-bottom:1px solid var(--border);background:var(--inset);white-space:nowrap}',
      'dialog.mihomo-dlg .m-table td{padding:9px 11px;border-bottom:1px solid var(--line,var(--border));vertical-align:middle;color:var(--text)}',
      'dialog.mihomo-dlg .m-table td.col-nowrap{white-space:nowrap}',
      'dialog.mihomo-dlg .m-table .cell-clip{display:block;max-width:240px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}',
      'dialog.mihomo-dlg .m-table tr:last-child td{border-bottom:0}',
      'dialog.mihomo-dlg .m-table td.empty{text-align:center;padding:24px 12px;color:var(--muted)}',
      'dialog.mihomo-dlg .m-table .btn.mini-btn{height:28px;min-height:28px;padding:2px 9px;font-size:12px;border-radius:7px}',
      'dialog.mihomo-dlg .btn{height:34px;padding:4px 12px;font-size:12.5px;line-height:1.2;display:inline-flex;align-items:center;justify-content:center;gap:5px;box-sizing:border-box}',
      'dialog.mihomo-dlg .btn.mini-btn{height:32px;padding:3px 10px;font-size:12px;border-radius:8px}',
      'dialog.mihomo-dlg .select-trigger{height:34px;min-height:34px}',
      'dialog.mihomo-dlg .m-table td{overflow:hidden}',
      'dialog.mihomo-dlg .badge,dialog.mihomo-dlg .src-pill{white-space:nowrap!important;display:inline-block}',
      'dialog.mihomo-dlg .ph-table-scroll th:nth-child(3),dialog.mihomo-dlg .ph-table-scroll td:nth-child(3){white-space:nowrap}',
      'dialog.mihomo-dlg .m-table .pool-tag{display:inline-flex;align-items:center;margin:2px 4px 2px 0}',
      'dialog.mihomo-dlg .ph-toolbar{display:flex;flex-direction:row;flex-wrap:wrap;justify-content:space-between;align-items:center;gap:10px}',
      'dialog.mihomo-dlg .ph-toolbar .select-wrap{margin:0!important}',
      'dialog.mihomo-dlg .ph-intro-panel{display:flex;flex-direction:column;align-items:center;text-align:center;padding:26px 18px;border:1px dashed var(--border);border-radius:12px;background:var(--field)}',
      'dialog.mihomo-dlg .ph-intro-icon{font-size:34px;margin-bottom:6px}',
      'dialog.mihomo-dlg .ph-intro-title{margin:0 0 8px;font-size:16px;color:var(--text)}',
      'dialog.mihomo-dlg .ph-intro-desc{margin:0 0 16px;font-size:13px;color:var(--muted);max-width:520px;line-height:1.6}',
      'dialog.mihomo-dlg .ph-empty-box{padding:28px 16px;text-align:center;color:var(--muted);background:var(--field);border:1px dashed var(--border);border-radius:10px;font-size:13px}',
      'dialog.mihomo-dlg .ph-report-head{display:flex;flex-direction:row;justify-content:space-between;align-items:center;flex-wrap:wrap;gap:10px}',
      'dialog.mihomo-dlg .ph-table-wrap td.ell-cell{display:block;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}',
      'dialog.mihomo-dlg .pool-tag{display:inline-block;padding:1px 8px;border-radius:99px;font-size:11px;background:var(--primary-soft);color:var(--primary-text);margin:1px 3px 1px 0}',
      'dialog.mihomo-dlg .sub-grid-2{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:12px;width:100%}',
      'dialog.mihomo-dlg .sub-card{background:var(--field);border:1px solid var(--border);border-radius:12px;padding:13px 14px;display:flex;flex-direction:column;gap:8px;min-width:0}',
      'dialog.mihomo-dlg .sub-card.off{opacity:.68}',
      'dialog.mihomo-dlg .sub-card-head{display:flex;align-items:center;justify-content:space-between;gap:8px}',
      'dialog.mihomo-dlg .sub-card-title{font-weight:600;font-size:14px;color:var(--text);overflow:hidden;text-overflow:ellipsis;white-space:nowrap}',
      'dialog.mihomo-dlg .sub-tag-badge{display:inline-block;padding:2px 8px;border-radius:99px;font-size:11px;background:var(--primary-soft);color:var(--primary-text);font-weight:550}',
      'dialog.mihomo-dlg .src-pill{display:inline-block;padding:2px 8px;border-radius:99px;font-size:11px;background:var(--inset);color:var(--muted)}',
      'dialog.mihomo-dlg .mgr-actions{display:flex;flex-wrap:wrap;gap:8px;margin-top:auto}',
      'dialog.mihomo-dlg .tabs{display:inline-flex;align-items:center;gap:4px;padding:3px;border-radius:10px;background:var(--inset)}',
      'dialog.mihomo-dlg .tabs button{border:0;background:transparent;padding:5px 12px;border-radius:8px;font-size:12.5px;color:var(--muted);cursor:pointer;white-space:nowrap}',
      'dialog.mihomo-dlg .tabs button[aria-pressed="true"]{background:var(--panel);color:var(--text);font-weight:600;box-shadow:0 1px 3px rgba(0,0,0,.08)}',
      'dialog.mihomo-dlg .mgr-actions .btn{min-height:32px;padding:4px 11px;font-size:12.5px}',
      'dialog.mihomo-dlg .ell{overflow:hidden;text-overflow:ellipsis;white-space:nowrap}',
      'dialog.mihomo-dlg .mini-muted{font-size:11.5px;color:var(--muted);line-height:1.45;margin:0}',
      'dialog.mihomo-dlg .mb12{margin-bottom:12px}',
      'dialog.mihomo-dlg .empty{padding:22px 12px;text-align:center;color:var(--muted);font-size:12.5px;display:block!important;min-height:0!important;place-content:initial;justify-items:normal}',
      'dialog.mihomo-dlg table.m-table-fixed{table-layout:fixed;width:100%!important;border-collapse:separate;border-spacing:0}',
      'dialog.mihomo-dlg table.m-table-fixed td{overflow:hidden;text-overflow:ellipsis;vertical-align:middle;background:var(--panel)}',
      'dialog.mihomo-dlg table.m-table-fixed td.rp-td-empty{display:table-cell!important;width:auto!important;padding:34px 16px!important;text-align:center!important;color:var(--muted)!important;font-size:12.5px;line-height:1.6;white-space:normal!important;word-break:normal;overflow-wrap:normal;background:var(--panel)}',
      'dialog.mihomo-dlg table.m-table-fixed td.rp-td-domain{font-family:ui-monospace,SFMono-Regular,Menlo,Consolas,monospace;font-size:12.5px;white-space:nowrap;overflow:hidden;text-overflow:ellipsis;user-select:text;-webkit-user-select:text}',
      'dialog.mihomo-dlg .cs-url,.dialog.mihomo-dlg .rp-tag{user-select:text;-webkit-user-select:text}',
      'dialog.mihomo-dlg .cs-unsaved-badge{font-size:11px;color:var(--amber,#8a4f00);font-weight:600}',
      'dialog.mihomo-dlg table.m-table-fixed td.rp-td-ops{white-space:nowrap;text-align:right;padding-right:10px!important}',
      'dialog.mihomo-dlg table.m-table-fixed td.rp-td-ops .btn{margin-left:4px}',
      'dialog.mihomo-dlg .dl-wrap{max-height:min(340px,42vh)!important;overflow-y:auto!important;overflow-x:hidden!important}',
      'dialog.mihomo-dlg .rv-toolbar .select-wrap.zp-enhanced{flex:0 0 auto!important;width:136px!important;margin:0!important}',
      'dialog.mihomo-dlg .sub-list-head{display:flex!important;flex-direction:row!important;flex-wrap:nowrap!important;align-items:center!important;justify-content:space-between!important;gap:16px;width:100%;margin-bottom:12px}',
      'dialog.mihomo-dlg .sub-list-desc{flex:1 1 0;min-width:0;line-height:1.55;font-size:12px;color:var(--muted)}',
      'dialog.mihomo-dlg .sub-list-add-btn{flex:0 0 auto!important;white-space:nowrap!important}',
      'dialog.mihomo-dlg .tp-subject{font-size:12.5px;color:var(--muted);padding:9px 12px;border-radius:10px;background:var(--inset);margin:0 0 14px;word-break:break-word}',
      'dialog.mihomo-dlg .tp-subject b{color:var(--text);font-weight:600}',
      'dialog.mihomo-dlg .tp-section{margin-bottom:14px}',
      'dialog.mihomo-dlg .tp-section-title{font-size:12px;font-weight:600;color:var(--muted);margin-bottom:8px}',
      'dialog.mihomo-dlg .tp-card-list{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:8px}',
      'dialog.mihomo-dlg .tp-card-grid{display:grid;grid-template-columns:repeat(3,minmax(0,1fr));gap:8px;max-height:320px;overflow-y:auto;padding:2px}',
      'dialog.mihomo-dlg .tp-card{appearance:none;-webkit-appearance:none;cursor:pointer;font:inherit;text-align:left;display:flex;flex-direction:row;align-items:center;gap:9px;padding:11px 12px;border-radius:11px;border:1.5px solid var(--border);background:var(--field);color:var(--text);min-width:0;width:100%;box-sizing:border-box}',
      'dialog.mihomo-dlg .tp-card:hover{border-color:var(--primary);background:var(--inset)}',
      'dialog.mihomo-dlg .tp-card.on{border-color:var(--primary);background:var(--primary-soft)}',
      'dialog.mihomo-dlg .tp-card-dot{width:9px;height:9px;border-radius:99px;flex:0 0 9px;background:var(--primary)}',
      'dialog.mihomo-dlg .tp-card.direct .tp-card-dot{background:var(--green,#13704d)}',
      'dialog.mihomo-dlg .tp-card.reject .tp-card-dot{background:var(--red,#b93232)}',
      'dialog.mihomo-dlg .tp-card-body{flex:1 1 0;min-width:0;display:flex;flex-direction:column;gap:3px}',
      'dialog.mihomo-dlg .tp-card-title{font-size:13px;font-weight:600;color:var(--text);line-height:1.3;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}',
      'dialog.mihomo-dlg .tp-card-sub{font-size:11.5px;color:var(--muted);line-height:1.35;overflow:hidden;text-overflow:ellipsis;white-space:nowrap}',
      'dialog.mihomo-dlg .tp-card-check{flex:0 0 auto;font-size:11px;font-weight:600;color:var(--primary-text);background:var(--panel);padding:2px 7px;border-radius:99px}',
      'dialog.mihomo-dlg .tp-card-arrow{flex:0 0 auto;font-size:12px;color:var(--muted);opacity:.5}',
      'dialog.mihomo-dlg .rv-summary{display:flex;flex-direction:column;gap:6px;margin-bottom:12px}',
      'dialog.mihomo-dlg .rv-name{font-size:15px;font-weight:650;color:var(--text)}',
      'dialog.mihomo-dlg .rv-tags{display:flex;flex-wrap:wrap;gap:6px}',
      'dialog.mihomo-dlg .badge{display:inline-flex;align-items:center;gap:4px;padding:2px 8px;border-radius:999px;font-size:12px;font-weight:550;background:var(--inset);color:var(--text);white-space:nowrap}',
      'dialog.mihomo-dlg .badge.green{background:var(--green-soft);color:var(--green)}',
      'dialog.mihomo-dlg .badge.blue{background:var(--blue-soft);color:var(--blue)}',
      'dialog.mihomo-dlg .badge.muted{background:var(--inset);color:var(--muted)}',
      'dialog.mihomo-dlg .rv-toolbar{display:flex;flex-direction:row;align-items:center;flex-wrap:nowrap;gap:8px;margin-bottom:8px;width:100%}',
      'dialog.mihomo-dlg .rv-toolbar input{flex:1 1 0;min-width:0;width:auto!important;height:34px;font-size:13px;box-sizing:border-box}',
      'dialog.mihomo-dlg .rv-toolbar .btn{flex:0 0 auto;white-space:nowrap}',
      'dialog.mihomo-dlg .sv-count-bar{font-size:11.5px;color:var(--muted);margin:2px 0 8px}',
      'dialog.mihomo-dlg .sv-dom-list{border:1px solid var(--border);border-radius:11px;background:var(--field);max-height:380px;overflow-y:auto;padding:6px;display:flex;flex-direction:column;gap:3px}',
      'dialog.mihomo-dlg .sv-dom-row{display:flex;flex-direction:row;align-items:center;gap:10px;padding:7px 10px;border-radius:8px;background:var(--panel);border:1px solid var(--line)}',
      'dialog.mihomo-dlg .sv-dom-idx{flex:0 0 26px;width:26px;text-align:right;font-size:11px;color:var(--muted);font-variant-numeric:tabular-nums}',
      'dialog.mihomo-dlg .sv-dom-name{flex:1 1 0;min-width:0;font-family:ui-monospace,SFMono-Regular,Menlo,Consolas,monospace;font-size:12.5px;color:var(--text);word-break:break-all;background:transparent;padding:0}',
      'dialog.mihomo-dlg .sv-dom-empty{padding:24px 12px;text-align:center;color:var(--muted);font-size:12.5px}',
      'dialog.mihomo-dlg .rv-list{border:1px solid var(--border);border-radius:11px;background:var(--field);max-height:420px;overflow-y:auto;padding:4px}',
      'dialog.mihomo-dlg .rv-row{display:flex;align-items:center;gap:8px;padding:5px 8px;border-radius:7px}',
      'dialog.mihomo-dlg .pager-bar{display:flex;align-items:center;justify-content:center;gap:10px;flex-wrap:wrap;margin-top:10px;flex-direction:column;align-items:stretch}',
      'dialog.mihomo-dlg .expand-btn{appearance:none;cursor:pointer;font:inherit;display:flex;align-items:center;justify-content:center;text-align:center;gap:6px;width:100%;padding:8px 14px;margin:0;border-radius:10px;border:1px dashed var(--line);background:transparent;font-size:12.5px;font-weight:550;color:var(--primary-text);box-sizing:border-box}',
      'dialog.mihomo-dlg .expand-chevron{width:15px;height:15px;flex:0 0 15px;display:inline-block}',
      '@media(max-width:760px){dialog.mihomo-dlg .tp-card-list,dialog.mihomo-dlg .tp-card-grid{grid-template-columns:1fr}dialog.mihomo-dlg .sub-list-head{flex-wrap:wrap}}',
      'dialog.mihomo-dlg .sub-update-bar{display:flex;flex-direction:column;gap:6px;padding:10px 12px;border:1px solid var(--border);border-radius:10px;background:var(--inset)}',
      'dialog.mihomo-dlg .sub-update-left{display:flex;flex-direction:row;align-items:center;gap:8px;flex-wrap:wrap}',
      'dialog.mihomo-dlg .sub-update-left select{width:auto!important;max-width:100%;margin:0}',
      'dialog.mihomo-dlg .pick-only-checked{display:inline-flex!important;flex-direction:row!important;align-items:center;gap:6px;font-size:12.5px;color:var(--text);white-space:nowrap;cursor:pointer;margin:0;padding:4px 8px;border-radius:8px;background:var(--field)}',
      'dialog.mihomo-dlg .pick-only-checked input[type=checkbox]{width:15px;height:15px;margin:0;flex-shrink:0}',
      'dialog.mihomo-dlg .gp-pick-card{gap:8px;align-items:center}',
      'dialog.mihomo-dlg .gp-pick-body{display:flex;flex-direction:column;min-width:0;flex:1;overflow:hidden;gap:2px}',
      'dialog.mihomo-dlg .gp-pick-body b{display:block;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;font-size:12.5px;line-height:1.35}',
      'dialog.mihomo-dlg .gp-pick-body small{display:block;overflow:hidden;text-overflow:ellipsis;white-space:nowrap;font-size:11px;line-height:1.3}',
      'dialog.mihomo-dlg .gp-pick-card .pick-delay{flex-shrink:0;margin-left:auto}',
      'dialog.mihomo-dlg .gp-pick-card .pick-delay .badge{font-size:11px;padding:1px 7px;white-space:nowrap}',
      'dialog.mihomo-dlg .gp-pick-card.is-checked{background:var(--primary-soft);outline:1px solid var(--primary)}',
      'dialog.mihomo-dlg .btn-spin{display:inline-block;animation:mihomoSpin 0.8s linear infinite}',
      '@keyframes mihomoSpin{from{transform:rotate(0deg)}to{transform:rotate(360deg)}}',
      'dialog.mihomo-dlg .btn.is-loading{opacity:0.85}',
      'dialog.mihomo-dlg .btn.btn-edit-blue{background:rgba(22,99,237,0.1)!important;color:#1d4ed8!important;border-color:rgba(22,99,237,0.24)!important}',
      'dialog.mihomo-dlg .btn.btn-del-red{background:rgba(220,38,38,0.08)!important;color:#dc2626!important;border-color:rgba(220,38,38,0.22)!important}',
      'dialog.mihomo-dlg .ph-kpi-grid{display:grid!important;grid-template-columns:repeat(4,minmax(0,1fr))!important;gap:12px;width:100%;box-sizing:border-box}',
      'dialog.mihomo-dlg .ph-kpi{box-sizing:border-box;min-width:0}',
      'dialog.mihomo-dlg .ph-kpi-label{display:block;white-space:nowrap;overflow:hidden;text-overflow:ellipsis}',
      'dialog.mihomo-dlg .ph-kpi-val{display:block}',
      'dialog.mihomo-dlg .ph-rep-title-wrap{display:flex;flex-direction:row;align-items:center;gap:10px;flex-wrap:wrap}',
      'dialog.mihomo-dlg .ph-rep-time{font-size:12.5px;color:var(--muted)}',
      'dialog.mihomo-dlg .btn.btn-del-red{background:rgba(220,38,38,0.08)!important;color:#dc2626!important;border-color:rgba(220,38,38,0.22)!important}',
      'dialog.mihomo-dlg a.btn{text-decoration:none}',
      '@media(max-width:720px){dialog.mihomo-dlg,dialog.mihomo-dlg.mihomo-wide,dialog.mihomo-dlg.mihomo-confirm{width:100%!important}dialog.mihomo-dlg .grid-2-form,dialog.mihomo-dlg .sub-grid-2{grid-template-columns:1fr}dialog.mihomo-dlg .flex-2-form{flex-direction:column}dialog.mihomo-dlg .pick-list{grid-template-columns:1fr}}'
    ].join('\n');
    hd.head.appendChild(st);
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
    var m = openWidget.querySelector('.select-menu');
    if (m && m.parentNode) m.parentNode.removeChild(m);
    openWidget.classList.remove('open');
    var b = openWidget.querySelector('.select-trigger');
    if (b) b.setAttribute('aria-expanded', 'false');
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
    try { h.doc.removeEventListener('keydown', h.onDocKey, true); } catch (_) {}
    try { window.removeEventListener('resize', h.onReposition); } catch (_) {}
    try { window.parent.removeEventListener('resize', h.onReposition); } catch (_) {}
  }

  function positionMenu(wrap, menu) {
    var btn = wrap.querySelector('.select-trigger');
    if (!btn) return;
    var r = btn.getBoundingClientRect();
    var isInDialog = menu.parentNode && menu.parentNode.tagName === 'DIALOG';
    var vw = (isInDialog ? window.parent.innerWidth : window.innerWidth) || window.innerWidth;
    var vh = (isInDialog ? window.parent.innerHeight : window.innerHeight) || window.innerHeight;
    var menuW = Math.min(Math.max(r.width, 160), vw - 16);
    var availBelow = vh - r.bottom - 8;
    var availAbove = r.top - 8;
    var menuH = Math.min(menu.scrollHeight || 220, 280);
    menu.style.left = Math.max(8, Math.min(r.left, vw - menuW - 8)) + 'px';
    menu.style.width = menuW + 'px';
    menu.style.minWidth = menuW + 'px';
    menu.style.maxHeight = Math.max(120, Math.min(280, (availBelow < 200 && availAbove > availBelow ? availAbove : availBelow) - 6)) + 'px';
    menu.style.bottom = '';
    if (availBelow < menuH + 8 && availAbove > availBelow) {
      menu.style.top = 'auto';
      menu.style.bottom = Math.max(8, vh - r.top + 6) + 'px';
    } else {
      menu.style.top = (r.bottom + 6) + 'px';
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
    wrap.className = 'select-wrap zp-enhanced' + (sel.getAttribute('data-mini') === '1' && !inDialog ? ' mini-sel' : '');
    if (inDialog) {
      if (sel.getAttribute('data-mini') === '1' && sel.style && sel.style.width) {
        wrap.style.cssText = 'width:' + sel.style.width + '!important;max-width:100%!important;min-width:0!important;position:relative;flex:0 0 auto';
        wrap.classList.add('mini-sel');
      } else {
        wrap.style.cssText = 'width:100%!important;max-width:none!important;min-width:160px!important;position:relative';
      }
    } else if (sel.style && sel.style.width && sel.style.width !== 'auto') {
      wrap.style.width = sel.style.width;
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
        positionMenu(wrap, menu);
        wrap.classList.add('open');
        btn.setAttribute('aria-expanded', 'true');

        var onDocDown = function (e) {
          if (!wrap.contains(e.target) && !menu.contains(e.target)) closeHostOpenSelect();
        };
        var onDocKey = function (e) {
          if (e.key === 'Escape') { e.stopPropagation(); closeHostOpenSelect(); btn.focus(); }
        };
        var onRepo = function () { if (menu.parentNode) positionMenu(wrap, menu); };
        setTimeout(function () {
          docForSel.addEventListener('mousedown', onDocDown, true);
          docForSel.addEventListener('keydown', onDocKey, true);
          window.addEventListener('resize', onRepo);
          try { window.parent.addEventListener('resize', onRepo); } catch (_) {}
        }, 0);
        hostOpenSelect = { wrap: wrap, menu: menu, sel: sel, doc: docForSel, onDocDown: onDocDown, onDocKey: onDocKey, onReposition: onRepo };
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
      wrap.appendChild(menu2);
      positionMenu(wrap, menu2);
      wrap.classList.add('open');
      btn.setAttribute('aria-expanded', 'true');
      openWidget = wrap;
    });

    syncTriggerLabel(sel, wrap);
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
      for (var i = hostModalStack.length - 1; i >= 0; i--) {
        if (hostModalStack[i].srcKey === srcKey) {
          cleanupHostDialogRecord(hostModalStack[i]);
          return;
        }
      }
    }
    if (hostModalStack.length) {
      cleanupHostDialogRecord(hostModalStack[hostModalStack.length - 1]);
    }
  }

  function closeAllHostModals() {
    while (hostModalStack.length) closeHostModal();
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
    if (!openWidget || openWidget.contains(ev.target)) return;
    closeOpenWidget();
  });
  d.addEventListener('keydown', function (e) { if (e.key === 'Escape') closeOpenWidget(); });
  window.addEventListener('resize', closeOpenWidget);
  window.addEventListener('pagehide', closeAllHostModals);

  MH.openHostModal = openHostModal;
  MH.closeHostModal = closeHostModal;
  MH.closeAllHostModals = closeAllHostModals;
  MH.askConfirm = askConfirm;
  MH.enhanceSelect = enhanceSelect;
  MH.refreshAllCustomSelects = refreshAllCustomSelects;
  MH.syncDialogSelects = syncDialogSelects;
  MH.initAllCustomSelects = initAllCustomSelects;
  MH.chevronSVG = chevronSVG;
})();
