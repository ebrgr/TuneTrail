// ISSUE-289: fetch public notes only when an update or the About action needs them.
(() => {
  const dialog = document.getElementById('news-dialog');
  if (!dialog || typeof dialog.showModal !== 'function') return;
  const current = dialog.dataset.newsCurrent;
  const endpoint = new URL('release-notes.json', document.currentScript.src);
  endpoint.search = new URLSearchParams({ v: current, lang: document.documentElement.lang });
  const key = 'tunetrail.news.seen';
  const entries = dialog.querySelector('[data-news-entries]');
  let opener;
  let request;
  let busy = false;
  let announced = false;
  function remember() {
    try { localStorage.setItem(key, current); } catch { /* Storage can be disabled. */ }
  }
  // All release prose becomes textContent, including Markdown that looks like HTML.
  function textElement(tag, text) {
    const element = document.createElement(tag);
    element.textContent = text;
    return element;
  }
  async function load() {
    if (!request) {
      request = (async () => {
        const response = await fetch(endpoint, { signal: AbortSignal.timeout(10000), credentials: 'omit' });
        if (!response.ok) throw new Error('Release notes unavailable');
        const data = await response.json();
        if (data.Current !== current || !Array.isArray(data.Versions) || !Array.isArray(data.Entries)) {
          throw new Error('Unexpected release notes');
        }
        return data;
      })();
    }
    try { return await request; }
    catch (error) { request = null; throw error; }
  }
  function render(data, since) {
    const wanted = data.Versions.slice(0, since).filter(item => item.Visible);
    const selected = new Set(wanted.map(item => item.Version));
    const shown = data.Entries.filter(entry => selected.has(entry.Version));
    entries.replaceChildren();
    shown.forEach(entry => {
      const section = document.createElement('section');
      section.lang = 'en';
      section.append(textElement('h3', entry.Version));
      entry.Blocks.forEach(block => {
        if (block.Heading) section.append(textElement('h4', block.Heading));
        else {
          const list = document.createElement('ul');
          block.Items.forEach(item => list.append(textElement('li', item)));
          section.append(list);
        }
      });
      entries.append(section);
    });
    dialog.querySelector('[data-news-empty]').hidden = wanted.length > 0;
    dialog.querySelector('[data-news-limit]').hidden = !shown.some(entry => entry.Truncated) && shown.length === wanted.length;
    return wanted.length;
  }
  async function open(trigger, seen) {
    if (busy || document.querySelector('dialog[open]')) return;
    busy = true;
    const previousFocus = trigger || document.activeElement;
    try {
      const data = await load();
      const since = trigger ? data.Versions.length : data.Versions.findIndex(item => item.Version === seen);
      // Unknown/newer markers are retained so a downgrade does not consume a later update.
      if (!trigger && since <= 0) { announced = true; return; }
      // A different modal may have opened while the request was in flight.
      if (document.querySelector('dialog[open]')) return;
      const count = render(data, since);
      if (trigger || count > 0) {
        opener = previousFocus;
        dialog.showModal();
      }
      announced = true;
      remember();
    } catch {
      // Failed requests leave acknowledgement intact and manual navigation useful.
      if (trigger) window.location.assign(trigger.href);
    } finally { busy = false; }
  }
  document.querySelectorAll('[data-news-open]').forEach(trigger => {
    trigger.addEventListener('click', event => {
      if (busy || event.button !== 0 || event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return;
      event.preventDefault();
      void open(trigger);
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
  // Native dialog forms and Escape share dismissal with backdrop clicks.
  dialog.addEventListener('click', event => {
    if (event.target !== dialog) return;
    const box = dialog.getBoundingClientRect();
    if (event.clientX < box.left || event.clientX > box.right || event.clientY < box.top || event.clientY > box.bottom) dialog.close();
  });
  let seen;
  try { seen = localStorage.getItem(key); } catch { return; }
  if (!seen) { remember(); return; }
  if (seen === current) return;
  // Keep listening until successfully displayed/acknowledged, including modals opened during fetch.
  function announce() { if (!announced) void open(null, seen); }
  document.querySelectorAll('dialog').forEach(other => {
    if (other !== dialog) other.addEventListener('close', announce);
  });
  announce();
})();
