(function () {
  const { registerWidgetType, esc } = window.DashboardCore;

  registerWidgetType({
    type: 'traefik',
    template: (id, p) => `
      <div class="card" style="--widget-accent: var(--cyan)">
        <div class="card-header">
          <div class="card-icon">&#8646;</div>
          <div>
            <div class="card-title">${esc(p?.name || 'Traefik')}</div>
            <div class="card-sub" id="traefik-sub-${id}">Reverse proxy</div>
          </div>
          <button class="card-remove" title="Remove">&times;</button>
        </div>
        <div class="stat-row">
          <span class="pill">Routers</span>
          <span class="stat-val" id="traefik-routers-${id}">&mdash;</span>
        </div>
        <div class="stat-row">
          <span class="pill">Services</span>
          <span class="stat-val" id="traefik-services-${id}">&mdash;</span>
        </div>
        <div class="stat-row">
          <span class="pill">Requests</span>
          <span class="stat-val" id="traefik-requests-${id}">&mdash;</span>
        </div>
        <div class="section-label">By status code</div>
        <div id="traefik-codes-${id}" class="mono" style="font-size:12px;color:var(--muted2)">&mdash;</div>
      </div>`,
    onMetrics: (id, s) => {
      if (!s) return;
      document.getElementById(`traefik-routers-${id}`).textContent = s.routers ?? '—';
      document.getElementById(`traefik-services-${id}`).textContent = s.services ?? '—';
      document.getElementById(`traefik-requests-${id}`).textContent =
        s.requests_total != null ? Math.round(s.requests_total) : '—';
      const codes = s.requests_by_code || {};
      const keys = Object.keys(codes);
      document.getElementById(`traefik-codes-${id}`).innerHTML = keys.length
        ? keys.sort().map((k) => `${esc(k)}: ${Math.round(codes[k])}`).join(' &middot; ')
        : '—';
      document.getElementById(`traefik-sub-${id}`).textContent = s.error ? s.error : 'Reverse proxy';
    },
  });
})();
