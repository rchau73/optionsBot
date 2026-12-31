/**
 * @jest-environment node
 */
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { GET as list } from "@/app/api/lab/runs/route";
import * as listModule from "@/app/api/lab/runs/route";
import * as oneModule from "@/app/api/lab/runs/[id]/route";
import { ANALYSIS_REFUSED, ANALYSIS_WITHHELD, L10_ANALYSIS_GATE_OPEN, LAB_LABEL, readRun } from "@/lib/lab";
import { signedIn, useTestAuth } from "@/test/auth";
import labStress from "@/content/lab-stress.json";

// #539: the strategy-change lab's read-only API, managers and admins.

const one = oneModule.GET;
const A = "20261012T093000Z";
const B = "20261018T120000Z";

let dir, root, logs;
const backtestRun = (over = {}) => ({
  net_usd: 1200,
  return_pct: 1.2,
  fees_usd: 300,
  worst_week_usd: -800,
  worst_week_pct: -0.8,
  max_drawdown_usd: 1500,
  max_drawdown_pct: 1.5,
  ...over,
});
const replayRun = (over = {}) => ({ net: 0.01, return_pct: 0.5, fees: 0.004, worst_week_pct: -0.3, max_drawdown: 0.02, ...over });
const report = (over = {}) => ({
  disclaimer: "Backtested/replayed, not a promise: modelled fills, prices and margin on past or scripted data.",
  underlying: "BTC",
  base: "config_btc.yaml",
  proposed: "my.yaml",
  diffs: [{ key: "slots.0.delta", base: "0.15", proposed: "0.12" }],
  backtest: { ran: true, equity_usd: 100000, base: backtestRun(), proposed: backtestRun({ return_pct: 1.8, fees_usd: 400 }) },
  replay: { ran: true, equity: 2, base: replayRun(), proposed: replayRun({ error: "boom" }) },
  stress: { ran: false },
  replay_days: 5,
  window_days: 7,
  ...over,
});
const put = (id, content, file = "report.json") => {
  fs.mkdirSync(path.join(dir, id), { recursive: true });
  fs.writeFileSync(path.join(dir, id, file), typeof content === "string" ? content : JSON.stringify(content));
};
const req = (cookie, url, method = "GET") => new Request(`http://monitor${url}`, { method, headers: cookie ? { cookie } : {} });
const ctx = (id) => ({ params: Promise.resolve({ id }) });

beforeEach(() => {
  root = fs.mkdtempSync(path.join(os.tmpdir(), "lab-"));
  dir = path.join(root, "compare");
  fs.mkdirSync(dir);
  process.env.COMPARE_DIR = dir;
  logs = [];
  jest.spyOn(console, "error").mockImplementation((l) => logs.push(l));
  jest.spyOn(console, "log").mockImplementation((l) => logs.push(l));
  useTestAuth();
});
afterEach(() => {
  jest.restoreAllMocks();
  fs.rmSync(root, { recursive: true, force: true });
  delete process.env.COMPARE_DIR;
});

