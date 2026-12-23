# Verify a shared site

Choose feature checks. Shared has no auth. Test privately on a local
instance or authorized disposable site, never in a live collection just to
check reachability. Static briefs need no DB writes or AI calls.

## Before deployment

```sh
shared doctor
shared deploy ./site --name mysite --dry-run
```

Confirm server, site name, and removed files. Deploy replaces static files but
does not commit source. Check Git status and keep source, assets, and
measurements in the intended repository. Compare the installed skill with
`/skill.md` and `doctor`'s hash before updating it.

## Readable page acceptance

- State purpose, audience, status, conclusion, and next action on the first
  screen. Label examples, measurements, estimates, assumptions, proposals, and
  pending work. Keep sources and measurement timestamps near claims.
- Keep prose near 65-80 characters per line, with readable sizes and contrast,
  including disabled states. Test 320, 390, 768, and 1280 CSS pixels, 200% zoom,
  and long titles, URLs, IDs, and names. Code and tables may scroll; pages must
  not scroll horizontally by accident.
- Show an example before the architecture diagram. Give diagrams text
  equivalents; keep SVG labels inside boxes at narrow widths. Keep background
  and evidence from burying the answer. Add expand-all for collapsible content
  hidden from browser search.
- Use Tab and Shift-Tab to reach controls and check visible focus. Name buttons
  and associate labels and errors programmatically. Check that Enter and Space
  activate controls and Escape dismisses UI. Check comments without text
  selection, print output, and reduced motion.
- Report the URL, source path, checks run, and gaps. HTTP 200 alone does not
  prove rendering or interaction. Preserve the site's design; these checks are
  not an accessibility audit.

## Static brief or dashboard

1. Check console/network errors, source links, assets, long values, narrow
   layouts, and keyboard use. Distinguish example values from measurements.
   Label `localStorage` checklists browser-local, not shared state.
2. Reload for persistence. Skip unused DB/AI calls. Inspect the deploy preview;
   deploy only when authorized. Use its printed URL. If public links exist,
   check a bookmarked asset after replacement.

## Interactive review page

Use a local instance or disposable site approved for writes.

1. Add section and selected-text comments by keyboard; confirm quotes highlight.
2. Reload and open another tab. Confirm comment, resolution, and decision
   changes persist in both without duplicate threads.
3. Change prose but keep the section ID. Resolve an anchor only if saved quote
   and context still identify the passage.
4. Remove or duplicate the passage, or change its section. Keep the thread with
   a moved or ambiguous state; never attach it elsewhere.
5. Disconnect and reconnect. Check missed-event resync and that closing the view
   releases subscriptions. Check missing-backend and failed-write messages.
6. Remove only test records you created, or remove the disposable site.

Mocked browser tests cover layout and controls, not real routing, persistence,
WebSocket scoping, or reconnect behavior.

## AI features

`shared doctor` reports configuration without contacting upstream services.
Configured does not mean reachable. Generate only when required and when both
target and cost are approved. Check loading, streaming, errors, and rate limits.
Keep API keys out of site files and data. General tests must work without credentials.

## Local platform smoke test

Use temporary data and a fresh site name, not your normal daemon. For example:

```sh
go build -o /tmp/shared-check/ ./cmd/...
export SHARED_DATA="$(mktemp -d)"
SHARED_ADDR=127.0.0.1:18787 SHARED_BASE_HOST=localhost \
  SHARED_URL_MODE=path /tmp/shared-check/sharedd
```

In another terminal, with an explicit server target:

```sh
/tmp/shared-check/shared doctor --server http://localhost:18787
/tmp/shared-check/shared init /tmp/shared-check/proposal --template proposal
/tmp/shared-check/shared deploy /tmp/shared-check/proposal --name review-check \
  --server http://localhost:18787 --dry-run
/tmp/shared-check/shared deploy /tmp/shared-check/proposal --name review-check \
  --server http://localhost:18787
# Open the printed /s/review-check/ URL and exercise the checks above.
/tmp/shared-check/shared versions review-check --server http://localhost:18787
```

Repeat in subdomain mode for host scoping. Keep server, profile, and project
config temporary. For conflict protection, deploy from two source directories,
advance one version, and confirm the other refuses unattended replacement.
Keep test data until done; stop only your daemon and remove only temporary data
you created.

## Repository checks

Node 22+ runs dependency-free SDK and starter contract tests; Go covers HTTP,
manifests, provenance, profiles, and deploy helpers. No package manager or
frontend build is needed.

```sh
go vet ./...
go test ./...
go test -race ./...
node --test
for os in linux windows darwin; do
  CGO_ENABLED=0 GOOS="$os" go build -o /tmp/shared-check/build-$os/ ./...
done
nix build
```

CI runs Go, Node, cross-build, and Nix checks. The optional dependency-free
browser test builds both binaries, starts an isolated daemon and Chrome profile,
deploys starters and hello, checks 320/390/768/1280-pixel layouts, and tests
two-tab comments, decisions, moved anchors, checklist persistence, and SDK cleanup:

```sh
node scripts/browser-smoke.cjs
# If Chrome is not on PATH:
CHROME_BIN=/path/to/chromium node scripts/browser-smoke.cjs
```

The test uses temporary HOME, config, and data, cleans them up, makes no AI
calls, and never connects to your daemon. Chrome or Chromium is optional. These
tests do not prove screen-reader support or a full accessibility audit.
