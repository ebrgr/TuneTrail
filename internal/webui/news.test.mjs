import { readFileSync } from 'node:fs';
import { runInNewContext } from 'node:vm';
import test from 'node:test';
import assert from 'node:assert/strict';

const source = readFileSync(new URL('../../assets/js/news.js', import.meta.url), 'utf8');
// Execute the shipped controller against a minimal native-dialog/storage boundary.
function visit(seen, { blocked = false, otherModal = false } = {}) {
  const listeners = {};
  const versions = [
    { Version: '0.0.144', Visible: true },
    { Version: '0.0.143', Visible: false },
    { Version: '0.142', Visible: true },
    { Version: '0.111', Visible: true },
  ];
  const entries = versions.filter(v => v.Visible).map(v => ({ dataset: { newsVersion: v.Version }, hidden: false }));
  const empty = {}, limit = {};
  let marker = seen;
  const dialog = {
    dataset: { newsCurrent: '0.0.144', newsVersions: JSON.stringify(versions) },
    open: false,
    querySelectorAll: () => entries,
    querySelector: selector => selector === '[data-news-empty]' ? empty : limit,
    addEventListener: (type, fn) => { listeners[type] = fn; },
    showModal() { this.open = true; },
    close() { this.open = false; listeners.close(); },
  };
  const trigger = { addEventListener: (_, fn) => { listeners.open = fn; }, isConnected: true, closest: () => null, focus() {} };
  const other = { addEventListener: (_, fn) => { listeners.otherClose = fn; } };
  const document = {
    body: {}, activeElement: null,
    getElementById: () => dialog,
    querySelector: () => otherModal || dialog.open,
    querySelectorAll: selector => selector === '[data-news-open]' ? [trigger] : [dialog, other],
  };
  runInNewContext(source, { document, localStorage: {
    getItem() { if (blocked) throw Error('blocked'); return marker; },
    setItem(_, v) { if (blocked) throw Error('blocked'); marker = v; },
  } });
  return { dialog, entries, marker: () => marker, reopen: () => listeners.open({ preventDefault() {} }),
    dismissOther: () => { otherModal = false; listeners.otherClose(); } };
}

test('first visit and same release stay silent', () => {
  const first = visit(null);
  assert.equal(first.dialog.open, false);
  assert.equal(first.marker(), '0.0.144');
  assert.equal(visit('0.0.144').dialog.open, false);
});
test('upgrade across numbering schemes shows only unseen visible notes, once', () => {
  const update = visit('0.142');
  assert.equal(update.dialog.open, true);
  assert.deepEqual(update.entries.map(e => e.hidden), [false, true, true]);
  update.dialog.close();
  assert.equal(visit(update.marker()).dialog.open, false);
  update.reopen();
  assert.equal(update.dialog.open, true);
  assert.deepEqual(update.entries.map(e => e.hidden), [false, false, false]);
});
test('unknown and newer markers stay silent; blocked storage preserves manual opening', () => {
  for (const version of ['corrupt', '0.0.999']) {
    const page = visit(version);
    assert.equal(page.dialog.open, false);
    assert.equal(page.marker(), version);
  }
  const page = visit(null, { blocked: true });
  assert.equal(page.dialog.open, false);
  page.reopen();
  assert.equal(page.dialog.open, true);
});
test('pending update waits for a modal and cannot announce twice', () => {
  const page = visit('0.142', { otherModal: true });
  assert.equal(page.marker(), '0.142');
  page.dismissOther();
  assert.equal(page.dialog.open, true);
  page.dialog.close();
  page.dismissOther();
  assert.equal(page.dialog.open, false);
});
