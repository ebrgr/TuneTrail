'use strict';
const assert = require('node:assert/strict');

// Fetch the real login form so preauth cookies and CSRF match the submitted request.
async function adminLogin(context, origin, username, password) {
  const page = await context.request.get(origin + '/login');
  assert.equal(page.status(), 200);
  const token = (await page.text()).match(/name="csrf_token" value="([^"]+)"/);
  assert.ok(token, 'login CSRF field');
  return context.request.post(origin + '/admin/login', {
    form: {csrf_token: token[1], username, password},
    headers: {Origin: origin}, maxRedirects: 0,
  });
}
module.exports = {adminLogin};
