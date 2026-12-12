/* Real Chrome/Firefox history checks. Only the Python runner's disposable SQLite may be changed. */
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const os = require('node:os');
const net = require('node:net');
const http = require('node:http');
const https = require('node:https');
const {spawn, execFileSync} = require('node:child_process');
const {X509Certificate, createHash} = require('node:crypto');
const [backend, database, output, mode, profileID, key, cert] = process.argv.slice(2);
let phase = 'setup';
const networkAssets = [];
const sleep = ms => new Promise(resolve => setTimeout(resolve, ms));

// This boundary rejects database paths outside a fixture explicitly created by the runner.
function expireFixtureSessions() {
  assert(fs.existsSync(path.join(path.dirname(database), 'CACHE_TEST_FIXTURE')));
  assert(path.basename(path.dirname(path.dirname(database))).startsWith('tunetrail-cache106-'));
  execFileSync('python3', ['-c',
    'import sqlite3,sys; c=sqlite3.connect(sys.argv[1]); c.execute("UPDATE sessions SET expires_at=1"); c.commit(); c.close()', database]);
}

// Fresh fixtures bootstrap the administrator as "default" (ISSUE-275), so read
// the actual admin username from the disposable database instead of hardcoding one.
function fixtureAdminUsername() {
  const value = execFileSync('python3', ['-c',
    'import sqlite3,sys; c=sqlite3.connect(sys.argv[1]); print(c.execute("SELECT username FROM users WHERE role=\'admin\' ORDER BY id LIMIT 1").fetchone()[0])', database]);
  return value.toString().trim();
}

// Observe real pageshow events without modifying cache or injecting synthetic restoration.
const observe = () => {
  window.__cacheDoc = crypto.randomUUID();
  addEventListener('pageshow', event => {
    window.__cachePersisted = event.persisted;
    const events = JSON.parse(sessionStorage.getItem('cache-events') || '[]');
    events.push({path: location.pathname, persisted: event.persisted});
    sessionStorage.setItem('cache-events', JSON.stringify(events));
  });
};

// Use an isolated Chrome profile with normal HTTP and back/forward caches enabled.
async function chrome(origin) {
  const {chromium} = require(process.env.PLAYWRIGHT_MODULE || 'playwright');
  const tlsArgs = [];
  if (mode === 'https') {
    // Trust only this disposable certificate in this browser; never alter system trust.
    const publicKey = new X509Certificate(fs.readFileSync(cert)).publicKey.export({type:'spki',format:'der'});
    tlsArgs.push('--ignore-certificate-errors-spki-list='+createHash('sha256').update(publicKey).digest('base64'));
  }
  const browser = await chromium.launch({
    headless: true,
    executablePath: process.env.CHROME_PATH || '/Applications/Google Chrome.app/Contents/MacOS/Google Chrome',
    ignoreDefaultArgs: ['--disable-back-forward-cache'],
    args: ['--host-resolver-rules=MAP fonts.googleapis.com ~NOTFOUND, MAP fonts.gstatic.com ~NOTFOUND', ...tlsArgs],
  });
  const context = await browser.newContext({locale: 'en-US', timezoneId: 'UTC'});
  await context.addCookies([
    {name: 'tz', value: 'UTC', url: origin}, {name: 'tunetrail-weekstart', value: '0', url: origin},
  ]);
  await context.addInitScript(observe);
  const page = await context.newPage();
  page.on('dialog', dialog => dialog.accept());
  const cdp = await context.newCDPSession(page);
  await cdp.send('Network.enable');
  await cdp.send('Network.setBlockedURLs', {urls: ['https://fonts.googleapis.com/*', 'https://fonts.gstatic.com/*']});
  return {
    version: browser.version(),
    evaluate: expression => page.evaluate(expression),
    goto: url => page.goto(url, {waitUntil: 'load'}),
    back: () => page.goBack({waitUntil: 'commit'}),
    offline: value => context.setOffline(value),
    // Keep the close bounded so a stalled Browser.close can never hang the run.
    close: () => Promise.race([browser.close(), sleep(5000)]),
  };
}

