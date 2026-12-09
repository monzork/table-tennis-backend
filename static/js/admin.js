/**
 * admin.js — Extracted JavaScript for the Open TDM Nicaragua admin portal.
 * Previously inline in layouts/admin.html.
 */

// ── Theme Switcher ────────────────────────────────────────────────────────────
var THEME_KEY = 'club-theme';

function applyTheme(theme) {
    const isProj = (theme === 'proj');
    document.body.classList.toggle('proj', isProj);
    const label = document.getElementById('theme-label');
    const iconProj = document.getElementById('theme-icon-proj');
    const iconDark = document.getElementById('theme-icon-dark');
    if (label) label.textContent = isProj ? '← Admin Mode' : 'Projector';
    if (iconProj) iconProj.classList.toggle('hidden', !isProj);
    if (iconDark) iconDark.classList.toggle('hidden', isProj);
}

function toggleTheme() {
    const next = document.body.classList.contains('proj') ? 'dark' : 'proj';
    localStorage.setItem(THEME_KEY, next);
    applyTheme(next);
}

// Restore saved preference immediately (before first paint)
applyTheme(localStorage.getItem(THEME_KEY) || 'dark');

// ── Participant Selection Sync ────────────────────────────────────────────────
// Synchronise search/filter checked state for player selection cards.
document.addEventListener('change', function(e) {
    if (e.target.classList.contains('participant-checkbox')) {
        const grid = e.target.closest('#player-selection-grid, #edit-player-selection-grid');
        if (!grid) return;

        const isEdit = grid.id === 'edit-player-selection-grid';
        const containerId = isEdit ? 'edit-selected-participants-hidden' : 'selected-participants-hidden';
        const container = document.getElementById(containerId);
        if (!container) return;

        const val = e.target.value;
        const existing = container.querySelector(`input[value="${val}"]`);

        if (e.target.checked) {
            if (!existing) {
                const hidden = document.createElement('input');
                hidden.type = 'hidden';
                hidden.name = 'participant_ids[]';
                hidden.value = val;
                container.appendChild(hidden);
            }
        } else {
            if (existing) {
                existing.remove();
            }
        }
    }
});

// After HTMX swaps the player grid, re-sync checked state from the hidden inputs.
document.addEventListener('htmx:afterSwap', function(e) {
    const target = e.target;
    if (target && (target.id === 'player-selection-grid' || target.id === 'edit-player-selection-grid')) {
        const isEdit = target.id === 'edit-player-selection-grid';
        const containerId = isEdit ? 'edit-selected-participants-hidden' : 'selected-participants-hidden';
        const container = document.getElementById(containerId);
        if (!container) return;

        const checkboxes = target.querySelectorAll('.participant-checkbox');
        checkboxes.forEach(cb => {
            const val = cb.value;
            const existing = container.querySelector(`input[value="${val}"]`);
            if (cb.checked) {
                if (!existing) {
                    const hidden = document.createElement('input');
                    hidden.type = 'hidden';
                    hidden.name = 'participant_ids[]';
                    hidden.value = val;
                    container.appendChild(hidden);
                }
            } else {
                if (existing) {
                    existing.remove();
                }
            }
        });
    }
});

// Every table offers two codes: the live point-by-point scoreboard and the
// form for typing finished sets. scoreUrl is always the latter's address.
function qrPrintStyle() {
    return `
        body { font-family: sans-serif; margin: 0; padding: 0; text-align: center; }
        .page { page-break-after: always; height: 100vh; display: flex; flex-direction: column; align-items: center; justify-content: center; overflow: hidden; }
        .qr-img { width: 36vh; height: 36vh; max-width: 80vw; max-height: 80vw; }
        .qr-single { width: 80vmin; height: 80vmin; max-width: 800px; max-height: 800px; }
        .table-text { font-size: 40vmin; font-weight: bold; margin: 0; line-height: 1; }
        .label { font-size: 6vmin; margin-bottom: 20px; color: #555; text-transform: uppercase; letter-spacing: 2px; }
        .qr-label { font-size: 4vmin; font-weight: bold; text-transform: uppercase; letter-spacing: 1px; }
        .qr-gap { height: 7vh; }
        @media print {
            @page { margin: 0; }
            body { -webkit-print-color-adjust: exact; }
        }
    `;
}

