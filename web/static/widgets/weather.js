(function () {
  const { registerWidgetType, esc } = window.DashboardCore;

  registerWidgetType({
    type: 'weather',
    template: (id, p) => `
      <div class="card" style="--widget-accent: var(--yellow)">
        <div class="card-header">
          <div class="card-icon">&#9728;</div>
          <div>
            <div class="card-title" id="weather-label-${id}">${esc(p?.name || 'Weather')}</div>
            <div class="card-sub" id="weather-condition-${id}">&mdash;</div>
          </div>
          <button class="card-remove" title="Remove">&times;</button>
        </div>
        <div class="stat-row">
          <span class="stat-val" id="weather-temp-${id}" style="font-size:28px">&mdash;</span>
        </div>
        <div class="stat-row">
          <span class="pill">Humidity</span>
          <span class="stat-val" id="weather-humidity-${id}">&mdash;</span>
        </div>
        <div class="stat-row">
          <span class="pill">Wind</span>
          <span class="stat-val" id="weather-wind-${id}">&mdash;</span>
        </div>
      </div>`,
    onMetrics: (id, s) => {
      if (!s) return;
      if (s.label) document.getElementById(`weather-label-${id}`).textContent = s.label;
      document.getElementById(`weather-condition-${id}`).textContent = s.condition || '—';
      document.getElementById(`weather-temp-${id}`).textContent =
        s.temp != null ? `${s.temp.toFixed(1)}${s.unit || ''}` : '—';
      document.getElementById(`weather-humidity-${id}`).textContent =
        s.humidity_pct != null ? `${s.humidity_pct.toFixed(0)}%` : '—';
      document.getElementById(`weather-wind-${id}`).textContent =
        s.wind_speed != null ? `${s.wind_speed.toFixed(1)} km/h` : '—';
    },
  });
})();
