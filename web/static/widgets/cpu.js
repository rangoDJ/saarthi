(function () {
  const { registerWidgetType, fmtPct } = window.DashboardCore;

  registerWidgetType({
    type: 'cpu',
    template: (id) => `
      <div class="card" style="--widget-accent: var(--blue)">
        <div class="card-header">
          <div class="card-icon">&#9636;</div>
          <div>
            <div class="card-title">CPU</div>
            <div class="card-sub">Utilization</div>
          </div>
          <button class="card-remove" title="Remove">&times;</button>
        </div>
        <div class="stat-row">
          <span class="stat-val" id="cpu-pct-${id}">&mdash;</span>
        </div>
        <div class="bar-wrap"><div class="bar-fill" id="cpu-bar-${id}" style="width:0%"></div></div>
      </div>`,
    onMetrics: (id, s) => {
      if (!s) return;
      document.getElementById(`cpu-pct-${id}`).textContent = fmtPct(s.pct);
      document.getElementById(`cpu-bar-${id}`).style.width = `${Math.min(100, s.pct || 0)}%`;
    },
  });
})();
