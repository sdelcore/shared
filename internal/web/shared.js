/* shared.js — client SDK for shared sites. Served at /shared.js on every site. */
(function () {
  'use strict';

  // The server replaces the marker below with the URL mode it is running in:
  // subdomain mode names the site in the host, path mode puts it in the path
  // under a prefix. Everything here is built on BASE, so a page written once
  // works under either scheme with no change to its markup.
  var SHARED_URL = { mode: 'subdomain', prefix: '' };
  /*__SHARED_URL_CONFIG__*/

  // basePath is the site's own prefix in path mode ('' in subdomain mode).
  // In path mode the page's own path is <prefix>/<site>/..., so the site is the
  // segment after the prefix and every API call belongs under it.
  function basePath() {
    if (SHARED_URL.mode !== 'path') return '';
    var segs = location.pathname.split('/').filter(function (s) { return s !== ''; });
    var pre = SHARED_URL.prefix.split('/').filter(function (s) { return s !== ''; });
    if (segs.length <= pre.length) return '';
    for (var i = 0; i < pre.length; i++) {
      if (segs[i] !== pre[i]) return '';
    }
    return '/' + segs.slice(0, pre.length + 1).join('/');
  }

  var BASE = basePath();
  const NAME_RE = /^[a-z0-9][a-z0-9-]{0,62}$/;

  function validName(value, kind) {
    if (typeof value !== 'string' || !NAME_RE.test(value)) {
      throw new TypeError(kind + ' must match /^[a-z0-9][a-z0-9-]{0,62}$/; for example, "posts" or "team-chat".');
    }
    return value;
  }

  function validDocumentID(id) {
    if (typeof id !== 'string' || !id.trim()) throw new TypeError('document id must be a non-empty string, for example doc.id.');
  }

  function validateDocumentData(data, operation) {
    if (!data || typeof data !== 'object' || Array.isArray(data)) {
      throw new TypeError('db collection ' + operation + ' expects a document object, e.g. { title: "hello" }.');
    }
  }

  function validateHandlers(handlers) {
    if (!handlers || typeof handlers !== 'object' || Array.isArray(handlers)) {
      throw new TypeError('db.subscribe expects an object with optional onCreate, onUpdate, and onDelete functions; e.g. collection.subscribe({ onCreate: doc => render(doc) }).');
    }
    const names = ['onCreate', 'onUpdate', 'onDelete'];
    Object.keys(handlers).forEach(function (key) {
      if (!names.includes(key)) {
        throw new TypeError('Unknown db.subscribe handler "' + key + '"; use onCreate, onUpdate, or onDelete, e.g. { onCreate: doc => render(doc) }.');
      }
      if (typeof handlers[key] !== 'function') {
        throw new TypeError('db.subscribe ' + key + ' must be a function receiving a document, e.g. ' + key + ': doc => render(doc).');
      }
    });
  }

  async function request(path, options) {
    const res = await fetch(BASE + path, options);
    if (!res.ok) {
      let msg = res.status + ' ' + res.statusText;
      try {
        const body = await res.json();
        if (body && body.error) msg = body.error;
      } catch (_) {}
      throw new Error(msg);
    }
    if (res.status === 204) return null;
    return res.json();
  }

  function json(method, path, body) {
    return request(path, {
      method,
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    });
  }

  function wsURL(path) {
    const proto = location.protocol === 'https:' ? 'wss:' : 'ws:';
    return proto + '//' + location.host + BASE + path;
  }

  function reconnectingSocket(url, onMessage, onOpen) {
    const MAX_QUEUE = 100;
    let ws = null;
    let closed = false;
    let retry = null;
    let everOpened = false;
    const queue = [];

    function flush() {
      while (queue.length && ws && ws.readyState === WebSocket.OPEN) {
        ws.send(queue.shift());
      }
    }

    function connect() {
      if (closed) return;
      ws = new WebSocket(url);
      ws.onopen = function () {
        if (closed) return;
        flush();
        if (onOpen) onOpen(everOpened);
        everOpened = true;
      };
      ws.onmessage = onMessage;
      ws.onclose = function () {
        ws = null;
        if (!closed) retry = setTimeout(connect, 1000);
      };
    }
    connect();

    return {
      send(data) {
        if (closed) return;
        if (ws && ws.readyState === WebSocket.OPEN) {
          ws.send(data);
        } else {
          if (queue.length >= MAX_QUEUE) queue.shift();
          queue.push(data);
        }
      },
      close() {
        closed = true;
        if (retry !== null) clearTimeout(retry);
        queue.length = 0;
        if (ws) ws.close();
      },
    };
  }

  const db = {
    collection(name) {
      validName(name, 'collection name');
      const base = '/api/db/' + encodeURIComponent(name);
      return {
        async create(data) {
          validateDocumentData(data, 'create');
          return json('POST', base, data);
        },
        async list() {
          const body = await request(base);
          return body.docs || [];
        },
        async get(id) {
          validDocumentID(id);
          return request(base + '/' + encodeURIComponent(id));
        },
        async update(id, data) {
          validDocumentID(id);
          validateDocumentData(data, 'update');
          return json('PUT', base + '/' + encodeURIComponent(id), data);
        },
        async delete(id) {
          validDocumentID(id);
          return request(base + '/' + encodeURIComponent(id), { method: 'DELETE' });
        },
        subscribe(handlers) {
          validateHandlers(handlers);
          // Track id -> updatedAt so we can detect changes missed while the
          // socket was disconnected and replay them on reconnect.
          const snapshot = new Map();
          let active = true;

          async function resync(isReconnect) {
            let docs;
            try {
              docs = await request(base);
            } catch (_) {
              return;
            }
            if (!active) return;
            docs = (docs && docs.docs) || [];
            const seen = new Set();
            for (const doc of docs) {
              if (!active) return;
              seen.add(doc.id);
              const prev = snapshot.get(doc.id);
              snapshot.set(doc.id, doc.updatedAt);
              if (!isReconnect) continue;
              if (prev === undefined) {
                if (handlers.onCreate) handlers.onCreate(doc);
              } else if (prev !== doc.updatedAt) {
                if (handlers.onUpdate) handlers.onUpdate(doc);
              }
            }
            for (const id of Array.from(snapshot.keys())) {
              if (!active) return;
              if (seen.has(id)) continue;
              snapshot.delete(id);
              if (isReconnect && handlers.onDelete) handlers.onDelete({ id });
            }
          }

          const sock = reconnectingSocket(wsURL(base + '/subscribe'), function (msg) {
            if (!active) return;
            let event;
            try {
              event = JSON.parse(msg.data);
            } catch (_) {
              return;
            }
            const doc = event.doc || {};
            if (event.type === 'created') {
              snapshot.set(doc.id, doc.updatedAt);
              if (handlers.onCreate) handlers.onCreate(doc);
            } else if (event.type === 'updated') {
              snapshot.set(doc.id, doc.updatedAt);
              if (handlers.onUpdate) handlers.onUpdate(doc);
            } else if (event.type === 'deleted') {
              snapshot.delete(doc.id);
              if (handlers.onDelete) handlers.onDelete(doc);
            }
          }, resync);
          return { close() { active = false; sock.close(); } };
        },
      };
    },
  };

  async function streamChat(body, onToken) {
    const res = await fetch(BASE + '/api/ai/chat', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(body),
    });
    if (!res.ok) {
      let msg = res.status + ' ' + res.statusText;
      try {
        const b = await res.json();
        if (b && b.error) msg = b.error;
      } catch (_) {}
      throw new Error(msg);
    }
    const reader = res.body.getReader();
    const decoder = new TextDecoder();
    let buffer = '';
    let content = '';
    for (;;) {
      const { value, done } = await reader.read();
      if (done) break;
      buffer += decoder.decode(value, { stream: true });
      let nl;
      while ((nl = buffer.indexOf('\n')) >= 0) {
        const line = buffer.slice(0, nl).trim();
        buffer = buffer.slice(nl + 1);
        if (!line.startsWith('data:')) continue;
        const data = line.slice(5).trim();
        if (data === '' || data === '[DONE]') continue;
        let event;
        try {
          event = JSON.parse(data);
        } catch (_) {
          continue;
        }
        const choice = event.choices && event.choices[0];
        const delta = choice && choice.delta && choice.delta.content;
        if (delta) {
          content += delta;
          if (onToken) onToken(delta);
        }
      }
    }
    return content;
  }

  function validateAIOptions(opts, kind) {
    if (opts === undefined) return {};
    if (!opts || typeof opts !== 'object' || Array.isArray(opts)) {
      throw new TypeError(kind + ' options must be an object.');
    }
    return opts;
  }

  const ai = {
    async chat(messages, opts) {
      opts = validateAIOptions(opts, 'ai.chat');
      if (typeof messages === 'string') {
        if (!messages.trim()) throw new TypeError('ai.chat string must not be empty; use ai.chat("Hello").');
        messages = [{ role: 'user', content: messages }];
      }
      if (!Array.isArray(messages) || messages.length === 0 || messages.some(function (message) {
        return !message || typeof message !== 'object' || Array.isArray(message) ||
          (message.role !== 'user' && message.role !== 'assistant') || typeof message.content !== 'string';
      })) {
        throw new TypeError('ai.chat expects a non-empty string or [{ role: "user"|"assistant", content: string }], plus optional opts as the second argument.');
      }
      if (opts.system !== undefined && typeof opts.system !== 'string') throw new TypeError('ai.chat opts.system must be a string.');
      if (opts.model !== undefined && typeof opts.model !== 'string') throw new TypeError('ai.chat opts.model must be a string.');
      if (opts.max_tokens !== undefined && (!Number.isInteger(opts.max_tokens) || opts.max_tokens <= 0)) throw new TypeError('ai.chat opts.max_tokens must be a positive integer.');
      if (opts.stream !== undefined && typeof opts.stream !== 'boolean') throw new TypeError('ai.chat opts.stream must be a boolean.');
      if (opts.onToken !== undefined && typeof opts.onToken !== 'function') throw new TypeError('ai.chat opts.onToken must be a function receiving each text token.');
      const body = { messages };
      if (opts.system) body.system = opts.system;
      if (opts.model) body.model = opts.model;
      if (opts.max_tokens) body.max_tokens = opts.max_tokens;
      if (opts.stream) {
        body.stream = true;
        return streamChat(body, opts.onToken);
      }
      const res = await json('POST', '/api/ai/chat', body);
      return res.content;
    },
    async image(prompt, opts) {
      if (prompt && typeof prompt === 'object') {
        if (opts !== undefined) throw new TypeError('ai.image options-object overload takes one argument: ai.image({ prompt: "...", size: "1024x1024" }).');
        opts = prompt;
        prompt = opts.prompt;
      }
      opts = validateAIOptions(opts, 'ai.image');
      if (typeof prompt !== 'string' || !prompt.trim()) throw new TypeError('ai.image expects a non-empty prompt string, e.g. ai.image("a red bicycle", { size: "1024x1024" }), or ai.image({ prompt: "a red bicycle" }).');
      if (opts.model !== undefined && typeof opts.model !== 'string') throw new TypeError('ai.image opts.model must be a string.');
      if (opts.size !== undefined && typeof opts.size !== 'string') throw new TypeError('ai.image opts.size must be a string.');
      const body = { prompt };
      if (opts.model) body.model = opts.model;
      if (opts.size) body.size = opts.size;
      return json('POST', '/api/ai/image', body);
    },
  };

  const uploads = {
    async upload(file) {
      if (!file || !['[object File]', '[object Blob]'].includes(Object.prototype.toString.call(file))) throw new TypeError('uploads.upload expects a File or Blob, e.g. fileInput.files[0].');
      const form = new FormData();
      form.append('file', file);
      return request('/api/uploads', { method: 'POST', body: form });
    },
  };

  const ws = {
    channel(name) {
      if (name === undefined || name === null || name === '') name = 'default';
      if (typeof name !== 'string') throw new TypeError('channel name must be a string, e.g. shared.ws.channel("lobby").');
      const url = wsURL('/api/ws?channel=' + encodeURIComponent(name));
      const listeners = [];
      let active = true;
      const sock = reconnectingSocket(url, function (msg) {
        if (!active) return;
        let data;
        try {
          data = JSON.parse(msg.data);
        } catch (_) {
          data = msg.data;
        }
        listeners.forEach(function (fn) { fn(data); });
      });
      const channel = {
        send(obj) {
          sock.send(JSON.stringify(obj));
        },
        onMessage(fn) {
          if (typeof fn !== 'function') throw new TypeError('ws.channel(...).onMessage expects a function, e.g. room.onMessage(message => render(message)).');
          listeners.push(fn);
        },
        close() { active = false; listeners.length = 0; sock.close(); },
      };
      Object.defineProperty(channel, 'onmessage', {
        set() { throw new TypeError('Use room.onMessage(callback), not room.onmessage = callback.'); },
      });
      return channel;
    },
  };

  window.shared = {
    version: '1',
    db,
    ai,
    uploads,
    ws,
    identity() {
      return request('/api/identity');
    },
  };
})();