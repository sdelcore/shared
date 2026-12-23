---
name: shared-sites
description: Build, verify, and deploy static sites and apps on the self-hosted Shared platform.
---

# Shared sites

**No authentication: trusted LAN/VPN only.** Anyone who can reach the server can
read or write its sites. Site scoping is not a permission system; path-mode
sites also share a browser origin. Keep credentials and private secrets out.

## Workflow

1. Find the target server. Read its served skill (`/skill.md`) and SDK
   (`/shared.js`). Treat the server's contract as authoritative. Compare its SDK
   version and skill hash when provided. Do not assume this source file is newer.
2. Use static HTML, CSS, and JS unless you need persistence, realtime updates,
   uploads, identity, or AI. Start from an existing site when appropriate. Name
   the source directory and repository.
3. Build a readable page. Lead with the answer, audience, status, and next
   action. Keep body text roughly 65-80 characters wide. Use clear hierarchy,
   readable labels, sufficient contrast, and real examples. Distinguish
   measurements, assumptions, and proposals.
4. Verify the page locally. Check syntax, links, assets, responsive layout,
   keyboard access, long text, empty and error states, and readability at mobile
   width and 200% zoom. Use `textContent`, not `innerHTML`, for untrusted text.
5. Before deployment, inspect exactly what will be replaced. Deployment replaces
   the complete remote site directory and removes remote files that are absent
   locally. Use a new site name for a new deliverable unless you intend to
   replace an existing site. `--force` bypasses conflict protection. Use it only
   with explicit user authorization, never just because a deploy was cancelled.
6. Deploy only to the intended server. Use the exact URL from the server or CLI.
   Do not guess the host, scheme, or path prefix, or build URLs from examples.
   Report the URL, source location, and checks you ran.

## Server and CLI contract

The target server uses subdomain URLs (`http://<site>.<base-host>/`) or path
URLs (`http://<base-host><prefix>/<site>/`). Its served skill describes the
mode. Use deploy output for the exact URL. Load
`<script src="/shared.js"></script>`. The SDK resolves API and websocket URLs
for the current site in either mode.

Use these commands with a current CLI/server; older installs may need updating:

- `shared doctor`: read-only report of selected server and selection source, reachability, URL mode, public origin, client/server version, skill hash, and configured feature availability. It must not make AI calls or create documents.
- `shared server add <name> <url>` saves a profile; `shared server use <name>` selects it; `shared server list` shows profiles and the active target. Never silently switch servers.
- `shared deploy <dir> --name <site> --dry-run` shows added, changed, and removed files and the full-replacement warning without writing remotely.
- `shared init [dir] --template basic|report|proposal|dashboard --agent claude|pi|codex|agents` scaffolds the selected template/agent setup without overwriting existing files.
- `shared skill install --agent claude|pi|codex|agents` installs the canonical skill for the selected agent targets.

The read-only `/api/info` endpoint includes `skillHash` and `sdkVersion` for provenance without exposing secrets or calling AI. Feature flags describe configuration, not a successful upstream test; `images` means a default image model is configured. Never include credentials or secret configuration values in reports.

Server selection is `--server`, `--profile`, `SHARED_SERVER`, nearest project
`.shared/config.json`, active global profile, then localhost. Use
`shared server set-project <profile-or-url>` to pin a project; `doctor` explains
its selection. Skill installation accepts `--dir <skills-directory>` for an
explicit destination and reports its source/hash. Existing installs are skipped
unless replacement is explicitly requested.

### Existing sites and recovery

```sh
shared list                 # deployed sites and their last deployer
shared open mysite          # use the URL reported by the server
shared versions mysite      # current deployment and retained prior versions
shared rollback mysite      # restore the newest retained copy; reversible
shared backup [file]        # download all server data as a gzipped tarball
shared rm mysite            # permanently delete static files, DB, uploads, versions
```

Replacement deploys retain prior static versions (default 3,
`SHARED_KEEP_VERSIONS`). They do not remove DB/uploads. A preview does not reserve
the site: an intervening deployment can still cause a conflict. Do not bypass it
without approval. A successful deploy saves source/version/recovery information
under `.shared/`, but never commits or backs up the site's source repository.

