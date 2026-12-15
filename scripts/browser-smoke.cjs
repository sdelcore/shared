#!/usr/bin/env node
'use strict';

// Optional real-browser integration test. All writes stay on its own loopback daemon.
const assert = require('node:assert/strict');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const net = require('node:net');
const { spawn, spawnSync } = require('node:child_process');
const { once } = require('node:events');

const root = path.resolve(__dirname, '..');
const temp = fs.mkdtempSync(path.join(os.tmpdir(), 'shared-browser-'));
const children = [];
const tabs = [];
const delay = ms => new Promise(resolve => setTimeout(resolve, ms));
let logs = '';

async function freePort() {
  const socket = net.createServer();
  socket.listen(0, '127.0.0.1');
  await once(socket, 'listening');
  const port = socket.address().port;
  await new Promise(resolve => socket.close(resolve));
  return port;
}

function run(command, args, env) {
  const result = spawnSync(command, args, { cwd: root, env, encoding: 'utf8' });
  assert.equal(result.status, 0, `${command} ${args.join(' ')}\n${result.stderr}\n${result.stdout}`);
  return result.stdout.trim();
}

function launch(command, args, env) {
  const child = spawn(command, args, { cwd: root, env, stdio: ['ignore', 'pipe', 'pipe'] });
  children.push(child);
  child.on('error', error => { logs += `${error.message}\n`; });
  for (const stream of [child.stdout, child.stderr]) stream.on('data', data => { logs += data; });
  return child;
}

async function waitFor(fn, label) {
  const end = Date.now() + 20000;
  let last;
  while (Date.now() < end) {
    try { const result = await fn(); if (result) return result; } catch (error) { last = error; }
    await delay(100);
  }
  throw new Error(`Timed out: ${label}${last ? ': ' + last.message : ''}`);
}

async function openTab(debugPort, url) {
  console.log('Opening browser page:', url);
  const target = await (await fetch(`http://127.0.0.1:${debugPort}/json/new?about:blank`, { method: 'PUT' })).json();
  const socket = new WebSocket(target.webSocketDebuggerUrl);
  await once(socket, 'open');
  let next = 0;
  const pending = new Map();
  const errors = [];
  socket.addEventListener('message', event => {
    const message = JSON.parse(event.data);
    if (process.env.DEBUG_CDP) console.log('CDP receive:', event.data.slice(0, 600));
    if (message.method === 'Runtime.exceptionThrown') errors.push(message.params.exceptionDetails);
    if (message.id) {
      const request = pending.get(message.id);
      if (!request) return;
      pending.delete(message.id);
      clearTimeout(request.timer);
      if (message.error) request.reject(new Error(JSON.stringify(message.error)));
      else request.resolve(message.result);
    }
  });
  function call(method, params = {}) {
    return new Promise((resolve, reject) => {
      const id = ++next;
      const timer = setTimeout(() => { pending.delete(id); reject(new Error(`CDP timeout: ${method} for ${url}`)); }, 30000);
      pending.set(id, { resolve, reject, timer });
      if (process.env.DEBUG_CDP) console.log('CDP send:', id, method, params);
      socket.send(JSON.stringify({ id, method, params }));
    });
  }
  async function evaluate(expression) {
    const result = await call('Runtime.evaluate', { expression, returnByValue: true, awaitPromise: true });
    assert.ok(!result.exceptionDetails, JSON.stringify(result.exceptionDetails));
    return result.result.value;
  }
  const tab = { call, evaluate, errors, socket, id: target.id };
  tabs.push(tab);
  await call('Runtime.enable');
  await call('Page.enable');
  await call('Page.bringToFront');
  try {
    await call('Page.navigate', { url });
  } catch (error) {
    console.error('Navigation state:', await evaluate('({url:location.href,state:document.readyState,text:document.body.innerText.slice(0,1000)})'));
    throw error;
  }
  await waitFor(() => evaluate(`location.href === ${JSON.stringify(new URL(url).href)} && document.readyState === "complete"`), url);
  return tab;
}

async function click(tab, selector) {
  const point = await tab.evaluate(`(() => { const node = document.querySelector(${JSON.stringify(selector)}); node.scrollIntoView({block:'center'}); const r=node.getBoundingClientRect(); return {x:r.x+r.width/2,y:r.y+r.height/2}; })()`);
  await tab.call('Input.dispatchMouseEvent', {type:'mousePressed',button:'left',clickCount:1,...point});
  await tab.call('Input.dispatchMouseEvent', {type:'mouseReleased',button:'left',clickCount:1,...point});
}

