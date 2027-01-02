# API routes the monitor reads

Part of the [monitor README](../README.md). What the monitor's server asks of the bots, route by route.

## How it works

```
browser ──1 s polls──▶ Next.js server ──read-only proxy──▶ bot API (Go, internal/api)
                       /api/bots/<bot>/<endpoint>           /api/status · positions · orders · pnl · pnl/history · events · account · trades · summary · performance · income · strangles/payoff · explain
```

- Each bot exposes a read-only JSON API when `BOT_API_ADDR` is set.
  It is built from the bot's in-memory state — **no Deribit calls, no order endpoints**.
- The browser talks only to the Next.js server, which forwards an allow-list of GET endpoints (`lib/bots.js`).
  Bot URLs are configured with `BOT_APIS` and never reach the browser.
- Who may read each monitor `GET` route is one table, `READ_ROUTES` in `lib/auth/routeRoles.js` (#782; `frontend/docs/users-and-roles.md` "The read matrix"); a new `GET` route needs its line, or `__tests__/read-matrix.test.js` fails naming it.
- Events are fetched incrementally (`/events?since=<seq>`); a bot restart is detected and the feed resumes.
- Every item of `/api/events` and `/api/trades` carries `plain` (#201): one sentence in everyday words — what happened, why, what follows — from the bot's catalogue (`internal/api/explain.go`; the same words as `last_action.reason`).
  A journal value the catalogue does not know yet gets a generic sentence beginning "The bot recorded a step that has no plain-words explanation yet".
  The Activity feed and the trade history lead with it (#287, "What you see"); every other field is unchanged.
- `GET /api/chart` (allow-listed in `lib/bots.js`) is what the Overview's price chart reads beyond the status, when it opens and every 5 minutes, never every second:
  `candles`, the perpetual's last 365 completed daily candles from the breakout signal's source (on testnet the **mainnet** perpetual: the market the hedge's levels and signals come from; read once per UTC day; `candles_error` when it cannot, the hedge trades still served),
  and `hedge_trades`, the breakout method's perpetual fills and closes from the journal (`at`, `side`, `filled_usd`, `price`, `change`; the delta method's re-hedges left out, by each line's `method`, `orders.PerpMethod`).
- `GET /api/status` carries, for the overview's price chart (#394):
  - `sma.candles` is `[{date (UTC day, YYYY-MM-DD), open, high, low, close}]`, oldest first.
    It holds the last 60 completed days of the perpetual and today's live candle.
    The live candle's high and low follow the prices the bot pushes, and the day roll commits it.
    It comes from the daily history the bot already loads at startup, so there is no new Deribit call.
    It is `[]` or null before any history.
  - `median_flip` is the bias window's median flip under `gex_direction: bias`, 0 otherwise.
  - `gex_as_of` is when the GEX snapshot behind `market` was computed, null before the first.
  - `flip_buffer_pct` and `market.gamma_flip` are as before.
- `GET /api/status` names the volatility reading behind `market.dvol` in `vol_source` (#1027, `marketdata.VolSource`): "DVOL" for BTC and ETH, "chain ATM IV 30d" for SOL and XRP (#834), so the assistant calls it by its name.
- `GET /api/summary` (#177; in the proxy allow-list since #246, readable by any signed-in role, shown as the investor summary) answers a holder's four questions in one call.
  Coin amounts are in `underlying` (BTC or ETH), USD at today's `spot` unless said otherwise:
  - `holding` — `strangles`, `legs`, `calls`, `puts`, `notional_coin`, `notional_usd`, `nearest_expiry` and `nearest_dte` (null with no legs), `nearest` (#320: `{expiry, put_strike, call_strike}` — the highest short put and the lowest short call on the nearest expiry, a side with no short leg null; null with no legs), `coin`.
  - `income`:
    - `months` are the last 6 UTC calendar months, oldest first, the current one last.
      Each is `{month: "YYYY-MM", realised_coin, realised_usd, closes}`.
      The figures are journal closes net of fees, with USD at each close's spot.
      A month without closes is zeros.
    - Since #319 each month also says where it came from:
      - `premium_coin` (paid to you), `buyback_coin` (paid to buy back) and `fees_coin` (exchange fees, opening share + closing fee).
      - Costs are positive, and `premium − buyback − fees = realised_coin`.
      - `premium_usd`, `buyback_usd` and `fees_usd` are at each close's spot, and they add up to `realised_usd`.
    - `spot_start`, `spot_end`, `spot_days` and `hold_usd` are null here (filled by `/api/income`).
    - `this_month` is the last of `months`.
    - `unrealised_coin` and `unrealised_usd` are the open book at its marks.
    - `coin` and `basis` are as named.
    - `summary` is null (see `/api/income`).
  - `worst_case` — **a model, label it so**: `model` (the text to show), `available` (false with `reason` when spot or DVOL is missing — show "unknown", never 0), `sigmas` (3), `dvol`, `move_pct`, `coin`, and `down` / `up` each `{spot, loss_coin, loss_usd, pct_of_equity}` (positive = money lost; `pct_of_equity` null without the equity).
    Black–Scholes on each leg's current IV, one day passed, spot moved ±3 daily σ (σ = DVOL ÷ √365); `loss_coin` is the USD loss at the moved spot.
    `scenarios` (#318): the same repricing for −3, −2, 0, +2, +3 σ, worst fall first, each `{sigmas, move_pct (signed), spot, result_coin, result_usd, pct_of_equity}` — **signed results, + = gain** (the opposite sign of `loss_*`); ±3σ are exactly `down` / `up` negated, 0σ is one day of time decay (a gain for a short book); `[]` when not available.
    `pct_of_equity` is of Deribit's equity in the coin (the account summary the decision loop reads).
  - `environment` (live | testnet) and `stop_loss_multiple` (`stop_loss_multiplier`: a leg is bought back once it has lost this multiple of its premium) — for the worst-case page's badge and words.
  - `delta_exit_threshold` and `repair_cooldown_hours` (#322) are the config's delta exit and the wait after a stop, in hours.
  - `strangle` holds the "How it works" page's live numbers (`internal/api/howitworks.go`, pure `HowItWorksOf`).
    It is the short strangle with both legs and the nearest expiry, null when none is held.
    - `strangle_id`, `expiry` and `spot` (USD).
    - `put` and `call`, each `{instrument, strike, qty, premium_coin (paid when sold), exit_line}`.
    - `premium_coin` for both legs: the most it can earn.
    - `break_even_low` and `break_even_high` are the coin's price at expiry where the coin-settled strangle neither earns nor loses.
      The put's is qty·K ÷ (premium + qty) and the call's is qty·K ÷ (qty − premium).
      `break_even_high` is null when the call cannot cost the whole payment.
    - `exit_lines` is false with `exit_lines_reason` when there is no IV, no threshold or the strangle is at expiry.
      Then both `exit_line` are null.
    - `exit_lines_model`.

    `exit_line` is the coin's price at which the leg's Black–Scholes |Δ| reaches `delta_exit_threshold`.
    The model uses the leg's IV (DVOL when missing), a zero rate and today.
    It is a model; the bot's delta exit reads Deribit's live delta.
  - `last_action` is null before the first trade, else the journal's latest open or close (or hedge trade, below).
    - `at`, `kind` (open | close | hedge), `instrument`, `option_type` and `qty`.
    - `rule` is the journal's reason, e.g. `stop_loss`.
    - `reason` is the rule in plain words, e.g. "Bought back the put: it lost twice its premium (stop-loss)".
    - `detail` is the rule's numbers.
    - For a close, `pnl_coin` and `pnl_usd`.
    - `spot` (#320) is the coin's index price at the action, in USD; it is omitted when the journal has none.
    - `kind: "hedge"` (#794) when the futures hedge's newest `hedge_fill` or `hedge_closed` is newer than the last open or close (a tie keeps the option trade).
      Then `rule` is the change, `reason` its `ExplainHedge` sentence, `instrument` the perpetual, `side` buy | sell and `size_usd` the USD filled; `qty` is 0 and `option_type` empty.
      A `hedge_closed` carries `pnl_coin` (the journal's realised, net of the fee) and `pnl_usd` (at its price).
      `side` and `size_usd` are absent otherwise; `lib/hedgeWords.js` `hedgeActionWhat` words it ("sold 300 USD of the perpetual").
  - `idle` (#781, `internal/api/idle.go`, pure `IdleOf`) is null while the bot holds a strangle (or works an entry) with entries allowed, else why it is not trading.
    - `reason` is the journal's latest skip word (`strategy.Skip*`) or freeze (`risk_frozen`) after its latest open or close, `halted` after the kill switch, or empty when no line says why.
    - While entries are blocked only a reason that blocks every entry counts (`risk_frozen`, `gex_wait`, `stop_deferred`, `margin_limit`, `margin_unknown`); a freeze with no such line takes the view's freeze reason as `detail`, `seq` 0.
    - `blocked` (entries not allowed), `held`, `seq` and `at` of the journal line (0/null without one), `plain` its sentence, `detail` its numbers; no amount and no secret.
- `GET /api/performance?range=7d|30d|all` (#232; default `30d`, any other range → 400; in the proxy allow-list, readable by any signed-in role and the read-only service token; not shown on screen yet) is `internal/perf`'s summary of the bot's P&L history (`data/pnl_history.jsonl`, every recorded point, never a Deribit call).
  `all` starts at the first recorded point.
  Amounts are in `unit` (#1016): the coin for BTC and ETH, USDC for SOL and XRP (the history's `pnl_unit`, else the settlement currency of the underlying, as `/api/summary`):
  - `unit` — the amounts' unit; an older bot without it is read as the settlement unit of its name (`settlementUnit`).
  - `label` — `live` or `testnet` (from `DERIBIT_ENV`): show it, so testnet figures are never read as live.
    `range`, `from`, `to`, `as_of`, `points`, `source`.
  - `net_pnl` (coin: change of the cumulative total, realised + unrealised net of fees, first point → last), `net_pnl_known` (false with no point), `net_pnl_usd` (at the window's last spot; null without a spot).
  - `equity` (coin, at the window start: Deribit's margin balance from the first line that carries one — a USD balance under cross collateral is converted at that line's spot, except for a USDC bot, whose USD or USDC balance is taken as it is (#1016, `EquityInPnLUnit`); never computed from P&L), `equity_known`, `equity_reason` (why it is unknown, or where it came from).
    While equity is unknown **every percentage of equity is null** — `return_pct`, `return_usd_pct`, `excess_return_pct`, `max_drawdown.pct`, `worst_week.pct` — show "unknown", never 0.
  - Hold the coin: `hold_known`, `spot_start`, `spot_end`, `hold_return_usd_pct` (spot end ÷ start − 1), `hold_return_coin_pct` (0: a held coin stays one coin); `return_usd_pct` (the strategy in USD) and `excess_return_pct` (= `return_usd_pct` − `hold_return_usd_pct`) need both equity and spot.
  - `max_drawdown` `{coin (≤ 0), pct}`; `worst_week` `{known (false until the window holds 7 days), start, end, coin, pct}`.
  - Coverage: `days`, `days_covered`, `missing_days` (UTC dates `YYYY-MM-DD` with no point — listed, never filled in).
- `GET /api/balance` (#1082; in the proxy allow-list, any signed-in role; the Overview's [balance in coin](menu-and-pages.md#balance-in-coin-1082)) is the account's balance in its settlement currency (`internal/api/balance.go`, pure `BuildBalance`):
  - `now` = Deribit's equity from the account poll (`source: account`, with `cash` = its balance and `open` = equity − balance), else the history's last balance (`source: history`, `cash`/`open` null); `known: false` with a `reason` when neither exists;
  - `changes`: `today`, `week`, `month`, `start`, each from the last balance at or before the period's start (`partial` when the history starts later, `from` says when), `change` net of the `transfers` in between, `pct` of the money in the account (the base plus each transfer weighted by the share of the period it was there, Modified Dietz, #1087; null under 1 % of the money put in);
  - `series` (each UTC day's last balance, then now), `months` (each UTC month net of its transfers; `partial` when it starts late or is not over), `to_collect` (mark × size of the short options held), `now_usd`, `spot`;
  - `transfers` (deposits, withdrawals, transfers and spot trades of the coin, kind `spot`, since the first balance, from `private/get_transaction_log` every 10 minutes, `account.TransferLog`) and `transfers_known` (false until the first read: the changes may then include them).
  - `exchange_log_until` (#1085): the last day backfilled from the transaction log, null when none; the readings up to it are the cash balance after each UTC day's last log line (`history.Backfill`, `data/balance_backfill.jsonl`, read once at startup for the days before the P&L history), not the equity.
- `GET /api/income` (#319; in the proxy allow-list, any signed-in role; shown on the [income page](menu-and-pages.md#income-page)) is `/api/summary`'s `income` completed with the P&L history (`data/pnl_history.jsonl` over the months shown; its own route because it reads months of raw points, while the summary is polled every second):
  - each month's `spot_start`, `spot_end` (the coin's first and last recorded spot in the month), `spot_days` (days between them) and `hold_usd` — the account's equity at the month's start (Deribit's margin balance, coin) × (`spot_end` − `spot_start`): what holding the coin alone did in USD; null with `hold_reason` when the month has no spot or no balance recorded.
    In coin, holding alone is 0 by definition.
  - `summary` holds these fields:
    - `from`, `to`, `label` (`live` | `testnet`) and `source`.
    - `total_6m` `{coin, usd}`: the realised months added.
    - `equity` is coin at the window start, null when unknown, with `equity_note`.
    - `return_pct` is `total_6m.coin` ÷ equity ("% more coin than holding"), null when equity is unknown.
    - `average_month` `{coin, usd}` is over the `active_months` with at least one close, null before the first close.
    - `up_months` and `down_months`.
    - `worst_month` `{month, coin, usd, spot_move_pct, spot_days}` is the lowest realised coin.
      The move is null when not recorded, and the whole object is null before the first close.
    - `worst_week` `{known, start, end, coin, pct}` is `internal/perf`'s worst 7 days of the total, in coin.
      `pct` is of equity, null when unknown.
    - `days`, `days_covered` and `missing_days` (listed, never filled in).
- `GET /api/strangles/payoff` (#391; in the proxy allow-list, any signed-in role; the [Positions page](menu-and-pages.md#what-you-see), the overview's strangle cards and the payoff modal) is the payoff chart of every open strangle (`internal/api/payoff.go`, pure `PayoffOf(view, now)`, from the strategy's view — never a Deribit call).
  Coin amounts in `underlying`, prices and USD at today's `spot`:
  - `as_of`, `underlying`, `spot`, `dvol`, `model` (the label to show: "Black–Scholes on each leg's IV, zero rate"), `delta_exit_threshold`, `stop_loss_multiple`, `bot_net_delta` (the bot's net delta from the view, coin, short-signed) and `bot_net_delta_usd_per_1pct` (× spot ÷ 100), and `strangles` (ordered by slot DTE, then expiry; `[]` when nothing is held).
  - `hedge` (#695; null without a perpetual) is `perp_usd`, `perp_delta_coin`, `options_delta_coin` (the sum of the strangles' `coin_delta`), `band_coin`, `method` (delta or breakout, #1046: the card's note follows it), `avg_price` (what the curves count from: the ledger's on index pricing, testnet, else the exchange's), `split` and `not_split_reason`.
  - With `split` true each strangle has `hedge_share_usd` and `hedge_share_delta_coin` (signed; they add up to the perpetual), `coin_delta` (each leg's delta less its mark in coin, the hedge's own measure) and `net_delta_with_hedge_coin`.
    It also has `unrealised_with_hedge_coin`, `unrealised_with_hedge_usd` and `hedged_break_evens` (where the hedged expiry curve crosses zero on the chart), and each point has `today_hedged_pnl` and `expiry_hedged_pnl`.
    `hedge_moves` is `move_pct` ±5/±10/±20, `spot`, `options_coin`, `options_usd`, `hedged_coin` and `hedged_usd`, null without a today curve.
    All of them are null otherwise: no perpetual, the options' delta inside the band, the band unknown or a leg without greeks.
  - Each strangle has `strangle_id`, `slot` `{dte, delta}`, `expiry`, `dte` (fractional days) and `spot`.
  - Its `legs` are the short legs, put first.
    - `position_id`, `instrument`, `option_type`, `strike`, `qty` and `premium_coin`.
    - `mark` is coin per option.
    - `iv` is a fraction, 0 = unknown.
    - `delta` is per option.
    - `unrealised_coin`.
    - `position_delta` is −Δ × qty, in coin, and `position_delta_usd_per_1pct` is its USD form.
    - `stop_loss_mark`.
    - `exit_line` is the price where |Δ| reaches `delta_exit_threshold` today (How it works' `ExitLinePrice`).
    - `stop_level` is the price where the leg's modelled mark reaches `stop_loss_mark`.
    - `exit_line` and `stop_level` are each null when not computable.
  - `missing` is `[{option_type, rule, reason}]`, the side a one-legged strangle lacks.
    It carries `held_legs`' rule and reason, or "unknown: …" when none is reported.
  - `premium_coin` is what the legs were paid: the most it can earn.
  - `unrealised_coin` and `unrealised_usd` are the book's P&L now, net of opening fees.
  - `earned_pct` is unrealised ÷ premium × 100, null without a premium.
  - `net_delta_coin` and `net_delta_usd_per_1pct`.
  - `break_even_low` and `break_even_high` are the at-expiry payoff's zeros, as in How it works.
    They are null when that side is not held or cannot lose the whole premium.
  - `today` is false when the today curve, exit lines and stop levels cannot be computed.
    Then `today_reason` says why: "unknown: no implied volatility for <instrument>", "no spot price" or "at expiry".
  - `points` are `{price, expiry_pnl, today_pnl}` in coin, in ascending price.
    - There are 121 evenly spaced prices over ±3 daily σ beyond the outer break-evens.
    - The spot, the strikes and the break-evens themselves are added.
    - `expiry_pnl` is the coin-settled payoff at expiry: premium − qty × intrinsic ÷ price, before fees.
    - `today_pnl` is the P&L if bought back now.
      It is the book's unrealised P&L moved by the model's change in each leg's value from spot.
      At spot it is exactly `unrealised_coin`.
      It is null when `today` is false.
- `GET /api/explain?seq=<event seq>` or `?trade=<trade seq>` (#314) is the facts the journal recorded about one event.
  It is in the proxy allow-list, for any signed-in role.
  No page uses it yet; it is the assistant's grounded input for "why did the bot do that".
  It is built in `internal/api/explanation.go` (pure `BuildExplanation`) from the in-memory recent events `/api/events` serves, never from a file read or a Deribit call.
  - `event` is as in `/api/events`, with `plain`.
  - `rule` is the trigger, close reason, skip reason word, risk change or new trend.
  - `detail` is the rule's numbers; a skip without one gives its skip reason.
  - `market` has `as_of`, `spot`, `dvol`, `iv_percentile`, `gex_regime`, `gamma_flip`, `flip_buffer_pct`, `trend`, `sma_trend`, `gex_bias`, and the option's `delta`, `bid`, `ask` and `mid`.
    0 or absent means not recorded; `market` is null when the line records no market.
  - `related` are the same instrument's or slot's events within ±30 min, oldest first, each with `plain`.
    It is `[]` for a line that names neither, e.g. a risk change.
  - `source` is `"journal"`.
  An event (or a trade's event) no longer in memory → 404 `{"error": "not in recent history"}`, never a reconstruction; neither or both parameters, or a non-positive integer → 400.

### `POST /api/admin/users/<id>/unlock` (#846)

Lifts the sign-in lock of a person's username, on the monitor's own server (`app/api/admin/users/[id]/unlock/route.js`, `AuthService.unlockUser`); no bot call.
Admins only, same-origin JSON `{}`; the Users page's **Unlock** button sends it.
- `{"unlocked": true}` when the username was locked: its lock and recent failures are deleted from `auth.db` and one audit line, `login_unlocked`, names the admin, the person and the lifted `locked_until`.
- `{"unlocked": false}` when it was not locked: nothing changes and no audit line is written.
- Sessions and the password are untouched; `GET /api/admin/users` shows `locked_until` on a row only while it is locked.
- The full answer and refusals: `users-and-roles.md` "`POST /api/admin/users/<id>/unlock`".

### `POST /api/assistant` (#191, #1073)

One question to the help assistant, answered on the monitor's own server (`app/api/assistant/route.js`, `lib/assistant/service.js`); with `bot` it reads that bot's journal and page routes.
Any signed-in role, same-origin JSON `{"question", "bot"?, "seq"?, "previous_question"?}`.
- `previous_question` (#1073): the person's preceding question in the panel's tab, a string of at most 500 characters; another type or a longer one → 400.
  It joins a short follow-up's search and triggers only, never the model's prompt, and the review log keeps it on the answer line.
- The full answer, the follow-up rule and the refusals: `assistant.md` "`POST /api/assistant`" and its Flow.

### `GET` and `POST /api/bots/<bot>/hedge` (#657)

The futures hedge experiment of one bot (`app/api/bots/[bot]/hedge/route.js`), shown as a card per bot on the Account page (`components/FuturesHedge.jsx`).
- `GET` forwards to the bot's `GET /api/hedge`: `hedge` (mode, since, by, the perpetual, options and net delta, band, orders in the last hour, `shed_now`, `benchmark` with `pricing` and `pricing_note`, `testnet`, the real perpetual's `realised_coin` and `fees_coin`, `book_scenarios`: the book at −10/−5/+5/+10 % with and without the perpetual (#666),
  `kill_switch`, and `halted`, `halt_reason`, `recheck_at`, `not_holding` when the hedge cannot trade, #664), `switchable` and, on a live bot, `switch_off_reason`.
  The monitor reads it on every poll of `fetchBotState`: the Overview's Net delta tile and hedge line, the Details row, and the Positions card and whole-book panel (`hooks/usePayoff.js`) show it.
  `?preview=true` adds `preview` (what switching off would do: the close and its fee, delta and IM/MM now → after, the options' P&L at −10/−5/+5/+10 %, `warnings`) or `preview_error`; it reads the exchange, so it waits up to 25 s.
- `POST {"enabled": true|false}` forwards to the bot's `POST /api/hedge` with `BOT_ADMIN_TOKEN` and the person as `actor`; admins only, same-origin JSON, audited as `futures_hedge_switched`.
  The bot refuses it live (403) and answers 409 when it refuses (the perpetual could not be closed: the experiment stays on).

### `GET /api/help/tips` (#588)

The plain-words tips, read by the monitor's own server (`app/api/help/tips/route.js`); no bot call, nothing personal logged.
Any signed-in role; 401 without a session.
- No query: `{tips: [...]}`, every setting's tip, by key.
- `?key=<setting>`: `{kind: "setting", key, meaning, unit, raise_risk, raise_income, video (id or null), needs_product_owner}` (plus `policy_note` for those).
  `needs_product_owner` is true for the core-policy settings (the tip has a `policy_note`).
  A key with no tip is 404 `{"error": "no tip for this setting"}`, never an empty tip.
- `?term=<term, setting key or label>`: `{kind: "term", term, short, risk_income}` from `content/glossary.json`; unknown → 404.
- The source is `docs/product/education/tips.json`; the image reads its copy `content/tips.json` (a test fails when stale).
- `lib/tips.js` `findTip(key)` answers a setting's tip, else the glossary term's, else null.
- No screen uses it yet.
### `GET /api/help/videos` (#611)

The how-to video manifest, read by the monitor's own server (`app/api/help/videos/route.js`); no bot call, nothing personal logged.
Any signed-in role; 401 without a session.
- `{videos: [...]}`, every video in id order: `id`, `title`, `task`, `duration_sec` (planned, at most 90), `captions` (repo path of the `.vtt`), `tips` (the tip keys that link it) and `status` (`storyboard` or `recorded`).
- An unrecorded video has no file URL.
- The source is `docs/product/education/videos.json`; the image reads its copy `content/videos.json` (a test fails when stale).
- `lib/videos.js`: `findVideo(id)`, `videosForTip(tipKey)`, `allVideos()`.
- No screen uses it yet.

### `GET /api/lab/runs/<id>/preview` (#682)

Says what confirming a finished lab run would change, on the monitor's own server (`app/api/lab/runs/[id]/preview/route.js`, `lib/labpreview.js`); no bot call, no config written, nothing applied.
Managers and admins.
- Each setting's current and proposed value, the account, the person, the numbers labelled as backtested, the fragility flags and the text of the audit line.
- `confirm_token` is null when `needs_product_owner` or `stale` is true, or the run has no numbers for the proposal; `reasons` says why.
- It is null too when the replay covered fewer than `PREVIEW_MIN_REPLAY_DAYS` (4) of the run's days, or the report has no count (written before #926: "coverage unknown"); `backtested` carries `replay_days` and `window_days` (#926).
- `backtested.stress` (#998) is the run's stress block, as on `GET /api/lab/runs` (`stressOf`, `lib/lab.js`): each standard shock's current and proposed return, lowest equity and highest maintenance margin in percent, the book's time and the changed settings the stress does not see; shown only, never a reason to refuse.
  The shock titles and its two fixed sentences come from `content/lab-stress.json`, which `go run ./cmd/paramdocs` writes from `evidence.ShockTitles` (`tests/lab_stress_test.go` fails when stale).
- `fragility` (#1017, `fragilityOf`, `lib/lab.js`) covers every changed setting: `checks` (each checked setting with its `cliffs`), `cliffs` (all of them; null when none was checked), `not_checked` (each with its `title` and `reason`, for example not a number, out of time, no neighbour to try or no figures to compare) and a `note` naming them; `key` is the first checked, for older readers.
  A setting not checked is never read as "no sharp change"; shown only, never a reason to refuse, and the confirm token does not depend on it.
  `GET /api/lab/runs` and `/<id>` carry the same as `cliffs` (counted across every check) and `fragility` (`checked` keys, `not_checked`); an older report with one `neighbours` reads as before.
- `may_confirm` (#890) says whether this person may confirm for this account; when false, `may_confirm_reason` says why in plain words and `confirm_token` is null.
  It is the apply route's own role and account-link check (`decisionRefusal`, `lib/labapply.js`), so the field and the refusal cannot disagree.
- Each answered preview writes one audit line, `parameter_change_previewed`; a refusal writes none.
- The full answer and refusals: `users-and-roles.md` "`GET /api/lab/runs/<id>/preview`".
- No screen uses it yet.

### `POST /api/lab/runs/<id>/apply` (#741)

Records the change a manager confirms with the preview's token, on the monitor's own server (`app/api/lab/runs/[id]/apply/route.js`, `lib/labapply.js`); no bot call, no config written, nothing applied.
Managers and admins, same-origin JSON `{"confirm_token"}`.
- The server recomputes the preview and refuses a token that does not match it or is over 15 minutes old, a core policy (the product owner approves those), a stale or out-of-range value, a run not done, a run already recorded and a run whose proposal was dropped (#890).
- Success is `COMPARE_DIR/applied/<id>.json`, written once, and 201 `applied: false, recorded: true` with the numbers labelled as backtested and the risks beside them.
- Each recorded change writes one audit line, `parameter_change_recorded`; a refusal writes none.
- A record never stands without its audit line: when the audit line cannot be written, the record is removed and the answer is 500, so the manager can confirm again.
- The full answer and refusals: `users-and-roles.md` "`POST /api/lab/runs/<id>/apply`".
- No screen uses it yet.

### `POST /api/lab/runs/<id>/drop` (#890)

Records a manager's decision to leave the setting as it is, on the monitor's own server (`app/api/lab/runs/[id]/drop/route.js`, `lib/labapply.js`); no bot call, no config written, nothing applied.
Managers and admins, same-origin JSON (no body needed), the apply route's role and account-link check.
- Only a done run with a proposal; a run already dropped, or whose change was recorded, is refused with the reason, and a dropped run can no longer be confirmed.
- Success is `COMPARE_DIR/dropped/<id>.json`, written once (the person as an 8-character hash, the account, the run and the time; no setting value, no amount), and 201 `applied: false, dropped: true`.
- Each drop writes one audit line, `parameter_change_dropped`; a refusal writes none, and an audit line that cannot be written takes the record back (500).
- `cmd/labstats` counts the drops beside the recorded changes.
- The full answer and refusals: `users-and-roles.md` "`POST /api/lab/runs/<id>/drop`".
- No screen uses it yet.

### `POST /api/lab/requests` (#641)

Asks for a comparison run of the shipped config against proposed values, on the monitor's own server (`app/api/lab/requests/route.js`, `lib/labrequests.js`); no bot call, no config written, nothing applied.
Managers and admins, same-origin JSON `{"settings": [{"key", "value"}], "underlying"?}` (BTC by default, at most 5 values).
- Each value is checked like `POST /api/lab/validate`; a refused one answers 400 with the reason and queues nothing.
- A valid request is one file in the private queue `COMPARE_DIR/requests/`, status `queued`, for the runner (`scripts/lab_runner.sh`); `GET /api/lab/runs` lists it with its status under `requests` until its report is listed.
- At most 3 requests per person waiting or running (429); one queued over a day is expired.
- The full answer and refusals: `users-and-roles.md` "`POST /api/lab/requests`".
- No screen uses it yet.

### `POST /api/lab/validate` (#586)

Checks a proposed setting value for the strategy-change lab, on the monitor's own server (`app/api/lab/validate/route.js`, `lib/labvalidate.js`); no bot call, nothing written or applied.
Managers and admins, same-origin JSON `{"key", "value", "underlying"?}` (BTC by default).
- `valid` and `reasons` (the range, step and kind from the Go catalogue, then the cross rules `Validate` enforces against that underlying's shipped config), `core_policy` with `policy_note` "changing the default needs the product owner", the setting's tip and its `current` value.
- `cross_rules_checked: false` with a `cross_rules_note` for rules that depend on the whole list (the margin bands' "lowest starts at 0", "no two start at the same percentile"): listed, not checked for one value; `Validate` checks them when the run's config loads.
- The source is `content/lab-settings.json`, generated by `go run ./cmd/paramdocs` (`tests/lab_settings_test.go` fails when stale).
- Unknown key → 404; a key fixed in code → 400 "not tunable".
- The full answer and refusals: `users-and-roles.md` "`POST /api/lab/validate`".
- No screen uses it yet.

- **Every page and every `/api` route needs a signed-in session** (below).
  The bots' APIs know nothing about it: they stay unpublished on the compose network and the monitor reaches them as before (with `BOT_ADMIN_TOKEN` for close and rebalance).
- `GET /api/auth/sessions` and `DELETE /api/auth/sessions/<id>` (#584) are the monitor's own, never forwarded to a bot: a person's sessions and signing out the other ones ([Sign-in](sign-in.md#active-sessions), [Users and roles](users-and-roles.md)).
- `GET /api/auth/security-summary` (#803) is the monitor's own, never forwarded to a bot: the signed-in person's previous sign-in and the wrong passwords typed for their username since ([Sign-in](sign-in.md#sign-in-summary), [Users and roles](users-and-roles.md)).
  Its `access` field (#968) is the accounts the person may act on, for the Account page's "Accounts you can act on" card.
- `GET /api/auth/my-data` (#750) is the monitor's own, never forwarded to a bot: the signed-in person's own data as one JSON file ([Sign-in](sign-in.md#download-my-data), [Users and roles](users-and-roles.md)).
- `GET /api/admin/audit/export?user=&action=&from=&to=` (#702) is the monitor's own too, never forwarded to a bot: an admin downloads the filtered audit trail as CSV, at most 50,000 lines, and the export writes an `audit_exported` line ([Audit](audit.md#routes)).
