# Static starter templates

`web.StarterFiles(name)` returns relative paths and file bytes for `basic`,
`report`, `proposal`, or `dashboard`. Create directories as needed and skip
existing paths. Starters never replace user files.

- `basic` is exactly the existing `InitIndexHTML` scaffold.
- `report` is a static answer-first brief. Its checklist is browser-local only; the page does not claim to persist it.
- `proposal` stores decisions (`proposal-decisions`) separately from comments (`proposal-comments`) in `shared.db`. It creates no records automatically. It creates comments only after an explicit save and closes subscriptions on page exit. The service has no authentication, so anyone who can reach the server can access site data.
- `dashboard` contains prominent example-only values and makes no database, AI, or live-measurement calls.

## Validation checklist

Before sharing a customized starter:

- Replace all prompt and example content, links, timestamps, and statuses. Verify
  sources and measurements instead of carrying sample claims forward.
- Check the page at narrow mobile widths and 200% zoom. Long identifiers, URLs,
  and values should wrap without horizontal page scrolling.
- Navigate with the keyboard. Check focus visibility, form labels, and status
  announcements. Make sure color is not the only way to identify an action.
- Disable images and SVG. Confirm that text still explains each diagram. Check
  print layout and reduced-motion settings.
- For proposal edits, preserve section IDs. Test comments after you change nearby
  prose, repeat quoted text, delete the quote, or remove a section. Review moved
  or orphaned labels. Do not assume an old anchor still points to the right text.
- Test proposal persistence and reconnect behavior on an authorized disposable
  site or local instance. Save, reload, and check from two clients. Static tests
  do not prove that the service or browser integration works.

## Tests

From the repository root, run `GOPATH="$HOME/go" go test ./internal/web` and `node --test internal/web/starters/proposal/review.test.cjs`. The Node tests cover only the pure anchor helper; they are not browser or persistence tests.
