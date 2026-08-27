(function () {
  const { registerWidgetType, esc, sparklineSVG } = window.DashboardCore;

  function row(st) {
    const changeClass = st.change_pct >= 0 ? 'c-green' : 'c-red';
    const sign = st.change_pct >= 0 ? '+' : '';
    return `
      <div class="watch-row">
        <div class="watch-label">
          <div class="watch-symbol">${esc(st.symbol)}</div>
          <div class="watch-price">${st.price != null ? st.price.toLocaleString(undefined, { maximumFractionDigits: 2 }) : '—'}</div>
        </div>
        <div class="watch-spark">${sparklineSVG(st.sparkline)}</div>
        <div class="watch-change ${changeClass}">${sign}${(st.change_pct ?? 0).toFixed(2)}%</div>
      </div>`;
  }

  registerWidgetType({
    type: 'stocks',
    template: (id, p) => `
      <div class="card" style="--widget-accent: var(--green)">
        <div class="card-header">
          <div class="card-icon">&#128200;</div>
          <div>
            <div class="card-title">${esc(p?.name || 'Stock Watchlist')}</div>
            <div class="card-sub">Watchlist</div>
          </div>
          <button class="card-remove" title="Remove">&times;</button>
        </div>
        <div id="stocks-rows-${id}"></div>
      </div>`,
    onMetrics: (id, s) => {
      if (!s) return;
      document.getElementById(`stocks-rows-${id}`).innerHTML =
        (s.stocks || []).map(row).join('') || '<div class="empty-state">No symbols configured.</div>';
    },
  });
})();
