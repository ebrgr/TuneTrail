// ISSUE-289: local browser acknowledgement, independent of login and server configuration.
(() => {
  const dialog = document.getElementById('news-dialog');
  if (!dialog || typeof dialog.showModal !== 'function') return;
  const versions = JSON.parse(dialog.dataset.newsVersions) || [];
  const current = dialog.dataset.newsCurrent;
  const key = 'tunetrail.news.seen';
  const entries = [...dialog.querySelectorAll('[data-news-version]')];
  let opener;
  function remember() {
    try { localStorage.setItem(key, current); } catch { /* Storage can be disabled. */ }
  }
  function show(since, trigger) {
    if (document.querySelector('dialog[open]')) return false;
    const wanted = versions.slice(0, since).filter(item => item.Visible);
    const selected = new Set(wanted.map(item => item.Version));
    let shown = 0;
    let truncated = false;
    entries.forEach(entry => {
      entry.hidden = !selected.has(entry.dataset.newsVersion);
      if (!entry.hidden) {
        shown++;
        truncated ||= entry.dataset.newsTruncated === 'true';
      }
    });
    dialog.querySelector('[data-news-empty]').hidden = wanted.length > 0;
    dialog.querySelector('[data-news-limit]').hidden = !truncated && shown === wanted.length;
    opener = trigger || document.activeElement;
    dialog.showModal();
    return true;
  }
  document.querySelectorAll('[data-news-open]').forEach(trigger => {
    trigger.addEventListener('click', event => {
      event.preventDefault();
      if (show(versions.length, trigger)) remember();
    });
  });
  dialog.addEventListener('close', () => {
    if (dialog.open) return;
    if (opener?.isConnected && opener !== document.body) {
      const more = opener.closest('.nav-more');
      if (more) more.open = true;
      opener.focus();
    }
  });
  // Escape, native method=dialog buttons and backdrop clicks use the same close path.
  dialog.addEventListener('click', event => {
    if (event.target !== dialog) return;
    const box = dialog.getBoundingClientRect();
    if (event.clientX < box.left || event.clientX > box.right || event.clientY < box.top || event.clientY > box.bottom) dialog.close();
  });
  let seen;
  try { seen = localStorage.getItem(key); } catch { return; }
  const index = versions.findIndex(item => item.Version === seen);
  // Unknown versions and first visits establish a baseline; downgrades keep the newer marker.
  if (!seen || index < 0) {
    if (!seen) remember();
    return;
  }
  if (index === 0) return;
  if (!versions.slice(0, index).some(item => item.Visible)) { remember(); return; }
  // Do not consume an update behind another modal; retry when that modal closes.
  let announced = false;
  function announce() {
    if (!announced && show(index)) { announced = true; remember(); }
  }
  announce();
  if (!dialog.open) {
    document.querySelectorAll('dialog').forEach(other => {
      if (other !== dialog) other.addEventListener('close', announce, { once: true });
    });
  }
})();