async function main() {
  const chrome = process.env.CHROME_BIN || ['google-chrome-stable', 'chromium', 'chromium-browser', 'google-chrome']
    .find(command => spawnSync('which', [command], { stdio: 'ignore' }).status === 0);
  assert.ok(chrome, 'Set CHROME_BIN to a Chrome/Chromium executable. Node 22+ and Go are also required.');
  const env = {
    ...process.env,
    GOPATH: process.env.HOME ? path.join(process.env.HOME, 'go') : process.env.GOPATH,
    HOME: path.join(temp, 'home'),
    XDG_CONFIG_HOME: path.join(temp, 'config'),
    SHARED_SERVER: '', SHARED_PROFILE: '',
    SHARED_DATA: path.join(temp, 'data'),
    SHARED_BASE_HOST: 'localhost', SHARED_URL_MODE: 'path', SHARED_PATH_PREFIX: '/s',
    SHARED_PUBLIC_ORIGIN: '', SHARED_PUBLIC_URL: '', OPENAI_BASE_URL: '', OPENAI_API_KEY: '',
  };
  fs.mkdirSync(env.HOME, { recursive: true });
  const bin = path.join(temp, 'bin');
  fs.mkdirSync(bin);
  run('go', ['build', '-o', bin + path.sep, './cmd/...'], { ...process.env, GOPATH: env.GOPATH });
  const port = await freePort();
  const origin = `http://localhost:${port}`;
  env.SHARED_ADDR = `127.0.0.1:${port}`;
  env.SHARED_PUBLIC_ORIGIN = origin;
  launch(path.join(bin, 'sharedd'), [], env);
  await waitFor(async () => (await fetch(origin + '/api/info')).ok, 'temporary daemon');
  const cli = (...args) => run(path.join(bin, 'shared'), args, env);
  const info = JSON.parse(cli('doctor', '--server', origin, '--json'));
  assert.ok(info, 'doctor JSON');
  const urls = [];
  for (const template of ['basic', 'report', 'proposal', 'dashboard']) {
    const dir = path.join(temp, template);
    cli('init', dir, '--template', template);
    const before = await (await fetch(origin + `/api/manifest?site=${template}-check`)).json();
    cli('deploy', dir, '--name', `${template}-check`, '--server', origin, '--dry-run');
    assert.deepEqual(await (await fetch(origin + `/api/manifest?site=${template}-check`)).json(), before, 'dry-run is read-only');
    assert.ok(!fs.existsSync(path.join(dir, '.shared', 'state.json')), 'dry-run does not persist deploy state');
    const url = cli('deploy', dir, '--name', `${template}-check`, '--server', origin);
    assert.equal(url, `${origin}/s/${template}-check/`);
    urls.push(url);
  }
  const helloDir = path.join(temp, 'hello');
  fs.cpSync(path.join(root, 'examples', 'hello'), helloDir, { recursive: true });
  const hello = cli('deploy', helloDir, '--name', 'hello-check', '--server', origin);
  urls.push(hello);
  const debugPort = await freePort();
  launch(chrome, [
    '--headless=new', '--no-sandbox', '--disable-dev-shm-usage', '--host-resolver-rules=MAP localhost 127.0.0.1',
    '--no-first-run', '--no-default-browser-check', '--disable-background-networking',
    '--disable-component-update', '--disable-sync', '--metrics-recording-only', '--disable-background-timer-throttling',
    '--disable-renderer-backgrounding', '--disable-backgrounding-occluded-windows',
    `--user-data-dir=${path.join(temp, 'chrome')}`, `--remote-debugging-port=${debugPort}`, 'about:blank',
  ], env);
  await waitFor(async () => (await fetch(`http://127.0.0.1:${debugPort}/json/version`)).ok, 'isolated Chrome');
  const home = await openTab(debugPort, origin);
  try {
    await waitFor(() => home.evaluate('document.querySelectorAll(".site").length === 5'), 'homepage listing');
  } catch (error) {
    console.error(await home.evaluate('({url: location.href, text: document.body.innerText, html: document.documentElement.outerHTML.slice(-3000)})'));
    console.error('Browser exceptions:', home.errors);
    throw error;
  }
  assert.match(await home.evaluate('document.getElementById("site-count").textContent'), /5 sites/);
  const pages = [home];
  for (const url of urls) pages.push(await openTab(debugPort, url));
  for (const page of pages) {
    for (const width of [320, 390, 768, 1280]) {
      await page.call('Emulation.setDeviceMetricsOverride', { width, height: 900, deviceScaleFactor: 1, mobile: false });
      const layout = await page.evaluate(`({
        title: document.title,
        width: innerWidth,
        scroll: document.documentElement.scrollWidth,
        buttons: [...document.querySelectorAll('button')].filter(b => !b.hidden && !b.textContent.trim() && !b.getAttribute('aria-label') && !b.getAttribute('title')).length
      })`);
      assert.ok(layout.scroll <= layout.width + 1, `${layout.title} overflows at ${width}: ${layout.scroll}`);
      assert.equal(layout.buttons, 0, `${layout.title} has unnamed buttons`);
    }
    assert.deepEqual(page.errors, [], 'No uncaught browser exceptions');
    console.log(`PASS browser layouts: ${await page.evaluate('document.title')}`);
  }
  const report = pages[2];
  await click(report, '.checklist input');
  await report.call('Page.reload');
  await waitFor(() => report.evaluate('document.readyState === "complete" && document.querySelector(".checklist input").checked'), 'browser-local checklist survives reload');
  console.log('PASS browser-local report checklist persistence');

  const proposal = pages[3];
  await proposal.evaluate('document.getElementById("decision-text").value = "Disposable review decision"; true');
  await click(proposal, '#decision-form button[type="submit"]');
  await waitFor(() => proposal.evaluate('document.querySelectorAll("#decision-list li").length === 1'), 'save proposal decision');
  const secondReview = await openTab(debugPort, urls[2]);
  await waitFor(() => secondReview.evaluate('document.querySelectorAll("#decision-list li").length === 1'), 'persisted decision in second tab');
  const quote = await proposal.evaluate(`(() => {
    const node = document.querySelector('#current-state p').firstChild;
    const range = document.createRange(); range.setStart(node, 8); range.setEnd(node, 25);
    const selection = getSelection(); selection.removeAllRanges(); selection.addRange(range);
    return selection.toString();
  })()`);
  assert.ok(quote.startsWith(' '), 'whitespace anchor regression fixture');
  await click(proposal, '#comment-selection');
  await proposal.evaluate('document.getElementById("comment-text").value = "Disposable selected-text comment"; true');
  await click(proposal, '#comment-form button[type="submit"]');
  await waitFor(() => proposal.evaluate('document.querySelectorAll("#comment-list li").length === 1'), 'save selected-text comment');
  await waitFor(() => secondReview.evaluate('document.querySelectorAll("#comment-list li").length === 1'), 'live comment in second tab');
  assert.equal(await proposal.evaluate(`shared.db.collection('proposal-comments').list().then(docs => docs[0].anchor.quote)`), quote);
  assert.ok(await proposal.evaluate('!!document.querySelector("#current-state mark.review-anchor")'), 'new quote is highlighted');
  await proposal.evaluate(`document.querySelector('#current-state p').prepend('Changed context. '); shared.db.collection('proposal-comments').list().then(docs => shared.db.collection('proposal-comments').update(docs[0].id, {text:'Updated review comment'}))`);
  await waitFor(() => proposal.evaluate('document.querySelector("#comment-list .anchor-state").textContent.startsWith("MOVED")'), 'edited quote is labeled moved');
  assert.equal(await proposal.evaluate('document.querySelectorAll("#current-state mark.review-anchor").length'), 0, 'uncertain anchor is not highlighted');
  await click(proposal, '#comment-list button');
  await waitFor(() => secondReview.evaluate('document.querySelector("#comment-list .comment-meta").textContent.startsWith("RESOLVED")'), 'resolved state sync');
  await proposal.evaluate('document.getElementById("comment-section-target").value = "current-state"; true');
  await click(proposal, '#comment-section');
  await proposal.call('Input.dispatchKeyEvent', {type:'keyDown',key:'Escape',code:'Escape'});
  await proposal.call('Input.dispatchKeyEvent', {type:'keyUp',key:'Escape',code:'Escape'});
  assert.equal(await proposal.evaluate('document.getElementById("comment-form").hidden'), true, 'Escape dismisses comment form');
  assert.deepEqual(proposal.errors, []);
  assert.deepEqual(secondReview.errors, []);
  console.log('PASS proposal decisions, selected-text/whitespace anchors, moved state, live resolution, and keyboard dismissal');

  const helloPage = pages[5];
  await helloPage.evaluate(`document.querySelector('input[name="name"]').value='Browser test'; document.querySelector('input[name="message"]').value='Disposable guestbook entry'; true`);
  await click(helloPage, '#entry-form button');
  await waitFor(() => helloPage.evaluate('document.querySelector("#entries").textContent.includes("Disposable guestbook entry")'), 'actual guestbook form');
  assert.deepEqual(helloPage.errors, []);
  console.log('PASS actual hello example save and subscription contract');

  // Exercise the real SDK in two independent tabs, not a mocked fetch/socket.
  const a = pages[1], b = await openTab(debugPort, urls[0]);
  await a.evaluate(`window.created = []; window.subscription = shared.db.collection('smoke').subscribe({onCreate: doc => created.push(doc.id)}); true`);
  await delay(300);
  const id = await b.evaluate(`shared.db.collection('smoke').create({title:'disposable browser test'}).then(doc => doc.id)`);
  await waitFor(() => a.evaluate(`created.includes(${JSON.stringify(id)})`), 'two-tab subscription');
  await b.evaluate(`shared.db.collection('smoke').delete(${JSON.stringify(id)})`);
  await a.evaluate('subscription.close(); true');
  console.log('PASS real two-tab DB creation, subscription, deletion, and cleanup');
  console.log('All browser checks used disposable local data; no production services or AI calls.');
}

main().catch(error => { console.error(error.stack); console.error(logs.slice(-6000)); process.exitCode = 1; }).finally(async () => {
  for (const tab of tabs) tab.socket.close();
  for (const child of children.reverse()) {
    if (child.exitCode !== null) continue;
    const exited = once(child, 'exit');
    child.kill('SIGTERM');
    await Promise.race([exited, delay(3000)]);
    if (child.exitCode === null) { child.kill('SIGKILL'); await Promise.race([exited, delay(1000)]); }
  }
  fs.rmSync(temp, { recursive: true, force: true });
});