// type is 'live', 'manual' or 'both'.
function qrCodesPerPage(type) {
    return type === 'both' ? 2 : 1;
}

// onload runs once per image, so the caller knows when it can print.
function qrPrintPage(scoreUrl, type, onload) {
    const size = type === 'both' ? '' : ' qr-single';
    const code = (label, url) => `
            <div class="qr-label">${label}</div>
            <img class="qr-img${size}" src="${window.location.origin}/qr?size=1000&data=${encodeURIComponent(url)}" onload="${onload}" />`;
    const codes = [];
    if (type !== 'manual') codes.push(code('En vivo · punto por punto', scoreUrl + '/live'));
    if (type !== 'live') codes.push(code('Escribir sets', scoreUrl));
    return `<div class="page">${codes.join('<div class="qr-gap"></div>')}</div>`;
}

// Asks which code to print. onPick runs inside the button's click, so the print
// window it opens is not treated as an unwanted popup.
function chooseQRType(onPick) {
    const es = document.documentElement.lang !== 'en';
    const options = [
        ['live', es ? 'En vivo (punto por punto)' : 'Live (point by point)'],
        ['manual', es ? 'Escribir sets' : 'Type scores'],
        ['both', es ? 'Los dos' : 'Both'],
        ['', es ? 'Cancelar' : 'Cancel'],
    ];
    const overlay = document.createElement('dialog');
    overlay.id = 'qr-type-chooser';
    overlay.className = 'modal bg-black/85 p-6';
    overlay.onclose = () => overlay.remove();
    const box = document.createElement('div');
    box.style.cssText = 'width:100%;max-width:340px;background:#111;border:1px solid rgba(255,255,255,.15);border-radius:24px;padding:1.5rem;display:flex;flex-direction:column;gap:.75rem;text-align:center';
    const title = document.createElement('h3');
    title.textContent = es ? '¿Qué código QR imprimir?' : 'Which QR code to print?';
    title.style.cssText = 'color:#fff;font-weight:800';
    box.appendChild(title);
    for (const [type, label] of options) {
        const btn = document.createElement('button');
        btn.type = 'button';
        btn.dataset.qrType = type;
        btn.textContent = label;
        btn.style.cssText = 'padding:.85rem;border-radius:14px;border:1px solid rgba(255,255,255,.15);font-weight:800;' +
            (type ? 'background:#fff;color:#000' : 'background:transparent;color:#9ca3af');
        btn.addEventListener('click', () => {
            overlay.remove();
            if (type) onPick(type);
        });
        box.appendChild(btn);
    }
    overlay.appendChild(box);
    document.body.appendChild(overlay);
    overlay.showModal();
}

function printQRCode() {
    chooseQRType(printTableQR);
}

function printTableQR(type) {
    const printWindow = window.open('', '', 'width=800,height=600');
    
    let html = `
        <html>
            <head>
                <title>Print QR</title>
                <style>${qrPrintStyle()}</style>
            </head>
            <body>
                ${qrPrintPage(currentQRScoreUrl, type, `if(++window.loadedCount === ${qrCodesPerPage(type)}) { window.print(); window.close(); }`)}
    `;
    
    if (currentQRTableNumber) {
        html += `
                <div class="page" style="page-break-after: auto;">
                    <div class="label">Mesa</div>
                    <div class="table-text">${currentQRTableNumber}</div>
                </div>
        `;
    }
    
    html += `
            </body>
            <script>window.loadedCount = 0;</script>
        </html>
    `;
    
    printWindow.document.write(html);
    printWindow.document.close();
}

