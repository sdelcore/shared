const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const vm = require('node:vm');

const source = fs.readFileSync('internal/web/shared.js', 'utf8');

function setup({ mode = 'subdomain', pathname = '/', fetchImpl } = {}) {
  const sockets = [];
  const timers = [];
  const fetchCalls = [];
  class MockWebSocket {
    static OPEN = 1;
    constructor(url) { this.url = url; this.readyState = 0; sockets.push(this); }
    send(data) { (this.sent ||= []).push(data); }
    open() { this.readyState = MockWebSocket.OPEN; this.onopen?.(); }
    message(data) { this.onmessage?.({ data }); }
    drop() { this.readyState = 3; this.onclose?.(); }
    close() { this.readyState = 3; }
  }
  const fetch = fetchImpl || (async (url, options) => {
    fetchCalls.push({ url, options });
    return { ok: true, status: 200, statusText: 'OK', json: async () => ({ docs: [] }) };
  });
  const context = {
    window: {}, location: { protocol: 'http:', host: 'example.test', pathname },
    WebSocket: MockWebSocket, fetch, FormData: class { append() {} }, TextDecoder,
    setTimeout(fn, delay) { timers.push({ fn, delay }); return timers.length; },
    clearTimeout() {}, console, Map, Set, URL,
  };
  const config = `SHARED_URL = { mode: '${mode}', prefix: '${mode === 'path' ? '/sites' : ''}' };`;
  vm.runInNewContext(source.replace('/*__SHARED_URL_CONFIG__*/', config), context);
  return { shared: context.window.shared, sockets, timers, fetchCalls, MockWebSocket };
}

test('publishes version and resolves database and socket URLs in both URL modes', () => {
  const sub = setup({ mode: 'subdomain', pathname: '/' });
  assert.equal(sub.shared.version, '1');
  assert.equal(typeof sub.shared.db.collection('posts').subscribe({}).close, 'function');
  assert.equal(sub.sockets[0].url, 'ws://example.test/api/db/posts/subscribe');
  const path = setup({ mode: 'path', pathname: '/sites/demo/index.html' });
  path.shared.db.collection('posts').list();
  path.shared.ws.channel('lobby');
  assert.equal(path.fetchCalls[0].url, '/sites/demo/api/db/posts');
  assert.equal(path.sockets[0].url, 'ws://example.test/sites/demo/api/ws?channel=lobby');
});

test('validates names and callback contracts before creating sockets', () => {
  const { shared, sockets } = setup();
  assert.throws(() => shared.db.collection('Bad Name'), /collection name.*posts/);
  assert.throws(() => shared.db.collection('posts').subscribe(() => {}), /expects an object.*onCreate/);
  assert.throws(() => shared.db.collection('posts').subscribe({ onDelete: true }), /onDelete must be a function/);
  assert.throws(() => shared.db.collection('posts').subscribe({ oncreate() {} }), /Unknown db.subscribe handler.*onCreate/);
  const room = shared.ws.channel('room');
  assert.throws(() => room.onMessage(null), /expects a function.*onMessage/);
  assert.throws(() => { room.onmessage = () => {}; }, /Use room.onMessage/);
  assert.equal(sockets.length, 1, 'only valid channel registration created a socket');
  assert.throws(() => shared.ws.channel(123), /channel name/);
  shared.ws.channel('design:review / one');
  assert.match(sockets[1].url, /channel=design%3Areview%20%2F%20one$/);
});

test('queues up to 100 channel messages and flushes them when the socket opens', () => {
  const { shared, sockets } = setup();
  const room = shared.ws.channel('room');
  for (let i = 0; i < 102; i++) room.send({ i });
  assert.equal(sockets[0].sent, undefined);
  sockets[0].open();
  assert.equal(sockets[0].sent.length, 100);
  assert.deepEqual(JSON.parse(sockets[0].sent[0]), { i: 2 });
  assert.deepEqual(JSON.parse(sockets[0].sent[99]), { i: 101 });
});

test('reconnect resubscribes and replays creates, updates, and deletes with replay ID shape', async () => {
  const fetchCalls = [];
  let docs = [{ id: 'a', updatedAt: '1' }, { id: 'b', updatedAt: '1' }];
  const env = setup({ fetchImpl: async url => {
    fetchCalls.push(url);
    return { ok: true, status: 200, statusText: 'OK', json: async () => ({ docs }) };
  } });
  const events = [];
  const sub = env.shared.db.collection('posts').subscribe({
    onCreate: doc => events.push(['create', doc]),
    onUpdate: doc => events.push(['update', doc]),
    onDelete: doc => events.push(['delete', doc]),
  });
  env.sockets[0].open();
  await new Promise(resolve => setImmediate(resolve));
  env.sockets[0].message(JSON.stringify({ type: 'created', doc: { id: 'c' } }));
  env.sockets[0].drop();
  assert.equal(env.timers.length, 1);
  env.timers.shift().fn();
  assert.equal(env.sockets.length, 2);
  docs = [{ id: 'a', updatedAt: '2' }, { id: 'c', updatedAt: '1' }];
  env.sockets[1].open();
  await new Promise(resolve => setImmediate(resolve));
  assert.equal(fetchCalls.length, 2);
  assert.deepEqual(events.map(e => e[0]), ['create', 'update', 'create', 'delete']);
  assert.equal(JSON.stringify(events[3][1]), '{"id":"b"}');
  assert.equal(typeof sub.close, 'function');
});

