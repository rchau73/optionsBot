// The keyboard and focus decision sheet (#977, epic E12), from the measured findings of #963:
// the nearest passing focus colours, the first-focus options per dialog and the Details skip options.
// Pure apart from reading the sources it counts (components/, app/); the test writes
// docs/product/responsive-a11y-keyboard-candidates.md when UPDATE_KEYBOARD_SHEET=1.
// It changes no colour, token, class or component of the monitor.
import fs from "node:fs";
import path from "node:path";
import { AA_LARGE, colorDistance, contrastRatio, hueGap, hueOf, parseColor, toHex } from "@/lib/a11y";
import { THEMES } from "@/test/contrastPairs";
import { TAILWIND_PALETTE } from "@/test/tailwindPalette";

export const SHEET_PATH = "docs/product/responsive-a11y-keyboard-candidates.md";
export const REGENERATE = "UPDATE_KEYBOARD_SHEET=1 npm test -- keyboard-candidates";

/** Chrome's default focus ring, what a control with `focus-visible:outline-2` and no colour of its own shows (baseline finding #1). */
export const DEFAULT_RING = "#005fcc";

/** The surfaces a focus ring is drawn on (the ring sits outside the control, on what is behind it), and where each is seen. */
export const SURFACES = [
  { name: "surface", where: "the page background: Filters, the menu bar" },
  { name: "panel", where: "every panel body, and the dialogs' own panel" },
  { name: "slate-800", where: "chips, tabs, the consent bar" },
  { name: "slate-900", where: "the assistant's and survey's text boxes" },
];

const MARGIN = 1.5; // the "with room to spare" candidate: 4.5:1, the body-text bar, for a 3:1 requirement

const ROOT = path.join(__dirname, "..");
const WIDTH_OR_STYLE = /^(\d|offset|none|dashed|dotted|double|hidden|inset)/;

function surfaceColor(name, tokens) {
  return tokens[name] ?? TAILWIND_PALETTE[name];
}

/** The ratio of a ring colour on each surface, and the lowest. */
export function ringRatios(ring, tokens = THEMES.dark) {
  const per = SURFACES.map((s) => ({ ...s, ratio: contrastRatio(ring, surfaceColor(s.name, tokens)) }));
  return { per, min: Math.min(...per.map((p) => p.ratio)) };
}

/** The first colour toward white (hue kept, 1 % steps) whose lowest ratio on every surface reaches `need`; null when none does. */
export function nearestRing(from, need, tokens = THEMES.dark) {
  const c = parseColor(from);
  for (let pct = 0; pct <= 100; pct++) {
    const value = toHex({ r: c.r + (255 - c.r) * (pct / 100), g: c.g + (255 - c.g) * (pct / 100), b: c.b + (255 - c.b) * (pct / 100) });
    if (ringRatios(value, tokens).min >= need) return value;
  }
  return null;
}

/** Walk a folder for .jsx files, sorted, so the counts do not depend on the machine. */
function jsxFiles(dir) {
  return fs
    .readdirSync(dir, { withFileTypes: true })
    .sort((a, b) => a.name.localeCompare(b.name))
    .flatMap((e) => (e.isDirectory() ? jsxFiles(path.join(dir, e.name)) : e.name.endsWith(".jsx") ? [path.join(dir, e.name)] : []));
}

/**
 * The controls that draw a focus ring by class: each string literal holding `focus-visible:outline`,
 * grouped by the colour it names (`testnet`) or "none" (the browser's default ring).
 * Returns { byColour: { colour: { controls, files: [name] } } }.
 */
