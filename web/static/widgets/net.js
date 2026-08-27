(function () {
  const { registerWidgetType, fmtSpeed } = window.DashboardCore;

  registerWidgetType({
    type: 'net',
    template: (id) => `
      <div class="card" style="--widget-accent: var(--teal)">
        <div class="card-header">
          <div class="card-icon">&#8646;</div>
          <div>
            <div class="card-title">Network</div>
            <div class="card-sub">Throughput</div>
          </div>
          <button class="card-remove" title="Remove">&times;</button>
        </div>
        <div class="stat-row">
          <span class="pill">&darr; Down</span>
          <span class="stat-val" id="net-rx-${id}">&mdash;</span>
        </div>
        <div class="stat-row">
          <span class="pill">&uarr; Up</span>
          <span class="stat-val" id="net-tx-${id}">&mdash;</span>
        </div>
      </div>`,
    onMetrics: (id, s) => {
      if (!s) return;
      document.getElementById(`net-rx-${id}`).textContent = fmtSpeed(s.rx_bps);
      document.getElementById(`net-tx-${id}`).textContent = fmtSpeed(s.tx_bps);
    },
  });
})();