function printAllTableQRs() {
    const btns = document.querySelectorAll('.qr-table-btn');
    if (btns.length === 0) {
        showToast(document.documentElement.lang === 'es' ? 'No hay mesas para imprimir.' : 'No tables found to print.', "error");
        return;
    }
    
    let validUrls = [];
    
    btns.forEach(btn => {
        const tableNumber = btn.dataset.table;
        const tournamentId = btn.dataset.tournamentId;
        const eventId = btn.dataset.eventId;
        
        let scoreUrl;
        if (eventId && eventId !== "" && eventId !== "null" && eventId !== "undefined") {
            scoreUrl = window.location.origin + '/score/e/' + eventId + '/table/' + tableNumber;
        } else if (tournamentId && tournamentId !== "" && tournamentId !== "null" && tournamentId !== "undefined") {
            scoreUrl = window.location.origin + '/score/t/' + tournamentId + '/table/' + tableNumber;
        } else {
            return;
        }
        
        validUrls.push({ tableNumber, scoreUrl });
    });
    
    if (validUrls.length === 0) {
        showToast(document.documentElement.lang === 'es' ? 'No hay enlaces válidos para imprimir.' : 'No valid URLs found to print.', "error");
        return;
    }

    chooseQRType((type) => printTableQRs(validUrls, type));
}

function printTableQRs(validUrls, type) {
    const printWindow = window.open('', '', 'width=800,height=600');
    let html = `
        <html>
            <head>
                <title>Print All Tables QR</title>
                <style>${qrPrintStyle()}</style>
            </head>
            <body>
    `;
    
    validUrls.forEach((item, index) => {
        html += qrPrintPage(item.scoreUrl, type, `if(++window.loadedCount === ${validUrls.length * qrCodesPerPage(type)}) { window.print(); window.close(); }`);
        html += `
                <div class="page" style="${index === validUrls.length - 1 ? 'page-break-after: auto;' : ''}">
                    <div class="label">Mesa</div>
                    <div class="table-text">${item.tableNumber}</div>
                </div>
        `;
    });
    
    html += `
            </body>
            <script>window.loadedCount = 0;</script>
        </html>
    `;
    
    printWindow.document.write(html);
    printWindow.document.close();
}

// ── Toasts & UI Notifications ──────────────────────────────────────────────────
// Open modals sit in the top layer, above any z-index. Re-showing the toast
// container as a popover puts it above them, whether showToast() or an htmx
// out-of-band swap added the toast.
if (document.getElementById('toast-container')) {
    new MutationObserver((records) => {
        const container = records[0].target;
        if (!records.some(r => r.addedNodes.length)) return;
        if (container.matches(':popover-open')) container.hidePopover();
        container.showPopover();
    }).observe(document.getElementById('toast-container'), { childList: true });
}

function showToast(message, type = 'success') {
    const container = document.getElementById('toast-container');
    if (!container) return;

    const toast = document.createElement('div');
    const colorClass = type === 'error' ? 'bg-club-panel border-red-500/30' : 'bg-emerald-700 border-emerald-400';
    toast.className = `cursor-pointer flex items-center gap-3 px-5 py-4 rounded-2xl border ${colorClass} shadow-2xl transition-all duration-500 transform translate-x-full opacity-0 pointer-tournaments-auto max-w-sm`;

    const icon = type === 'error'
        ? `<svg class="w-5 h-5 text-red-400 shrink-0" fill="none" stroke="currentColor" viewBox="0 0 24 24"><path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M12 9v3.75m-9.303 3.376c-.866 1.5.217 3.374 1.948 3.374h14.71c1.73 0 2.813-1.874 1.948-3.374L13.949 3.378c-.866-1.5-3.032-1.5-3.898 0L2.697 16.126zM12 15.75h.007v.008H12v-.008z"></path></svg>`
        : `<svg class="w-5 h-5 text-white shrink-0" fill="none" stroke="currentColor" viewBox="0 0 24 24"><path stroke-linecap="round" stroke-linejoin="round" stroke-width="2" d="M9 12l2 2 4-4m6 2a9 9 0 11-18 0 9 9 0 0118 0z"></path></svg>`;

    toast.innerHTML = `${icon}<span class="text-xs font-bold uppercase tracking-wider whitespace-pre-line ${type === 'error' ? 'text-white/90' : 'text-white'}"></span>`;
    toast.lastElementChild.textContent = message; // may hold player names

    container.appendChild(toast);

    requestAnimationFrame(() => {
        toast.classList.remove('translate-x-full', 'opacity-0');
    });

    const dismiss = () => {
        toast.style.opacity = '0';
        toast.style.transform = 'translateX(100%)';
        setTimeout(() => toast.remove(), 300);
    };
    toast.onclick = dismiss;
    
    // Auto dismiss all toasts, longer for errors
    setTimeout(dismiss, type === 'error' ? 6000 : 4500);
}

