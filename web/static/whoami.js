(function () {
  fetch('/api/me').then((r) => r.json()).then((d) => {
    const el = document.getElementById('whoami');
    if (!el) return;
    const label = d.display_name || d.user || 'unknown';
    const admin = d.is_admin ? ' ★' : '';
    el.textContent = `\u{1F464} ${label}${admin}`;
    if (d.auth_source) el.title = `Signed in via ${d.auth_source === 'header' ? 'forward-auth' : 'local login'}`;
  }).catch(() => {});
})();
