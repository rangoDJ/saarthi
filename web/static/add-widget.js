(function () {
  const { fetchJSON, apiPost, esc } = window.DashboardCore;

  const modal = document.getElementById('add-widget-modal');
  const body = document.getElementById('add-widget-body');
  const openBtn = document.getElementById('add-widget-btn');
  const closeBtn = document.getElementById('add-widget-close');
  const searchInput = document.getElementById('add-widget-search');

  function open() { modal.classList.remove('hidden'); if (searchInput) searchInput.value = ''; render(); }
  function close() { modal.classList.add('hidden'); }

  openBtn?.addEventListener('click', open);
  closeBtn?.addEventListener('click', close);
  modal?.addEventListener('click', (e) => { if (e.target === modal) close(); });

  // Filters the already-rendered list client-side by name substring — once
  // there are enough plugin types installed, scrolling a flat list gets
  // tedious. Hides a section's label too when every item in it is filtered
  // out, so an empty "Active widgets..." header doesn't linger.
  function applySearchFilter() {
    const q = (searchInput?.value || '').toLowerCase().trim();
    body.querySelectorAll('.add-widget-list').forEach((list) => {
      let anyVisible = false;
      list.querySelectorAll('.add-widget-item').forEach((item) => {
        const match = !q || item.textContent.toLowerCase().includes(q);
        item.style.display = match ? '' : 'none';
        if (match) anyVisible = true;
      });
      list.style.display = anyVisible ? '' : 'none';
      const label = list.previousElementSibling;
      if (label && label.classList.contains('section-label')) {
        label.style.display = anyVisible ? '' : 'none';
      }
    });
  }
  searchInput?.addEventListener('input', applySearchFilter);

  function fieldInput(pluginType, field, credentials) {
    if (field.type === 'secret') {
      return CredentialsUI.pickerHTML(pluginType, field, null, credentials);
    }
    return `
      <div class="settings-field">
        <label>${esc(field.label)}${field.required ? ' *' : ''}</label>
        <input type="text" placeholder="${esc(field.placeholder || '')}" data-key="${esc(field.key)}">
      </div>`;
  }

  async function render() {
    body.innerHTML = '<div class="empty-state">Loading…</div>';
    const [plugins, types] = await Promise.all([
      fetchJSON('/api/plugins'),
      fetchJSON('/api/instance-types'),
    ]);

    const layout = window.DashboardApp.getLayout();
    const onLayout = new Set(layout.map((l) => l.ref));

    const notOnDashboard = plugins.plugins.filter((p) => p.active && !onLayout.has(`${p.kind}:${p.id}`));

    const existingHTML = notOnDashboard.length
      ? `<div class="section-label">Active widgets not on your dashboard</div>
         <div class="add-widget-list">${notOnDashboard.map((p) => `
           <button class="add-widget-item" data-ref="${p.kind}:${esc(p.id)}">
             <span>${esc(p.name)}</span><span class="pill">+ Add</span>
           </button>`).join('')}</div>`
      : '';

    const typesHTML = `
      <div class="section-label">Create a new plugin instance</div>
      <div class="add-widget-list">${types.types.map((t) => `
        <button class="add-widget-item" data-newtype="${esc(t.type_id)}">
          <span>${esc(t.name)}</span><span class="pill">+ New</span>
        </button>`).join('')}</div>
      <div id="new-instance-form"></div>`;

    body.innerHTML = existingHTML + typesHTML;

    body.querySelectorAll('[data-ref]').forEach((btn) => {
      btn.addEventListener('click', () => {
        window.DashboardApp.addToLayout(btn.dataset.ref);
        close();
      });
    });

    body.querySelectorAll('[data-newtype]').forEach((btn) => {
      btn.addEventListener('click', () => {
        const type = types.types.find((t) => t.type_id === btn.dataset.newtype);
        renderNewInstanceForm(type);
      });
    });
  }

  async function renderNewInstanceForm(type) {
    const form = document.getElementById('new-instance-form');
    const credentials = await CredentialsUI.loadCredentials();
    const isWeather = type.type_id === 'weather';
    const fieldsHTML = isWeather
      ? WeatherUI.fieldHTML(null)
      : (type.fields || []).map((f) => fieldInput(type.type_id, f, credentials)).join('');
    form.innerHTML = `
      <div class="settings-field">
        <label>Name</label>
        <input type="text" id="new-instance-name" placeholder="${esc(type.name)}">
      </div>
      ${fieldsHTML}
      <button class="save-btn" id="new-instance-test" style="background:var(--surface2);color:var(--text)">Test connection</button>
      <button class="save-btn" id="new-instance-save">Create</button>
      <span class="save-status" id="new-instance-status"></span>`;
    CredentialsUI.bindPickers(form);
    if (isWeather) WeatherUI.bind(form, document.getElementById('new-instance-name'));

    function collectValues() {
      const values = {};
      form.querySelectorAll('input[data-key], select[data-key]').forEach((input) => { values[input.dataset.key] = input.value; });
      return { values, credential_refs: CredentialsUI.collectCredentialRefs(form) };
    }

    document.getElementById('new-instance-test').addEventListener('click', async () => {
      const status = document.getElementById('new-instance-status');
      status.textContent = 'Testing…';
      try {
        const { values, credential_refs } = collectValues();
        const res = await apiPost('/api/instances/test', { plugin: type.type_id, values, credential_refs });
        status.textContent = res.active ? 'Reachable ✓' : `Not reachable: ${res.reason}`;
      } catch (e) {
        status.textContent = `Error: ${e.message}`;
      }
    });

    document.getElementById('new-instance-save').addEventListener('click', async () => {
      const { values, credential_refs } = collectValues();
      const name = document.getElementById('new-instance-name').value;
      const status = document.getElementById('new-instance-status');
      status.textContent = 'Creating…';
      try {
        const res = await apiPost('/api/instances', { plugin: type.type_id, name, enabled: true, values, credential_refs });
        await window.DashboardApp.refreshPlugins();
        window.DashboardApp.addToLayout(`instance:${res.id}`);
        close();
      } catch (e) {
        status.textContent = `Error: ${e.message}`;
      }
    });
  }
})();
