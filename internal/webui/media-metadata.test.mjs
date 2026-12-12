import {readFileSync} from 'node:fs';
import {runInNewContext} from 'node:vm';
import test from 'node:test';
import assert from 'node:assert/strict';

const source = readFileSync(new URL('../../assets/js/media-metadata.js', import.meta.url), 'utf8');

// Model only the browser boundary: successful searches must replace content, never the dialog shell.
function review({modal = true, fail = false} = {}) {
  const handlers = {}, requests = [], created = [];
  const saveButton = {disabled: false};
  const button = {disabled: false}, scroll = {scrollTop: 124}, newScroll = {scrollTop: 0};
  const query = {focus(options) {this.focused = options;}};
  const panel = {replaceChildren(message) {this.message = message;}};
  const dialog = {width: 1100, height: 800};
  let replaced = 0;
  const updated = {
    querySelectorAll: () => [],
    querySelector: selector => selector === '[name="query"]' ? query : newScroll,
  };
  const content = {
    querySelector: selector => selector === '.metadata-review-body' ? scroll : selector === '[form="metadata-save"]' ? saveButton : panel,
    replaceWith(node) {assert.equal(node, updated); replaced++;},
  };
  class Form {
    dataset = {searchError: 'Service unavailable'};
    action = '/admin/health/metadata?profile=1';
    method = 'post';
    matches = selector => selector === '.metadata-search-form';
    closest = selector => selector.startsWith('dialog.') ? (modal ? dialog : null) : content;
    querySelectorAll = () => [button];
    setAttribute(name, value) {this[name] = value;}
    removeAttribute(name) {delete this[name];}
  }
  const form = new Form();
  runInNewContext(source, {
    document: {
      addEventListener: (name, fn) => {handlers[name] = fn;},
      createElement: tag => {created.push(tag); return {setAttribute() {}};},
    },
    window: {}, HTMLFormElement: Form, URLSearchParams,
    FormData: class { *[Symbol.iterator]() {yield ['csrf_token', 'csrf']; yield ['submission_token', 'ticket']; yield ['query', 'Edited title'];} },
    DOMParser: class {parseFromString() {return {querySelector: () => updated};}},
    fetch: async (url, options) => {
      requests.push({url, options});
      if (fail) throw Error('offline');
      assert.equal(button.disabled, true);
      assert.equal(saveButton.disabled, true);
      assert.equal(form['aria-busy'], 'true');
      return {ok: true, text: async () => '<section id="metadata-review">...</section>'};
    },
  });
  return {
    form, requests, dialog, query, button, saveButton, panel, newScroll, created, replacements: () => replaced,
    async search() {
      let prevented = false;
      await handlers.submit({target: form, preventDefault() {prevented = true;}});
      return prevented;
    },
  };
}

test('modal search preserves its shell, scroll and focus while renewing the protected form', async () => {
  const page = review();
  assert.equal(await page.search(), true);
  assert.equal(page.replacements(), 1);
  assert.deepEqual(page.created, []);
  assert.deepEqual(page.dialog, {width: 1100, height: 800});
  assert.equal(page.newScroll.scrollTop, 124);
  assert.equal(page.query.focused.preventScroll, true);
  assert.equal(page.requests[0].options.method, 'POST');
  assert.equal(page.requests[0].options.body.get('csrf_token'), 'csrf');
  assert.equal(page.requests[0].options.body.get('submission_token'), 'ticket');
  assert.equal(page.requests[0].options.body.get('query'), 'Edited title');
  assert.equal(page.form.dataset.pending, undefined);
  assert.equal(page.button.disabled, false);
  assert.equal(page.saveButton.disabled, false);
});

test('native page search keeps its ordinary POST fallback', async () => {
  const page = review({modal: false});
  assert.equal(await page.search(), false);
  assert.equal(page.requests.length, 0);
});

test('network errors stay inside the results panel and restore the search controls', async () => {
  const page = review({fail: true});
  assert.equal(await page.search(), true);
  assert.equal(page.replacements(), 0);
  assert.equal(page.panel.message.textContent, 'Service unavailable');
  assert.equal(page.panel.message.className, 'message message-error');
  assert.equal(page.button.disabled, false);
  assert.equal(page.saveButton.disabled, false);
  assert.equal(page.form.dataset.pending, undefined);
});

test('a pending search cannot submit twice', async () => {
  const page = review();
  page.form.dataset.pending = '1';
  assert.equal(await page.search(), true);
  assert.equal(page.requests.length, 0);
});