// Check for pending success toasts on page load
(function() {
    const pending = sessionStorage.getItem('pending_toast');
    if (pending) {
        showToast(pending, 'success');
        sessionStorage.removeItem('pending_toast');
    }
})();

// htmx drops 4xx responses, which lost the error toasts the server sends with
// them. Let those through, leaving the request's own target untouched.
document.body.addEventListener('htmx:beforeSwap', function(evt) {
    if (evt.detail.xhr.status === 400 && evt.detail.serverResponse.includes('beforeend:#toast-container')) {
        evt.detail.shouldSwap = true;
        evt.detail.swapOverride = 'none';
    }
});
// Sent by the server in the HX-Trigger header (e.g. "table is occupied").
document.body.addEventListener('show-toast', function(evt) {
    showToast(evt.detail.message, evt.detail.type);
});

// Clear pending toast if HTMX returns a response error
document.body.addEventListener('htmx:responseError', function() {
    sessionStorage.removeItem('pending_toast');
});

// ── Global styled confirm (replaces native confirm() for every hx-confirm) ──────
document.body.addEventListener('htmx:confirm', function(evt) {
    const modal = document.getElementById('global-confirm-modal');
    // No hx-confirm, or no modal (htmx then asks with confirm() itself).
    if (!evt.detail.question || !modal) return;

    evt.preventDefault();
    document.getElementById('global-confirm-msg').textContent = evt.detail.question;
    modal.returnValue = '';
    // Assigned, not added: this file runs again after boosted navigation.
    modal.onclose = () => {
        if (modal.returnValue === 'ok') evt.detail.issueRequest(true);
    };
    modal.showModal();
});

// Auto-reload bracket and matches after player move
document.body.addEventListener('htmx:afterOnLoad', function(evt) {
    const path = (evt.detail.pathInfo && evt.detail.pathInfo.requestPath) || 
                 (evt.detail.requestConfig && evt.detail.requestConfig.path) || '';
    if (path.includes('/move-player')) {
        htmx.trigger('#bracket-container', 'reload-bracket');
        htmx.trigger('#custom-matches-list', 'reload-matches');
    }
});

// ── Drag & Drop ── JS reads data-* attributes at drop time → htmx.ajax() POST.
// Server responds with HX-Trigger: reload-bracket → bracket reloads automatically.

function onDragStart(event, playerId) {
    event.dataTransfer.setData('text/plain', playerId);
    event.dataTransfer.effectAllowed = 'move';
    event.currentTarget.classList.add('opacity-40');
}

function onDragEnd(event) {
    event.currentTarget.classList.remove('opacity-40');
}

function onDragOver(event) {
    event.preventDefault();
    event.dataTransfer.dropEffect = 'move';
}

function onDragEnter(event, el) {
    event.preventDefault();
    el.classList.remove('border-white/5');
    el.classList.add('border-red-500/50', 'bg-red-500/5', 'scale-[1.01]');
}

function onDragLeave(event, el) {
    el.classList.add('border-white/5');
    el.classList.remove('border-red-500/50', 'bg-red-500/5', 'scale-[1.01]');
}

