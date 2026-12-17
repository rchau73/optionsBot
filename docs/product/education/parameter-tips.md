# Parameter tips: the audit (#1115, epic E11)

Every tuned setting has a plain-words tip. This file is the audit of `config.Tunables()` against the tip content (2026-12-17); nothing was missing, so no tip was written or rewritten.

Where each part lives:
- The tip itself is in `docs/product/education/tips.json` (copy: `frontend/content/tips.json`): what it is, the unit, what raising it does to risk, what raising it does to income, and a policy note for core-policy settings.
- `frontend/content/lab-settings.json` is the generated list of settings with their ranges (`go run ./cmd/paramdocs`).
- `docs/product/education/tip-placement.md` says on which monitor page a setting shows, or why on none.

The glossary has no entry per setting key: a glossary term is its own tip, and a setting's tip is in `tips.json`.

## The checks

`tests/tips_coverage_test.go` runs them on every setting and fails naming the key:
- a setting with no tip, and a tip for no setting;
- a sentence over 25 words, a jargon word with no glossary entry, and a promised return;
- a range quoted in a tip ("0.01 to 0.49") that differs from the `Min` and `Max` the catalogue gives, which is what `Validate` enforces. Write a range only as digits, so the check can read it; a range the catalogue does not have is refused.

`tests/parameter_tips_audit_test.go` fails when the table below lacks a setting of the catalogue, lists one that is gone, or says "no" for a source that has none.

Figures in a tip also need their line in `tests/testdata/help_numbers.json` (#981).

## The audit

Settings are in alphabetical order. A "yes" means the source has the setting.

| setting | tip in tips.json | lab settings | tip placement |
| --- | --- | --- | --- |
| `backtest.commission_per_contract` | yes | yes | yes |
| `backtest.fill_model` | yes | yes | yes |
| `backtest.limit_fill_rule` | yes | yes | yes |
| `backtest.margin_call_liquidation` | yes | yes | yes |
| `backtest.slippage_pct` | yes | yes | yes |
| `delta_drift_threshold` | yes | yes | yes |
| `delta_exit_threshold` | yes | yes | yes |
| `dte_delta_matrix[].deltas[]` | yes | yes | yes |
| `dte_delta_matrix[].dte` | yes | yes | yes |
| `gamma_flip_buffer_sd` | yes | yes | yes |
| `gex_direction` | yes | yes | yes |
| `iv_margin_bands[].max_im_pct` | yes | yes | yes |
| `iv_margin_bands[].min_iv_pct` | yes | yes | yes |
| `max_leg_size_multiple` | yes | yes | yes |
| `max_mm_pct` | yes | yes | yes |
| `min_premium` | yes | yes | yes |
| `repair_cooldown_hours` | yes | yes | yes |
| `roi_take_profit` | yes | yes | yes |
| `rollout_dte` | yes | yes | yes |
| `stop_loss_multiplier` | yes | yes | yes |
| `strategy_id` | yes | yes | yes |
| `underlying` | yes | yes | yes |
