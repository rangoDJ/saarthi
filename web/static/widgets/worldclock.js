(function () {
  const { registerWidgetType, esc } = window.DashboardCore;
  const state = {}; // instanceId -> zones[]

  function tick(id) {
    const root = document.getElementById(`worldclock-rows-${id}`);
    if (!root) return;
    const zones = state[id] || [];
    root.innerHTML = zones.map((z) => {
      let time = '—', label = z;
      try {
        time = new Intl.DateTimeFormat(undefined, {
          timeZone: z, hour: '2-digit', minute: '2-digit', second: '2-digit', hour12: false,
        }).format(new Date());
        label = z.split('/').pop().replace(/_/g, ' ');
      } catch (e) { /* invalid zone, show raw */ }
      return `<div class="stat-row"><span class="pill">${esc(label)}</span><span class="stat-val mono">${esc(time)}</span></div>`;
    }).join('') || '<div class="empty-state">No timezones configured.</div>';
  }

  registerWidgetType({
    type: 'worldclock',
    template: (id, p) => `
      <div class="card" style="--widget-accent: var(--orange)">
        <div class="card-header">
          <div class="card-icon">&#9200;</div>
          <div>
            <div class="card-title">${esc(p?.name || 'World Clock')}</div>
            <div class="card-sub">Multiple timezones</div>
          </div>
          <button class="card-remove" title="Remove">&times;</button>
        </div>
        <div id="worldclock-rows-${id}"></div>
      </div>`,
    init: (id) => {
      setInterval(() => tick(id), 1000);
    },
    onMetrics: (id, s) => {
      if (!s) return;
      state[id] = s.zones || [];
      tick(id);
    },
  });
})();