function onDrop(event, el) {
    event.preventDefault();
    el.classList.add('border-white/5');
    el.classList.remove('border-red-500/50', 'bg-red-500/5', 'scale-[1.01]');

    const playerId = event.dataTransfer.getData('text/plain');
    if (!playerId) return;

    const eventId = el.dataset.eventId;
    const targetGroupId = el.dataset.groupId || '';

    htmx.ajax('POST', '/admin/events/' + eventId + '/move-player', {
        source: document.body,
        swap: 'none',
        values: { playerId, targetGroupId }
    });
}

function onDragOverRow(event) {
    event.preventDefault();
    event.stopPropagation();
    event.dataTransfer.dropEffect = 'move';
}

function onDragEnterRow(event, el) {
    event.preventDefault();
    event.stopPropagation();
    el.classList.add('border-t-2', 'border-red-500/70', 'bg-red-500/5');
}

function onDragLeaveRow(event, el) {
    event.stopPropagation();
    el.classList.remove('border-t-2', 'border-red-500/70', 'bg-red-500/5');
}

function onDropRow(event, el) {
    event.preventDefault();
    event.stopPropagation();
    el.classList.remove('border-t-2', 'border-red-500/70', 'bg-red-500/5');

    const playerId = event.dataTransfer.getData('text/plain');
    if (!playerId) return;

    const eventId = el.dataset.eventId;
    const targetGroupId = el.dataset.groupId || '';
    const targetIndex   = parseInt(el.dataset.targetIndex ?? '-1', 10);

    htmx.ajax('POST', '/admin/events/' + eventId + '/move-player', {
        source: document.body,
        swap: 'none',
        values: { playerId, targetGroupId, targetIndex }
    });
}

function onDropKnockoutRow(event, el) {
    event.preventDefault();
    event.stopPropagation();
    el.classList.remove('border-t-2', 'border-red-500/70', 'bg-red-500/5');

    const playerId = event.dataTransfer.getData('text/plain');
    if (!playerId) return;

    const eventId = el.dataset.eventId;
    const divId = el.dataset.divId;
    const targetIndex = parseInt(el.dataset.targetIndex ?? '-1', 10);

    const tbody = el.closest('tbody');
    const rows = Array.from(tbody.querySelectorAll('tr[data-player-id]'));
    let playerIds = rows.map(r => r.dataset.playerId);

    const sourceIndex = playerIds.indexOf(playerId);
    if (sourceIndex > -1 && sourceIndex !== targetIndex) {
        playerIds.splice(sourceIndex, 1);
        playerIds.splice(targetIndex, 0, playerId);
    }

    htmx.ajax('POST', '/admin/events/' + eventId + '/save-knockout-seeds', {
        source: document.body,
        swap: 'none',
        values: { divId: divId, playerIds: JSON.stringify(playerIds) }
    });
}

var currentQRTableNumber = '';
var currentQRScoreUrl = '';

function showQRCodeModal(matchId, matchup, tableNumber, tournamentId, eventId) {
    const modal = document.getElementById('qr-modal');
    const matchupEl = document.getElementById('qr-matchup');
    
    currentQRTableNumber = tableNumber || '';
    
    let scoreUrl;
    if (tableNumber && tableNumber !== "" && tableNumber !== "null" && tableNumber !== "undefined") {
        if (eventId && eventId !== "" && eventId !== "null" && eventId !== "undefined") {
            scoreUrl = window.location.origin + '/score/e/' + eventId + '/table/' + tableNumber;
        } else if (tournamentId && tournamentId !== "" && tournamentId !== "null" && tournamentId !== "undefined") {
            scoreUrl = window.location.origin + '/score/t/' + tournamentId + '/table/' + tableNumber;
        } else {
            scoreUrl = window.location.origin + '/score/' + matchId;
        }
    } else {
        scoreUrl = window.location.origin + '/score/' + matchId;
    }
    
    matchupEl.textContent = matchup + (tableNumber ? ' (Table ' + tableNumber + ')' : '');
    currentQRScoreUrl = scoreUrl;
    selectQRMode('live');
    modal.showModal();
}