// The installed, unpatched Firefox speaks standard WebDriver BiDi, not Playwright/Juggler.
async function firefox(origin) {
  const listener = net.createServer();
  await new Promise(resolve => listener.listen(0, '127.0.0.1', resolve));
  const port = listener.address().port;
  await new Promise(resolve => listener.close(resolve));
  const profile = fs.mkdtempSync(path.join(os.tmpdir(), 'tunetrail-firefox106-'));
  fs.writeFileSync(path.join(profile, 'user.js'), [
    'user_pref("network.dns.localDomains", "fonts.googleapis.com,fonts.gstatic.com");',
    'user_pref("network.proxy.type", 0);',
    'user_pref("intl.accept_languages", "en-US,en");',
    'user_pref("browser.shell.checkDefaultBrowser", false);',
  ].join('\n'));
  const child = spawn(process.env.TUNETRAIL_TEST_FIREFOX_PATH || '/Applications/Firefox.app/Contents/MacOS/firefox',
    ['--headless', '--no-remote', '--profile', profile, '--remote-debugging-port', String(port)], {stdio: 'ignore'});
  let socket;
  try {
    for (let i=0; i<100; i++) {
      try {
        socket = await new Promise((resolve, reject) => {
          const ws = new WebSocket(`ws://127.0.0.1:${port}/session`);
          ws.addEventListener('open', () => resolve(ws), {once: true});
          ws.addEventListener('error', reject, {once: true});
        });
        break;
      } catch { await sleep(100); }
    }
    assert(socket, 'Firefox BiDi readiness');
    let sequence = 0;
    const pending = new Map();
    const send = (method, params = {}) => new Promise((resolve, reject) => {
      const id = ++sequence;
      const timer = setTimeout(() => { pending.delete(id); reject(Error('BiDi timeout '+method)); }, 20000);
      pending.set(id, {resolve, reject, timer});
      socket.send(JSON.stringify({id, method, params}));
    });
    socket.addEventListener('message', event => {
      const message = JSON.parse(event.data);
      if (message.method === 'browsingContext.userPromptOpened') {
        send('browsingContext.handleUserPrompt', {context: message.params.context, accept: true}).catch(() => {});
      }
      const request = pending.get(message.id);
      if (!request) return;
      clearTimeout(request.timer);
      pending.delete(message.id);
      if (message.type === 'error') request.reject(Error(JSON.stringify(message)));
      else request.resolve(message.result);
    });
    const session = await send('session.new', {capabilities: {alwaysMatch: {acceptInsecureCerts: true}}});
    await send('session.subscribe', {events: ['browsingContext.userPromptOpened']});
    await send('script.addPreloadScript', {functionDeclaration: observe.toString()});
    const {context} = await send('browsingContext.create', {type: 'tab'});
    for (const [name,value] of [['tz','UTC'],['tunetrail-weekstart','0']]) {
      await send('storage.setCookie', {cookie: {name, value: {type: 'string', value}, domain: '127.0.0.1', path: '/', sameSite: 'lax', secure: origin.startsWith('https:')}, partition: {type: 'context', context}});
    }
    return {
      version: session.capabilities.browserVersion,
      evaluate: async expression => {
        const result = await send('script.evaluate', {
          // The wrapper awaits one expression inside parentheses, so callers must
          // pass a single expression; statement sequences belong in an IIFE.
          expression: `(async()=>JSON.stringify(await (${expression})))()`,
          target: {context}, awaitPromise: true,
        });
        if (result.type === 'exception') throw Error(result.exceptionDetails.text);
        return result.result.value === undefined ? undefined : JSON.parse(result.result.value);
      },
      goto: url => send('browsingContext.navigate', {context, url, wait: 'complete'}),
      back: () => send('browsingContext.traverseHistory', {context, delta: -1}),
      close: async () => {
        socket.close();
        const exited = new Promise(resolve => child.once('exit', resolve));
        child.kill();
        await Promise.race([exited, sleep(3000)]);
        fs.rmSync(profile, {recursive: true, force: true});
      },
    };
  } catch (error) {
    socket?.close(); child.kill();
    fs.rmSync(profile, {recursive: true, force: true});
    throw error;
  }
}

