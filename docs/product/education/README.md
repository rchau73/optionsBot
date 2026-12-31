# In-product education (E11)

Index of the education material.
- `education-screens.md` (#1028): the spec the E11 prototype is built from: where tips, videos, risk notes and empty states appear, their states, phone and accessibility rules, and the UI stories that follow.
  - `tests/education_screens_test.go` fails, naming it, on a menu page, video, risk note, event or empty-state panel the spec does not place.
- `video-storyboards.md`: the how-to videos, one `video.<id>` section each. Eleven: the nine of the monitor's pages and settings, then `video.read_usdc_bot` (a SOL or XRP bot, in USDC; #969) and `video.notifications` (the bell; #948). None is recorded yet.
- `recording-kit.md` (#935): the recording sheet of the first three videos (`video.read_summary`, `video.margin_bar`, `video.position_worst_case`): the demo scenario, the shots with seconds and voice-over, the pre-flight list and what not to show.
  - `tests/videos_coverage_test.go` fails, naming the video id, when a sheet's shots add up to over 90 s, its voice-over differs from its caption file or breaks the plain-words rules; and when `videos.json` says `recorded` with no file URL, no caption text or over 90 s, or `storyboard` with a file URL.
- `comprehension-test.md`: the protocol that measures whether the tips and videos work.
  - `comprehension-run-sheet.md` (#1048): how to run a round, starting with `scripts/usability_round.sh comprehension`; its prompts are the protocol's word for word.
  - `comprehension-sheet.csv` is the score sheet to copy, `comprehension-sheet-example.csv` a synthetic filled one; `scripts/product/comprehension_score.py` scores it (how: `comprehension-test.md` section 6a).
  - `comprehension-example.csv` is a synthetic table per tip key, the script's other input (#718).
- `empty-states.md`: the copy of every monitor panel with no data.
- `tips.json`: a plain-words tip for every tunable setting (#492): meaning, unit, what raising it does to risk and to income, a video id where one fits.
  - Core-policy settings say a change needs the product owner.
  - Keys are the catalogue's (`config.Tunables()`), in alphabetical order.
  - Glossary terms are their own tips (`short` and `risk_income` in `frontend/content/glossary.json`).
  - The futures hedge's terms (coin delta, perpetual, inverse perpetual, hedge band, hedge vs shed, hedge unavailable, kill switch perpetual) are glossary tips; `TestTips_EveryHedgeTermHasATip` (#681) names a hedge term with no tip or no "testnet" in it. A new hedge term goes in its `hedgeTerms` list.
  - `tests/tips_coverage_test.go` fails on a tunable or glossary term with no tip, a sentence over 25 words, a jargon word with no glossary entry, or a promised return; it names the key or term.
  - The monitor serves it since #588: `GET /api/help/tips` (`frontend/docs/api-routes.md`) and `frontend/lib/tips.js`. No screen uses the route yet; the first one comes after the epic's prototype is approved.
  - The monitor image is built from `frontend/` alone, so it reads a copy, `frontend/content/tips.json`.
    After editing this file run `cp docs/product/education/tips.json frontend/content/tips.json`; `frontend/__tests__/tips-route.test.js` fails on a stale copy.
- `parameter-tips.md` (#1115): the audit of `config.Tunables()` against the tips, the lab settings and the tip placement (all 22 covered), and the checks on them.
  - `tests/parameter_tips_audit_test.go` fails, naming the key, when its table lacks a tunable or lists a gone one; a range quoted in a tip must equal the catalogue's (`tests/tips_coverage_test.go`).
- `videos.json`: the manifest of the how-to videos (#611), one entry per `video.<id>` section of the storyboards, keys in alphabetical order.
  - Each entry has `captions` (path), `duration_sec` (planned, at most 90), `id`, `status` (`storyboard` or `recorded`), `task` (one task), `tips` (the tip keys that link it) and `title`. No file URL while a video is unrecorded.
  - `captions/<id>.vtt`: one caption file per video, built from the storyboard's captions.
  - `tests/videos_coverage_test.go` fails on a storyboard with no entry, an entry with no storyboard, a tip whose video id is missing or does not list it, and a caption sentence over 25 words, with a jargon word with no glossary entry or a promised return; it names the id.
  - The monitor serves it: `GET /api/help/videos` (`frontend/docs/api-routes.md`) and `frontend/lib/videos.js`. No screen uses it yet.
  - The image reads a copy: after editing run `cp docs/product/education/videos.json frontend/content/videos.json`; `frontend/__tests__/videos-route.test.js` fails on a stale copy.

- `tip-placement.md` (#728): per monitor page, the glossary terms and settings it shows, the tip key and video for each and the spot; the roles that see the page; the terms and settings on no page, each with a reason.
  - `tests/tip_placement_test.go` fails, naming the page and the key, on a menu page with no section, a term or setting with no tip, a video id missing from `videos.json`, a key out of alphabetical order, and a term or setting neither placed nor listed.
  - A new menu page, glossary term or tunable needs its row there in the same PR. No screen uses the map yet.

## Numbers in the help (#981)

Every figure written in digits in the glossary, the tips, the video titles, tasks and captions, the empty states, the confirm notes and the monitor guide has a line in `tests/testdata/help_numbers.json`.
The line quotes the words around the figure and says where it comes from:
- a setting of the effective BTC and ETH configs (`config:`, or `btc:` and `eth:` where they differ and the sentence names both),
- a Go or JS constant (`code:`), or a value a pattern reads from a file (`match:`),
- the smallest or largest of every value a pattern finds (`min:`, `max:`),
- or `example:` with the reason, for an illustrative figure or a definition.

A figure that claims several values (two coins, every slot) names each source, joined by ` | `, or `*` in a setting's path for every slot; all must equal it.
A source is the code that applies the value, not a copy of it for display; where several places apply or show it, the line names them all.
Comment lines are never read as a source.

`tests/help_numbers_test.go` fails, naming the file, the entry and the number, when a source changes, a figure has no line, or a line's quote left the text.
A new figure needs its line in the same PR; the file keeps its keys in alphabetical order.
A value spelled in words ("twelve weeks") is not checked, so write rule values in digits.

## Measuring use (#642)

The events `tip_opened`, `video_played`, `video_completed` and `help_resolved` (analytics event plan §2) carry catalogue ids only, never an amount or text, and follow the E13 consent: with analytics off nothing is sent.
Their ids must exist in `tips.json` and `videos.json` (the collector refuses others).
The weekly usage report's "Education" section reads them: tips and videos per active person, the share of resolved help from tips and videos against the assistant, and the tip keys to rewrite.
With no events it says "No data yet". No screen emits the events until the first tip or video screen ships.