describe("Scenario: list runs", () => {
  test("both appear, newest first, with the setting changed and the headline numbers", async () => {
    put(A, report());
    put(B, report({ underlying: "ETH", diffs: [{ key: "min_premium", base: "0.001", proposed: "0.002" }], replay: { ran: false } }));
    const { cookie } = await signedIn("mgr", "manager");
    const res = await list(req(cookie, "/api/lab/runs"));
    expect(res.status).toBe(200);
    const { runs } = await res.json();
    expect(runs.map((r) => r.id)).toEqual([B, A]);
    expect(runs[0].changed).toEqual([{ key: "min_premium", base: "0.001", proposed: "0.002" }]);
    expect(runs[0].replay).toBeNull();
    expect(runs[1]).toEqual({
      id: A,
      time: "2026-10-12T09:30:00Z",
      underlying: "BTC",
      label: LAB_LABEL,
      changed: [{ key: "slots.0.delta", base: "0.15", proposed: "0.12" }],
      replay_days: 5,
      window_days: 7,
      backtest: {
        base: { return_pct: 1.2, worst_week_pct: -0.8, max_drawdown_pct: 1.5, fees_pct: 0.3 },
        proposed: { return_pct: 1.8, worst_week_pct: -0.8, max_drawdown_pct: 1.5, fees_pct: 0.4 },
      },
      // Percentages only: drawdown and fees as % of the starting equity; a failed run is null.
      replay: { base: { return_pct: 0.5, worst_week_pct: -0.3, max_drawdown_pct: 1, fees_pct: 0.2 }, proposed: null },
      stress: { label: LAB_LABEL, ran: false, note: labStress.not_run, book_at: null, shocks: [], not_modelled: null },
      stress_ran: false,
      windows: null,
      cliffs: null,
      fragility: null,
      history: null,
      history_status: null,
    });
    expect(logs.join("\n")).toContain("lab runs listed");
  });

  test("a report written before #926 lists its coverage as null, never a guess", async () => {
    put(A, report({ replay_days: undefined, window_days: undefined }));
    const { cookie } = await signedIn("mgr", "manager");
    const { runs } = await (await list(req(cookie, "/api/lab/runs"))).json();
    expect(runs[0]).toMatchObject({ replay_days: null, window_days: null });
  });

  test("every run carries the label and the risk fields beside the return", async () => {
    put(A, report());
    const { cookie } = await signedIn("boss", "admin");
    const { runs } = await (await list(req(cookie, "/api/lab/runs"))).json();
    expect(runs[0].label).toBe("backtested, not a forecast");
    for (const side of [runs[0].backtest.base, runs[0].backtest.proposed, runs[0].replay.base]) {
      expect(Object.keys(side).sort()).toEqual(["fees_pct", "max_drawdown_pct", "return_pct", "worst_week_pct"]);
    }
  });

  test("windows' wins and the neighbours' cliffs are counted; no amount reaches the list", async () => {
    const windows = { summary: { backtest: { run: 4, proposed_wins: 3, base_wins: 1 }, replay: { run: 2, proposed_wins: 0, base_wins: 2 } } };
    put(A, report({ windows, neighbours: { cliffs: [{ reason: "worst week" }] } }));
    const { cookie } = await signedIn("mgr", "manager");
    const { runs } = await (await list(req(cookie, "/api/lab/runs"))).json();
    expect(runs[0].windows).toEqual({ backtest: { run: 4, proposed_wins: 3, base_wins: 1 }, replay: { run: 2, proposed_wins: 0, base_wins: 2 } });
    expect(runs[0].cliffs).toBe(1);
    const text = JSON.stringify(runs);
    for (const amount of ["net_usd", "fees_usd", "worst_week_usd", "max_drawdown_usd", '"net"', '"fees"']) expect(text).not.toContain(amount);
  });

  // #1017: the fragility check of every changed setting.
  const nb = (key, cliffs) => ({ key, title: `${key} title`, rows: [{ value: 1, backtest: { fees: 123.45 } }], cliffs });
  test("Scenario: two numbers changed — the cliffs are counted across both checks, each setting named", async () => {
    put(A, report({ neighbours: nb("gamma_flip_buffer_sd", [{ detail: "a" }]), neighbours_more: [nb("roi_take_profit", [{ detail: "b" }, { detail: "c" }])] }));
    const { cookie } = await signedIn("mgr", "manager");
    const { runs } = await (await list(req(cookie, "/api/lab/runs"))).json();
    expect(runs[0].cliffs).toBe(3);
    expect(runs[0].fragility).toEqual({ checked: ["gamma_flip_buffer_sd", "roi_take_profit"], not_checked: [] });
    expect(JSON.stringify(runs)).not.toContain("123.45");
    const single = await (await one(req(cookie, `/api/lab/runs/${A}`), ctx(A))).json();
    expect(single).toMatchObject({ cliffs: 3, fragility: { checked: ["gamma_flip_buffer_sd", "roi_take_profit"] } });
  });

  test("Scenario: the check runs out of time — the unfinished setting is named as not checked, never counted as no cliff", async () => {
    const late = { key: "roi_take_profit", title: "Take-profit", number: true, reason: "the check did not finish within its 20-minute time limit" };
    put(A, report({ neighbours_not_checked: [late] }));
    const { cookie } = await signedIn("mgr", "manager");
    const { runs } = await (await list(req(cookie, "/api/lab/runs"))).json();
    // Nothing checked: no count of cliffs (null, not 0), the setting named with its reason.
    expect(runs[0].cliffs).toBeNull();
    expect(runs[0].fragility).toEqual({ checked: [], not_checked: [{ key: "roi_take_profit", title: "Take-profit", reason: late.reason }] });
  });

  // #982: the report's history section as cmd/compare -history-into writes it (compare.History).
  const week = (label, amount, pct) => ({ label, amount, pct });
  const history = {
    label: "backtested, not a forecast",
    weeks: 12,
    from: "2026-09-07T00:00:00Z",
    to: "2026-11-29T00:00:00Z",
    backtest: {
      run: 12, of: 12, better: 7, worse: 4, tied: 1, missing: [],
      worst_week_base: week("2026-W40", -2100, -2.1), worst_week_proposed: week("2026-W40", -1500, -1.5),
      largest_drawdown_base: week("2026-W41", 2600, 2.6), largest_drawdown_proposed: week("2026-W40", 1900, 1.9),
    },
    replay: {
      run: 2, of: 12, better: 1, worse: 1, tied: 0, missing_note: "no recorded book between the two days",
      missing: ["2026-W37", "2026-W38", "2026-W39", "2026-W40", "2026-W41", "2026-W42", "2026-W43", "2026-W44", "2026-W45", "2026-W46"],
      worst_week_base: week("2026-W47", -0.01, -0.5), worst_week_proposed: week("2026-W48", -0.004, -0.2),
      largest_drawdown_base: week("2026-W47", 0.02, 1), largest_drawdown_proposed: week("2026-W47", 0.01, 0.5),
    },
    windows: { unit: "week", rows: [{ label: "2026-W37", backtest: { ran: true, base: { net: 1234 } } }], summary: {} },
  };

  test("Scenario: a finished run has a history — weeks better, worse and tied beside the 7-day headline, percentages only", async () => {
    put(A, report({ history }));
    const { cookie } = await signedIn("mgr", "manager");
    const { runs } = await (await list(req(cookie, "/api/lab/runs"))).json();
    expect(runs[0].backtest.proposed.return_pct).toBe(1.8); // the 7-day headline as before
    expect(runs[0].history).toEqual({
      label: LAB_LABEL,
      weeks: 12,
      from: "2026-09-07",
      to: "2026-11-29",
      backtest: {
        run: 12, of: 12, better: 7, worse: 4, tied: 1, missing: [],
        worst_week: { base: { week: "2026-W40", pct: -2.1 }, proposed: { week: "2026-W40", pct: -1.5 } },
        largest_drawdown: { base: { week: "2026-W41", pct: 2.6 }, proposed: { week: "2026-W40", pct: 1.9 } },
      },
      replay: expect.objectContaining({ run: 2, of: 12, better: 1, worse: 1, tied: 0 }),
    });
    const text = JSON.stringify(runs[0].history);
    for (const amount of ['"amount"', '"net"', "1234", "2100"]) expect(text).not.toContain(amount);
    const detail = await (await one(req(cookie, `/api/lab/runs/${A}`), ctx(A))).json();
    expect(detail.history).toEqual(runs[0].history);
  });

  test("Scenario: thin replay history — 2 of 12 weeks, the missing ones named, none counted as a tie", async () => {
    put(A, report({ history }));
    const { cookie } = await signedIn("mgr", "manager");
    const { runs } = await (await list(req(cookie, "/api/lab/runs"))).json();
    const r = runs[0].history.replay;
    expect([r.run, r.of]).toEqual([2, 12]);
    expect(r.missing).toEqual(history.replay.missing);
    expect(r.better + r.worse + r.tied).toBe(r.run);
  });

  test("a report without a history (before #982, or its pass failed) lists it as null", async () => {
    put(A, report());
    put(B, report({ history: "broken" }));
    const { cookie } = await signedIn("mgr", "manager");
    const { runs } = await (await list(req(cookie, "/api/lab/runs"))).json();
    expect(runs.map((r) => r.history)).toEqual([null, null]);
  });

  test("a run whose history pass is running or failed says so (history_status); a written history has none", async () => {
    put(A, report({ history_status: { state: "running", started_at: "2026-10-12T09:40:00Z", amount: 5 } }));
    put(B, report({ history_status: { state: "not_run", started_at: "2026-10-12T09:40:00Z", note: "the history took longer than 1h0m0s" } }));
    const { cookie } = await signedIn("mgr", "manager");
    const { runs } = await (await list(req(cookie, "/api/lab/runs"))).json();
    const byId = Object.fromEntries(runs.map((r) => [r.id, r.history_status]));
    expect(byId[A]).toEqual({ state: "running", started_at: "2026-10-12T09:40:00Z", note: null });
    expect(byId[B]).toEqual({ state: "not_run", started_at: "2026-10-12T09:40:00Z", note: "the history took longer than 1h0m0s" });
    put(A, report({ history, history_status: { state: "running" } }));
    put(B, report({ history_status: { state: "unknown" } }));
    const again = (await (await list(req(cookie, "/api/lab/runs"))).json()).runs;
    expect(again.map((r) => r.history_status)).toEqual([null, null]);
  });

  test("an empty or missing dir is an empty list; an unreadable report is skipped", async () => {
    const { cookie } = await signedIn("mgr", "manager");
    // `requests` (#641): the run requests with no report yet, none here.
    const empty = { runs: [], requests: [] };
    expect(await (await list(req(cookie, "/api/lab/runs"))).json()).toEqual(empty);
    put(A, "{ broken");
    expect(await (await list(req(cookie, "/api/lab/runs"))).json()).toEqual(empty);
    expect(logs.join("\n")).toContain("lab runs unreadable");
    process.env.COMPARE_DIR = path.join(root, "nowhere");
    expect(await (await list(req(cookie, "/api/lab/runs"))).json()).toEqual(empty);
  });
});

