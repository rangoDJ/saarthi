(function () {
  const { registerWidgetType, esc } = window.DashboardCore;

  registerWidgetType({
    type: 'immich',
    template: (id, p) => `
      <div class="card" style="--widget-accent: var(--pink)">
        <div class="card-header">
          <div class="card-icon">&#128247;</div>
          <div>
            <div class="card-title">${esc(p?.name || 'Immich')}</div>
            <div class="card-sub">Photo library</div>
          </div>
          <button class="card-remove" title="Remove">&times;</button>
        </div>
        <div class="stat-row">
          <span class="pill">Photos</span>
          <span class="stat-val" id="immich-photos-${id}">&mdash;</span>
        </div>
        <div class="stat-row">
          <span class="pill">Videos</span>
          <span class="stat-val" id="immich-videos-${id}">&mdash;</span>
        </div>
        <div class="stat-row">
          <span class="pill">Library size</span>
          <span class="stat-val" id="immich-usage-${id}">&mdash;</span>
        </div>
        <div class="section-label">Disk</div>
        <div class="bar-wrap"><div class="bar-fill" id="immich-diskbar-${id}" style="width:0%"></div></div>
        <div class="card-sub" id="immich-disksub-${id}">&mdash;</div>
      </div>`,
    onMetrics: (id, s) => {
      if (!s) return;
      document.getElementById(`immich-photos-${id}`).textContent = s.photos ?? '—';
      document.getElementById(`immich-videos-${id}`).textContent = s.videos ?? '—';
      document.getElementById(`immich-usage-${id}`).textContent =
        s.usage_gb != null ? `${s.usage_gb.toFixed(1)} GB` : '—';
      document.getElementById(`immich-diskbar-${id}`).style.width = `${Math.min(100, s.disk_used_pct || 0)}%`;
      document.getElementById(`immich-disksub-${id}`).textContent =
        s.disk_used_gb != null ? `${s.disk_used_gb.toFixed(0)} / ${s.disk_total_gb.toFixed(0)} GB` : '—';
    },
  });
})();
