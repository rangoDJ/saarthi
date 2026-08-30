// Core: widget-type registry, polling scheduler, dashboard layout
// persistence, and small utilities every widget file relies on via
// window.DashboardCore.
//
// A widget *type* (registered by registerWidgetType) is a template/render
// recipe — "cpu", "traefik", "weather", etc. A user's dashboard is a list
// of *instances* of those types: exactly one for each built-in (id equals
// its type), and zero or more per-user plugin instances they've created
// (each with its own generated id). The same "traefik" type can be
// rendered twice on one dashboard if a user adds two Traefik instances —
// DOM ids are scoped by instance id, never by type, to keep that safe.
(function () {
  'use strict';

  const TYPES = {};

  function registerWidgetType(def) {
    if (!def || !def.type) throw new Error('registerWidgetType: missing type');
    TYPES[def.type] = def;
  }

  function esc(s) {
    return String(s).replace(/[&<>"']/g, (c) => ({
      '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;',
    }[c]));
  }

  const DASH_TOKEN = document.querySelector('meta[name="dashboard-token"]')?.content || '';

  async function apiPost(path, body, method) {
    const res = await fetch(path, {
      method: method || 'POST',
      headers: {
        'Content-Type': 'application/json',
        'X-Requested-With': 'MyDashboard',
        ...(DASH_TOKEN ? { 'X-Dashboard-Token': DASH_TOKEN } : {}),
      },
      body: body !== undefined ? JSON.stringify(body) : undefined,
    });
    if (!res.ok) throw new Error(await res.text());
    return res.json().catch(() => ({}));
  }

  async function fetchJSON(path) {
    const res = await fetch(path);
    if (!res.ok) throw new Error(`GET ${path} -> ${res.status}`);
    return res.json();
  }

  function every(fn, ms) {
    let running = false;
    setInterval(async () => {
      if (running || document.hidden) return;
      running = true;
      try { await fn(); } catch (e) { console.error(e); } finally { running = false; }
    }, ms);
  }

  function setOnline(online) {
    const banner = document.getElementById('conn-banner');
    if (!banner) return;
    banner.classList.toggle('show', !online);
  }

  function fmtBytes(n) {
    if (n == null || Number.isNaN(n)) return '—';
    const units = ['B', 'KB', 'MB', 'GB', 'TB'];
    let i = 0;
    while (n >= 1024 && i < units.length - 1) { n /= 1024; i++; }
    return `${n.toFixed(i === 0 ? 0 : 1)} ${units[i]}`;
  }
  function fmtSpeed(bps) { return bps == null || Number.isNaN(bps) ? '—' : `${fmtBytes(bps)}/s`; }
  function fmtPct(p) { return p == null || Number.isNaN(p) ? '—' : `${p.toFixed(1)}%`; }

  // sparklineSVG renders a tiny inline mini-graph from a flat array of
  // numbers — no Chart.js/canvas needed for a glance-sized trend line.
  function sparklineSVG(points, opts) {
    opts = opts || {};
    const w = opts.width || 120, h = opts.height || 32;
    if (!points || points.length < 2) {
      return `<svg width="${w}" height="${h}" viewBox="0 0 ${w} ${h}"></svg>`;
    }
    const min = Math.min(...points), max = Math.max(...points);
    const range = max - min || 1;
    const stepX = w / (points.length - 1);
    const coords = points.map((p, i) => {
      const x = i * stepX;
      const y = h - ((p - min) / range) * h;
      return `${x.toFixed(1)},${y.toFixed(1)}`;
    });
    const up = points[points.length - 1] >= points[0];
    const color = opts.color || (up ? 'var(--green)' : 'var(--red)');
    return `<svg width="${w}" height="${h}" viewBox="0 0 ${w} ${h}" preserveAspectRatio="none">
      <polyline points="${coords.join(' ')}" fill="none" stroke="${color}" stroke-width="1.5" vector-effect="non-scaling-stroke"/>
    </svg>`;
  }

  // ---- rolling in-memory history, for the sparklines widgets draw beside
  // their live value. Intentionally not persisted: it's a "trend since this
  // tab opened" view, not a historical record — resets on reload just like
  // every other live metric here.
  const HISTORY = {};
  const HISTORY_MAX = 60;
  function pushHistory(key, value) {
    if (value == null || Number.isNaN(value)) return HISTORY[key] || [];
    const arr = HISTORY[key] || (HISTORY[key] = []);
    arr.push(value);
    if (arr.length > HISTORY_MAX) arr.shift();
    return arr;
  }

  // ---- per-widget alert thresholds ------------------------------------
  //
  // Lets a user flag a widget's card when its percentage metric crosses a
  // warning/critical line, with an optional browser notification. Stored
  // per-browser in localStorage (keyed by widget id) rather than synced to
  // the server — this is a personal viewing preference, not dashboard
  // state other viewers of a shared link should see.
  const THRESH_KEY = 'saarthi-thresholds';
  const DEFAULT_THRESHOLDS = { warn: 75, crit: 90 };
  const activeAlerts = new Set(); // "widgetId:warn" / "widgetId:crit" currently firing

  function loadThresholds() {
    try { return JSON.parse(localStorage.getItem(THRESH_KEY) || '{}'); } catch { return {}; }
  }
  function getThreshold(id, defaults) {
    const t = loadThresholds()[id];
    return t && typeof t.warn === 'number' && typeof t.crit === 'number' ? t : (defaults || DEFAULT_THRESHOLDS);
  }
  function setThreshold(id, val) {
    const all = loadThresholds();
    all[id] = val;
    try { localStorage.setItem(THRESH_KEY, JSON.stringify(all)); } catch { /* private browsing, etc. */ }
  }

  function notifyOnce(id, level, title, body) {
    const key = `${id}:${level}`;
    if (activeAlerts.has(key)) return;
    activeAlerts.add(key);
    if (!('Notification' in window)) return;
    if (Notification.permission === 'granted') {
      new Notification(title, { body });
    } else if (Notification.permission === 'default') {
      Notification.requestPermission();
    }
  }

  // evaluateAlert applies/clears the warn/crit CSS classes on cardEl based
  // on pct against the widget's saved thresholds, and fires a one-shot
  // notification on each new crossing (re-armed once the value drops back
  // below that line, so a stuck-high value doesn't notify every poll).
  function evaluateAlert(id, pct, cardEl, label, defaults) {
    if (!cardEl) return;
    const t = getThreshold(id, defaults);
    cardEl.classList.remove('alert-warn', 'alert-crit');
    if (pct == null || Number.isNaN(pct)) {
      activeAlerts.delete(`${id}:warn`);
      activeAlerts.delete(`${id}:crit`);
      return;
    }
    if (pct >= t.crit) {
      cardEl.classList.add('alert-crit');
      notifyOnce(id, 'crit', `${label}: critical`, `${label} is at ${pct.toFixed(1)}% (>= ${t.crit}%)`);
    } else if (pct >= t.warn) {
      cardEl.classList.add('alert-warn');
      activeAlerts.delete(`${id}:crit`);
      notifyOnce(id, 'warn', `${label}: warning`, `${label} is at ${pct.toFixed(1)}% (>= ${t.warn}%)`);
    } else {
      activeAlerts.delete(`${id}:warn`);
      activeAlerts.delete(`${id}:crit`);
    }
  }

  // openThresholdEditor pops a small floating form near anchorEl to edit
  // one widget's warn/crit thresholds, saving via setThreshold on submit.
  function openThresholdEditor(anchorEl, id, defaults) {
    document.querySelectorAll('.threshold-popover').forEach((el) => el.remove());
    const current = getThreshold(id, defaults);
    const pop = document.createElement('div');
    pop.className = 'threshold-popover';
    pop.innerHTML = `
      <div class="settings-field">
        <label>Warning %</label>
        <input type="number" min="0" max="100" id="th-warn" value="${current.warn}">
      </div>
      <div class="settings-field">
        <label>Critical %</label>
        <input type="number" min="0" max="100" id="th-crit" value="${current.crit}">
      </div>
      <button class="save-btn" id="th-save" type="button">Save</button>`;
    document.body.appendChild(pop);

    const rect = anchorEl.getBoundingClientRect();
    pop.style.top = `${window.scrollY + rect.bottom + 6}px`;
    pop.style.left = `${window.scrollX + rect.left}px`;

    const onOutsideClick = (e) => {
      if (pop.contains(e.target) || e.target === anchorEl) return;
      cleanup();
    };
    function cleanup() {
      pop.remove();
      document.removeEventListener('click', onOutsideClick, true);
    }
    setTimeout(() => document.addEventListener('click', onOutsideClick, true), 0);

    pop.querySelector('#th-save').addEventListener('click', () => {
      const warn = Number(pop.querySelector('#th-warn').value);
      const crit = Number(pop.querySelector('#th-crit').value);
      if (!Number.isNaN(warn) && !Number.isNaN(crit)) setThreshold(id, { warn, crit });
      cleanup();
    });
  }

  window.DashboardCore = {
    registerWidgetType, esc, apiPost, fetchJSON, every, fmtBytes, fmtSpeed, fmtPct, sparklineSVG,
    pushHistory, evaluateAlert, openThresholdEditor,
  };

  // ---- bootstrap -----------------------------------------------------

  let grid;
  let plugins = [];   // GET /api/plugins entries: {id, type, name, category, kind, active, reason}
  let layout = [];    // GET /api/dashboard entries: {ref, x, y, w, h}
  const readOnly = document.body.dataset.readonly === 'true';
  const shareToken = readOnly ? location.pathname.split('/').filter(Boolean).pop() : null;
  const publicPluginsURL = shareToken ? `/api/public/${shareToken}/plugins` : null;
  const publicMetricsURL = shareToken ? `/api/public/${shareToken}/metrics` : null;

  function pluginById(id) {
    return plugins.find((p) => p.id === id);
  }

  function refToPlugin(ref) {
    if (ref.startsWith('builtin:')) return pluginById(ref.slice('builtin:'.length));
    if (ref.startsWith('instance:')) return pluginById(ref.slice('instance:'.length));
    return null;
  }

  // Structural changes (add/remove a widget) save immediately: a debounced
  // save can be silently cancelled by navigating to another page (e.g.
  // Settings) before the timer fires, which is exactly how a just-added
  // widget could vanish on the next visit. Debouncing is only appropriate
  // for continuous drag/resize events, where saving on every intermediate
  // frame would be wasteful.
  async function saveLayoutNow() {
    clearTimeout(saveLayoutDebounced._t);
    try {
      await apiPost('/api/dashboard', { layout: layoutFromGrid() });
    } catch (e) { console.error('failed to save layout', e); }
  }

  function saveLayoutDebounced() {
    clearTimeout(saveLayoutDebounced._t);
    saveLayoutDebounced._t = setTimeout(saveLayoutNow, 500);
  }

  function layoutFromGrid() {
    if (!grid) return layout;
    return grid.save(false).map((node) => ({
      ref: node.id, x: node.x, y: node.y, w: node.w, h: node.h,
    }));
  }

  function buildGrid() {
    // GridStack keeps its own internal engine state (node positions, ids)
    // separate from the DOM. Previously this function replaced the DOM
    // (innerHTML = '') and called GridStack.init() again on the same
    // container without destroying the prior instance first — GridStack
    // does not treat that as "reinitialize from scratch": its engine kept
    // believing the OLD set of widgets still existed, so grid.save() (used
    // to build the payload for POST /api/dashboard) kept reporting a
    // removed widget as still present. Destroying the previous instance
    // before rebuilding forces a real re-scan of the new DOM.
    const container = document.getElementById('grid');
    if (grid) {
      grid.destroy(false); // false: we manage the DOM ourselves below
      grid = null;
      // GridStack caches its instance on the container element itself
      // (container.gridstack) and GridStack.init() reuses that cached
      // instance — including its stale internal engine/node list — if the
      // property is still set, even after destroy(). Clearing it forces a
      // genuinely fresh instance that re-scans the DOM we're about to
      // rebuild below, instead of "resurrecting" widgets we just removed.
      container.gridstack = null;
    }
    container.innerHTML = '';

    const items = layout.filter((l) => {
      const p = refToPlugin(l.ref);
      return p && p.active && TYPES[p.type];
    });

    if (items.length === 0) {
      container.innerHTML = '<div class="empty-state">No widgets on this dashboard yet.'
        + (readOnly ? '' : ' Use “Add widget” to get started.') + '</div>';
      return;
    }

    for (const item of items) {
      const p = refToPlugin(item.ref);
      const def = TYPES[p.type];
      const el = document.createElement('div');
      el.className = 'grid-stack-item';
      el.setAttribute('gs-id', item.ref);
      el.setAttribute('gs-x', item.x);
      el.setAttribute('gs-y', item.y);
      el.setAttribute('gs-w', item.w);
      el.setAttribute('gs-h', item.h);

      const content = document.createElement('div');
      content.className = 'grid-stack-item-content';
      content.innerHTML = def.template(p.id, p);
      const removeBtn = content.querySelector('.card-remove');
      if (removeBtn) {
        if (readOnly) removeBtn.remove();
        else removeBtn.dataset.ref = item.ref;
      }
      el.appendChild(content);
      container.appendChild(el);
    }

    grid = GridStack.init({
      column: 12,
      cellHeight: 60,
      margin: 8,
      handle: '.card-header',
      float: true,
      oneColumnSize: 700,
      disableDrag: readOnly,
      disableResize: readOnly,
    }, container);

    if (!readOnly) grid.on('change', saveLayoutDebounced);

    for (const item of items) {
      const p = refToPlugin(item.ref);
      const def = TYPES[p.type];
      const root = document.querySelector(`[gs-id="${cssEscape(item.ref)}"]`);
      if (def.init) def.init(p.id, root);
    }
  }

  function cssEscape(s) { return window.CSS && CSS.escape ? CSS.escape(s) : s.replace(/[^a-zA-Z0-9_-]/g, '\\$&'); }

  // GridStack's oneColumnSize option only picks the initial column count at
  // GridStack.init() time — this build has no built-in window-resize
  // listener that re-checks it afterward (confirmed: no 'resize' listener
  // anywhere in the vendored bundle), so without this the grid would stay
  // frozen at whatever column count it started with, never collapsing to a
  // single column on a narrower window or expanding back on a wider one.
  let resizeDebounce;
  window.addEventListener('resize', () => {
    clearTimeout(resizeDebounce);
    resizeDebounce = setTimeout(() => {
      if (grid) grid.checkDynamicColumn();
    }, 150);
  });

  document.addEventListener('click', (e) => {
    const btn = e.target.closest('.card-remove');
    if (!btn) return;
    const ref = btn.dataset.ref;
    if (!ref) return;
    layout = layout.filter((l) => l.ref !== ref);
    buildGrid();
    saveLayoutNow();
  });

  async function pollMetricsOnce() {
    let data;
    try {
      data = await fetchJSON(readOnly ? publicMetricsURL : '/api/metrics');
      setOnline(true);
    } catch (e) {
      setOnline(false);
      return;
    }
    for (const item of layout) {
      const p = refToPlugin(item.ref);
      if (!p || !p.active) continue;
      const def = TYPES[p.type];
      if (def && def.onMetrics) def.onMetrics(p.id, data[p.id]);
    }
  }

  // Plugin instance detection (Detect()) runs in a background goroutine on
  // the server — creating an instance returns immediately, before it's
  // necessarily known to be active. refreshPlugins() (called right after
  // creation) can therefore still report it inactive, so buildGrid()'s
  // active-only filter would silently drop it from the grid with no further
  // update, since /api/plugins was otherwise only ever fetched once at
  // boot. Repolling it and rebuilding when the active set actually changes
  // both fixes that race and keeps the dashboard honest if a widget's
  // reachability changes later (e.g. Traefik goes down, or comes back up).
  function activeSetKey() {
    return plugins.filter((p) => p.active).map((p) => `${p.kind}:${p.id}`).sort().join(',');
  }

  async function pollPluginsOnce() {
    if (readOnly) return;
    let before;
    try {
      before = activeSetKey();
      await refreshPlugins();
    } catch (e) {
      return;
    }
    if (activeSetKey() !== before) buildGrid();
  }

  function startPolling() {
    every(pollMetricsOnce, 2000);
    pollMetricsOnce();
    every(pollPluginsOnce, 5000);
  }

  async function boot() {
    // Pages that only need window.DashboardCore's utilities (e.g. the
    // Settings page, via credentials-ui.js) include this file without a
    // #grid container — nothing to bootstrap there.
    if (!document.getElementById('grid')) return;
    try {
      if (readOnly) {
        const data = await fetchJSON(publicPluginsURL);
        // Public visibility carries no saved position (it's independent of
        // the owner's private layout) — auto-arrange in a simple 3-column
        // flow, same fallback used for a brand-new private dashboard.
        layout = data.items.map((it, i) => ({
          ref: it.ref, x: (i % 3) * 4, y: Math.floor(i / 3) * 4, w: 4, h: 4,
        }));
        plugins = data.items.map((it) => ({ ...it.info, active: true, kind: it.ref.startsWith('builtin:') ? 'builtin' : 'instance' }));
      } else {
        const [pluginsRes, layoutRes] = await Promise.all([
          fetchJSON('/api/plugins'),
          fetchJSON('/api/dashboard'),
        ]);
        plugins = pluginsRes.plugins || [];
        layout = layoutRes.layout || [];
        if (layout.length === 0) {
          // First run: default to showing every currently active widget.
          layout = plugins.filter((p) => p.active).map((p, i) => ({
            ref: `${p.kind}:${p.id}`, x: (i % 3) * 4, y: Math.floor(i / 3) * 4, w: 4, h: 4,
          }));
        }
      }
      setOnline(true);
    } catch (e) {
      console.error('failed to load dashboard', e);
      setOnline(false);
      return;
    }
    buildGrid();
    startPolling();
  }

  async function refreshPlugins() {
    if (readOnly) return;
    const res = await fetchJSON('/api/plugins');
    plugins = res.plugins || [];
  }

  window.DashboardApp = {
    reload: boot, getPlugins: () => plugins, getLayout: () => layout,
    addToLayout, refreshPlugins, buildGrid, saveLayoutDebounced, saveLayoutNow,
  };

  function addToLayout(ref) {
    if (layout.some((l) => l.ref === ref)) return;
    const maxY = layout.reduce((m, l) => Math.max(m, l.y + l.h), 0);
    layout.push({ ref, x: 0, y: maxY, w: 4, h: 4 });
    buildGrid();
    saveLayoutNow();
  }

  document.addEventListener('DOMContentLoaded', boot);
})();
