# Verify A Shared Site

Choose checks for the feature being delivered. A static research brief does not
need a document write or an AI generation. Shared has no authentication: keep
private tests on a local instance or an explicitly authorized disposable site.
Never create test records in a live collection just to check reachability.

## Before Deployment

```sh
shared doctor
shared deploy ./site --name mysite --dry-run
```

Confirm the selected server, the exact site name, and every removed file. Deploy
replaces all static files, not just the ones changed locally. It does not commit
source. Check Git status and keep the source directory, assets, and measurements
in the intended repository before calling the deliverable backed up.

The skill installed for your agent can differ from the target server. Read the
server's `/skill.md` and compare the hash shown by `doctor`; do not overwrite an
installed skill without choosing to update it.

## Readable Page Acceptance

- The first screen says what this is, who it is for, its current status, the
  conclusion, and the next decision or action. Examples are labeled examples.
- Main prose has a comfortable reading width (roughly 65-80 characters), readable
  body and label sizes, and enough contrast in normal and disabled states.
- A concrete example explains the flow before the full architecture diagram.
  Every diagram has a text equivalent; SVG labels fit their boxes at narrow widths.
- Verified measurements, estimates, assumptions, proposals, and pending work are
  visibly different. Sources and measurement timestamps stay near the claims.
- Background, alternatives, and raw evidence do not bury the answer. Collapsible
  material has an expand-all route when browser search would otherwise miss it.
- Test at 320, 390, 768, and 1280 CSS pixels, at 200% zoom, and with long titles,
  URLs, identifiers, and names. Intentional code/table scrolling is fine;
  accidental whole-page horizontal scrolling is not.
- Tab and Shift-Tab reach every control with visible focus. Buttons have useful
  names; input labels and errors are programmatically associated. Enter/Space
  activate controls, Escape closes dismissible UI, and selection is not the only
  way to comment. Check print output and reduced-motion preferences too.
- Completion reports give the actual URL, source path, what was exercised, and
  what remains untested. An HTTP 200 alone is not a rendering or interaction test.

These are useful acceptance checks, not a substitute for an accessibility audit.
Preserve an existing site's design language rather than imposing a new template.

## Static Brief Or Dashboard

1. Open the actual page and inspect console and network errors. Check source
   links, relative assets, long values, narrow layouts, and keyboard interactions.
2. Check that examples cannot be mistaken for live measurements and that a
   localStorage checklist is clearly labeled browser-local, not shared state.
3. Reload and check the intended persistence. Do not make DB or AI calls when
   the page does not use them.
4. Inspect the deploy preview, deploy once authorized, then use the printed URL.
   Check an existing bookmarked asset when replacing a site with public links.

## Interactive Review Page

Use a local instance or a disposable site approved for test writes.

1. Add a section comment using the keyboard. Add a selected-text comment with
   nearby context; check the quoted passage is highlighted.
2. Reload and open another tab. Confirm creation, resolution, and decision changes
   persist and appear in both tabs without duplicate threads.
3. Change surrounding prose while preserving the section ID. The anchor should
   resolve only when the saved quote/context still identifies the passage.
4. Remove or duplicate the passage or change its section. The thread must remain
   available with a moved/ambiguous anchor state, never silently attach elsewhere.
5. Disconnect and reconnect. Check missed events resync and closing the view
   releases subscriptions. Test missing backend and failed-write messages.
6. Remove only the test records you created, or remove the disposable site.

A browser test using a mocked SDK can validate layout and controls, but does not
validate real routing, persistence, WebSocket scoping, or reconnect behavior.

## AI Features

`shared doctor` reports configuration without contacting the upstream service.
A configured feature is not a guarantee that a gateway/model is reachable.
Run a generation only if the feature requires it and the target/cost is
approved. Check loading, streaming, errors, and rate-limit handling; do not put
API keys in site files or data. General tests must work without credentials.

## Local Platform Smoke Test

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

Repeat in subdomain mode to check host scoping. Keep server/profile/project
configuration for these tests in temporary directories. To test conflict
protection, deploy from two separate source directories, advance the server
version from one, and confirm the other refuses unattended replacement.
Retain the test directory until verification is complete; stop only the daemon
you started and remove only the temporary data you created.

## Repository Checks

No package manager or frontend compilation is needed. Node 22+ runs dependency-
free SDK and starter contract tests; Go covers HTTP, manifests, provenance,
profiles, and deployment helpers.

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

CI runs Go checks, Node contract tests, cross-builds, and the Nix package build.
A dependency-free optional real-browser test builds both binaries, starts its
own loopback daemon and isolated Chrome profile, deploys all starters and the
hello example, checks 320/390/768/1280-pixel layouts, and exercises real two-tab
comments, decisions, moved anchors, local checklist persistence, and SDK cleanup:

```sh
node scripts/browser-smoke.cjs
# If Chrome is not on PATH:
CHROME_BIN=/path/to/chromium node scripts/browser-smoke.cjs
```

It uses temporary HOME/config/data directories, removes them after the run, and
makes no AI calls. It does not connect to your normal daemon. Chrome/Chromium is
optional; Node contract tests and the Go suite do not require it. Real-browser
checks do not establish screen-reader support or a complete accessibility audit;
do not claim those from unit, mocked-SDK, or layout results alone.
