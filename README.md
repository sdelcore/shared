# shared

A Go server for static sites, addressed by subdomain or path. Deploys replace
the whole site. The client API provides a document DB with realtime
subscriptions, AI chat proxy, uploads, websocket channels, and identity. Add
`<script src="/shared.js">` to a page.

**No auth. Single user, trusted network only.** Anyone who can reach the port
can read or write everything. Use a LAN or VPN, never the open internet.

## Attribution

Inspired by Shopify's [Quick](https://shopify.engineering/quick), this
independent project follows single-server hosting, FTP-style deploys, fixed
client API, and no-permissions design. It is not affiliated with Shopify.

## Quickstart (NixOS)

```sh
direnv allow          # or: nix develop

# run the server
go run ./cmd/sharedd

# in another shell: build the CLI and deploy the example site
go build -o bin/ ./...
bin/shared deploy examples/hello --name hello

# open it
xdg-open http://hello.localhost:8787
```

The homepage at `http://localhost:8787` lists sites, sizes, and update times.
Its `×` button deletes a site and all its data.

## Install

`sharedd` runs on Linux. The `shared` CLI ships for Linux and Windows.

### Hosting the server

**NixOS / Nix.** The flake packages both binaries. Install them with Nix, or
use the NixOS module instead to run a hardened `sharedd` service with state in
`/var/lib/shared`:

```sh
nix profile install github:sdelcore/shared
```

```nix
{
  inputs.shared.url = "github:sdelcore/shared";
}
```

```nix
{ inputs, ... }:
{
  imports = [ inputs.shared.nixosModules.default ];

  services.shared = {
    enable = true;
    baseHost = "shared.example";     # sites at <name>.shared.example
    openFirewall = true;
    # environmentFile = "/run/secrets/shared.env";  # OPENAI_BASE_URL, OPENAI_API_KEY
  };
}
```

