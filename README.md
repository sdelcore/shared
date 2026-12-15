# shared

One small Go server that hosts many static sites — subdomain per site, or path
per site when the host cannot do wildcard names — a whole-site replacement deploy flow, and
a batteries-included client-side JS API — a document DB with realtime
subscriptions, an AI chat proxy, file uploads, websocket channels, and identity.
Drop a `<script src="/shared.js">` into any page and go.

**No auth. Single user, trusted network only.** Anyone who can reach the port
can read and write everything. Run it on your LAN or behind a VPN, not the
open internet.

## Attribution

This project is a self-hosted reimplementation of the ideas behind
[Quick](https://shopify.engineering/quick), Shopify's internal hosting platform
that "lets anyone at Shopify ship a site in seconds." The architecture
(deliberately simple single-server hosting, FTP-style deploys, a fixed client
API with db/ai/uploads/websockets/identity, no permissions by design) comes
from their engineering write-up; this codebase is an independent from-scratch
implementation for personal use, and is not affiliated with Shopify.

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

The homepage at `http://localhost:8787` lists all deployed sites, each with its
on-disk size and last-updated time. Each site card also has a `×` button that
deletes the site and all its data (same as `shared rm`).

## Install

Two parts: `sharedd`, the server you host on one Linux box on your network,
and `shared`, the CLI you run from any machine to deploy to it. The server
only ships for Linux; the CLI ships for Linux and Windows.

### Hosting the server

**NixOS / Nix.** The flake packages both binaries:

```sh
nix profile install github:sdelcore/shared
```

On NixOS, use the bundled module instead — it runs `sharedd` as a hardened
systemd service with state in `/var/lib/shared`:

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

Or build from source. This needs Go 1.24+, which is newer than what Ubuntu
24.04's apt ships — install it from [go.dev/dl](https://go.dev/dl/):

```sh
CGO_ENABLED=0 go install github.com/sdelcore/shared/cmd/...@latest
```

The binaries are pure Go and fully static; nothing else is required. To run
the server under systemd, drop this in `/etc/systemd/system/shared.service`:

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

Any machine on the network can deploy to the server; point the CLI at it with
`--server` or `$SHARED_SERVER` (default `http://localhost:8787`).

**Linux / macOS.** The linux release tarball above includes the CLI, or:

```sh
go install github.com/sdelcore/shared/cmd/shared@latest
```

**Windows** (CLI only — the server is not supported on Windows). Download
`shared_<version>_windows_amd64.zip` (or `arm64`) from the
[releases page](https://github.com/sdelcore/shared/releases), unzip
`shared.exe` somewhere on `PATH`, and set the server once:

```powershell
setx SHARED_SERVER http://shared.example
shared list
```

**Or let your agent do it.** The repo ships an
[install-shared-cli](skills/install-shared-cli/SKILL.md) agent skill that
picks the right method for the current OS. A running server serves it, so no
clone is needed:

```sh
# Claude Code
mkdir -p ~/.claude/skills/install-shared-cli
curl -sfo ~/.claude/skills/install-shared-cli/SKILL.md \
  "$SHARED_SERVER/api/skills/install-shared-cli"
```

## CLI

The `shared` binary talks to the server over HTTP. Use a named server profile
or pass `--server`; `shared doctor` shows exactly which target was selected.
No diagnostic command generates AI requests or writes test documents.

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

Server selection is explicit `--server`, explicit `--profile`, `$SHARED_SERVER`,
the nearest project `.shared/config.json`, the active global profile, then
`http://localhost:8787`. An invalid configured target is an error, not permission
to silently deploy somewhere else. Every network command accepts `--server`
and `--profile`; `server set-project` records a project target. Profile settings
live in the platform user configuration directory under `shared/config.json`.

**Deploy replaces, it does not merge.** Remote static files missing from the
local package are removed. Database documents and uploads are separate and
survive a replacement. Preview before replacing a site, particularly from a
new checkout. `--dry-run` hashes the same packaged bytes that a deploy would
send, reads the remote manifest, and does not deploy or update local deploy
state. Ordinary deploys print a replacement/removal notice to stderr while
preserving the URL on stdout. Use `--force` only after explicitly deciding to
overwrite a conflicting deployment; do not use it as automatic error recovery.

A successful deployment records source-directory and Git provenance, reports
its deployment version and rollback command, and saves a local receipt under
`.shared/`. This does not commit or back up your source. Review untracked/dirty
source and commit it through your normal workflow before treating a deliverable
as safely stored. Repository provenance is a local path, never a credential-
bearing Git remote URL.

`shared init` skips existing files. `--template` chooses `basic`, `report`,
`proposal`, or `dashboard`; the last three are editable plain-static starting
points, not a framework or a build step. The proposal includes selected-text
comments, explicit moved-anchor states, and separately stored decisions. The
report's checklist is labeled browser-local; dashboard values are explicitly
examples until replaced with your measurements.

`--agent` chooses `claude`, `pi`, `codex`, or the shared `agents` convention for
both scaffolded and globally installed skills. Existing skill files are not
overwritten unless `skill install --force` is explicit. Installs report their
source and content hash so `doctor` can identify a stale or built-in copy.
`shared backup` defaults to `shared-backup-<yyyymmdd-hhmmss>.tar.gz` in the
current directory. See [verification](docs/verification.md) for proportional,
safe checks and a readable-page acceptance checklist.

## Agent skills

The skills live in [`skills/`](skills/) as ordinary markdown, are embedded in
both binaries, and are served by a running server:

| Endpoint | Returns |
|---|---|
| `GET /skill.md` | the `shared-sites` skill (base host only) |
| `GET /api/skills` | the available skills and their URLs |
| `GET /api/skills/<name>` | one skill as `text/markdown` |
| `GET /api/info` | SDK/server version, served-skill hash, routing, and configured capabilities |

`/skill.md` is served on the base host only. On a site host that path belongs
to the site, so a deployed file of the same name still wins.

`shared skill install` fetches from the server first and falls back to its
built-in copy when the server is unreachable. The reason: an agent then reads
the skill for the server it is deploying to, not the one the CLI was built
from.

## URL schemes

A site is addressed one of two ways, chosen for the whole server:

| Mode | Site URL | Use when |
| --- | --- | --- |
| `subdomain` (default) | `http://<name>.<base-host><port>/` | you control wildcard DNS and a wildcard certificate |
| `path` | `http://<base-host><port><prefix>/<name>/` | you do not: a Tailscale machine name, an IP address, a proxy that routes on the path, a domain one level deep |

```sh
SHARED_URL_MODE=path SHARED_PATH_PREFIX=/s sharedd   # http://host:8787/s/hello/
SHARED_URL_MODE=subdomain sharedd                    # http://hello.host:8787/ (default)
```

Everything else follows the mode without configuration: `shared deploy` and
`shared rollback` print the site's real URL, `/api/sites` carries a `url` per
site, `shared open` reads that URL back from the server, the home page links each
site at its own address, upload URLs come back under the right prefix, and the
skill served at `/skill.md` says which scheme the server uses. A page's markup is
the same either way — the SDK resolves the site from the page's own address, so
`<script src="/shared.js"></script>` and every `/api/...` call land on the right
site.

### Behind a reverse proxy / tailscale serve

`sharedd` serves plain HTTP on a listen address. Put a TLS proxy in front of it
and the listen address stops describing how clients reach the server, so tell it
the origin that they actually use:

```sh
SHARED_ADDR=127.0.0.1:8787 \
SHARED_URL_MODE=path \
SHARED_PUBLIC_URL=https://host.example.ts.net \
  sharedd
```

Set `SHARED_BASE_HOST` to the same host (`host.example.ts.net`); when it is unset
it defaults to the public URL's host, and a value that disagrees with it is a
startup error rather than a silently wrong URL. With that running, a deploy of
`hello` prints `https://host.example.ts.net/s/hello/`, `/api/sites` states the
same URL, `shared open hello` opens it, and `/skill.md` names it.

The value is scheme plus host[:port] only — no path, query or fragment; a single
trailing slash is accepted and dropped. The scheme is `https` or `http`, the port
is optional (leave it off for 443), and the listen port no longer appears in any
stated URL. Unset, every URL is exactly what the listen address implies.

Behind Tailscale, a serve rule to loopback is all the proxy you need:

```sh
tailscale serve --bg --https=443 http://127.0.0.1:8787
```

The proxy must pass the original `Host` header through: in subdomain mode the
site is read from it, and path mode routes on the path regardless.

`SHARED_PUBLIC_ORIGIN` (NixOS `publicOrigin`) is also supported. Unlike the
legacy `SHARED_PUBLIC_URL` setting, it can keep a separate internal base host
as a LAN alias. It accepts no trailing slash. If both settings are supplied,
they must identify the same origin; conflicting settings are a startup error.

### Subdomain routing

Each site lives at `http://<name>.<base-host><port>/`. Modern browsers resolve
any `*.localhost` name to `127.0.0.1` without `/etc/hosts` entries, so
`http://hello.localhost:8787` just works out of the box. To serve under a real
domain on your LAN, set `SHARED_BASE_HOST` (e.g. `shared.lan`) and point a
wildcard DNS record at the box.

Per-site data endpoints (db, uploads, ws) use the requesting site — the first
label of the `Host` header in subdomain mode, the segment under the path prefix
in path mode. This avoids accidentally mixing data, but is not an authorization
boundary: the platform has no auth, and path-mode sites share a browser origin. The deploy endpoint takes its target from `?site=`. Site names
must match `^[a-z0-9][a-z0-9-]{0,62}$`.

## Client API

Every site can load the shared client library:

```html
<script src="/shared.js"></script>
```

The library scopes everything to the current site automatically. `shared.version`
identifies the SDK contract, and `internal/web/shared.d.ts` supplies TypeScript
and editor declarations, also served at `/shared.d.ts`, without requiring a frontend build. Synchronous methods
such as `subscribe` and `channel` return close handles; document, identity,
upload, and AI operations return promises. Invalid callback shapes produce an
error with a correct usage example rather than a silently inactive listener.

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

A proxy to an OpenAI-compatible chat API (OpenAI, or a gateway like LiteLLM) —
your key stays on the server.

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

Requires `OPENAI_BASE_URL` and `OPENAI_API_KEY` to be set on the server;
image generation also needs `SHARED_AI_IMAGE_MODEL` (or a `model` in the call).
Otherwise calls fail with an error message.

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
| `GET` | `/api/info` | Read-only versions, skill hash, routing/origin, and configured feature booleans; no credentials or upstream calls |
| `GET` | `/api/manifest?site=N` | Read-only sorted file paths, sizes, SHA-256 hashes, and current version; missing site is version 0 with no files |
| `POST` | `/api/deploy?site=N` | Body: gzipped tarball of site dir → `{"site","url","version","provenance"}`; 409 on version conflict (see below) |
| `POST` | `/api/rollback?site=N` | Restore the newest saved version → `{"site","url","version"}` |
| `GET` | `/api/versions?site=N` | `{"current":{"seq","time","deployer","source"},"versions":[{"timestamp"}]}`, newest first |
| `GET` | `/api/sites` | `{"sites":[{"name","updatedAt","bytes","views","deployer","deploys"}]}` (`bytes` = total on-disk size) |
| `DELETE` | `/api/sites/{name}` | Remove a site and all its data → `{"deleted":true}` |
| `GET` | `/api/export` | Streams a gzipped tarball of the entire data directory |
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

Per-site endpoints (db, uploads, ws) take the site from the request's subdomain,
or from the segment under the path prefix in path mode (`/s/<site>/api/...`). The
platform endpoints (info, manifest, deploy, sites, versions, rollback, export, skills) stay at the
root and name their site explicitly.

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

Everything is plain files — back it up with whatever you already use.

## Deletion and rollback

Each replacement deploy moves the previous site into
`versions/<site>/<unix-timestamp>/` and prunes to the newest
`SHARED_KEEP_VERSIONS` (default 3; set `0` to just discard the old copy).

```sh
shared versions mysite    # list saved versions, newest first
shared rollback mysite     # swap in the newest version; the current one is
                           # kept as a new version, so rollback is reversible
shared rm mysite           # delete the site, its db, uploads, and versions
```

`shared rm` (or `DELETE /api/sites/<name>`) removes everything for a site and
evicts its in-memory collection state, closing any open subscriptions.

## Deploy attribution and overwrite protection

Every deploy and rollback is recorded in `meta/<site>.json` with a sequence
number, timestamp, and deployer identity, sent by the CLI as
`X-Shared-Deployer`: the git email configured for the deployed directory plus
the machine, e.g. `you@example.com (user@hostname)`, or just `user@hostname`
without git. `shared list` and `shared versions` show who deployed last.

Deploys are also guarded against accidental overwrites, git
`--force-with-lease` style: the CLI remembers the version it last deployed
(in `.shared/state.json` next to the site, never uploaded) and sends it as
`X-Shared-Prev-Version`. If someone else deployed in between, the server
answers 409 with their identity and the CLI asks before overwriting:

```
hello was deployed by alice@host at 2026-07-14T23:40:23Z since your last deploy — overwrite? [y/N]
```

With no local state (fresh checkout, new machine) the CLI instead asks the
server who deployed last and warns if it wasn't you. `--force` (or the
`X-Shared-Force: 1` header) skips both checks; requests without a
prev-version header (curl, older CLIs) are accepted unchecked.

## Metrics

The server counts page views per site — `GET` requests for HTML documents,
not assets or API calls — batched in memory and flushed to `meta/<site>.json`
every 30 seconds, with per-day buckets kept for 30 days. Totals show up in
`shared list`, on the homepage, and in `GET /api/sites`.
