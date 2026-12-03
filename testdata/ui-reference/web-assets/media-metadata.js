/* Enhance the profile-scoped REVIEW form; its native page remains the fallback. */
(() => {
  let loading = false;
  document.addEventListener('click', async event => {
    const link = event.target.closest('[data-media-metadata]');
    if (!link || event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey || !window.HTMLDialogElement) return;
    event.preventDefault();
    if (loading) return;
    loading = true;
    try {
      const response = await fetch(link.href, {credentials: 'same-origin', headers: {Accept: 'text/html'}});
      if (!response.ok) throw new Error('metadata unavailable');
      const page = new DOMParser().parseFromString(await response.text(), 'text/html');
      const content = page.querySelector('#metadata-review');
      if (!content) throw new Error('metadata unavailable');
      const dialog = document.createElement('dialog');
      dialog.className = 'metadata-review-dialog admin-main';
      dialog.setAttribute('aria-labelledby', 'metadata-review-title');
      dialog.append(content);
      content.querySelectorAll('[data-metadata-close]').forEach(button => button.addEventListener('click', close => {close.preventDefault(); dialog.close();}));
      dialog.addEventListener('close', () => {dialog.remove(); link.focus();}, {once: true});
      document.body.append(dialog);
      dialog.showModal();
    } catch { location.assign(link.href); }
    finally { loading = false; }
  });
})();