// mode is 'live' (point by point) or 'manual' (type the sets).
function selectQRMode(mode) {
    const url = mode === 'live' ? currentQRScoreUrl + '/live' : currentQRScoreUrl;
    document.getElementById('qr-image').src = '/qr?size=1000&data=' + encodeURIComponent(url);
    document.getElementById('qr-open-btn').href = url;
    document.getElementById('qr-copy-btn').onclick = function() {
        navigator.clipboard.writeText(url).then(() => {
            showToast(document.documentElement.lang === 'es' ? '📋 ¡Enlace copiado!' : '📋 Link copied to clipboard!', 'success');
        }).catch(err => {
            console.error('Could not copy text: ', err);
        });
    };
    for (const name of ['live', 'manual']) {
        const btn = document.getElementById('qr-mode-' + name);
        const active = name === mode;
        btn.setAttribute('aria-pressed', active);
        btn.classList.toggle('bg-white', active);
        btn.classList.toggle('text-black', active);
        btn.classList.toggle('bg-white/5', !active);
        btn.classList.toggle('text-white', !active);
    }
}

function openScoreModal(url) {
    document.getElementById('score-modal').showModal();
    htmx.ajax('GET', url, { target: '#score-modal-body', swap: 'innerHTML' });
}

document.addEventListener('DOMContentLoaded', () => {
  const initDragToScroll = () => {
    const containers = document.querySelectorAll('.overflow-x-auto');
    containers.forEach(ele => {
      if (ele.dataset.dragInitialized) return;
      ele.dataset.dragInitialized = 'true';
      
      ele.style.cursor = 'grab';
      let pos = { top: 0, left: 0, x: 0, y: 0 };
      
      const mouseDownHandler = function(e) {
        if (e.target.closest('[draggable="true"]') || e.target.closest('button') || e.target.closest('a')) {
          return;
        }
        e.preventDefault(); // Prevent Firefox from starting native drag which gets the page stuck
        ele.style.cursor = 'grabbing';
        ele.style.userSelect = 'none';
        pos = {
          left: ele.scrollLeft,
          top: ele.scrollTop,
          x: e.clientX,
          y: e.clientY,
        };

        document.addEventListener('mousemove', mouseMoveHandler);
        document.addEventListener('mouseup', mouseUpHandler);
      };

      const mouseMoveHandler = function(e) {
        const dx = e.clientX - pos.x;
        const dy = e.clientY - pos.y;
        ele.scrollTop = pos.top - dy;
        ele.scrollLeft = pos.left - dx;
      };

      const mouseUpHandler = function() {
        document.removeEventListener('mousemove', mouseMoveHandler);
        document.removeEventListener('mouseup', mouseUpHandler);
        ele.style.cursor = 'grab';
        ele.style.removeProperty('user-select');
      };

      ele.addEventListener('mousedown', mouseDownHandler);
    });
  };
  
  initDragToScroll();
  document.body.addEventListener('htmx:afterSwap', () => {
      initDragToScroll();
  });
});

// The boards re-render #board-columns after score updates. Keep the page scroll,
// each column's scroll and each match's chosen table across that swap, otherwise
// starting or updating one match jumps around and resets every table dropdown.
(function () {
    const isBoard = e => e.detail.target && e.detail.target.id === 'board-columns';
    const key = f => f.getAttribute('hx-post');
    const tableSelects = root => root.querySelectorAll('form[hx-post] select[name="tableNumber"]');
    let saved = null;
    document.addEventListener('htmx:beforeSwap', e => {
        if (!isBoard(e) || !e.detail.shouldSwap) return; // a 204 swaps nothing
        saved = { y: window.scrollY, cols: [...e.detail.target.querySelectorAll('[data-col]')].map(c => c.scrollTop), tables: {} };
        tableSelects(e.detail.target).forEach(s => { if (s.value) saved.tables[key(s.form)] = s.value; });
    });
    document.addEventListener('htmx:afterSettle', e => {
        if (!isBoard(e) || !saved) return;
        tableSelects(e.detail.target).forEach(s => {
            const v = saved.tables[key(s.form)];
            if (!v || s.value === v) return;
            // Dropdowns hold only their placeholder until used, so add the option back, unless the table was taken meanwhile.
            if (document.querySelector('#board-table-options option[value="' + v + '"]')?.disabled) return;
            s.add(new Option('T' + v, v, true, true));
        });
        e.detail.target.querySelectorAll('[data-col]').forEach((c, i) => { c.scrollTop = saved.cols[i] || 0; });
        window.scrollTo(0, saved.y);
        saved = null;
    });
})();

