(function () {
  const DASH_TOKEN = document.querySelector('meta[name="dashboard-token"]')?.content || '';

  async function apiCall(path, method, body) {
    const res = await fetch(path, {
      method: method || 'GET',
      headers: {
        'Content-Type': 'application/json',
        'X-Requested-With': 'MyDashboard',
        ...(DASH_TOKEN ? { 'X-Dashboard-Token': DASH_TOKEN } : {}),
      },
      body: body !== undefined ? JSON.stringify(body) : undefined,
    });
    if (!res.ok) throw new Error(await res.text());
    return res.json().catch(() => ({}));
  }

  function esc(s) {
    return String(s).replace(/[&<>"']/g, (c) => ({
      '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;',
    }[c]));
  }

  // ---- System (global builtins) --------------------------------------

  function publicToggleHTML(ref, isPublic) {
    return `
      <div class="visibility-row">
        <span class="section-hint" style="margin:0">Show on public dashboard</span>
        <div class="toggle small ${isPublic ? 'on' : ''}" data-role="public-toggle" data-ref="${esc(ref)}"><div class="toggle-knob"></div></div>
      </div>`;
  }

  function bindPublicToggle(row) {
    const toggle = row.querySelector('[data-role="public-toggle"]');
    if (!toggle) return;
    toggle.addEventListener('click', async () => {
      const isPublic = !toggle.classList.contains('on');
      toggle.classList.toggle('on', isPublic);
      try {
        await apiCall('/api/visibility', 'POST', { ref: toggle.dataset.ref, public: isPublic });
      } catch (e) {
        toggle.classList.toggle('on', !isPublic);
      }
    });
  }

  function renderGlobal(p) {
    const statusClass = p.active ? 'active' : (p.enabled ? 'inactive' : '');
    const statusText = p.active ? 'Active' : (p.reason || (p.enabled ? 'Inactive' : 'Disabled'));
    return `
      <div class="plugin-row" data-plugin="${esc(p.id)}">
        <div class="plugin-row-head">
          <div>
            <div class="plugin-row-title"><span class="status-dot ${statusClass}"></span>${esc(p.name)}</div>
            <div class="plugin-row-meta">${esc(p.category)} &middot; ${esc(statusText)}</div>
          </div>
          <div class="toggle ${p.enabled ? 'on' : ''}" data-role="toggle"><div class="toggle-knob"></div></div>
        </div>
        ${publicToggleHTML(p.ref, p.public)}
      </div>`;
  }

  async function loadGlobal() {
    const data = await apiCall('/api/settings');
    const container = document.getElementById('settings-list');
    container.innerHTML = data.plugins.map(renderGlobal).join('');
    for (const p of data.plugins) {
      const row = container.querySelector(`[data-plugin="${CSS.escape(p.id)}"]`);
      const toggle = row.querySelector('[data-role="toggle"]');
      toggle.addEventListener('click', async () => {
        const enabled = !toggle.classList.contains('on');
        toggle.classList.toggle('on', enabled);
        try {
          await apiCall(`/api/settings/${encodeURIComponent(p.id)}`, 'POST', { enabled });
          setTimeout(loadGlobal, 500);
        } catch (e) {
          toggle.classList.toggle('on', !enabled);
        }
      });
      bindPublicToggle(row);
    }
  }

  // ---- My plugins (per-user instances) --------------------------------

  function fieldInput(inst, field, credentials) {
    if (field.type === 'secret') {
      return CredentialsUI.pickerHTML(inst.plugin, field, inst.credential_refs?.[field.key], credentials);
    }
    return `
      <div class="settings-field">
        <label>${esc(field.label)}${field.required ? ' *' : ''}</label>
        <input type="text" placeholder="${esc(field.placeholder || '')}"
          value="${esc(inst.values?.[field.key] || '')}" data-key="${esc(field.key)}">
      </div>`;
  }

  function renderInstance(inst, credentials) {
    const statusClass = inst.active ? 'active' : (inst.enabled ? 'inactive' : '');
    const statusText = inst.active ? 'Active' : (inst.reason || (inst.enabled ? 'Inactive' : 'Disabled'));
    const fieldsHTML = inst.plugin === 'weather'
      ? WeatherUI.fieldHTML(inst.values)
      : (inst.fields || []).map((f) => fieldInput(inst, f, credentials)).join('');
    return `
      <div class="plugin-row" data-instance="${esc(inst.id)}">
        <div class="plugin-row-head">
          <div>
            <div class="plugin-row-title"><span class="status-dot ${statusClass}"></span>${esc(inst.name)} <span class="pill">${esc(inst.plugin)}</span></div>
            <div class="plugin-row-meta">${esc(statusText)}</div>
          </div>
          <div class="toggle ${inst.enabled ? 'on' : ''}" data-role="toggle"><div class="toggle-knob"></div></div>
        </div>
        <div class="settings-fields">
          <div class="settings-field"><label>Name</label><input type="text" value="${esc(inst.name)}" data-role="name"></div>
          ${fieldsHTML}
        </div>
        <button class="save-btn" data-role="test" style="background:var(--surface2);color:var(--text)">Test connection</button>
        <button class="save-btn" data-role="save">Save</button>
        <button class="save-btn" data-role="delete" style="background:var(--red)">Delete</button>
        <span class="save-status" data-role="status"></span>
        ${publicToggleHTML(inst.ref, inst.public)}
      </div>`;
  }

  async function loadInstances() {
    const [data, credentials] = await Promise.all([apiCall('/api/instances'), CredentialsUI.loadCredentials()]);
    const container = document.getElementById('instances-list');
    container.innerHTML = data.instances.length
      ? data.instances.map((inst) => renderInstance(inst, credentials)).join('')
      : '<div class="empty-state">No plugin instances yet — add one from the dashboard.</div>';

    for (const inst of data.instances) {
      const row = container.querySelector(`[data-instance="${CSS.escape(inst.id)}"]`);
      row.querySelector('[data-role="toggle"]').addEventListener('click', (e) => {
        e.currentTarget.classList.toggle('on');
      });
      row.querySelector('[data-role="save"]').addEventListener('click', () => saveInstance(row, inst.id));
      row.querySelector('[data-role="delete"]').addEventListener('click', () => deleteInstance(row, inst.id));
      row.querySelector('[data-role="test"]').addEventListener('click', () => testInstance(row, inst.plugin));
      bindPublicToggle(row);
      CredentialsUI.bindPickers(row);
      if (inst.plugin === 'weather') WeatherUI.bind(row, row.querySelector('[data-role="name"]'));
    }
  }

  async function saveInstance(row, id) {
    const enabled = row.querySelector('[data-role="toggle"]').classList.contains('on');
    const name = row.querySelector('[data-role="name"]').value;
    const values = {};
    row.querySelectorAll('input[data-key], select[data-key]').forEach((input) => { values[input.dataset.key] = input.value; });
    const credential_refs = CredentialsUI.collectCredentialRefs(row);
    const status = row.querySelector('[data-role="status"]');
    status.textContent = 'Saving…';
    try {
      await apiCall(`/api/instances/${encodeURIComponent(id)}`, 'POST', { name, enabled, values, credential_refs });
      status.textContent = 'Saved';
      setTimeout(loadInstances, 600);
    } catch (e) {
      status.textContent = `Error: ${e.message}`;
    }
  }

  async function testInstance(row, pluginType) {
    const values = {};
    row.querySelectorAll('input[data-key], select[data-key]').forEach((input) => { values[input.dataset.key] = input.value; });
    const credential_refs = CredentialsUI.collectCredentialRefs(row);
    const status = row.querySelector('[data-role="status"]');
    status.textContent = 'Testing…';
    try {
      const res = await apiCall('/api/instances/test', 'POST', { plugin: pluginType, values, credential_refs });
      status.textContent = res.active ? 'Reachable ✓' : `Not reachable: ${res.reason}`;
    } catch (e) {
      status.textContent = `Error: ${e.message}`;
    }
  }

  async function deleteInstance(row, id) {
    if (!confirm('Delete this plugin instance? It will be removed from any dashboard it appears on.')) return;
    try {
      await apiCall(`/api/instances/${encodeURIComponent(id)}`, 'DELETE');
      loadInstances();
    } catch (e) {
      alert(`Error: ${e.message}`);
    }
  }

  // ---- API keys vault ---------------------------------------------------

  function credentialRowHTML(c, usedBy) {
    const usageNote = usedBy.length
      ? `<div class="plugin-row-meta">Used by: ${usedBy.map(esc).join(', ')}</div>`
      : `<div class="plugin-row-meta" style="color:var(--muted)">Not used by any instance</div>`;
    return `
      <div class="plugin-row" data-cred="${esc(c.id)}">
        <div class="plugin-row-head">
          <div>
            <div class="plugin-row-title">${esc(c.label)}</div>
            <div class="plugin-row-meta">${esc(c.plugin)} &middot; ${esc(c.field_key)}</div>
            ${usageNote}
          </div>
          <button class="save-btn" style="background:var(--red)" data-role="delete-cred">Delete</button>
        </div>
      </div>`;
  }

  async function loadApiKeys() {
    const [credData, typesData, instData] = await Promise.all([
      apiCall('/api/credentials'), apiCall('/api/instance-types'), apiCall('/api/instances'),
    ]);
    // Map credential id -> names of instances currently referencing it, so
    // deleting a key shows exactly what breaks instead of a vague warning.
    const usageByCred = {};
    for (const inst of instData.instances) {
      for (const credId of Object.values(inst.credential_refs || {})) {
        (usageByCred[credId] = usageByCred[credId] || []).push(inst.name || inst.plugin);
      }
    }

    const container = document.getElementById('apikeys-list');
    container.innerHTML = credData.credentials.length
      ? credData.credentials.map((c) => credentialRowHTML(c, usageByCred[c.id] || [])).join('')
      : '<div class="empty-state">No API keys saved yet.</div>';

    container.querySelectorAll('[data-cred]').forEach((row) => {
      row.querySelector('[data-role="delete-cred"]').addEventListener('click', async () => {
        const usedBy = usageByCred[row.dataset.cred] || [];
        const warning = usedBy.length
          ? `Delete this key? These instances will stop working until you pick a replacement: ${usedBy.join(', ')}.`
          : 'Delete this key?';
        if (!confirm(warning)) return;
        await apiCall(`/api/credentials/${encodeURIComponent(row.dataset.cred)}`, 'DELETE');
        loadApiKeys();
      });
    });

    // Build a flattened, deduplicated list of every secret field across
    // every plugin type, for the "add a new key" form's target picker.
    const secretFields = [];
    for (const t of typesData.types) {
      for (const f of (t.fields || [])) {
        if (f.type === 'secret') secretFields.push({ plugin: t.type_id, pluginName: t.name, field: f });
      }
    }
    const form = document.getElementById('apikeys-add-form');
    form.innerHTML = `
      <div class="settings-field">
        <label>For</label>
        <select id="apikey-target">
          ${secretFields.map((sf) => `<option value="${esc(sf.plugin)}::${esc(sf.field.key)}">${esc(sf.pluginName)} — ${esc(sf.field.label)}</option>`).join('')}
        </select>
      </div>
      <div class="settings-field"><label>Label</label><input type="text" id="apikey-label" placeholder="My key"></div>
      <div class="settings-field"><label>Value</label><input type="password" id="apikey-value"></div>
      <button class="save-btn" id="apikey-save">Add key</button>
      <span class="save-status" id="apikey-status"></span>`;

    document.getElementById('apikey-save').addEventListener('click', async () => {
      const [plugin, fieldKey] = document.getElementById('apikey-target').value.split('::');
      const label = document.getElementById('apikey-label').value;
      const value = document.getElementById('apikey-value').value;
      const status = document.getElementById('apikey-status');
      try {
        await apiCall('/api/credentials', 'POST', { plugin, field_key: fieldKey, label, value });
        loadApiKeys();
      } catch (e) {
        status.textContent = `Error: ${e.message}`;
      }
    });
  }

  // ---- Share ----------------------------------------------------------

  async function loadShare() {
    const data = await apiCall('/api/share');
    const container = document.getElementById('share-section');
    const fullURL = `${location.origin}${data.url}`;
    container.innerHTML = `
      <div class="plugin-row">
        <div class="plugin-row-head">
          <div>
            <div class="plugin-row-title">Public read-only link</div>
            <div class="plugin-row-meta mono" id="share-url">${data.public ? esc(fullURL) : '(disabled)'}</div>
          </div>
          <div class="toggle ${data.public ? 'on' : ''}" id="share-toggle"><div class="toggle-knob"></div></div>
        </div>
        <button class="save-btn" id="share-regenerate">Regenerate link</button>
        <span class="save-status" id="share-status"></span>
      </div>`;

    document.getElementById('share-toggle').addEventListener('click', async (e) => {
      const public_ = !e.currentTarget.classList.contains('on');
      try {
        await apiCall('/api/share', 'POST', { public: public_, regenerate: false });
        loadShare();
      } catch (err) {
        document.getElementById('share-status').textContent = `Error: ${err.message}`;
      }
    });
    document.getElementById('share-regenerate').addEventListener('click', async () => {
      if (!confirm('Regenerate your share link? The old link will stop working.')) return;
      try {
        await apiCall('/api/share', 'POST', { public: data.public, regenerate: true });
        loadShare();
      } catch (err) {
        document.getElementById('share-status').textContent = `Error: ${err.message}`;
      }
    });
  }

  // ---- Authentication status -------------------------------------------

  async function loadAuthStatus() {
    const container = document.getElementById('auth-status');
    if (!container) return;
    try {
      const [me, health] = await Promise.all([apiCall('/api/me'), apiCall('/api/auth-health')]);
      const sourceLabel = me.auth_source === 'header' ? 'Forward-auth proxy (SSO)' : 'Local login';
      const rows = [
        `<div class="plugin-row-meta">Signed in as <strong>${esc(me.display_name || me.user)}</strong> via ${esc(sourceLabel)}${me.is_admin ? ' &middot; admin' : ''}</div>`,
      ];
      if (me.email) rows.push(`<div class="plugin-row-meta">${esc(me.email)}</div>`);
      if (health.configured) {
        const dot = health.reachable ? 'active' : 'inactive';
        const text = health.reachable ? 'Reachable' : (health.error || `HTTP ${health.status}`);
        rows.push(`<div class="plugin-row-meta"><span class="status-dot ${dot}"></span>Forward-auth proxy: ${esc(text)}</div>`);
      }
      container.innerHTML = rows.join('');
    } catch (e) {
      container.innerHTML = `<div class="plugin-row-meta">Error: ${esc(e.message)}</div>`;
    }
  }

  // ---- Backup / restore ------------------------------------------------

  function initBackupRestore() {
    const fileInput = document.getElementById('restore-file');
    const restoreBtn = document.getElementById('restore-btn');
    const status = document.getElementById('backup-status');
    if (!restoreBtn) return;

    restoreBtn.addEventListener('click', () => fileInput.click());
    fileInput.addEventListener('change', async () => {
      const file = fileInput.files[0];
      if (!file) return;
      if (!confirm('Restore from this file? It will replace all of your current plugin instances, API keys, layout, and share settings.')) {
        fileInput.value = '';
        return;
      }
      status.textContent = 'Restoring…';
      try {
        const text = await file.text();
        const data = JSON.parse(text);
        await apiCall('/api/restore', 'POST', data);
        status.textContent = 'Restored — reloading…';
        setTimeout(() => location.reload(), 800);
      } catch (e) {
        status.textContent = `Error: ${e.message}`;
      } finally {
        fileInput.value = '';
      }
    });
  }

  document.addEventListener('DOMContentLoaded', () => {
    loadAuthStatus();
    loadShare();
    loadApiKeys();
    loadInstances();
    loadGlobal();
    initBackupRestore();
  });
})();
