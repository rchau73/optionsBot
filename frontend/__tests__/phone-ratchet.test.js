// The phone ratchet (#1116): e2e/ratchet.js on made-up reports, one test per
// scenario of the story, and the committed baseline's ratchet section.
import fs from "node:fs";
import path from "node:path";
import { BYTES_TOLERANCE, REQUESTS_TOLERANCE, RATCHET_METRICS, UPDATE_COMMAND, compareRatchet, pageScreen, ratchetOf, runRatchet, toleranceOf, tolerancesNote, updateRatchet } from "@/e2e/ratchet";
import { KEYBOARD_REASONS, OVERFLOW_TOLERANCE_PX } from "@/e2e/phone";

// The three reports of one run, for the overview (and, with `extra`, more pages).
function reports({ overflow = 0, targets = 1, text = [11], focus = 0, requests = 30, bytes = 100_000, extraPage = false } = {}) {
  const page = (o) => ({ widths: { 360: { overflow: { overflow_px: o, causes: [] } } } });
  const a11yPage = {
    small_targets: Array.from({ length: targets }, (_, i) => ({ key: `Page › button "B${i}"`, width: 30, height: 30, count: 1 })),
    small_text: text.map((font_px, i) => ({ key: `Page › span "t${i}"`, font_px, count: 1 })),
  };
  const kbPage = { findings: Array.from({ length: focus }, (_, i) => ({ reason: KEYBOARD_REASONS.noFocus, key: `Page › a "L${i}"`, count: 1 })) };
  const visible = { requests_per_min: requests, bytes_per_min: bytes, window_sec: 60, endpoints: 2, largest_bytes: 4000 };
  const measured = {
    pages: { overview: page(overflow), ...(extraPage ? { lab: page(0) } : {}) },
    content_states: {
      states: {
        "usdc-income": { status: "measured", widths: { 360: { overflow_px: 0, small_controls: [] }, 390: { overflow_px: 0, small_controls: [] } } },
        "assistant-draft": { status: "not_rendered", reason: "no draft" },
      },
    },
  };
  const a11y = {
    pages: { overview: a11yPage, ...(extraPage ? { lab: { small_targets: [], small_text: [] } } : {}) },
    keyboard: {
      pages: { overview: kbPage, ...(extraPage ? { lab: { findings: [] } } : {}) },
      dialogs: { close: { opened: true, steps: { focus_moved_inside: "pass", tab_stays_inside: "pass", closes: "pass", focus_returned: "fail" } } },
    },
  };
  const dataUse = { pages: { overview: { visible, hidden: { requests_per_min: 0 } }, ...(extraPage ? { lab: { visible, hidden: {} } } : {}) } };
  return { measured, a11y, dataUse };
}

const recorded = () => ({ ratchet: updateRatchet(undefined, ratchetOf(reports())) });

describe("the phone ratchet's figures (ratchetOf)", () => {
  test("one screen per page at 360 px, content state width and keyboard dialog, with their metrics", () => {
    const run = ratchetOf(reports());
    expect(run.screens).toEqual({
      "overview 360 px": { overflow_px: 0, small_targets: 1, smallest_text_px: 11, focus_failures: 0, requests_per_min: 30, bytes_per_min: 100_000 },
      "state usdc-income 360 px": { overflow_px: 0, small_targets: 0 },
      "state usdc-income 390 px": { overflow_px: 0, small_targets: 0 },
      "dialog close (keyboard)": { focus_failures: 1 },
    });
    // One more response per endpoint the page polls, per minute.
    expect(run.allowance["overview 360 px"]).toEqual({ requests_per_min: 2, bytes_per_min: 4000 });
  });

  test("no text under 12 px holds the screen at 12 px, so text shrinking under the bar fails", () => {
    expect(ratchetOf(reports({ text: [] })).screens["overview 360 px"].smallest_text_px).toBe(12);
  });

  test("a short data-use window scales the allowance to the minute", () => {
    const r = reports();
    r.dataUse.pages.overview.visible.window_sec = 10;
    expect(ratchetOf(r).allowance["overview 360 px"]).toEqual({ requests_per_min: 12, bytes_per_min: 24_000 });
  });

  test("every metric has words for the failure message", () => {
    const metrics = new Set(Object.values(ratchetOf(reports()).screens).flatMap((m) => Object.keys(m)));
    for (const m of metrics) expect(RATCHET_METRICS[m]?.words).toBeTruthy();
  });
});

