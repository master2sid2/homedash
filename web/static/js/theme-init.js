// Applies the stored theme before the first paint.
(() => {
  let mode = 'auto';
  try { mode = localStorage.getItem('homedash.theme') || localStorage.getItem('homedash.theme.default') || 'auto'; } catch { /* storage blocked */ }
  const dark = mode === 'dark' || (mode === 'auto' && matchMedia('(prefers-color-scheme: dark)').matches);
  document.documentElement.dataset.theme = dark ? 'dark' : 'light';
})();
