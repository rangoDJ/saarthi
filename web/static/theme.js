// Applies the saved (or system-default) light/dark theme before the page
// paints, and exposes a toggle for pages that show a theme button. Loaded
// as a normal (non-deferred) <head> script on every page so the
// data-theme attribute is set before first paint — avoids a flash of the
// wrong theme on load.
(function () {
  const KEY = 'saarthi-theme';

  function systemPrefersLight() {
    return window.matchMedia && window.matchMedia('(prefers-color-scheme: light)').matches;
  }

  function stored() {
    try { return localStorage.getItem(KEY); } catch { return null; }
  }

  function apply(theme) {
    document.documentElement.setAttribute('data-theme', theme);
  }

  function set(theme) {
    try { localStorage.setItem(KEY, theme); } catch { /* private browsing, etc. */ }
    apply(theme);
  }

  apply(stored() || (systemPrefersLight() ? 'light' : 'dark'));

  function toggle() {
    set(document.documentElement.getAttribute('data-theme') === 'light' ? 'dark' : 'light');
  }

  window.SaarthiTheme = { toggle, current: () => document.documentElement.getAttribute('data-theme') };

  document.addEventListener('DOMContentLoaded', () => {
    document.getElementById('theme-toggle')?.addEventListener('click', toggle);
  });
})();
