/* Native REVIEW pages remain usable without JavaScript; both entry points share this dialog. */
(() => {
  let loading = false;

  // Bind only the close controls of the current response, preserving native dialog focus behavior.
  function bindClose(content, dialog) {
    content.querySelectorAll('[data-metadata-close]').forEach(button => button.addEventListener('click', event => {
      event.preventDefault();
      dialog.close();
    }));
  }

  document.addEventListener('click', async event => {
    const link = event.target.closest('[data-media-metadata], [data-metadata-review]');
    if (!link || event.button !== 0 || event.metaKey || event.ctrlKey || event.shiftKey || event.altKey || !window.HTMLDialogElement) return;
    event.preventDefault();
    if (loading) return;
    loading = true;
    const href = link.dataset.reviewUrl || link.href;
    try {
      const response = await fetch(href, {credentials: 'same-origin', headers: {Accept: 'text/html'}});
      if (!response.ok) throw new Error('metadata unavailable');
      const page = new DOMParser().parseFromString(await response.text(), 'text/html');
      const content = page.querySelector('#metadata-review');
      if (!content) throw new Error('metadata unavailable');
      const dialog = document.createElement('dialog');
      dialog.className = 'metadata-review-dialog admin-main';
      dialog.setAttribute('aria-labelledby', 'metadata-review-title');
      dialog.append(content);
      bindClose(content, dialog);
      dialog.addEventListener('close', () => {dialog.remove(); link.focus();}, {once: true});
      document.body.append(dialog);
      dialog.showModal();
    } catch { location.assign(href); }
    finally { loading = false; }
  });

  // Replace content inside the existing shell so searching cannot turn the modal into a full page.
  document.addEventListener('submit', async event => {
    const form = event.target;
    if (!(form instanceof HTMLFormElement) || !form.matches('.metadata-search-form')) return;
    const dialog = form.closest('dialog.metadata-review-dialog');
    if (!dialog) return;
    event.preventDefault();
    if (form.dataset.pending) return;
    const body = new URLSearchParams(new FormData(form));
    form.dataset.pending = '1';
    form.setAttribute('aria-busy', 'true');
    form.querySelectorAll('button').forEach(button => {button.disabled = true;});
    const content = form.closest('#metadata-review');
    const saveButton = content.querySelector('[form="metadata-save"]');
    if (saveButton) saveButton.disabled = true;
    const scrollTop = content.querySelector('.metadata-review-body').scrollTop;
    try {
      const response = await fetch(form.action, {
        method: 'POST', body, credentials: 'same-origin', headers: {Accept: 'text/html'}
      });
      const page = new DOMParser().parseFromString(await response.text(), 'text/html');
      const updated = page.querySelector('#metadata-review');
      if (!updated) throw new Error('metadata unavailable');
      bindClose(updated, dialog);
      content.replaceWith(updated);
      updated.querySelector('.metadata-review-body').scrollTop = scrollTop;
      updated.querySelector('[name="query"]')?.focus({preventScroll: true});
    } catch {
      const panel = content.querySelector('.metadata-results-content');
      const message = document.createElement('p');
      message.className = 'message message-error';
      message.setAttribute('role', 'alert');
      message.textContent = form.dataset.searchError;
      panel.replaceChildren(message);
    } finally {
      if (saveButton) saveButton.disabled = false;
      delete form.dataset.pending;
      form.removeAttribute('aria-busy');
      form.querySelectorAll('button').forEach(button => {button.disabled = false;});
    }
  });
})();