describe("Scenario: a screen gets worse", () => {
  test("a PR adds a 30 px button: the check fails naming the screen, the metric, the baseline and the new value", () => {
    const result = runRatchet({ reports: reports({ targets: 2 }), baseline: recorded() });
    expect(result.code).toBe(1);
    const line = result.out.find((l) => l.startsWith("overview 360 px:"));
    expect(line).toBe("overview 360 px: kinds of tap target under 44 px (small_targets) is 2, baseline 1 (tolerance 0)");
  });

  test("zero tolerance for overflow on a screen that fits and for focus failures", () => {
    const { worse } = compareRatchet(recorded().ratchet, ratchetOf(reports({ overflow: 1, focus: 1 })));
    expect(worse).toEqual([
      "overview 360 px: focus failures (focus_failures) is 1, baseline 0 (tolerance 0)",
      "overview 360 px: page overflow (px) (overflow_px) is 1, baseline 0 (tolerance 0)",
    ]);
  });

  test("smaller drawn text fails beyond a tenth of a pixel", () => {
    expect(compareRatchet(recorded().ratchet, ratchetOf(reports({ text: [10.95] }))).worse).toEqual([]);
    expect(compareRatchet(recorded().ratchet, ratchetOf(reports({ text: [10.5] }))).worse).toEqual(["overview 360 px: smallest drawn text (px) (smallest_text_px) is 10.5, baseline 11 (tolerance 0.1)"]);
  });

  test("bytes may grow 5 % plus one response per endpoint; more fails", () => {
    const base = recorded().ratchet;
    const allowed = 100_000 * (1 + BYTES_TOLERANCE) + 4000;
    expect(compareRatchet(base, ratchetOf(reports({ bytes: allowed }))).worse).toEqual([]);
    expect(compareRatchet(base, ratchetOf(reports({ bytes: allowed + 1 }))).worse).toEqual([
      `overview 360 px: bytes per minute, visible (bytes_per_min) is ${allowed + 1}, baseline 100000 (tolerance ${allowed - 100_000})`,
    ]);
  });

  test("requests may grow 10 % plus one per endpoint (runner speed, pollers' timing); a poller twice as often fails", () => {
    const base = recorded().ratchet;
    // 30 × 10 % = 3, plus 2 endpoints: 35 passes, 36 fails.
    expect(compareRatchet(base, ratchetOf(reports({ requests: 35 }))).worse).toEqual([]);
    expect(compareRatchet(base, ratchetOf(reports({ requests: 36 }))).worse).toEqual([
      "overview 360 px: requests per minute, visible (requests_per_min) is 36, baseline 30 (tolerance 5)",
    ]);
    expect(compareRatchet(base, ratchetOf(reports({ requests: 60 }))).worse).toHaveLength(1);
  });

  test("the first CI run's request counts (a slower runner, PR #1124) stay within the tolerance", () => {
    // account 985 → 1039, details 973 → 1009, overview 988 → 1024, each with its run's endpoint allowance.
    for (const [base, now, endpoints] of [[985, 1039, 19], [973, 1009, 19], [988, 1024, 23]]) {
      expect(now - base).toBeLessThanOrEqual(toleranceOf("requests_per_min", base, { requests_per_min: endpoints }));
    }
    expect(REQUESTS_TOLERANCE).toBeLessThan(0.5);
  });

  test("a screen already overflowing keeps the phone check's wobble margin", () => {
    expect(toleranceOf("overflow_px", 0)).toBe(0);
    expect(toleranceOf("overflow_px", 918)).toBe(OVERFLOW_TOLERANCE_PX);
    const base = updateRatchet(undefined, ratchetOf(reports({ overflow: 918 })));
    expect(compareRatchet(base, ratchetOf(reports({ overflow: 918 + OVERFLOW_TOLERANCE_PX }))).worse).toEqual([]);
    expect(compareRatchet(base, ratchetOf(reports({ overflow: 918 + OVERFLOW_TOLERANCE_PX + 1 }))).worse).toHaveLength(1);
  });

  test("--update keeps a worse value at its baseline and still fails", () => {
    const result = runRatchet({ reports: reports({ targets: 3 }), baseline: recorded(), update: true });
    expect(result.code).toBe(1);
    expect(result.baseline.ratchet.screens["overview 360 px"].small_targets).toBe(1);
  });
});

