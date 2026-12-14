// Built into /theme.js (vite.config.ts, plugin themeBoot): a classic script that runs from <head>
// before the stylesheet, so a stored theme applies before first paint (no flash of the wrong theme).
// It is a file of its own, not inline, because the CSP forbids inline script (R-4.2.3).
//
// It must stay self-contained (no import or export: the build refuses it otherwise) and follow
// theme.ts's rule: "light" or "dark" pins the theme, anything else follows the system. theme.test.ts
// runs both on arbitrary stored values.
try {
  const stored = window.localStorage.getItem('crm.theme');
  if (stored === 'light' || stored === 'dark') {
    document.documentElement.setAttribute('data-theme', stored);
  }
} catch {
  // Storage blocked (private mode, a policy): follow the system.
}
