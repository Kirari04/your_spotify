// Applies a saved light or dark choice before the app loads, so the first
// paint already uses the right background. "system" is left to the
// stylesheet's prefers-color-scheme rule.
try {
  var saved = localStorage.getItem("yourspotify-theme");
  if (saved === "dark" || saved === "light") {
    document.documentElement.dataset.theme = saved;
  }
} catch {
  // Storage can be blocked; the system theme then applies.
}