// ── Board: columns/tables view, shared dropdown options, seating, menus, connection banner ──
(function () {
    const board = () => document.getElementById('board-columns');
    // The server renders the view named by this cookie, so it is the one source of truth.
    const cookieView = () => (document.cookie.match(/(?:^|; )board-view=(columns|tables)/) || [])[1] || 'columns';
    function showView(view) {
        const b = board();
        if (b) b.dataset.view = view;
        document.querySelectorAll('[data-board-view-btn]').forEach(btn =>
            btn.setAttribute('aria-pressed', btn.dataset.boardViewBtn === view));
    }
    function switchView(view) {
        const b = board();
        if (!b || b.dataset.view === view) return;
        document.cookie = 'board-view=' + view + '; path=/; max-age=31536000; SameSite=Lax';
        showView(view);
        const v = document.querySelector('#board-filters [name="v"]');
        if (v) v.value = ''; // never let the server answer "unchanged" to a view change
        const skeleton = document.getElementById('board-skeleton');
        if (skeleton) b.replaceChildren(skeleton.content.cloneNode(true));
        htmx.trigger(document.body, 'board-view-changed');
    }
    const initView = () => showView(cookieView());
    document.addEventListener('DOMContentLoaded', initView);
    document.addEventListener('htmx:load', e => { if (e.target === document.body || e.target.id === 'board-filters') initView(); });
    document.addEventListener('click', e => {
        const btn = e.target.closest('[data-board-view-btn]');
        if (btn) switchView(btn.dataset.boardViewBtn);
        // A "more" menu closes when anything outside it is clicked.
        document.querySelectorAll('details.board-menu[open]').forEach(d => { if (!d.contains(e.target)) d.removeAttribute('open'); });
    });

    // Dropdowns arrive with only their placeholder; the lists live once per response in <template>s
    // and are copied in the first time a dropdown is touched.
    const LISTS = { tables: 'board-table-options', 'free-tables': 'board-table-options', seat: 'board-seat-options' };
    function fill(e) {
        const s = e.target.closest && e.target.closest('select[data-fill]');
        if (!s || s.dataset.filled) return;
        const tpl = document.getElementById(LISTS[s.dataset.fill]);
        if (!tpl) return;
        s.dataset.filled = '1';
        const keep = s.value;
        [...s.options].forEach(o => { if (o.value) o.remove(); });
        let options = [...tpl.content.cloneNode(true).children];
        if (s.dataset.fill === 'free-tables') options = options.filter(o => !o.disabled);
        s.append(...options);
        s.value = keep;
    }
    document.addEventListener('focusin', fill);
    document.addEventListener('mousedown', fill, true);

    // "+N more": tick "show all" in the filter form so the choice survives refreshes.
    window.showAllBoard = function () {
        const all = document.querySelector('#board-filters [name="all"]');
        if (!all || all.checked) return;
        all.checked = true;
        all.dispatchEvent(new Event('change', { bubbles: true }));
    };

    // Seat the picked match on a free table (tables view).
    window.seatMatch = function (btn, table) {
        const url = btn.parentElement.querySelector('.seat-pick').value;
        if (!url) return;
        btn.disabled = true;
        htmx.ajax('POST', url, { values: { tableNumber: table }, swap: 'none' })
            .finally(() => { btn.disabled = false; });
    };

    // A dropped live connection leaves the board stale without a sign, so say so
    // and reload the columns as soon as the connection is back.
    let wasDown = false;
    const banner = on => { const el = document.getElementById('board-offline'); if (el) el.hidden = !on; };
    const down = () => { wasDown = true; banner(true); };
    document.addEventListener('htmx:wsClose', down);
    document.addEventListener('htmx:wsError', down);
    document.addEventListener('htmx:wsOpen', () => {
        banner(false);
        if (wasDown) { wasDown = false; htmx.trigger(document.body, 'score_updated'); }
    });
})();

