// Shared helper for rendering a "pick a stored API key" control wherever a
// plugin instance form has a secret-type field — used by both the
// Settings page's "My Plugins" editor and the dashboard's "Add widget"
// new-instance form, so a key entered once in the API Keys vault can be
// selected (not re-typed) anywhere it's needed.
(function () {
  const { apiPost, fetchJSON, esc } = window.DashboardCore;

  async function loadCredentials() {
    const data = await fetchJSON('/api/credentials');
    return data.credentials;
  }

  function pickerHTML(pluginType, field, selectedId, credentials) {
    const matches = credentials.filter((c) => c.plugin === pluginType && c.field_key === field.key);
    const options = matches.map((c) =>
      `<option value="${esc(c.id)}" ${c.id === selectedId ? 'selected' : ''}>${esc(c.label)}</option>`).join('');
    return `
      <div class="settings-field cred-field" data-plugin="${esc(pluginType)}" data-field-key="${esc(field.key)}">
        <label>${esc(field.label)}${field.required ? ' *' : ''}</label>
        <select data-role="cred-select">
          <option value="">${matches.length ? '— select a key —' : 'No keys saved yet'}</option>
          ${options}
          <option value="__new__">+ Add new key…</option>
        </select>
        <div class="cred-new-form hidden">
          <input type="text" placeholder="Label (e.g. My Finnhub Key)" data-role="cred-label">
          <input type="password" placeholder="Value" data-role="cred-value">
          <button type="button" class="save-btn" data-role="cred-save">Save key</button>
        </div>
      </div>`;
  }

  function bindPickers(root) {
    root.querySelectorAll('.cred-field').forEach((el) => {
      const select = el.querySelector('[data-role="cred-select"]');
      const form = el.querySelector('.cred-new-form');
      select.addEventListener('change', () => {
        form.classList.toggle('hidden', select.value !== '__new__');
      });
      el.querySelector('[data-role="cred-save"]').addEventListener('click', async () => {
        const label = el.querySelector('[data-role="cred-label"]').value;
        const value = el.querySelector('[data-role="cred-value"]').value;
        try {
          const res = await apiPost('/api/credentials', {
            plugin: el.dataset.plugin, field_key: el.dataset.fieldKey, label, value,
          });
          const opt = document.createElement('option');
          opt.value = res.id;
          opt.textContent = label || `${el.dataset.plugin} key`;
          select.insertBefore(opt, select.querySelector('option[value="__new__"]'));
          select.value = res.id;
          form.classList.add('hidden');
        } catch (e) {
          alert(`Error saving key: ${e.message}`);
        }
      });
    });
  }

  function collectCredentialRefs(root) {
    const refs = {};
    root.querySelectorAll('.cred-field').forEach((el) => {
      const select = el.querySelector('[data-role="cred-select"]');
      if (select.value && select.value !== '__new__') refs[el.dataset.fieldKey] = select.value;
    });
    return refs;
  }

  window.CredentialsUI = { loadCredentials, pickerHTML, bindPickers, collectCredentialRefs };
})();