describe("Scenario: a screen gets better", () => {
  test("a PR lowers a value: the check passes and says the baseline can be updated with --update", () => {
    const result = runRatchet({ reports: reports({ targets: 0 }), baseline: recorded() });
    expect(result.code).toBe(0);
    expect(result.out).toContain(`overview 360 px: kinds of tap target under 44 px (small_targets) is 0, baseline 1: better, the baseline can be updated with ${UPDATE_COMMAND}`);
    expect(UPDATE_COMMAND).toBe("bash scripts/phone_ratchet.sh --update");
  });

  test("--update writes the better value and leaves the other sections of the baseline alone", () => {
    const baseline = { pages: { overview: { widths: {} } }, dialogs: {}, ...recorded() };
    const result = runRatchet({ reports: reports({ targets: 0 }), baseline, update: true });
    expect(result.code).toBe(0);
    expect(result.baseline.ratchet.screens["overview 360 px"].small_targets).toBe(0);
    expect(result.baseline.pages).toBe(baseline.pages);
    expect(result.baseline.dialogs).toBe(baseline.dialogs);
  });

  test("an improvement within the noise is neither reported nor written", () => {
    const base = recorded();
    const run = ratchetOf(reports({ bytes: 99_000 }));
    expect(compareRatchet(base.ratchet, run).better).toEqual([]);
    expect(updateRatchet(base.ratchet, run).screens["overview 360 px"].bytes_per_min).toBe(100_000);
  });

  test("CI never writes the baseline", () => {
    const result = runRatchet({ reports: reports(), baseline: recorded(), update: true, ci: true });
    expect(result.code).toBe(2);
    expect(result.baseline).toBeUndefined();
  });
});

describe("Scenario: a new screen", () => {
  test("a page is added: the check fails until it is measured and its baseline written", () => {
    const baseline = recorded();
    const before = runRatchet({ reports: reports({ extraPage: true }), baseline });
    expect(before.code).toBe(1);
    expect(before.out).toContain(`${pageScreen("lab")}: a new screen, not in the baseline: measure it and write its baseline with ${UPDATE_COMMAND}`);
    const written = runRatchet({ reports: reports({ extraPage: true }), baseline, update: true });
    expect(written.baseline.ratchet.screens[pageScreen("lab")]).toEqual({ bytes_per_min: 100_000, focus_failures: 0, overflow_px: 0, requests_per_min: 30, small_targets: 0, smallest_text_px: 12 });
    expect(runRatchet({ reports: reports({ extraPage: true }), baseline: written.baseline }).code).toBe(0);
  });

  test("a screen of the baseline that the run did not measure fails, naming it", () => {
    const baseline = updateRatchet(undefined, ratchetOf(reports({ extraPage: true })));
    const { missing } = compareRatchet(baseline, ratchetOf(reports()));
    expect(missing).toEqual([`lab 360 px: in the baseline but not measured by this run (a screen that is gone leaves it with ${UPDATE_COMMAND})`]);
  });

  test("a missing report is an error, not a pass", () => {
    const r = reports();
    delete r.dataUse;
    const result = runRatchet({ reports: r, baseline: recorded() });
    expect(result.code).toBe(2);
    expect(result.out[0]).toMatch(/no report at frontend\/e2e\/data-use-report\.json/);
  });
});

describe("the committed baseline (e2e/phone-baseline.json)", () => {
  const baseline = JSON.parse(fs.readFileSync(path.join(__dirname, "..", "e2e", "phone-baseline.json"), "utf8"));

  test("has a ratchet section whose tolerances read as the code's", () => {
    expect(baseline.ratchet?.tolerances).toEqual(tolerancesNote());
  });

  test("ratchets every measured page at 360 px with every page metric, and every menu page's data use", () => {
    const screens = baseline.ratchet.screens;
    for (const page of Object.keys(baseline.pages)) {
      const s = screens[pageScreen(page)];
      expect(s).toBeDefined();
      for (const m of ["overflow_px", "small_targets", "smallest_text_px"]) expect(typeof s[m]).toBe("number");
    }
    expect(Object.keys(screens).some((s) => s.startsWith("state "))).toBe(true);
    expect(Object.keys(screens).some((s) => s.startsWith("dialog "))).toBe(true);
    expect(Object.values(screens).some((m) => typeof m.bytes_per_min === "number")).toBe(true);
  });

  test("keys sorted, so the file diffs cleanly", () => {
    const keys = Object.keys(baseline.ratchet.screens);
    expect(keys).toEqual([...keys].sort());
  });
});