export function ringUsage(root = ROOT) {
  const byColour = {};
  for (const file of ["components", "app"].flatMap((d) => jsxFiles(path.join(root, d)))) {
    const name = path.relative(root, file).split(path.sep).join("/");
    for (const lit of fs.readFileSync(file, "utf8").matchAll(/(["'`])((?:(?!\1)[^\n])*?focus-visible:outline(?:(?!\1)[^\n])*?)\1/g)) {
      const colour = [...lit[2].matchAll(/focus-visible:outline-([a-z][\w-]*)/g)].map((m) => m[1]).find((c) => !WIDTH_OR_STYLE.test(c)) ?? "none";
      const slot = (byColour[colour] ??= { controls: 0, files: [] });
      slot.controls += 1;
      if (!slot.files.includes(name)) slot.files.push(name);
    }
  }
  return { byColour };
}

/** The ring colour options: the nearest lighter default, the same with room to spare, and the token the monitor already uses. */
export function ringCandidates(tokens = THEMES.dark) {
  const list = [
    { label: "Nearest lighter blue", value: nearestRing(DEFAULT_RING, AA_LARGE, tokens), how: "the default ring lightened toward white in 1 % steps, hue kept, until every surface reaches 3:1" },
    { label: "Lighter blue with room", value: nearestRing(DEFAULT_RING, AA_LARGE + MARGIN, tokens), how: "the same, until every surface reaches 4.5:1 (a thin 2 px ring is easier to see with room to spare)" },
    { label: "The `testnet` token", value: toHex(tokens.testnet), how: "the colour the controls with `outline-testnet` already use, so one token for all" },
  ];
  return list.filter((c, i) => c.value && list.findIndex((o) => o.value === c.value) === i);
}

const f2 = (r) => r.toFixed(2);
const names = (files) => files.map((f) => `\`${f}\``).join(", ");

function colourSection(tokens) {
  const usage = ringUsage().byColour;
  const own = Object.entries(usage).filter(([c]) => c !== "none").sort((a, b) => a[0].localeCompare(b[0]));
  const none = usage.none ?? { controls: 0, files: [] };
  const cands = ringCandidates(tokens);
  const now = ringRatios(DEFAULT_RING, tokens);
  const out = ["## #1 The focus colour", "", `Now: Chrome's default ring \`${DEFAULT_RING}\`, lowest ${f2(now.min)}:1 (WCAG 1.4.11 needs ${AA_LARGE}:1). It fails on a surface where the ring is the only cue.`, ""];
  out.push("**The rule to decide:** one token for every control, whatever it sits on. The surfaces it must reach are:", "");
  out.push("| Surface | Colour | Where it is seen | Default ring now |", "|---|---|---|---|");
  for (const [i, s] of SURFACES.entries()) out.push(`| \`${s.name}\` | \`${toHex(surfaceColor(s.name, tokens))}\` | ${s.where} | ${f2(now.per[i].ratio)}${now.per[i].ratio >= AA_LARGE ? " ✓" : " ✗"} |`);
  out.push("", "Controls that draw a ring by class today (counted from the source: one per class string):", "");
  out.push("| Ring colour | Controls | Files |", "|---|---|---|");
  for (const [c, u] of own) out.push(`| \`outline-${c}\` | ${u.controls} | ${u.files.length} files |`);
  out.push(`| none of its own (the browser's default \`${DEFAULT_RING}\`) | ${none.controls} | ${none.files.length ? names(none.files) : "—"} |`, "");
  out.push("The default-ring count is the classes with `focus-visible:outline` and no colour. A button with no ring class at all (the dialogs' buttons) shows the browser's own two-tone ring, which the keyboard pass calls \"not computed\"; a token class would change those too, in the fix story.", "");
  out.push("| Option | Colour | " + SURFACES.map((s) => `On \`${s.name}\``).join(" | ") + " | Hue moved | Distance from now |", "|---|---|" + SURFACES.map(() => "---|").join("") + "---|---|");
  for (const c of cands) {
    const r = ringRatios(c.value, tokens);
    out.push(`| ${c.label} | \`${c.value}\` | ${r.per.map((p) => `${f2(p.ratio)} ✓`).join(" | ")} | ${Math.round(hueGap(hueOf(c.value), hueOf(DEFAULT_RING)))}° | ${colorDistance(c.value, DEFAULT_RING)} |`);
  }
  out.push("", "What each option does to the controls:", "");
  out.push("| Option | How it is found | Controls whose ring changes | Controls that keep it |", "|---|---|---|---|");
  const testnetN = usage.testnet?.controls ?? 0;
  for (const c of cands) {
    const isTestnet = c.value === toHex(tokens.testnet);
    const changed = isTestnet ? none.controls : none.controls + testnetN;
    const kept = isTestnet ? testnetN : 0;
    const note = isTestnet ? `${none.controls} default-ring controls turn \`testnet\` blue (no \`outline-testnet\` control changes)` : `${none.controls} default-ring controls and all ${testnetN} \`outline-testnet\` controls move to this colour`;
    out.push(`| ${c.label} | ${c.how} | ${changed} (${note}) | ${kept} |`);
  }
  out.push("", "Recommendation (the designer's call): the `testnet` token. It already passes on every surface, changes only the controls that fail today, and makes one token the whole rule. A new lighter blue is the choice if the ring should differ from the testnet accent.", "");
  return out.join("\n");
}

const DIALOGS = [
  ["Close (Details, `ManualClose.jsx`)", "the opener \"Close…\" keeps focus (the dialog has no focus move)", "none: Tab leaves for the page behind it", "back on the page, not on \"Close…\"", "Cancel, the safe choice"],
  ["Rebalance (Account, `Rebalance.jsx`)", "the opener \"Rebalance\" keeps focus", "none: Tab leaves for the page behind it", "back on the page, not on \"Rebalance\"", "Cancel, the safe choice"],
  ["Assistant, on (`AssistantPanel.jsx`)", "the input takes focus when the sheet mounts (`input.current?.focus()`)", "a trap on the phone sheet only (`FOCUSABLE`, first and last)", "back on \"Ask\" (passes)", "the input, as today"],
  ["Assistant, off (`AssistantPanel.jsx`)", "the input is disabled, so the focus call does nothing and focus stays on \"Ask\"", "the phone trap runs, but its first stop is the close button", "back on \"Ask\" (passes)", "the close button, or the off notice made focusable"],
];

function dialogSection() {
  const out = ["## #2 and #3 Where focus goes when a dialog opens", "", "First-focus options for each dialog. Each row says what the code does now; the trade-off is in words under the table.", ""];
  out.push("| Dialog | Today: first focus | Today: Tab | Today: on close | Recommended first focus |", "|---|---|---|---|---|");
  for (const d of DIALOGS) out.push(`| ${d.join(" | ")} |`);
  out.push("", "The options for a dialog's first focus:", "");
  out.push("- **Cancel** (the safe choice): a keyboard user who presses Enter by reflex cancels instead of closing a position or resizing the book. One extra Tab to reach the confirm button. Right for Close and Rebalance, which place orders.");
  out.push("- **The title** (`tabIndex=-1`, focused by code): a screen reader reads the question first, and Enter does nothing. Costs one Tab to reach any button, and needs a focus style of its own. Right where the first action is not obviously safe.");
  out.push("- **The first field**: fastest to type into. Close and Rebalance have no field; the assistant's input is this option, which is why it is the recommended one there.");
  out.push("", "What the assistant's phone sheet already has, and what sharing one trap takes:", "");
  out.push("- Already in `AssistantPanel.jsx`: first focus on the input, Tab wrapping between the first and last focusable, Escape closing, and focus returning to the opener.");
  out.push("- To share one trap: move the Tab wrap and the opener return into one hook (`useDialogFocus(ref, { first, onClose })`), used by the three dialogs; each passes its own first-focus target. One place to test, and the assistant's desktop side panel (no trap, by design) opts out. A story of its own, after the designer picks the targets.");
  out.push("- Assistant off: the sheet's input is disabled, so the target must be another control. The close button keeps the sheet usable by keyboard; the off notice (made focusable) tells a screen-reader user why first.", "");
  out.push("Recommendation (the designer's call): Cancel for Close and Rebalance, the input for the assistant on, the close button for the assistant off; one shared trap that also returns focus to the opener.", "");
  return out.join("\n");
}

/** Controls per row on Details, from the components (a row's own buttons), and the measured cap. */
export const DETAILS_ROWS = [
  ["A leg in the positions table (`PositionsTable.jsx`)", "1–2", "the strike (opens the payoff chart), and \"Close…\" while the bot allows it"],
  ["A held leg (`HeldLegs.jsx`)", "1", "the open leg's name (opens the payoff chart)"],
  ["A trade in the history (`TradeHistory.jsx`)", "2", "the expand arrow, and \"Why?\""],
];

function detailsSection(stops) {
  const out = ["## #4 Details has 80 or more Tab stops", "", `Measured at 360 px: ${stops} Tab stops, the cap of the keyboard pass (\`frontend/e2e/phone-baseline.json\`), so the real count is higher. A keyboard user reaches the end of the page only by tabbing through each row.`, ""];
  out.push("| Row | Stops per row | Which |", "|---|---|---|");
  for (const r of DETAILS_ROWS) out.push(`| ${r.join(" | ")} |`);
  out.push("", "| Option | What a keyboard user gains | What it costs |", "|---|---|---|");
  out.push("| A. A skip link to the end of each table (\"Skip the positions table\"), the first stop of the table | Jumps over dozens of stops in one key; a screen reader lists it | One link and one anchor per table; the rows stay as they are |");
  out.push("| B. Fewer stops per row: a row menu (one button that opens Close, Why? and the chart) | 1 stop per row instead of 2–3, so 80 stops reach about twice as many rows | A new menu control to design, build and test; one more press to reach an action; the chart link loses its direct stop |");
  out.push("| C. Leave it | Nothing new | The page stays at 80+ stops; a keyboard user still tabs through every row to reach what follows the table |");
  out.push("", "No option is built here. Recommendation (the designer's call): A now (cheap, no layout change); B only if the row actions grow.", "");
  return out.join("\n");
}

/** The details page's stops as measured, from the pinned phone baseline (never compared). */
export function measuredDetailsStops(root = ROOT) {
  const j = JSON.parse(fs.readFileSync(path.join(root, "e2e", "phone-baseline.json"), "utf8"));
  return j.keyboard.pages.details.stops;
}

/** The whole sheet as markdown, from today's tokens and sources. */
export function buildSheet(tokens = THEMES.dark, stops = measuredDetailsStops()) {
  return `${[
    "# Keyboard and focus: a decision sheet (E12, #977)",
    "",
    "A decision sheet for the designer, for the four keyboard findings of the accessibility baseline (`responsive-a11y-baseline.md`, \"Keyboard and focus\", measured in #963): the options, and what each does to the rest of the monitor.",
    "It changes no colour, token, class or component, and builds none of the options: the designer picks once the prototype (#654) is approved, and the fixes are later UI stories.",
    "",
    "**Generated** by `frontend/__tests__/keyboard-candidates.test.js` from `app/globals.css`, the focus classes in `components/` and `app/`, and `e2e/phone-baseline.json`; do not edit by hand.",
    `When a token, a surface or a control's ring changes the test fails and asks for \`${REGENERATE}\` from \`frontend/\`.`,
    "",
    colourSection(tokens),
    dialogSection(),
    detailsSection(stops),
  ].join("\n").trimEnd()}\n`;
}
