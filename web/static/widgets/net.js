(function () {
  const { registerWidgetType, fmtSpeed, pushHistory, sparklineSVG } = window.DashboardCore;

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
        <div class="chart-wrap" id="net-rx-spark-${id}"></div>
        <div class="stat-row">
          <span class="pill">&uarr; Up</span>
          <span class="stat-val" id="net-tx-${id}">&mdash;</span>
        </div>
        <div class="chart-wrap" id="net-tx-spark-${id}"></div>
      </div>`,
    onMetrics: (id, s) => {
      if (!s) return;
      document.getElementById(`net-rx-${id}`).textContent = fmtSpeed(s.rx_bps);
      document.getElementById(`net-tx-${id}`).textContent = fmtSpeed(s.tx_bps);
      const rxHistory = pushHistory(`net-rx:${id}`, s.rx_bps);
      const txHistory = pushHistory(`net-tx:${id}`, s.tx_bps);
      const rxSpark = document.getElementById(`net-rx-spark-${id}`);
      const txSpark = document.getElementById(`net-tx-spark-${id}`);
      if (rxSpark) rxSpark.innerHTML = sparklineSVG(rxHistory, { color: 'var(--teal)' });
      if (txSpark) txSpark.innerHTML = sparklineSVG(txHistory, { color: 'var(--orange)' });
    },
  });
})();