// Run the same cache, session and history invariants in each real browser.
async function run(driver, origin) {
  const wait = async (expression, label) => {
    for (let i=0; i<100; i++) {
      try { if (await driver.evaluate(expression)) return; } catch {}
      await sleep(100);
    }
    throw Error('Timeout: '+label);
  };
  const goto = async route => { await driver.goto(origin+route); await wait('document.readyState === "complete"', route); await sleep(250); };
  const home = '/cache-study?period=all_time&tz=UTC';
  const search = '/cache-study/search?q=Validation&period=all_time&tz=UTC';
  const resourceExpression = `performance.getEntriesByType('resource').filter(r=>new URL(r.name).pathname.startsWith('/web-assets/') && /\.(css|js|json)$/.test(new URL(r.name).pathname)).map(r=>({url:new URL(r.name).pathname+new URL(r.name).search,transfer:r.transferSize,bytes:r.encodedBodySize}))`;
  const controls = 'document.querySelectorAll("[data-listen-controls]").length';
  const rows = 'document.querySelectorAll("tr[data-track-id][data-unix]").length';
  const admin = fixtureAdminUsername();
  // In-page fetches get a hard deadline: page.evaluate has no navigation timeout,
  // so a stalled request would hang the whole validation instead of failing.
  const timed = expression => `Promise.race([${expression},new Promise((_,reject)=>setTimeout(()=>reject(Error('browser fetch timeout')),10000))])`;
  // Read the protected HTML forms inside the real browser, preserving its cookie jar.
  const login = () => evaluate(timed(`(async()=>{
    const page=await fetch('/login');
    const doc=new DOMParser().parseFromString(await page.text(),'text/html');
    const form=doc.querySelector('form[action="/admin/login"]');
    if(!form){if(!doc.querySelector('a[href*="sign-out"]'))throw Error('missing account state');return page.status;}
    const body=new URLSearchParams({csrf_token:form.querySelector('[name=csrf_token]').value,username:${JSON.stringify(admin)},password:'validation-password'});
    const result=await fetch('/admin/login',{method:'POST',body});
    if(!result.redirected||new URL(result.url).pathname!='/account')throw Error('HTML login failed');
    return result.status;
  })()`));
  const logout = () => evaluate(timed(`(async()=>{
    const page=await fetch('/admin/sign-out');
    const doc=new DOMParser().parseFromString(await page.text(),'text/html');
    const form=doc.querySelector('form[action="/admin/logout"]');if(!form)throw Error('missing logout form');
    const body=new URLSearchParams();for(const name of ['csrf_token','submission_token'])body.set(name,form.querySelector('[name='+name+']').value);
    const result=await fetch('/admin/logout',{method:'POST',body});
    if(!result.redirected||new URL(result.url).pathname!='/')throw Error('HTML logout failed');
    return result.status;
  })()`));
  const results = {mode, browser: driver.version, fixtureOnly: true, checks: []};
  const check = name => results.checks.push(name);
  // The app reloads once after a history navigation when the session state changed
  // (live.js/media-dialog revalidation), so retry evaluations that race that reload
  // and confirm a quiet window before reading post-restore state.
  const evaluate = async expression => {
    for (let attempt=0; attempt<100; attempt++) {
      try { return await driver.evaluate(expression); } catch { await sleep(100); }
    }
    throw Error('Timeout: evaluate never settled: '+expression.slice(0,80));
  };
  const settle = async label => {
    for (let attempt=0; attempt<100; attempt++) {
      let before;
      try { before = await driver.evaluate('window.__cacheDoc'); } catch { await sleep(100); continue; }
      await sleep(300);
      try { if (await driver.evaluate('window.__cacheDoc') === before) return; } catch {}
    }
    throw Error('Timeout: page kept reloading after '+label);
  };

  phase = 'first';
  await goto(home);
  await wait(`performance.getEntriesByType('resource').some(r=>new URL(r.name).pathname==='/web-assets/themes.json') && document.getElementById('custom-theme-input').value.length>0`, 'initial palette request completed');
  const first = await driver.evaluate(resourceExpression);
  phase = 'second';
  await goto(search);
  await wait(`performance.getEntriesByType('resource').some(r=>new URL(r.name).pathname==='/web-assets/themes.json')`, 'second palette request completed');
  const second = await driver.evaluate(resourceExpression);
  assert(first.length >= 6 && second.length >= 6, 'resource timing coverage');
  assert(networkAssets.some(r=>r.phase==='first' && r.bytes>0), 'origin saw initial asset bodies');
  assert(!networkAssets.some(r=>r.phase==='second'), 'second navigation contacted the asset origin');
  assert(second.every(r=>r.transfer===0), 'second navigation transferred assets: '+JSON.stringify({first,second}));
  assert(second.every(r=>r.url.includes('?v=')), 'unversioned asset');
  results.cache = {first, second, originRequests: networkAssets.filter(r=>r.phase==='first'||r.phase==='second')};
  phase = 'history';
  check('second navigation reuses CSS/JS/JSON without body transfer');
  await goto(home);
  await driver.evaluate(`(()=>{const image=document.querySelector('img[data-cover]');image.classList.remove('cover-failed');image.removeAttribute('srcset');image.src='/fictional-missing-cover.png'})()`);
  await wait(`(()=>{const image=document.querySelector('img[data-cover]');return image.classList.contains('cover-failed') && image.complete && image.naturalWidth>0 && new URL(image.src).pathname==='/web-assets/icons/Disc3.svg' && new URL(image.src).searchParams.has('v')})()`, 'versioned cover fallback');
  check('failed artwork uses a functioning versioned local SVG fallback');


  await goto(home);
  const id = await driver.evaluate('window.__cacheDoc');
  await driver.evaluate('window.scrollTo(0,400)');
  const scroll = await driver.evaluate('scrollY');
  await goto(search);
  await driver.back();
  await wait(`window.__cachePersisted === true && window.__cacheDoc === ${JSON.stringify(id)}`, 'actual bfcache restoration');
  assert.equal(await driver.evaluate('scrollY'), scroll);
  assert.equal(await driver.evaluate('location.search'), '?period=all_time&tz=UTC');
  check('actual bfcache document, query and scroll restored');

  await goto('/');
  const selectionID = await driver.evaluate('window.__cacheDoc');
  await goto(search);
  await driver.evaluate(`document.cookie='tunetrail-weekstart=1; Path=/'`);
  await driver.back();
  await wait(`window.__cachePersisted === true && window.__cacheDoc === ${JSON.stringify(selectionID)}`, 'selection restore without false week reload');
  await sleep(300);
  assert.equal(await driver.evaluate('window.__cacheDoc'), selectionID);
  await driver.evaluate(`document.cookie='tunetrail-weekstart=0; Path=/'`);
  check('profile selection ignores unresolved week preference and preserves bfcache');

  await driver.evaluate(`document.cookie='tz=UnknownZone; Path=/'`);
  await goto('/cache-study?period=all_time');
  const fallbackZoneID = await driver.evaluate('window.__cacheDoc');
  await goto(search);
  await driver.back();
  await wait(`window.__cachePersisted === true && window.__cacheDoc === ${JSON.stringify(fallbackZoneID)}`, 'unknown timezone without repeated reload');
  await sleep(300);
  assert.equal(await driver.evaluate('window.__cacheDoc'), fallbackZoneID);
  await driver.evaluate(`document.cookie='tz=UTC; Path=/'`);
  check('unknown timezone preference uses the server fallback without restore loops');

  assert.equal(await login(), 200);
  await goto(home);
  await wait(`${controls} === ${rows} && ${rows}>0`, 'authenticated controls');
  // Authenticated documents are served "private, no-store" (ISSUE-106 contract):
  // a browser may restore them from the back/forward cache or reload them on Back.
  // Verify the revalidated state on whichever path the browser takes, without
  // demanding a heap-cache restore that no-store allows the browser to skip.
  for (let cycle=0; cycle<2; cycle++) {
    await goto(search);
    const reactivateSearchID = await driver.evaluate('window.__cacheDoc');
    await driver.back();
    await wait(`window.__cacheDoc !== ${JSON.stringify(reactivateSearchID)} && document.readyState === "complete" && ${controls} === ${rows} && ${rows}>0`, 'reactivated controls');
  }
  check('two history cycles restore one administrative control per row');

  await goto(search);
  const logoutSearchID = await driver.evaluate('window.__cacheDoc');
  assert.equal(await logout(), 200);
  await driver.back();
  await wait(`window.__cacheDoc !== ${JSON.stringify(logoutSearchID)} && document.readyState === "complete"`, 'logout restore');
  await wait(`${controls} === 0`, 'logout removed controls');
  await settle('logout restore');
  assert.equal(await driver.evaluate(controls), 0);
  check('logout while away removes restored mutation controls');

  assert.equal(await login(), 200);
  await goto(home);
  await wait(`${controls}>0`, 'controls before expiry');
  await goto(search);
  const expirySearchID = await driver.evaluate('window.__cacheDoc');
  expireFixtureSessions();
  await driver.back();
  await wait(`window.__cacheDoc !== ${JSON.stringify(expirySearchID)} && document.readyState === "complete"`, 'expired restore');
  await wait(`${controls} === 0`, 'expiry removed controls');
  await settle('expired restore');
  assert.equal(await driver.evaluate(controls), 0);
  check('server-side expiry without client cookie change removes controls');

  assert.equal(await login(), 200);
  await goto(home);
  const count = await driver.evaluate(rows);
  await wait(`${controls}>0`, 'delete controls');
  await goto(search);
  const deleteSearchID = await driver.evaluate('window.__cacheDoc');
  await driver.back();
  await wait(`window.__cacheDoc !== ${JSON.stringify(deleteSearchID)} && document.readyState === "complete" && ${controls}>0`, 'delete after restoration');
  await settle('delete restore');
  await driver.evaluate('document.querySelector(".delete-listen").click()');
  await wait('!!document.querySelector("#selected-listen")', 'listen confirmation after restoration');
  // Firefox BiDi accepts a single expression, so keep the confirm-and-submit
  // sequence inside an IIFE instead of passing two statements to driver.evaluate.
  await driver.evaluate('(()=>{document.querySelector("#selected-listen input[name=confirm]").checked=true; document.querySelector("#selected-listen form").requestSubmit()})()');
  await wait(`${rows} < ${count}`, 'confirmed deletion after restoration');
  check('Confirmed listen deletion works after restoration with fresh authorization');

  if (driver.offline) {
    assert.equal(await login(), 200);
    await goto(home);
    await wait(`${controls}>0`, 'controls before offline restore');
    await goto(search);
    const offlineSearchID = await driver.evaluate('window.__cacheDoc');
    await driver.offline(true);
    try {
      try { await driver.back(); } catch {}
      await wait(`window.__cacheDoc !== ${JSON.stringify(offlineSearchID)} && document.readyState === "complete"`, 'offline restore landed');
      await wait(`${controls} === 0`, 'offline restore hides controls');
      await settle('offline restore');
      assert.equal(await driver.evaluate(controls), 0);
    } finally { await driver.offline(false); }
    check('offline restoration keeps public snapshot without mutation controls');
  }

  await goto(home);
  const languageID = await driver.evaluate('window.__cacheDoc');
  await goto(search);
  const languageStatus = await evaluate(timed(`fetch('/language',{method:'POST',body:new URLSearchParams({language:'pt-BR',return_to:${JSON.stringify(home)}})}).then(async r=>{await r.text();return r.status})`));
  assert.equal(languageStatus, 200);
  await driver.back();
  await wait(`document.documentElement.lang === 'pt-BR' && window.__cacheDoc !== ${JSON.stringify(languageID)}`, 'locale revalidation on restore');
  await settle('locale revalidation');
  const resetLanguage = await evaluate(timed(`fetch('/language',{method:'POST',body:new URLSearchParams({language:'en',return_to:${JSON.stringify(home)}})}).then(async r=>{await r.text();return r.status})`));
  assert.equal(resetLanguage, 200);
  check('restored locale mismatch reloads with the current HttpOnly language preference');

  assert.equal(await login(), 200);
  await goto('/admin?profile='+profileID);
  const adminID = await driver.evaluate('window.__cacheDoc');
  await goto(search);
  expireFixtureSessions();
  await driver.back();
  await wait(`document.querySelector('input[name="username"]') && !document.body.hidden`, 'administrative reload with expired session');
  await settle('administrative reload');
  assert.notEqual(await driver.evaluate('window.__cacheDoc'), adminID);
  check('administrative history revalidates expired session and does not reuse forms');
  results.history = await evaluate('JSON.parse(sessionStorage.getItem("cache-events"))');
  fs.writeFileSync(path.join(output,'browser.json'), JSON.stringify(results,null,2)+'\n');
}

