// Special-cased form for the "weather" plugin type: a city search box
// (backed by GET /api/plugins/weather/geocode) instead of asking the user
// to already know their location's latitude/longitude. The resolved lat/
// lon still land in hidden inputs with the same data-key attributes the
// generic instance-save code already looks for, so nothing else about the
// save flow needs to change.
(function () {
  const { fetchJSON, esc } = window.DashboardCore;

  function fieldHTML(currentValues) {
    const label = currentValues?.label || '';
    const lat = currentValues?.latitude || '';
    const lon = currentValues?.longitude || '';
    const units = currentValues?.units || 'metric';
    return `
      <div class="weather-search-field">
        <label>Location</label>
        <input type="text" data-role="weather-query" placeholder="Search for a city…" value="${esc(label)}" autocomplete="off">
        <div class="weather-search-results" data-role="weather-results" hidden></div>
        <div class="weather-selected" data-role="weather-selected" ${lat && lon ? '' : 'hidden'}>
          Selected: <strong data-role="weather-selected-label">${esc(label)}</strong>
        </div>
        <input type="hidden" data-key="label" data-role="weather-label" value="${esc(label)}">
        <input type="hidden" data-key="latitude" data-role="weather-lat" value="${esc(lat)}">
        <input type="hidden" data-key="longitude" data-role="weather-lon" value="${esc(lon)}">
      </div>
      <div class="settings-field">
        <label>Units</label>
        <select data-key="units">
          <option value="metric" ${units !== 'imperial' ? 'selected' : ''}>Metric (°C, km/h)</option>
          <option value="imperial" ${units === 'imperial' ? 'selected' : ''}>Imperial (°F, mph)</option>
        </select>
      </div>`;
  }

  function bind(root, nameInput) {
    const queryInput = root.querySelector('[data-role="weather-query"]');
    if (!queryInput) return;
    const resultsBox = root.querySelector('[data-role="weather-results"]');
    const selectedBox = root.querySelector('[data-role="weather-selected"]');
    const selectedLabel = root.querySelector('[data-role="weather-selected-label"]');
    const labelInput = root.querySelector('[data-role="weather-label"]');
    const latInput = root.querySelector('[data-role="weather-lat"]');
    const lonInput = root.querySelector('[data-role="weather-lon"]');

    let debounceTimer;
    queryInput.addEventListener('input', () => {
      clearTimeout(debounceTimer);
      const q = queryInput.value.trim();
      if (q.length < 2) {
        resultsBox.hidden = true;
        resultsBox.innerHTML = '';
        return;
      }
      debounceTimer = setTimeout(async () => {
        try {
          const data = await fetchJSON(`/api/plugins/weather/geocode?q=${encodeURIComponent(q)}`);
          const results = data.results || [];
          if (results.length === 0) {
            resultsBox.innerHTML = '<div class="weather-result-empty">No matches</div>';
            resultsBox.hidden = false;
            return;
          }
          resultsBox.innerHTML = results.map((r, i) => {
            const parts = [r.name, r.admin1, r.country].filter(Boolean);
            return `<div class="weather-result" data-idx="${i}">${esc(parts.join(', '))}</div>`;
          }).join('');
          resultsBox.hidden = false;
          resultsBox.querySelectorAll('.weather-result').forEach((el, i) => {
            el.addEventListener('click', () => {
              const r = results[i];
              const displayName = [r.name, r.admin1, r.country].filter(Boolean).join(', ');
              labelInput.value = r.name;
              latInput.value = r.latitude;
              lonInput.value = r.longitude;
              queryInput.value = displayName;
              selectedLabel.textContent = displayName;
              selectedBox.hidden = false;
              resultsBox.hidden = true;
              resultsBox.innerHTML = '';
              // Only auto-fill the widget's display name if the user hasn't
              // already typed one — a search result shouldn't clobber a
              // deliberate custom name like "Mom's place".
              if (nameInput && !nameInput.value.trim()) nameInput.value = r.name;
            });
          });
        } catch (e) {
          resultsBox.innerHTML = `<div class="weather-result-empty">Search failed: ${esc(e.message)}</div>`;
          resultsBox.hidden = false;
        }
      }, 300);
    });
  }

  window.WeatherUI = { fieldHTML, bind };
})();
