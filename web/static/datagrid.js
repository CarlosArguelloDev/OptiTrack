(function () {
  const states = new WeakMap();

  function getCellValue(tr, colIdx) {
    const td = tr.children[colIdx];
    if (!td) return '';
    if (td.dataset.groupVal !== undefined) return td.dataset.groupVal.trim();
    return (td.innerText || td.textContent || '').replace(/\s+/g, ' ').trim();
  }

  function getSortValue(tr, colIdx) {
    const td = tr.children[colIdx];
    if (!td) return '';
    if (td.dataset.sortVal !== undefined) {
      const n = parseFloat(td.dataset.sortVal);
      if (!Number.isNaN(n)) return n;
    }
    const txt = (td.innerText || td.textContent || '').replace(/\s+/g, ' ').trim();
    const num = parseFloat(txt.replace(/[%$,]/g, ''));
    if (!Number.isNaN(num) && /^[-+]?[\d,.]+%?$/.test(txt)) return num;
    return txt.toLowerCase();
  }

  function initGrid(root) {
    if (!root) return;

    const table = root.querySelector('table');
    if (!table) return;
    if (root.dataset.dgInit === '1' && table.dataset.dgTableInit === '1') return;

    const tbody = table.querySelector('tbody');
    if (!tbody) return;

    root.dataset.dgInit = '1';
    table.dataset.dgTableInit = '1';

    const dataRows = Array.from(tbody.querySelectorAll('tr[data-row]'));
    const headers = Array.from(table.querySelectorAll('thead th'));

    const state = {
      page: 1,
      pageSize: 25,
      sortCol: -1,
      sortDir: 'asc',
      groupCol: -1,
      hiddenCols: new Set(),
      collapsedGroups: new Set(),
      dataRows,
    };
    states.set(root, state);

    // Inject ⋮ menu button in headers with data-col
    headers.forEach((th, idx) => {
      if (!th.hasAttribute('data-col') || th.querySelector('.dg-col-btn')) return;
      th.classList.add('dg-th');
      const labelText = th.getAttribute('data-col');
      const wrap = document.createElement('div');
      wrap.className = 'flex items-center justify-between gap-1.5 w-full';

      const lbl = document.createElement('span');
      lbl.className = 'inline-flex items-center gap-1 truncate';
      lbl.innerHTML = th.innerHTML;

      const btn = document.createElement('button');
      btn.type = 'button';
      btn.className = 'dg-col-btn rounded p-0.5 text-slate-400 hover:bg-slate-200/70 hover:text-slate-700 cursor-pointer shrink-0';
      btn.setAttribute('aria-label', 'Opciones de columna ' + labelText);
      btn.innerHTML = '⋮';
      btn.addEventListener('click', (e) => {
        e.stopPropagation();
        openColMenu(root, th, idx, btn);
      });

      wrap.appendChild(lbl);
      wrap.appendChild(btn);
      th.innerHTML = '';
      th.appendChild(wrap);
    });

    // Select all checkbox
    const selectAll = root.querySelector('.dg-select-all');
    if (selectAll) {
      selectAll.addEventListener('change', () => {
        const checked = selectAll.checked;
        state.dataRows.forEach((tr) => {
          if (tr.style.display === 'none') return;
          const cb = tr.querySelector('.dg-row-cb');
          if (cb) {
            cb.checked = checked;
            tr.classList.toggle('dg-row-selected', checked);
          }
        });
      });
    }

    // Row checkboxes
    state.dataRows.forEach((tr) => {
      const cb = tr.querySelector('.dg-row-cb');
      if (cb) {
        cb.addEventListener('change', () => {
          tr.classList.toggle('dg-row-selected', cb.checked);
        });
      }
    });

    // Pagination controls
    const sizeSel = root.querySelector('.dg-page-size');
    const prevBtn = root.querySelector('.dg-prev');
    const nextBtn = root.querySelector('.dg-next');
    if (sizeSel) {
      sizeSel.addEventListener('change', () => {
        state.pageSize = sizeSel.value === 'all' ? 999999 : parseInt(sizeSel.value, 10) || 25;
        state.page = 1;
        renderGrid(root);
      });
    }
    if (prevBtn) {
      prevBtn.addEventListener('click', () => {
        if (state.page > 1) {
          state.page--;
          renderGrid(root);
        }
      });
    }
    if (nextBtn) {
      nextBtn.addEventListener('click', () => {
        const totalPages = Math.max(1, Math.ceil(state.dataRows.length / state.pageSize));
        if (state.page < totalPages) {
          state.page++;
          renderGrid(root);
        }
      });
    }

    // Export CSV button
    const exportBtn = root.querySelector('.dg-export');
    if (exportBtn && exportBtn.dataset.dgToolbarBound !== '1') {
      exportBtn.dataset.dgToolbarBound = '1';
      exportBtn.addEventListener('click', () => exportCSV(root));
    }

    // Reset columns / grouping chip
    const clearGroupBtn = root.querySelector('.dg-clear-group');
    if (clearGroupBtn && clearGroupBtn.dataset.dgToolbarBound !== '1') {
      clearGroupBtn.dataset.dgToolbarBound = '1';
      clearGroupBtn.addEventListener('click', () => {
        const s = states.get(root);
        if (!s) return;
        s.groupCol = -1;
        s.collapsedGroups.clear();
        renderGrid(root);
      });
    }
    const resetColsBtn = root.querySelector('.dg-reset-cols');
    if (resetColsBtn && resetColsBtn.dataset.dgToolbarBound !== '1') {
      resetColsBtn.dataset.dgToolbarBound = '1';
      resetColsBtn.addEventListener('click', () => {
        const s = states.get(root);
        if (!s) return;
        s.hiddenCols.clear();
        renderGrid(root);
      });
    }

    renderGrid(root);
  }

  function renderGrid(root) {
    const state = states.get(root);
    if (!state) return;
    const table = root.querySelector('table');
    const tbody = table.querySelector('tbody');
    const headers = Array.from(table.querySelectorAll('thead th'));

    // Remove generated group rows
    tbody.querySelectorAll('tr.dg-group-row').forEach((r) => r.remove());

    // Apply hidden columns
    headers.forEach((th, idx) => {
      const hidden = state.hiddenCols.has(idx);
      th.style.display = hidden ? 'none' : '';
    });

    // Sort rows if needed
    let rows = [...state.dataRows];
    if (state.sortCol >= 0) {
      rows.sort((a, b) => {
        const va = getSortValue(a, state.sortCol);
        const vb = getSortValue(b, state.sortCol);
        if (va < vb) return state.sortDir === 'asc' ? -1 : 1;
        if (va > vb) return state.sortDir === 'asc' ? 1 : -1;
        return 0;
      });
      rows.forEach((r) => tbody.appendChild(r));
    }

    // Group badge
    const groupBar = root.querySelector('.dg-group-bar');
    const groupNameEl = root.querySelector('.dg-group-name');
    if (groupBar && groupNameEl) {
      if (state.groupCol >= 0 && headers[state.groupCol]) {
        groupNameEl.textContent = headers[state.groupCol].getAttribute('data-col') || 'Columna';
        groupBar.classList.remove('hidden');
      } else {
        groupBar.classList.add('hidden');
      }
    }

    // Hidden cols chip
    const resetColsBtn = root.querySelector('.dg-reset-cols');
    if (resetColsBtn) {
      resetColsBtn.classList.toggle('hidden', state.hiddenCols.size === 0);
    }

    // Pagination or Grouping
    const total = rows.length;
    const totalPages = Math.max(1, Math.ceil(total / state.pageSize));
    if (state.page > totalPages) state.page = totalPages;
    const startIdx = (state.page - 1) * state.pageSize;
    const endIdx = Math.min(total, startIdx + state.pageSize);

    if (state.groupCol >= 0 && total > 0) {
      // Group all rows by groupCol value
      const groups = new Map();
      rows.forEach((tr) => {
        const key = getCellValue(tr, state.groupCol) || 'Sin valor';
        if (!groups.has(key)) groups.set(key, []);
        groups.get(key).push(tr);
      });

      const visibleColCount = Math.max(1, headers.length - state.hiddenCols.size);
      const frag = document.createDocumentFragment();
      groups.forEach((gRows, key) => {
        const collapsed = state.collapsedGroups.has(key);
        const gTr = document.createElement('tr');
        gTr.className = 'dg-group-row bg-slate-50/90 hover:bg-slate-100/80 cursor-pointer border-b border-slate-200';
        const td = document.createElement('td');
        td.colSpan = visibleColCount;
        td.className = 'px-4 py-2 text-xs font-semibold text-slate-800';
        td.innerHTML = `<span class="inline-flex items-center gap-2"><span class="text-slate-500 text-[10px]">${collapsed ? '▸' : '▾'}</span><span>${escapeHTML(key)}</span><span class="text-slate-400 font-normal">(${gRows.length})</span></span>`;
        gTr.appendChild(td);
        gTr.addEventListener('click', () => {
          if (state.collapsedGroups.has(key)) state.collapsedGroups.delete(key);
          else state.collapsedGroups.add(key);
          renderGrid(root);
        });
        frag.appendChild(gTr);

        gRows.forEach((tr) => {
          tr.style.display = collapsed ? 'none' : '';
          applyHiddenCells(tr, state.hiddenCols);
          frag.appendChild(tr);
        });
      });
      tbody.appendChild(frag);
    } else {
      rows.forEach((tr, i) => {
        const show = i >= startIdx && i < endIdx;
        tr.style.display = show ? '' : 'none';
        applyHiddenCells(tr, state.hiddenCols);
      });
    }

    // Update pagination text
    const rangeEl = root.querySelector('.dg-range');
    if (rangeEl) {
      rangeEl.textContent = total === 0 ? '0 de 0' : `${startIdx + 1}–${endIdx} de ${total}`;
    }
    const prevBtn = root.querySelector('.dg-prev');
    const nextBtn = root.querySelector('.dg-next');
    if (prevBtn) prevBtn.disabled = state.page <= 1 || state.groupCol >= 0;
    if (nextBtn) nextBtn.disabled = state.page >= totalPages || state.groupCol >= 0;

    // Pinned column sticky offsets
    applyPinnedOffsets(table);
  }

  function applyHiddenCells(tr, hiddenCols) {
    Array.from(tr.children).forEach((td, idx) => {
      td.style.display = hiddenCols.has(idx) ? 'none' : '';
    });
  }

  function applyPinnedOffsets(table) {
    const isDesktop = window.innerWidth >= 768;
    const headers = Array.from(table.querySelectorAll('thead th'));
    const rows = Array.from(table.querySelectorAll('tbody tr[data-row]'));
    let left = 0;
    let lastPinIdx = -1;
    headers.forEach((th, idx) => {
      const isDesktopOnly = th.classList.contains('dg-pin-desktop');
      const shouldPin = (th.classList.contains('dg-pin') && !isDesktopOnly) || (isDesktop && isDesktopOnly);
      if (th.style.display === 'none' || !shouldPin) {
        if (isDesktopOnly) th.classList.remove('dg-pin');
        th.style.left = '';
        rows.forEach((tr) => {
          const td = tr.children[idx];
          if (td) {
            td.classList.remove('dg-pin');
            td.style.left = '';
          }
        });
        return;
      }
      th.classList.add('dg-pin');
      th.style.left = left + 'px';
      rows.forEach((tr) => {
        const td = tr.children[idx];
        if (td) {
          td.classList.add('dg-pin');
          td.style.left = left + 'px';
        }
      });
      left += th.offsetWidth || 0;
      lastPinIdx = idx;
    });
    headers.forEach((th, idx) => th.classList.toggle('dg-pin-last', idx === lastPinIdx));
    rows.forEach((tr) => {
      Array.from(tr.children).forEach((td, idx) => td.classList.toggle('dg-pin-last', idx === lastPinIdx));
    });
  }

  function closeAllMenus() {
    document.querySelectorAll('.dg-floating-menu').forEach((m) => m.remove());
  }

  function openColMenu(root, th, colIdx, anchorBtn) {
    closeAllMenus();
    const state = states.get(root);
    const menu = document.createElement('div');
    menu.className = 'dg-floating-menu fixed z-50 w-48 rounded-xl border border-slate-200 bg-white py-1.5 shadow-xl text-xs text-slate-700';

    const items = [
      { label: '↑ Ordenar ascendente', action: () => { state.sortCol = colIdx; state.sortDir = 'asc'; renderGrid(root); } },
      { label: '↓ Ordenar descendente', action: () => { state.sortCol = colIdx; state.sortDir = 'desc'; renderGrid(root); } },
      { divider: true },
      { label: state.groupCol === colIdx ? '✕ Quitar agrupación' : '⊞ Agrupar por columna', action: () => { state.groupCol = state.groupCol === colIdx ? -1 : colIdx; state.collapsedGroups.clear(); renderGrid(root); } },
      { label: '⊘ Ocultar columna', action: () => { state.hiddenCols.add(colIdx); renderGrid(root); } },
    ];
    if (state.hiddenCols.size > 0) {
      items.push({ label: '↺ Mostrar todas', action: () => { state.hiddenCols.clear(); renderGrid(root); } });
    }

    items.forEach((it) => {
      if (it.divider) {
        const hr = document.createElement('div');
        hr.className = 'my-1 border-t border-slate-100';
        menu.appendChild(hr);
        return;
      }
      const b = document.createElement('button');
      b.type = 'button';
      b.className = 'w-full text-left px-3 py-1.5 hover:bg-slate-50 hover:text-slate-900 font-medium cursor-pointer flex items-center gap-2';
      b.textContent = it.label;
      b.addEventListener('click', (e) => {
        e.stopPropagation();
        closeAllMenus();
        it.action();
      });
      menu.appendChild(b);
    });

    document.body.appendChild(menu);
    const rect = anchorBtn.getBoundingClientRect();
    const top = Math.min(window.innerHeight - menu.offsetHeight - 8, rect.bottom + 4);
    const left = Math.min(window.innerWidth - menu.offsetWidth - 8, Math.max(8, rect.right - menu.offsetWidth));
    menu.style.top = top + 'px';
    menu.style.left = left + 'px';
  }

  function exportCSV(root) {
    const state = states.get(root);
    if (!state) return;
    const table = root.querySelector('table');
    const headers = Array.from(table.querySelectorAll('thead th'));
    const cols = [];
    headers.forEach((th, idx) => {
      if (!state.hiddenCols.has(idx) && th.hasAttribute('data-col')) {
        cols.push({ idx, name: th.getAttribute('data-col') });
      }
    });
    const lines = [cols.map((c) => csvEsc(c.name)).join(',')];
    state.dataRows.forEach((tr) => {
      if (tr.style.display === 'none') return;
      lines.push(cols.map((c) => csvEsc(getCellValue(tr, c.idx))).join(','));
    });
    const blob = new Blob(['\uFEFF' + lines.join('\r\n')], { type: 'text/csv;charset=utf-8;' });
    const url = URL.createObjectURL(blob);
    const a = document.createElement('a');
    a.href = url;
    a.download = (root.getAttribute('data-dg') || 'optitrack') + '.csv';
    document.body.appendChild(a);
    a.click();
    a.remove();
    URL.revokeObjectURL(url);
  }

  function csvEsc(s) {
    const v = String(s || '').replace(/"/g, '""');
    return `"${v}"`;
  }

  function escapeHTML(s) {
    return String(s).replace(/[&<>"']/g, (c) => ({ '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c]));
  }

  window.toggleDGPopover = function (id) {
    const target = document.getElementById(id);
    if (!target) return;
    document.querySelectorAll('.dg-popover').forEach((el) => {
      if (el.id !== id) el.classList.add('hidden');
    });
    target.classList.toggle('hidden');
  };

  window.sortDGFromToolbar = function (gridSelector, colIdx, dir) {
    const root = document.querySelector(gridSelector);
    if (!root) return;
    const state = states.get(root);
    if (!state) return;
    state.sortCol = colIdx;
    state.sortDir = dir || 'asc';
    renderGrid(root);
    document.querySelectorAll('.dg-popover').forEach((el) => el.classList.add('hidden'));
  };

  function parseLocalTimestamp(ts) {
    if (!ts) return null;
    const m = ts.trim().match(/^(\d{4})-(\d{2})-(\d{2})[T ](\d{2}):(\d{2})(?::(\d{2}))?/);
    if (!m) return null;
    return new Date(Number(m[1]), Number(m[2]) - 1, Number(m[3]), Number(m[4]), Number(m[5]), Number(m[6] || 0));
  }

  function updateParoTimers() {
    const timers = document.querySelectorAll('.paro-live-timer[data-start]');
    if (!timers.length) return;
    const now = Date.now();
    timers.forEach((el) => {
      const dt = parseLocalTimestamp(el.dataset.start);
      if (!dt) return;
      const sec = Math.max(0, Math.floor((now - dt.getTime()) / 1000));
      const h = Math.floor(sec / 3600);
      const m = Math.floor((sec % 3600) / 60);
      const s = sec % 60;
      const pad = (n) => String(n).padStart(2, '0');
      el.textContent = h > 0 ? `${h}:${pad(m)}:${pad(s)}` : `${pad(m)}:${pad(s)}`;
    });
  }

  function initAll() {
    document.querySelectorAll('[data-dg]').forEach(initGrid);
    updateParoTimers();
  }

  document.addEventListener('click', (e) => {
    if (!e.target.closest('.dg-floating-menu') && !e.target.closest('.dg-col-btn')) {
      closeAllMenus();
    }
    if (!e.target.closest('.dg-pop-wrap')) {
      document.querySelectorAll('.dg-popover').forEach((el) => el.classList.add('hidden'));
    }
  });

  document.addEventListener('DOMContentLoaded', initAll);
  document.addEventListener('htmx:afterSwap', initAll);
  document.addEventListener('htmx:afterSettle', updateParoTimers);
  if (window._paroTimerInterval) clearInterval(window._paroTimerInterval);
  window._paroTimerInterval = setInterval(updateParoTimers, 1000);
  window.addEventListener('resize', () => {
    document.querySelectorAll('[data-dg] table').forEach(applyPinnedOffsets);
  });
})();