(async () => {
  let proxy;
  let origin = backend;
  let driver;
  try {
    // Record actual origin traffic as well as Resource Timing: a browser may reload its first page.
    const forward = (req,res) => {
      const route = new URL(req.url, backend);
      const tracked = route.pathname.startsWith('/web-assets/') && /\.(css|js|json)$/.test(route.pathname);
      const entry = {phase, url: route.pathname+route.search, bytes: 0, status: 0};
      if (tracked) networkAssets.push(entry);
      const upstream = http.request(backend+req.url, {
        method:req.method, headers:{...req.headers,'x-forwarded-proto':mode==='https'?'https':'http'},
      }, response => {
        entry.status = response.statusCode;
        response.on('data', chunk => { entry.bytes += chunk.length; });
        res.writeHead(response.statusCode,response.headers);
        response.pipe(res);
      });
      // An abandoned client response (for example the failed offline navigation)
      // would otherwise leave this upstream socket open and the process alive.
      res.on('close', () => upstream.destroy());
      upstream.on('error', () => {res.writeHead(502);res.end();});
      req.pipe(upstream);
    };
    proxy = mode === 'https'
      ? https.createServer({key:fs.readFileSync(key),cert:fs.readFileSync(cert)},forward)
      : http.createServer(forward);
    await new Promise(resolve => proxy.listen(0,'127.0.0.1',resolve));
    origin=(mode==='https'?'https':'http')+'://127.0.0.1:'+proxy.address().port;
    driver = mode === 'firefox' ? await firefox(origin) : await chrome(origin);
    await run(driver,origin);
    console.log('PASS cache/history '+mode+' '+driver.version);
  } finally {
    if (driver) await driver.close();
    if (proxy) {
      await Promise.race([new Promise(resolve => proxy.close(resolve)), sleep(5000)]);
      // A browser that is already gone can leave a half-open keep-alive connection
      // behind, which would keep the server handle and the process alive forever.
      proxy.closeAllConnections?.();
      proxy.closeIdleConnections?.();
    }
  }
  // All checks and the evidence file are done by now; if a stray socket still holds
  // the event loop (an intermittent browser teardown race), exit with the same code.
  setTimeout(() => process.exit(process.exitCode === undefined ? 0 : process.exitCode), 8000).unref();
})().catch(error => { console.error(error);process.exitCode=1; });