// #998: the standard shocks beside the backtest, current against proposed in percent.
describe("stress shocks", () => {
  // One outcome as cmd/compare writes it (evidence.StressOutcome): amounts and the command beside the percentages.
  const outcome = (shock, over = {}) => ({
    shock,
    equity_end: 1.8765,
    return_pct: -6.5,
    vs_hold_coin: 0.4321,
    vs_hold_usd: 43210,
    realised: -0.1234,
    stops: 2,
    delta_exits: 1,
    rolls: 0,
    worst_mm_pct: 41.5,
    worst_equity_pct: -12.25,
    command: "go run ./cmd/stress -dir /Users/someone/data/stress/btc -shock " + shock,
    ...over,
  });
  const shocks = labStress.shocks.map((s) => s.shock);
  const stress = (over = {}) => ({
    ran: true,
    source: "/Users/someone/data/stress/btc (scripts/stress_inputs.sh) through cmd/stress",
    book_at: "2026-12-01T10:00:00Z",
    base: shocks.map((s) => outcome(s)),
    proposed: shocks.map((s) => outcome(s, { return_pct: -5, worst_mm_pct: 38, worst_equity_pct: -10 })),
    ...over,
  });
  const read = async (stored) => {
    put(A, report({ stress: stored, diffs: [{ key: "repair_cooldown_hours", base: "72", proposed: "48" }] }));
    const { cookie } = await signedIn("mgr", "manager");
    const listed = (await (await list(req(cookie, "/api/lab/runs"))).json()).runs[0];
    const detailText = await (await one(req(cookie, `/api/lab/runs/${A}`), ctx(A))).text();
    return { listed, detailText, detail: JSON.parse(detailText) };
  };

  test("every standard shock has a title (content/lab-stress.json, from evidence.ShockTitles)", () => {
    expect(shocks).toEqual(["crash", "rally", "crash40", "rally40", "chop"]);
    for (const s of labStress.shocks) expect(s.title).toMatch(/\w/);
  });

  test("Scenario: shocks side by side — base and proposed return, lowest equity and highest MM in percent, labelled", async () => {
    const { listed, detail } = await read(stress());
    expect(listed.stress.label).toBe("backtested, not a forecast");
    expect(listed.stress.ran).toBe(true);
    expect(listed.stress.note).toBeNull();
    expect(listed.stress.book_at).toBe("2026-12-01T10:00:00Z");
    expect(listed.stress.shocks.map((s) => s.shock)).toEqual(shocks);
    expect(listed.stress.shocks[0]).toEqual({
      shock: "crash",
      title: labStress.shocks[0].title,
      base: { return_pct: -6.5, worst_equity_pct: -12.25, worst_mm_pct: 41.5 },
      proposed: { return_pct: -5, worst_equity_pct: -10, worst_mm_pct: 38 },
    });
    expect(listed.stress_ran).toBe(true);
    expect(detail.stress).toEqual(listed.stress);
  });

  test("Scenario: a setting the stress cannot see — not_modelled names it with its title and says so", async () => {
    const { listed } = await read(stress({ not_modelled: ["repair_cooldown_hours"] }));
    expect(listed.stress.not_modelled).toEqual({
      settings: [{ key: "repair_cooldown_hours", title: expect.stringMatching(/\w/) }],
      note: labStress.not_modelled,
    });
    expect(listed.stress.not_modelled.note).toBe("the stress test does not model these settings, so its figures cannot show their change");
  });

  test("Scenario: stress did not run — ran false, one plain sentence, no path and no zero figure", async () => {
    const { listed, detailText } = await read({ ran: false, note: "no captured book in /Users/someone/data/stress/btc", source: "/Users/someone/x", base: null, proposed: null });
    expect(listed.stress).toMatchObject({ ran: false, note: labStress.not_run, book_at: null, shocks: [] });
    expect(listed.stress.note).not.toMatch(/\//);
    expect(detailText).not.toContain("/Users/someone");
  });

  test("Scenario: one shock failed — that side is null, the other still shown, the error not served", async () => {
    const proposed = shocks.map((s) => (s === "rally40" ? outcome(s, { error: "exit status 1: panic at /Users/someone/x.go", return_pct: 0 }) : outcome(s)));
    const { listed, detailText } = await read(stress({ proposed }));
    const rally40 = listed.stress.shocks.find((s) => s.shock === "rally40");
    expect(rally40.proposed).toBeNull();
    expect(rally40.base).toEqual({ return_pct: -6.5, worst_equity_pct: -12.25, worst_mm_pct: 41.5 });
    expect(detailText).not.toContain("panic");
  });

  test("Scenario: older report — no stress section answers as before with ran false", async () => {
    put(A, report({ stress: undefined }));
    const { cookie } = await signedIn("mgr", "manager");
    const listed = (await (await list(req(cookie, "/api/lab/runs"))).json()).runs[0];
    expect(listed.stress).toMatchObject({ ran: false, shocks: [], not_modelled: null });
    expect(listed.stress_ran).toBe(false);
    const res = await one(req(cookie, `/api/lab/runs/${A}`), ctx(A));
    expect(res.status).toBe(200);
  });

  // #1092: a SOL or XRP run (compare.StressReasonLinear) — the shocks are not validated for a USDC-settled book.
  test("Scenario: the stress cannot be validated — a SOL run says why in its own fixed sentence and shows no figure", async () => {
    const stored = { ran: false, reason: labStress.reason_linear, note: "the note with /Users/someone/x", source: "/Users/someone/data/stress/sol", base: null, proposed: null };
    const { listed, detail, detailText } = await read(stored);
    expect(listed.stress).toMatchObject({ ran: false, note: labStress.not_run_linear, book_at: null, shocks: [] });
    expect(labStress.not_run_linear).not.toBe(labStress.not_run);
    expect(detail.stress).toEqual(listed.stress);
    expect(detail.report.stress).toEqual({ ran: false, reason: labStress.reason_linear, book_at: null, base: null, proposed: null, not_modelled: [] });
    expect(detailText).not.toContain("/Users/someone");
  });

  test("Scenario: no cross-coin figure — a SOL report holding shock outcomes still serves none", async () => {
    const { listed, detailText } = await read(stress({ reason: labStress.reason_linear }));
    expect(listed.stress).toMatchObject({ ran: false, note: labStress.not_run_linear, shocks: [], book_at: null });
    expect(listed.stress_ran).toBe(false);
    for (const leak of ["-6.5", "41.5", "-12.25", "1.8765"]) expect(JSON.stringify(listed.stress) + detailText).not.toContain(leak);
  });

  test("Scenario: BTC and ETH runs are unchanged — no reason in their served report", async () => {
    const { detail } = await read(stress());
    expect(Object.keys(detail.report.stress).sort()).toEqual(["base", "book_at", "not_modelled", "proposed", "ran"]);
  });

  test("Scenario: no amounts leak — no stress amount, command or path in either route's answer", async () => {
    const { listed, detailText } = await read(stress({ not_modelled: ["repair_cooldown_hours"] }));
    for (const text of [JSON.stringify(listed), detailText]) {
      for (const leak of ["equity_end", "realised", "vs_hold", "command", "1.8765", "43210", "0.4321", "/Users/someone", "through cmd/stress", "run ./cmd", "source\":\"/"]) {
        expect(text).not.toContain(leak);
      }
    }
  });
});

describe("Scenario: a user may not", () => {
  test("403 on either lab route for the role user, 401 without a session", async () => {
    put(A, report());
    const { cookie } = await signedIn("viewer", "user");
    expect((await list(req(cookie, "/api/lab/runs"))).status).toBe(403);
    expect((await one(req(cookie, `/api/lab/runs/${A}`), ctx(A))).status).toBe(403);
    expect((await list(req(null, "/api/lab/runs"))).status).toBe(401);
    expect((await one(req(null, `/api/lab/runs/${A}`), ctx(A))).status).toBe(401);
  });
});

describe("Scenario: analysis withheld", () => {
  test("the analysis is not in the response and a notice says why", async () => {
    put(A, report());
    put(A, { text: "SECRET-ANALYSIS the proposal looks better" }, "analysis.json");
    put(A, "SECRET-ANALYSIS", "analysis.md");
    const read = jest.spyOn(fs, "readFileSync");
    const { cookie } = await signedIn("mgr", "manager");
    const res = await one(req(cookie, `/api/lab/runs/${A}`), ctx(A));
    expect(res.status).toBe(200);
    const text = await res.text();
    expect(text).not.toContain("SECRET-ANALYSIS");
    const body = JSON.parse(text);
    expect(body.analysis).toBe(ANALYSIS_WITHHELD);
    expect(body.analysis).toBe("withheld pending legal review");
    expect(read.mock.calls.map((c) => String(c[0])).filter((f) => f.includes("analysis"))).toEqual([]);
    expect(logs.join("\n")).toContain("lab run read");
  });

  test("the run carries the report as stored, the label and the headline", async () => {
    const stored = report();
    put(A, stored);
    const { cookie } = await signedIn("boss", "admin");
    const body = await (await one(req(cookie, `/api/lab/runs/${A}`), ctx(A))).json();
    // As stored, but for the stress section (#998): its percentages only, never its source, note or amounts.
    expect(body.report).toEqual({ ...stored, stress: { ran: false, book_at: null, not_modelled: [] } });
    expect(body.report.disclaimer).toBe(stored.disclaimer);
    expect(body.label).toBe(LAB_LABEL);
    expect(body.backtest.proposed.return_pct).toBe(1.8);
    expect(body.backtest.proposed.worst_week_pct).toBe(-0.8);
  });

  test("the L10 gate is closed until counsel's L10 answer is recorded", () => {
    // Opening the gate is a code change in lib/lab.js, after counsel answers L10
    // and the answer is recorded in docs/legal/preliminary-answers.md.
    const doc = fs.readFileSync(path.join(__dirname, "..", "..", "docs", "legal", "preliminary-answers.md"), "utf8");
    const l10 = doc.split("\n").filter((l) => l.includes("**L10**"));
    expect(l10).toHaveLength(1);
    const answered = /counsel'?s answer/i.test(l10[0]);
    if (!answered) expect(L10_ANALYSIS_GATE_OPEN).toBe(false);
  });

  test("with the gate open the analysis is served (the path the L10 answer unlocks)", () => {
    put(A, report());
    put(A, { text: "the analysis" }, "analysis.json");
    expect(readRun(dir, A, true).run.analysis).toEqual({ text: "the analysis" });
    expect(readRun(dir, A, false).run.analysis).toBe(ANALYSIS_WITHHELD);
  });

  test("Scenario: an invented figure — the analysis is withheld, the refusal is shown and the run's numbers remain (#1117)", () => {
    put(A, report());
    put(A, { reason: ANALYSIS_REFUSED, metrics: ["drawdown"], checked_at: "2026-12-17T00:00:00Z" }, "analysis_withheld.json");
    const run = readRun(dir, A, true).run;
    expect(run.analysis).toEqual({ withheld: true, text: ANALYSIS_REFUSED });
    expect(JSON.stringify(run.analysis)).not.toMatch(/drawdown|\d/);
    expect(run.backtest.proposed.return_pct).toBe(1.8);
    expect(run.backtest.proposed.worst_week_pct).toBe(-0.8);
    // Gate closed: the legal notice still wins.
    expect(readRun(dir, A, false).run.analysis).toBe(ANALYSIS_WITHHELD);
    // No analysis and no refusal: nothing, as before.
    fs.rmSync(path.join(dir, A, "analysis_withheld.json"));
    expect(readRun(dir, A, true).run.analysis).toBeNull();
  });
});

describe("Scenario: path traversal", () => {
  test.each(["../secrets", "..", "..%2Fsecrets", "a/b", `${A}/../x`, "", "2026-10-12", `${A}\n`])(
    "id %j is 404 and no file is read",
    async (id) => {
      fs.writeFileSync(path.join(root, "report.json"), JSON.stringify(report()));
      fs.mkdirSync(path.join(root, "secrets"));
      fs.writeFileSync(path.join(root, "secrets", "report.json"), JSON.stringify(report()));
      const read = jest.spyOn(fs, "readFileSync");
      const { cookie } = await signedIn("mgr", "manager");
      const res = await one(req(cookie, "/api/lab/runs/x"), ctx(id));
      expect(res.status).toBe(404);
      expect(read).not.toHaveBeenCalled();
    },
  );

  test("a valid id with no run is 404; a malformed report is 500 without its content", async () => {
    const { cookie } = await signedIn("mgr", "manager");
    expect((await one(req(cookie, `/api/lab/runs/${A}`), ctx(A))).status).toBe(404);
    put(A, '{"secret": "do-not-echo", broken');
    const res = await one(req(cookie, `/api/lab/runs/${A}`), ctx(A));
    expect(res.status).toBe(500);
    expect(await res.text()).not.toContain("do-not-echo");
    expect(logs.join("\n")).toContain("lab run unreadable");
    expect(logs.join("\n")).not.toContain("do-not-echo");
  });
});

describe("Scenario: read-only", () => {
  test("no lab route accepts POST, PUT, PATCH or DELETE", () => {
    for (const mod of [listModule, oneModule]) {
      expect(typeof mod.GET).toBe("function");
      for (const m of ["POST", "PUT", "PATCH", "DELETE"]) expect(mod[m]).toBeUndefined();
    }
  });

  test("none writes: reading the runs leaves the folder and every file as it was", async () => {
    put(A, report());
    put(A, { text: "x" }, "analysis.json");
    const snapshot = () =>
      fs.readdirSync(dir, { recursive: true }).sort().map((f) => [f, fs.statSync(path.join(dir, f)).isFile() ? fs.readFileSync(path.join(dir, f), "utf8") : ""]);
    const { cookie } = await signedIn("mgr", "manager");
    const before = snapshot();
    const writes = [jest.spyOn(fs, "writeFileSync"), jest.spyOn(fs, "appendFileSync"), jest.spyOn(fs, "mkdirSync"), jest.spyOn(fs, "rmSync")];
    await list(req(cookie, "/api/lab/runs"));
    await one(req(cookie, `/api/lab/runs/${A}`), ctx(A));
    for (const w of writes) expect(w).not.toHaveBeenCalled();
    for (const w of writes) w.mockRestore();
    expect(snapshot()).toEqual(before);
  });
});
