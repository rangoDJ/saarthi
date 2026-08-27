(function () {
  const { registerWidgetType, esc, sparklineSVG } = window.DashboardCore;

  function row(c) {
    const changeClass = c.change_24h_pct >= 0 ? 'c-green' : 'c-red';
    const sign = c.change_24h_pct >= 0 ? '+' : '';
    return `
      <div class="watch-row">
        <div class="watch-label">
          <div class="watch-symbol">${esc((c.symbol || c.id || '').toUpperCase())}</div>
          <div class="watch-price">${c.price != null ? c.price.toLocaleString(undefined, { maximumFractionDigits: 2 }) : '—'}</div>
        </div>
        <div class="watch-spark">${sparklineSVG(c.sparkline)}</div>
        <div class="watch-change ${changeClass}">${sign}${(c.change_24h_pct ?? 0).toFixed(2)}%</div>
      </div>`;
  }

  registerWidgetType({
    type: 'crypto',
    template: (id, p) => `
      <div class="card" style="--widget-accent: var(--orange)">
        <div class="card-header">
          <div class="card-icon">&#8383;</div>
          <div>
            <div class="card-title">${esc(p?.name || 'Crypto Tracker')}</div>
            <div class="card-sub" id="crypto-sub-${id}">&mdash;</div>
          </div>
          <button class="card-remove" title="Remove">&times;</button>
        </div>
        <div id="crypto-rows-${id}"></div>
      </div>`,
    onMetrics: (id, s) => {
      if (!s) return;
      document.getElementById(`crypto-sub-${id}`).textContent = (s.currency || 'usd').toUpperCase();
      document.getElementById(`crypto-rows-${id}`).innerHTML =
        (s.coins || []).map(row).join('') || '<div class="empty-state">No coins configured.</div>';
    },
  });
})();