// ── Board: live refresh, waiting time and a flash on what just changed ──────
(function () {
    const es = document.documentElement.lang === 'es';

    // "Waiting 23 min", turning amber then red the longer someone is left idle.
    function tickWaiting() {
        document.querySelectorAll('.waiting-since').forEach(el => {
            const since = new Date(el.dataset.time);
            if (isNaN(since)) return;
            const mins = Math.max(0, Math.floor((Date.now() - since) / 60000));
            el.textContent = (es ? 'Esperando ' : 'Waiting ') + mins + ' min';
            el.classList.toggle('text-gray-400', mins < 15);
            el.classList.toggle('text-yellow-400', mins >= 15 && mins < 30);
            el.classList.toggle('text-red-400', mins >= 30);
        });
    }
    setInterval(tickWaiting, 30000);
    document.addEventListener('htmx:afterSettle', tickWaiting);
    document.addEventListener('DOMContentLoaded', tickWaiting);

    // Every scored point broadcasts score_updated, so a busy hall would reload the board several
    // times a second on every screen. The first event schedules one reload shortly after, and
    // the events that follow ride along with it. (A fixed window, not a debounce: it never
    // waits longer than REFRESH_MS however many points arrive.)
    const REFRESH_MS = 800;
    let lastLive = 0, refreshTimer = 0;
    document.addEventListener('score_updated', e => {
        lastLive = Date.now();
        // A live point that leaves the sets won unchanged changes nothing a card shows.
        const d = e.detail || {};
        if (d.scoreA !== undefined && !d.matchStatus) {
            const card = document.querySelector('[data-card="' + CSS.escape(d.matchId + '-p') + '"]');
            if (card && card.dataset.sig.startsWith(d.scoreA + '-' + d.scoreB + '|')) return;
        }
        if (refreshTimer || !document.getElementById('board-filters')) return;
        refreshTimer = setTimeout(() => { refreshTimer = 0; htmx.trigger(document.body, 'board-refresh'); }, REFRESH_MS);
    });

    // The server tags each board with a version and answers 204 when the board a screen
    // already shows is still the current one; send back the version of the last full answer.
    document.addEventListener('htmx:afterRequest', e => {
        if (!e.detail.elt || e.detail.elt.id !== 'board-filters' || !e.detail.xhr) return;
        const version = e.detail.xhr.getResponseHeader('X-Board-Version');
        const input = e.detail.elt.querySelector('[name="v"]');
        if (version && input) input.value = version;
    });

    // After a live update, flash the cards that are new or whose data-sig changed.
    const board = () => document.getElementById('board-columns');
    const signatures = root => new Map([...root.querySelectorAll('[data-card]')].map(el => [el.dataset.card, el.dataset.sig]));
    let before = null;
    document.addEventListener('htmx:beforeSwap', e => {
        if (e.detail.target === board() && e.detail.shouldSwap) before = signatures(e.detail.target);
    });
    document.addEventListener('htmx:afterSettle', e => {
        if (e.detail.target !== board() || !before) return;
        const prev = before;
        before = null;
        if (Date.now() - lastLive > 15000 || matchMedia('(prefers-reduced-motion: reduce)').matches) return;
        signatures(e.detail.target).forEach((sig, key) => {
            if (prev.get(key) === sig) return;
            const el = e.detail.target.querySelector('[data-card="' + CSS.escape(key) + '"]');
            if (el) el.animate(
                [{ boxShadow: '0 0 0 3px rgba(250,204,21,.9)' }, { boxShadow: '0 0 0 0 rgba(250,204,21,0)' }],
                { duration: 2000, easing: 'ease-out' });
        });
    });
})();
