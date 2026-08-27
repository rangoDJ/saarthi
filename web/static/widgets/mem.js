(function () {
  const { registerWidgetType, fmtPct } = window.DashboardCore;

  registerWidgetType({
    type: 'mem',
    template: (id) => `
      <div class="card" style="--widget-accent: var(--purple)">
        <div class="card-header">
          <div class="card-icon">&#9635;</div>
          <div>
            <div class="card-title">Memory</div>
            <div class="card-sub" id="mem-sub-${id}">&mdash;</div>
          </div>
          <button class="card-remove" title="Remove">&times;</button>
        </div>
        <div class="stat-row">
          <span class="stat-val" id="mem-pct-${id}">&mdash;</span>
        </div>
        <div class="bar-wrap"><div class="bar-fill" id="mem-bar-${id}" style="width:0%"></div></div>
        <div class="section-label">Swap</div>
        <div class="bar-wrap"><div class="bar-fill" id="swap-bar-${id}" style="width:0%"></div></div>
      </div>`,
    onMetrics: (id, s) => {
      if (!s) return;
      document.getElementById(`mem-pct-${id}`).textContent = fmtPct(s.pct);
      document.getElementById(`mem-bar-${id}`).style.width = `${Math.min(100, s.pct || 0)}%`;
      document.getElementById(`swap-bar-${id}`).style.width = `${Math.min(100, s.swap_pct || 0)}%`;
      document.getElementById(`mem-sub-${id}`).textContent =
        `${s.used_gb?.toFixed(1) ?? '—'} / ${s.total_gb?.toFixed(1) ?? '—'} GB`;
    },
  });
})();
