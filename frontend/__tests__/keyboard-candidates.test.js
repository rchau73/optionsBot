// The keyboard and focus decision sheet (#977, epic E12): regenerated from the tokens and the
// focus classes and compared with docs/product/responsive-a11y-keyboard-candidates.md.
// Out of date → UPDATE_KEYBOARD_SHEET=1 npm test -- keyboard-candidates (from frontend/).
// No colour, token, class or component changes here.
import fs from "node:fs";
import path from "node:path";
import { AA_LARGE, contrastRatio } from "@/lib/a11y";
import { THEMES } from "@/test/contrastPairs";
import { buildSheet, DEFAULT_RING, REGENERATE, ringCandidates, ringRatios, ringUsage, SHEET_PATH, SURFACES } from "@/test/keyboardCandidates";

const REPO = path.join(__dirname, "..", "..");
const SHEET = path.join(REPO, SHEET_PATH);
const read = (...p) => fs.readFileSync(path.join(REPO, ...p), "utf8");

beforeAll(() => {
  if (process.env.UPDATE_KEYBOARD_SHEET === "1") fs.writeFileSync(SHEET, buildSheet());
});

describe("Scenario: the focus colour options are computed", () => {
  test("the current ring is the baseline's 2.9:1 on the panel", () => {
    expect(contrastRatio(DEFAULT_RING, THEMES.dark.panel).toFixed(1)).toBe("2.9");
    expect(read("docs", "product", "responsive-a11y-baseline.md")).toContain("2.9:1");
  });

  test("at least two colours reach 3:1 on every surface", () => {
    const cands = ringCandidates();
    expect(cands.length).toBeGreaterThanOrEqual(2);
    for (const c of cands) {
      for (const p of ringRatios(c.value).per) expect([c.value, p.name, p.ratio >= AA_LARGE]).toEqual([c.value, p.name, true]);
    }
  });

  test("the surfaces include the page background and the panel", () => {
    expect(SURFACES.map((s) => s.name)).toEqual(expect.arrayContaining(["surface", "panel"]));
  });

  test("the sheet lists the controls each option changes", () => {
    const usage = ringUsage().byColour;
    expect(usage.testnet.controls).toBeGreaterThan(50);
    expect(usage.none.controls).toBeGreaterThan(0);
    const sheet = fs.readFileSync(SHEET, "utf8");
    expect(sheet).toContain(`| \`outline-testnet\` | ${usage.testnet.controls} |`);
    expect(sheet).toContain("Controls whose ring changes");
  });
});

describe("Scenario: the sheet cannot go stale", () => {
  test("the committed sheet is today's", () => {
    expect(fs.readFileSync(SHEET, "utf8") === buildSheet() ? "up to date" : `${SHEET_PATH} is out of date: regenerate it with ${REGENERATE}`).toBe("up to date");
  });

  test("a changed focus token or surface changes the sheet, so the comparison above fails", () => {
    const before = buildSheet();
    expect(buildSheet({ ...THEMES.dark, testnet: "#0ea5e9" }) === before).toBe(false);
    expect(buildSheet({ ...THEMES.dark, panel: "#1b2a4a" }) === before).toBe(false);
  });
});

describe("Scenario: every dialog and its first-focus options are listed", () => {
  const sheet = () => fs.readFileSync(SHEET, "utf8");

  test("Close, Rebalance and the assistant on and off each have a row", () => {
    for (const d of ["Close (Details", "Rebalance (Account", "Assistant, on", "Assistant, off"]) expect(sheet()).toContain(`| ${d}`);
  });

  test("the options and the shared trap are described", () => {
    for (const w of ["**Cancel**", "**The title**", "**The first field**", "share one trap"]) expect(sheet()).toContain(w);
  });

  test("what the sheet says the assistant does is what its code does", () => {
    const code = read("frontend", "components", "AssistantPanel.jsx");
    expect(code).toContain("input.current?.focus()");
    expect(code).toContain("FOCUSABLE");
    expect(code).toMatch(/disabled=\{enabled === false\}/);
  });
});

describe("Scenario: Details has its options", () => {
  test("the stops and the three options", () => {
    const sheet = fs.readFileSync(SHEET, "utf8");
    expect(sheet).toContain("80 Tab stops");
    for (const o of ["| A. A skip link", "| B. Fewer stops per row", "| C. Leave it"]) expect(sheet).toContain(o);
  });
});

describe("the sheet is linked", () => {
  test("from the baseline page", () => {
    expect(read("docs", "product", "responsive-a11y-baseline.md")).toContain("responsive-a11y-keyboard-candidates.md");
  });
});