**Ubuntu / other Linux.** Download a static binary tarball from the
[releases page](https://github.com/sdelcore/shared/releases) and install it:

```sh
tar -xzf shared_*_linux_amd64.tar.gz
sudo install -m 0755 sharedd shared /usr/local/bin/
```

Or build from source with Go 1.24+, newer than Ubuntu 24.04's apt package.
Install Go from [go.dev/dl](https://go.dev/dl/):

```sh
CGO_ENABLED=0 go install github.com/sdelcore/shared/cmd/...@latest
```

The pure-Go binaries are static. To run the server under systemd, put this in
`/etc/systemd/system/shared.service`:

```ini
[Unit]
Description=shared site platform
After=network-online.target
Wants=network-online.target

[Service]
ExecStart=/usr/local/bin/sharedd
Environment=SHARED_ADDR=:8787
Environment=SHARED_DATA=/var/lib/shared
Environment=SHARED_BASE_HOST=localhost
DynamicUser=yes
StateDirectory=shared
WorkingDirectory=/var/lib/shared
Restart=on-failure
RestartSec=2

[Install]
WantedBy=multi-user.target
```

```sh
sudo systemctl daemon-reload
sudo systemctl enable --now shared
```

### Installing the CLI

Select a server with `--server` or `$SHARED_SERVER` (default
`http://localhost:8787`).

**Linux / macOS.** Install with Go. Linux users can also use the release
tarball above:

```sh
go install github.com/sdelcore/shared/cmd/shared@latest
```

**Windows** (CLI only; the server does not support Windows). Download
`shared_<version>_windows_amd64.zip` (or `arm64`) from the
[releases page](https://github.com/sdelcore/shared/releases), unzip
`shared.exe` somewhere on `PATH`, and set the server once:

```powershell
setx SHARED_SERVER http://shared.example
shared list
```

**Agent install.** The [install-shared-cli](skills/install-shared-cli/SKILL.md)
skill picks an OS-specific method and is served by the running server:

```sh
# Claude Code
mkdir -p ~/.claude/skills/install-shared-cli
curl -sfo ~/.claude/skills/install-shared-cli/SKILL.md \
  "$SHARED_SERVER/api/skills/install-shared-cli"
```

## CLI

The CLI uses HTTP. `shared doctor` shows the selected target and makes no AI
requests or test writes.

```sh
shared server add lan http://shared.example
shared server use lan             # select the default profile on this machine
shared server list                # show saved server profiles
shared doctor                     # read-only target/configuration diagnostics
shared doctor --profile lan --json
shared init [dir]                 # basic page + a shared-sites agent skill
shared init brief --template report --agent pi
shared init proposal --template proposal
shared init results --template dashboard
shared skill install --agent pi   # install for Pi; default agent is claude
shared deploy [dir] --name NAME --dry-run  # inspect added/changed/removed files
shared deploy [dir] --name NAME   # replace the site's complete static directory
shared list                       # deployed sites with size, views, last deployer
shared open NAME                  # print and open a site URL
shared versions NAME              # a site's saved versions, newest first
shared rollback NAME              # roll back to the newest saved version
shared rm NAME                    # delete a site and all its data
shared backup [file]              # download a gzipped tarball of all server data
```

- Targets resolve in this order: `--server`, `--profile`, `$SHARED_SERVER`,
  nearest `.shared/config.json`, active global profile, then
  `http://localhost:8787`. Invalid configured targets error. Network commands
  accept both flags; `server set-project` saves a project target. Profiles live
  under `shared/config.json` in the platform user config directory.
- **Deploy replaces, not merges.** Deploy deletes remote static files absent
  from the local package; DB documents and uploads survive. Preview first,
  especially from a new checkout. `--dry-run` hashes the bytes deploy would
  send, reads the remote manifest, and updates neither server nor local state.
  Normal deploys print replacement notices to stderr and the URL to stdout. Use
  `--force` only to knowingly overwrite a conflict, never for automatic recovery.
- Successful deploys record source and Git provenance, print the version and
  rollback command, and save a receipt under `.shared/`. They do not commit or
  back up source. Review and commit dirty or untracked files normally. Provenance
  uses a local path, never a credential-bearing Git remote URL.
- `shared init` skips existing files. `--template` selects `basic`, `report`,
  `proposal`, or `dashboard`; the last three are editable static starters, not
  a framework or build step. Proposals include selected-text comments,
  moved-anchor states, and separate decisions. Reports label checklists
  browser-local; dashboards mark values as examples.
- `--agent` selects `claude`, `pi`, `codex`, or `agents` for scaffolded and
  global skills. Installs preserve existing skills unless passed
  `skill install --force`; they report source and hash for `doctor`.
  `shared backup` defaults to `shared-backup-<yyyymmdd-hhmmss>.tar.gz` in the
  current directory. See [verification](docs/verification.md) for safe checks.

## Agent skills

The skills live in [`skills/`](skills/) as ordinary markdown, are embedded in
both binaries, and are served by a running server:

| Endpoint | Returns |
|---|---|
| `GET /skill.md` | the `shared-sites` skill (base host only) |
| `GET /api/skills` | the available skills and their URLs |
| `GET /api/skills/<name>` | one skill as `text/markdown` |
| `GET /api/info` | SDK/server version, served-skill hash, routing, and configured capabilities |

`/skill.md` is base-host only, identifies the URL scheme, and loses to a
same-named site file on site hosts. `shared skill install` uses the server copy,
falling back to its built-in copy if unreachable.

## URL schemes

Choose one URL mode per server:

| Mode | Site URL | Use when |
| --- | --- | --- |
| `subdomain` (default) | `http://<name>.<base-host><port>/` | you control wildcard DNS and a wildcard certificate |
| `path` | `http://<base-host><port><prefix>/<name>/` | you do not: a Tailscale machine name, an IP address, a proxy that routes on the path, a domain one level deep |

```sh
SHARED_URL_MODE=path SHARED_PATH_PREFIX=/s sharedd   # http://host:8787/s/hello/
SHARED_URL_MODE=subdomain sharedd                    # http://hello.host:8787/ (default)
```

Deploy and rollback return each site URL; `/api/sites` includes a `url` field,
and `shared open` uses it. Upload URLs follow the mode. The SDK resolves sites from
their address, so markup and `/api/...` calls stay the same.

### Behind a reverse proxy / tailscale serve

`sharedd` serves HTTP. Behind a TLS proxy, set the client-facing public origin:

```sh
SHARED_ADDR=127.0.0.1:8787 \
SHARED_URL_MODE=path \
SHARED_PUBLIC_URL=https://host.example.ts.net \
  sharedd
```

Set `SHARED_BASE_HOST` to the same host, or it defaults to the public URL's
host. A mismatch fails at startup. Set only scheme and host[:port], with no
path, query, or fragment. One trailing slash is accepted and removed. Use
`http` or `https`; omit port 443. Generated URLs use the public port, not the
listen port. Without a public URL, they follow the listen address. Deploying
`hello` with this setting prints `https://host.example.ts.net/s/hello/`. Forward
the original `Host` header for subdomain routing.

For Tailscale, serve loopback:

```sh
tailscale serve --bg --https=443 http://127.0.0.1:8787
```

`SHARED_PUBLIC_ORIGIN` (NixOS `publicOrigin`) allows a separate internal base
host as a LAN alias, unlike `SHARED_PUBLIC_URL`. It rejects a trailing slash.
If both settings are set, they must identify the same origin or startup fails.

### Subdomain routing

`*.localhost` resolves to `127.0.0.1` without `/etc/hosts`. For a LAN domain,
set `SHARED_BASE_HOST` (for example, `shared.lan`) and wildcard DNS. Per-site DB,
upload, and WS endpoints select sites by the first `Host` label or path
segment. This is not access control: there is no auth, and path-mode sites share
an origin. Deploy names its target with `?site=`; names match
`^[a-z0-9][a-z0-9-]{0,62}$`.

## Client API

```html
<script src="/shared.js"></script>
```

The library scopes requests to the current site. `shared.version` identifies
the SDK contract. TypeScript declarations in `internal/web/shared.d.ts` are
served at `/shared.d.ts`; no frontend build is needed. `subscribe` and `channel`
return close handles; document, identity, upload, and AI operations return
promises. Invalid callback shapes throw synchronously with a usage example.

### shared.db

A JSON document store. Documents get server-managed `id`, `createdAt`, and
`updatedAt` fields.

```js
const posts = shared.db.collection('posts');

const doc  = await posts.create({ title: 'hi', body: '...' });
const all  = await posts.list();                  // sorted by createdAt
const one  = await posts.get(doc.id);
await posts.update(doc.id, { title: 'hello' });
await posts.delete(doc.id);

// realtime: fires on created / updated / deleted
const sub = posts.subscribe({
  onCreate: doc => console.log('created', doc),
  onUpdate: doc => console.log('updated', doc),
  onDelete: doc => console.log('deleted', doc),
});
// sub.close() to stop. On reconnect after a drop, subscribe re-syncs and
// replays any create/update/delete missed while disconnected.
```

### shared.ai

A proxy for OpenAI-compatible chat APIs such as OpenAI and LiteLLM. The key
stays on the server.

```js
const reply = await shared.ai.chat('Summarize this in one line: ...');

// or full control:
const res = await shared.ai.chat('hi', {
  system: 'Be terse.',
  max_tokens: 256,
});

// streaming: pass stream + onToken to receive content deltas as they arrive.
// Still resolves with the full assembled string.
const full = await shared.ai.chat('Write a haiku about the sea.', {
  stream: true,
  onToken: text => process.stdout.write(text),
});
```

Image generation returns a persistent upload URL for the current site:

```js
const { url } = await shared.ai.image('a watercolor fox, minimal');
img.src = url;   // served from /uploads/<site>/<rand>-ai.png

// or with options:
const res = await shared.ai.image({ prompt: 'a logo', size: '512x512' });
```

Set server-side `OPENAI_BASE_URL` and `OPENAI_API_KEY`. Image generation also
needs `SHARED_AI_IMAGE_MODEL` or a per-call `model`; otherwise calls fail.

### shared.uploads

```js
const { url } = await shared.uploads.upload(fileInput.files[0]);
img.src = url;   // served from /uploads/<site>/<rand>-<name>
```

### shared.ws

Per-site broadcast channels. Each message is relayed to every *other* member
of the same channel.

```js
const room = shared.ws.channel('lobby');
room.onMessage(msg => console.log(msg));
room.send('hello everyone'); // sends before open are queued (up to 100)
room.close();
```

### shared.identity

```js
const me = await shared.identity();   // { email, name }
```

Returns the contents of `data/identity.json` if present, otherwise a default
derived from `SHARED_USER` (or `$USER`).

## HTTP API

| Method | Path | Description |
|---|---|---|
| `GET` | `/api/info` | Versions, skill hash, routing, and configured capability booleans; no credentials or upstream calls |
| `GET` | `/api/manifest?site=N` | Sorted paths, sizes, SHA-256 hashes, and version; missing site is version 0 with no files |
| `POST` | `/api/deploy?site=N` | Gzipped site tarball → `{"site","url","version","provenance"}`; 409 on version conflict |
| `POST` | `/api/rollback?site=N` | Restore the newest saved version → `{"site","url","version"}` |
| `GET` | `/api/versions?site=N` | `{"current":{"seq","time","deployer","source"},"versions":[{"timestamp"}]}`, newest first |
| `GET` | `/api/sites` | `{"sites":[{"name","updatedAt","bytes","views","deployer","deploys"}]}` (`bytes` is on-disk size) |
| `DELETE` | `/api/sites/{name}` | Remove a site and all its data → `{"deleted":true}` |
| `GET` | `/api/export` | Streams a gzipped archive of all server data |
| `GET` | `/api/db/{col}` | `{"docs":[...]}` |
| `POST` | `/api/db/{col}` | JSON body → created doc (201) |
| `GET` | `/api/db/{col}/{id}` | Doc, or 404 `{"error":...}` |
| `PUT` | `/api/db/{col}/{id}` | JSON body → updated doc |
| `DELETE` | `/api/db/{col}/{id}` | `{"deleted":true}` |
| `GET` | `/api/db/{col}/subscribe` | WebSocket; pushes `{"type","doc"}` events |
| `POST` | `/api/ai/chat` | `{"messages",...}` → `{"content","model","stop_reason"}`; with `"stream":true` streams OpenAI SSE |
| `POST` | `/api/ai/image` | `{"prompt","model?","size?"}` → `{"url"}` (201, saved to site uploads) |
| `POST` | `/api/uploads` | multipart field `file` → `{"url"}` (201) |
| `GET` | `/api/identity` | `{"email","name"}` |
| `GET` | `/api/ws?channel=C` | WebSocket broadcast channel |

Per-site endpoints use the subdomain or `<prefix>/<site>/api/...` in path mode.
Platform endpoints stay at root; site-specific calls name sites explicitly.

## Environment variables

| Variable | Default | Purpose |
|---|---|---|
| `SHARED_ADDR` | `:8787` | Listen address |
| `SHARED_DATA` | `./data` | Data directory |
| `SHARED_BASE_HOST` | `localhost` | Base host for both URL schemes |
| `SHARED_URL_MODE` | `subdomain` | `subdomain` (per-site host) or `path` (per-site path prefix) |
| `SHARED_PATH_PREFIX` | `/s` | Prefix for path mode; sites live at `<prefix>/<site>/` |
| `SHARED_PUBLIC_ORIGIN` | unset | Canonical external HTTP(S) origin for generated URLs; no path or credentials |
| `SHARED_PUBLIC_URL` | — | Origin clients use when a TLS proxy fronts sharedd, e.g. `https://host.example.ts.net`; scheme + host[:port], no path. Must match `SHARED_BASE_HOST` |
| `SHARED_KEEP_VERSIONS` | `3` | Prior deploys to keep per site for rollback; `0` disables versioning |
| `OPENAI_BASE_URL` | — | OpenAI-compatible base URL (e.g. `http://llm.example/v1`); enables `/api/ai/chat` |
| `OPENAI_API_KEY` | — | API key/token for the above (e.g. LiteLLM master key) |
| `SHARED_AI_MODEL` | `claude-opus-4-8` | Default AI model (e.g. `zen/kimi-k2.6`) |
| `SHARED_AI_IMAGE_MODEL` | — | Model for `/api/ai/image` (e.g. `gpt-image-1`); required unless passed per request |
| `SHARED_AI_RATE` | `30` | Per-site AI requests/min (burst 10); `0` disables the limiter |
| `SHARED_USER` | `$USER` | Name/email for the default identity |

## Data layout

```
data/
  sites/<name>/            deployed static files, one dir per site
  versions/<site>/<ts>/    prior deploys kept for rollback, named by unix time
  db/<site>/<col>.json     document store, one JSON file per collection
  uploads/<site>/          uploaded files
  meta/<site>.json         deploy history + view counts
  identity.json            optional identity override: {"email","name"}
```

Data uses plain files; back it up with your usual tools.

## Deletion and rollback

Each deploy moves the previous site to `versions/<site>/<unix-timestamp>/` and
keeps `SHARED_KEEP_VERSIONS` versions (default `3`; `0` disables versioning).

```sh
shared versions mysite    # list saved versions, newest first
shared rollback mysite     # swap in the newest version; the current one is
                           # kept as a new version, so rollback is reversible
shared rm mysite           # delete the site, its db, uploads, and versions
```

`shared rm` (or `DELETE /api/sites/<name>`) removes everything for a site and
evicts its in-memory collection state, closing any open subscriptions.

## Deploy attribution and overwrite protection

Deploys and rollbacks record sequence, time, and deployer in
`meta/<site>.json`. The CLI sends `X-Shared-Deployer` with the deployed
folder's Git email and machine (`you@example.com (user@hostname)`), or just
`user@hostname` without Git. `shared list` and `shared versions` show the last
deployer.

The CLI sends the version from `.shared/state.json` (never uploaded) as
`X-Shared-Prev-Version`. On conflict, the server returns 409 with the deployer's
identity. The CLI asks before overwriting:

```
hello was deployed by alice@host at 2026-07-14T23:40:23Z since your last deploy — overwrite? [y/N]
```

Without local state, the CLI asks who deployed last and warns if it was not
you. `--force` or `X-Shared-Force: 1` skips both checks. Requests without
`X-Shared-Prev-Version` (curl or older CLIs) are accepted unchecked.

## Metrics

The server counts HTML `GET`s, excluding assets and API calls. It flushes
in-memory batches to `meta/<site>.json` every 30 seconds, keeps daily counts for
30 days, and shows totals in `shared list`, the homepage, and `GET /api/sites`.