test('close stops retries and in-flight resync callbacks', async () => {
  let resolveFetch;
  const env = setup({ fetchImpl: () => new Promise(resolve => { resolveFetch = resolve; }) });
  const calls = [];
  const sub = env.shared.db.collection('posts').subscribe({ onCreate: doc => calls.push(doc) });
  env.sockets[0].open();
  sub.close();
  resolveFetch({ ok: true, status: 200, statusText: 'OK', json: async () => ({ docs: [{ id: 'a' }] }) });
  await new Promise(resolve => setImmediate(resolve));
  env.sockets[0].drop();
  if (env.timers[0]) env.timers[0].fn();
  assert.deepEqual(calls, []);
  assert.equal(env.sockets.length, 1);
});

test('AI validates positional messages/options and supports both valid image forms', async () => {
  const requests = [];
  const env = setup({ fetchImpl: async (url, options) => {
    requests.push(JSON.parse(options.body));
    return { ok: true, status: 200, statusText: 'OK', json: async () => ({ content: 'ok', url: '/uploads/a.png' }) };
  } });
  await assert.rejects(env.shared.ai.chat({ messages: [] }), /non-empty string or/);
  await assert.rejects(env.shared.ai.chat([{ role: 'system', content: 'x' }]), /non-empty string or/);
  await assert.rejects(env.shared.ai.chat('hello', { onToken: true }), /onToken must be a function/);
  await assert.rejects(env.shared.ai.image(''), /non-empty prompt/);
  await env.shared.ai.chat('hello', { system: 'Be brief', max_tokens: 2 });
  await env.shared.ai.image('red bicycle', { size: '1024x1024' });
  await env.shared.ai.image({ prompt: 'blue bicycle', model: 'image-model' });
  assert.deepEqual(requests[0], { messages: [{ role: 'user', content: 'hello' }], system: 'Be brief', max_tokens: 2 });
  assert.equal(requests[1].prompt, 'red bicycle');
  assert.equal(requests[2].prompt, 'blue bicycle');
});

test('closing before open prevents resync requests and queued sends', () => {
  const env = setup();
  const sub = env.shared.db.collection('posts').subscribe({});
  sub.close();
  env.sockets[0].open();
  assert.equal(env.fetchCalls.length, 0);
  const room = env.shared.ws.channel('room');
  room.send('queued');
  room.close();
  room.send('after close');
  env.sockets[1].open();
  assert.equal(env.sockets[1].sent, undefined);
});

test('streams AI text across chunk boundaries and propagates HTTP failures', async () => {
  const encoder = new TextEncoder();
  const data = encoder.encode('data: {"choices":[{"delta":{"content":"hello"}}]}\n\ndata: [DONE]\n');
  let chunk = 0;
  const env = setup({ fetchImpl: async () => ({
    ok: true,
    body: { getReader() { return { async read() { return chunk++ === 0 ? { value: data.slice(0, 18), done: false } : chunk === 2 ? { value: data.slice(18), done: false } : { done: true }; } }; } },
  }) });
  const tokens = [];
  assert.equal(await env.shared.ai.chat('hello', {stream: true, onToken: token => tokens.push(token)}), 'hello');
  assert.deepEqual(tokens, ['hello']);
  const failed = setup({ fetchImpl: async () => ({ok:false,status:429,statusText:'Too Many Requests',json:async () => ({error:'rate limited'})}) });
  await assert.rejects(failed.shared.ai.chat('hello', {stream:true}), /rate limited/);
});

test('propagates server errors and rejects invalid document/upload arguments', async () => {
  let calls = 0;
  const env = setup({ fetchImpl: async () => {
    calls++;
    return { ok: false, status: 503, statusText: 'Unavailable', json: async () => ({ error: 'service unavailable' }) };
  } });
  const posts = env.shared.db.collection('posts');
  await assert.rejects(posts.create(null), /expects a document object/);
  await assert.rejects(posts.get(''), /document id must be a non-empty string/);
  await assert.rejects(env.shared.uploads.upload(null), /expects a File or Blob/);
  await assert.rejects(env.shared.uploads.upload({}), /expects a File or Blob/);
  assert.equal(calls, 0, 'invalid arguments are rejected before fetch');
  await assert.rejects(posts.list(), /service unavailable/);
  assert.equal(calls, 1);
});