## SDK contract (`window.shared`)

`shared.version` is `'1'`. Editor declarations are served at `/shared.d.ts`.
DB reads and writes, uploads, identity, and AI calls return promises. Collection,
channel, and listener registration is synchronous. Invalid callback and
identifier shapes throw synchronously before the SDK opens a socket. Async API
validation rejects its promise.

### Documents

Collection names match `^[a-z0-9][a-z0-9-]{0,62}$`; examples: `posts`, `team-chat`.
Documents have server-managed `id`, `createdAt`, and `updatedAt`. `list()` returns
an array sorted by creation time.

```js
const posts = shared.db.collection('posts');
const doc = await posts.create({ title: 'hi' });
const all = await posts.list();
const one = await posts.get(doc.id);
await posts.update(doc.id, { title: 'updated' });
await posts.delete(doc.id);

const subscription = posts.subscribe({
  onCreate(doc) {},
  onUpdate(doc) {},
  onDelete(doc) {},
});
subscription.close();
```

`subscribe` requires an object with optional `onCreate`, `onUpdate`, and `onDelete` functions; a bare callback is invalid. Handlers receive a document directly, not an event wrapper. It returns `{ close() }`, not an unsubscribe function. The socket reconnects and replays missed changes: replayed deletes contain `{ id }`, while live delete notifications contain the deleted document. Closing prevents further retries and callbacks.

### Channels

```js
const room = shared.ws.channel('lobby'); // omitted name selects "default"
room.onMessage(message => console.log(message));
room.send({ hello: 'all' });
room.close();
```

Channel names are strings and can contain punctuation; omitted or empty names use `default`. `onMessage` must be a function; call repeatedly to register multiple listeners. Messages are JSON-parsed when possible, otherwise delivered as strings. Messages sent before the connection opens are queued (up to 100; oldest is discarded when full) and flushed on open. The server broadcasts to other members, not back to the sender. Close stops reconnection and callbacks.

### AI

Chat uses two positional arguments. Strings are shorthand for one user message; array roles are `user` or `assistant`, with string `content`. Put system instructions in `opts.system`, not in the messages array.

```js
const answer = await shared.ai.chat('Summarize this.');
const result = await shared.ai.chat(
  [{ role: 'user', content: 'Hello' }],
  { system: 'Be concise.', max_tokens: 256 },
);
const streamed = await shared.ai.chat('Explain this', {
  stream: true,
  onToken: token => output.append(token),
});
```

Image accepts either a prompt and options, or one options object containing `prompt`:

```js
const { url } = await shared.ai.image('a red bicycle', { size: '1024x1024' });
const other = await shared.ai.image({ prompt: 'a blue bicycle', model: 'image-model' });
```

AI requires server-side `OPENAI_BASE_URL` and `OPENAI_API_KEY`; missing values
produce 503. `SHARED_AI_MODEL` selects chat's default. Images need
`SHARED_AI_IMAGE_MODEL` or an intentional per-call `model` override.
`SHARED_AI_RATE` defaults to 30 requests/minute per site with a burst of 10;
0 disables the limiter and exceeding it produces 429. Model availability is
server-specific: do not hardcode model names unless the override is intentional.
A failed generation is not by itself evidence that the page is broken.

### Uploads and identity

```js
const { url } = await shared.uploads.upload(fileInput.files[0]);
image.src = url;
const me = await shared.identity(); // { email, name }
```

Uploads return a site-scoped URL. Do not store secrets in site data; anyone who can reach an unauthenticated Shared server can read and write its sites.

## Safe verification

- Start with read-only checks. Inspect served contracts, page links and assets,
  browser layout, and server reachability. Stubbed browser tests do not prove
  live persistence, routing, or reconnect behavior.
- For DB, upload, websocket, or AI behavior, use a disposable site and data set
  only with user authorization. AI generation may cost money. Do not call it just
  to test reachability. Never POST test documents to a live user's collection as
  a smoke test.
- Report whether checks were static, mocked, or live. Report any disposable-data
  cleanup. Do not expose credentials or server configuration secrets.
