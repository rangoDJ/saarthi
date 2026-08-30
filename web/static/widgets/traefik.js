(function () {
  const { registerWidgetType, esc, pushHistory, sparklineSVG, evaluateAlert, openThresholdEditor } = window.DashboardCore;

  // lastTotals tracks each widget instance's previous requests_total so
  // onMetrics can derive a requests/sec rate client-side — the API only
  // ever reports Traefik's raw cumulative Prometheus counter.
  const lastTotals = {};
  // A healthy proxy typically runs well under 1% errors, so the generic
  // 75/90 CPU-style defaults would never fire here — default this alert
  // much lower; still fully user-adjustable via the alert-cfg button.
  const ERROR_RATE_DEFAULTS = { warn: 5, crit: 20 };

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
          <button class="alert-cfg" id="traefik-alert-cfg-${id}" title="Set error-rate alert thresholds">&#9888;</button>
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
          <span class="pill">Backend servers</span>
          <span class="stat-val" id="traefik-servers-${id}">&mdash;</span>
        </div>
        <div class="stat-row">
          <span class="pill">Requests/s</span>
          <span class="stat-val" id="traefik-rps-${id}">&mdash;</span>
        </div>
        <div class="chart-wrap" id="traefik-rps-spark-${id}"></div>
        <div class="stat-row">
          <span class="pill">Error rate</span>
          <span class="stat-val" id="traefik-errrate-${id}">&mdash;</span>
        </div>
        <div class="stat-row">
          <span class="pill">Latency p50/p95/p99</span>
          <span class="stat-val" id="traefik-latency-${id}" style="font-size:13px">&mdash;</span>
        </div>
        <div class="section-label">By status code</div>
        <div id="traefik-codes-${id}" class="mono" style="font-size:12px;color:var(--muted2)">&mdash;</div>
        <div class="section-label">By entrypoint</div>
        <div id="traefik-entrypoints-${id}" class="mono" style="font-size:12px;color:var(--muted2)">&mdash;</div>
        <div class="section-label" id="traefik-mw-label-${id}" style="display:none">Middlewares</div>
        <div id="traefik-mw-${id}" class="mono" style="font-size:12px;color:var(--muted2)"></div>
      </div>`,
    init: (id, root) => {
      root.querySelector(`#traefik-alert-cfg-${id}`)?.addEventListener('click', (e) => openThresholdEditor(e.currentTarget, `${id}:errors`, ERROR_RATE_DEFAULTS));
    },
    onMetrics: (id, s) => {
      if (!s) return;
      document.getElementById(`traefik-routers-${id}`).textContent = s.routers ?? '—';
      document.getElementById(`traefik-services-${id}`).textContent = s.services ?? '—';

      const up = s.services_up ?? 0, down = s.services_down ?? 0;
      const serversEl = document.getElementById(`traefik-servers-${id}`);
      serversEl.textContent = (up + down) > 0 ? `${up} up${down ? ` / ${down} down` : ''}` : '—';
      serversEl.style.color = down > 0 ? 'var(--red)' : '';

      const total = s.requests_total ?? null;
      let rps = null;
      const prev = lastTotals[id];
      if (total != null && prev != null && total >= prev.total) {
        const dtSec = Math.max(1, (Date.now() - prev.at) / 1000);
        rps = (total - prev.total) / dtSec;
      }
      if (total != null) lastTotals[id] = { total, at: Date.now() };
      document.getElementById(`traefik-rps-${id}`).textContent = rps != null ? rps.toFixed(2) : '—';
      const rpsHistory = pushHistory(`traefik-rps:${id}`, rps);
      const rpsSpark = document.getElementById(`traefik-rps-spark-${id}`);
      if (rpsSpark) rpsSpark.innerHTML = sparklineSVG(rpsHistory);

      const errRate = s.error_rate_pct ?? null;
      document.getElementById(`traefik-errrate-${id}`).textContent = errRate != null ? `${errRate.toFixed(1)}%` : '—';
      evaluateAlert(`${id}:errors`, errRate, rpsSpark?.closest('.card'), 'Traefik error rate', ERROR_RATE_DEFAULTS);

      const p = (v) => (v != null ? `${Math.round(v)}ms` : '—');
      document.getElementById(`traefik-latency-${id}`).textContent =
        `${p(s.latency_p50_ms)} / ${p(s.latency_p95_ms)} / ${p(s.latency_p99_ms)}`;

      const codes = s.requests_by_code || {};
      const codeKeys = Object.keys(codes);
      document.getElementById(`traefik-codes-${id}`).innerHTML = codeKeys.length
        ? codeKeys.sort().map((k) => `${esc(k)}: ${Math.round(codes[k])}`).join(' &middot; ')
        : '—';

      const entrypoints = s.requests_by_entrypoint || {};
      const epKeys = Object.keys(entrypoints);
      document.getElementById(`traefik-entrypoints-${id}`).innerHTML = epKeys.length
        ? epKeys.sort().map((k) => `${esc(k)}: ${Math.round(entrypoints[k])}`).join(' &middot; ')
        : '—';

      const mws = s.middlewares || [];
      const mwLabel = document.getElementById(`traefik-mw-label-${id}`);
      if (mwLabel) mwLabel.style.display = mws.length ? '' : 'none';
      document.getElementById(`traefik-mw-${id}`).textContent = mws.length
        ? mws.map((m) => `${m.name} (${m.type})`).join(', ')
        : '';

      document.getElementById(`traefik-sub-${id}`).textContent = s.error ? s.error : 'Reverse proxy';
    },
  });
})();
