(function () {
  const { registerWidgetType, esc } = window.DashboardCore;

  registerWidgetType({
    type: 'nextcloud',
    template: (id, p) => `
      <div class="card" style="--widget-accent: var(--blue)">
        <div class="card-header">
          <div class="card-icon">&#9729;</div>
          <div>
            <div class="card-title">${esc(p?.name || 'Nextcloud')}</div>
            <div class="card-sub">Server stats</div>
          </div>
          <button class="card-remove" title="Remove">&times;</button>
        </div>
        <div class="stat-row">
          <span class="pill">Users</span>
          <span class="stat-val" id="nc-users-${id}">&mdash;</span>
        </div>
        <div class="stat-row">
          <span class="pill">Files</span>
          <span class="stat-val" id="nc-files-${id}">&mdash;</span>
        </div>
        <div class="stat-row">
          <span class="pill">Active (5m / 24h)</span>
          <span class="stat-val" id="nc-active-${id}">&mdash;</span>
        </div>
        <div class="section-label">Memory</div>
        <div class="bar-wrap"><div class="bar-fill" id="nc-membar-${id}" style="width:0%"></div></div>
        <div class="card-sub" id="nc-sub-${id}">&mdash;</div>
      </div>`,
    onMetrics: (id, s) => {
      if (!s) return;
      document.getElementById(`nc-users-${id}`).textContent = s.users ?? '—';
      document.getElementById(`nc-files-${id}`).textContent = s.files ?? '—';
      document.getElementById(`nc-active-${id}`).textContent =
        `${s.active_last_5min ?? '—'} / ${s.active_last_24h ?? '—'}`;
      document.getElementById(`nc-membar-${id}`).style.width = `${Math.min(100, s.mem_used_pct || 0)}%`;
      document.getElementById(`nc-sub-${id}`).textContent =
        `${s.free_space_gb != null ? s.free_space_gb.toFixed(0) + ' GB free' : '—'} · load ${s.cpu_load_1?.toFixed(2) ?? '—'}`;
    },
  });
})();
