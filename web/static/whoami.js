(function () {
  fetch('/api/me').then((r) => r.json()).then((d) => {
    const el = document.getElementById('whoami');
    if (el) el.textContent = `\u{1F464} ${d.user || 'unknown'}`;
  }).catch(() => {});
})();
