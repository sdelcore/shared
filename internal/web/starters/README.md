# Static starter templates

`web.StarterFiles(name)` returns the relative file paths and bytes for `basic`, `report`, `proposal`, or `dashboard`. The caller should create directories as needed and skip paths that already exist; these starters never replace user files.

- `basic` is exactly the existing `InitIndexHTML` scaffold.
- `report` is a static answer-first brief. Its checklist is browser-local only; the page does not claim to persist it.
- `proposal` keeps decisions (`proposal-decisions`) separate from comments (`proposal-comments`) in `shared.db`. It creates no records automatically. Comments are created only after explicit save; subscriptions are closed on page exit. This service has no authentication, so site data is accessible to anyone who can reach the server.
- `dashboard` contains prominent example-only values and makes no database, AI, or live-measurement calls.

## Validation checklist

Before sharing a customized starter:

- Replace all prompt/example content, links, timestamps, and statuses; verify sources and measurements rather than carrying sample claims forward.
- Check at narrow mobile width and at 200% zoom; long identifiers, URLs, and values should wrap without horizontal page scrolling.
- Navigate with keyboard only; verify focus visibility, form labels, status announcements, and that no action depends on color alone.
- Inspect the page with images/SVG unavailable and confirm each diagram's meaning remains present in text; check print layout and reduced-motion settings.
- For proposal edits, preserve section IDs and test comments after changing nearby prose, repeating quoted text, deleting the quote, and removing a section. Moved/orphaned labels must be reviewed; never assume an old anchor still points to the intended passage.
- Proposal persistence/reconnect behavior needs an authorized disposable site or local instance for a real save/reload/two-client test. Static tests do not prove the service or browser integration works.

## Tests

From the repository root, run `GOPATH="$HOME/go" go test ./internal/web` and `node --test internal/web/starters/proposal/review.test.cjs`. The Node tests cover only the pure anchor helper; they are not browser or persistence tests.
