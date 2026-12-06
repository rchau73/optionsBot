// Phone parity of the monitor (#996, epic E12). The desktop and phone layouts
// of the overview are read apart (jsdom applies no CSS) on the fixture states
// of test/phoneParityStates.js, and every claim of the inventory
// (test/phoneParity.js) is checked against what renders. The designer's sheet,
// docs/product/responsive-phone-parity.md, is built from the inventory:
// out of date → UPDATE_PARITY_SHEET=1 npm test -- phone-parity (from frontend/).
import fs from "node:fs";
import path from "node:path";
import { cloneElement } from "react";
import { fireEvent, render, screen } from "@testing-library/react";
import { AccountView } from "@/components/AccountPage";
import { ActivityView } from "@/components/ActivityPage";
import DetailsPage from "@/components/DetailsPage";
import MenuBar from "@/components/MenuBar";
import Monitor from "@/components/Monitor";
import { PositionsScreen } from "@/components/PositionsPage";
import { useMonitor } from "@/hooks/useMonitor";
import { usePathname, useSearchParams } from "next/navigation";
import {
  buildSheet, counts, ITEMS, OPTIONS, read, SHEET_PATH, snapshot, UPDATE_COMMAND, unmapped, WIDTH_BRANCHES, widthProblems,
} from "@/test/phoneParity";
import { monitorData, NOW, rememberVisit, STATES } from "@/test/phoneParityStates";

jest.mock("@/hooks/useMonitor", () => ({ useMonitor: jest.fn() }));
jest.mock("@/lib/track", () => ({ track: jest.fn(() => true) }));
jest.mock("next/navigation", () => ({ usePathname: jest.fn(), useSearchParams: jest.fn(), useRouter: jest.fn(() => ({ push: jest.fn(), replace: jest.fn() })) }));
jest.mock("@/lib/api/notifications", () => ({ fetchNotifications: jest.fn(() => new Promise(() => {})) }));
// Two points of history, so both P&L charts draw.
jest.mock("@/hooks/usePnlHistory", () => ({
  usePnlHistory: (names) => {
    const points = [0, 1].map((i) => ({ t: Date.parse("2026-10-27T12:00:00Z") + i * 3_600_000, totalUsd: 400 + i, realisedUsd: 300, total: 0.004, realised: 0.003, bots: {} }));
    return { points, perBot: Object.fromEntries((names ?? []).map((n) => [n, points])), error: null, loading: false };
  },
}));
jest.mock("recharts", () => {
  const actual = jest.requireActual("recharts");
  return { ...actual, ResponsiveContainer: ({ children }) => cloneElement(children, { width: 800, height: 400 }) };
});

const REPO = path.join(__dirname, "..", "..");
const SHEET = path.join(REPO, SHEET_PATH);

// Rewrite the sheet before any test reads it, so a first update run works without one.
beforeAll(() => {
  if (process.env.UPDATE_PARITY_SHEET === "1") fs.writeFileSync(SHEET, buildSheet());
});

const realFetch = global.fetch;
beforeEach(() => {
  jest.useFakeTimers({ now: NOW });
  // The Account page's own loads (hedge, consent, privacy) answer with nothing to show.
  global.fetch = jest.fn(() => new Promise(() => {}));
});
afterEach(() => {
  jest.useRealTimers();
  global.fetch = realFetch;
});

// --- rendering one state ------------------------------------------------------------

/** The overview of one state: { data, ctx, desktop, phone, unmount }. */
function overview(state) {
  const data = monitorData(state);
  useMonitor.mockReturnValue(data);
  rememberVisit(data.bots);
  const view = render(<Monitor bot="btc" />);
  const desktop = screen.getByTestId("desktop-monitor");
  const phone = desktop.previousElementSibling; // the sm:hidden wrapper; empty with no bot
  const ctx = { state, bots: data.bots, bot: data.bots.find((b) => b.name === "btc") ?? { name: "btc" } };
  return { data, ctx, desktop, phone, unmount: view.unmount };
}

const events = (bot) => {
  const a = bot.summary?.last_action;
  return a ? [{ seq: 5, kind: a.kind === "close" ? "close" : "open", at: a.at, instrument: a.instrument, qty: a.qty, reason: a.rule, pnl: a.pnl_coin }] : [];
};

/** The pages an item can be "elsewhere" on, rendered on the same fixtures with the same bot. */
const PAGES = {
  Account: ({ data }) => render(<AccountView bots={data.bots} error={data.error} polledAt={data.polledAt} />),
  Activity: ({ ctx }) => render(<ActivityView bot={ctx.bot.name} events={[]} trades={events(ctx.bot)} now={NOW} />),
  "Details (pro)": () => render(<DetailsPage />),
  "Details (pro): P&L panel opened": () => {
    const view = render(<DetailsPage />);
    fireEvent.click(screen.getByRole("button", { name: /P&L in USD \(every range\)/ })); // the one in-page tap
    return view;
  },
  Positions: ({ data, ctx }) => render(<PositionsScreen names={data.names ?? []} bot={ctx.bot.name} payoff={ctx.bot.payoff} error={ctx.bot.payoffError} hedge={ctx.bot.hedge} />),
  "Phone overview: other coin": () => {
    const view = render(<Monitor bot="btc" />);
    const phone = screen.getByTestId("phone-overview");
    const eth = [...phone.querySelectorAll("button")].find((b) => b.textContent === "ETH");
    if (!eth) return { ...view, container: phone }; // a state with one bot has no other coin: nothing to read
    fireEvent.click(eth); // the one tap
    return { ...view, container: screen.getByTestId("phone-overview") };
  },
};

/** The states an item is checked in: those it names, where the desktop shows it. */
const statesOf = (item) => item.states ?? Object.keys(STATES);

// One render per state and page, read once (#996 review): every item's probe runs on the snapshots.
const cache = new Map();
const entryOf = (state) => {
  if (!cache.has(state)) {
    const o = overview(state);
    cache.set(state, { data: o.data, ctx: o.ctx, desktop: snapshot(o.desktop), phone: snapshot(o.phone), pages: {} });
    o.unmount();
  }
  return cache.get(state);
};
const pageOf = (e, page) => {
  if (!e.pages[page]) {
    useMonitor.mockReturnValue(e.data);
    rememberVisit(e.data.bots);
    window.localStorage.removeItem("monitor.panel.pnl");
    const view = PAGES[page](e);
    e.pages[page] = snapshot(view.container);
    view.unmount();
  }
  return e.pages[page];
};

/**
 * Checks one claim on every state of the item where the desktop shows it.
 * damage: changes the live phone layout first (a fresh render, not the cache).
 * A missing item must be on neither the phone overview nor any page of PAGES.
 * Returns { problems, checked } — checked: how many states the desktop showed it in.
 */
function checkItem(item, { damage } = {}) {
  const problems = [];
  let checked = 0;
  for (const state of statesOf(item)) {
    let e = entryOf(state);
    if (damage) {
      const o = overview(state);
      damage(o);
      e = { ...e, phone: snapshot(o.phone) };
      o.unmount();
    }
    if (!item.desktop(e.desktop, e.ctx)) continue;
    checked += 1;
    const { status, shows, page } = item.phone;
    const onPhone = shows(e.phone, e.ctx);
    if (status === "on_screen" && !onPhone) problems.push(`${item.id}: not on the phone overview in state "${state}"`);
    if (status === "missing") {
      if (onPhone) problems.push(`${item.id}: marked missing but the phone overview now shows it (state "${state}"): update its entry in frontend/test/phoneParity.js`);
      // Every page, on the first state that shows the item (the P&L panel variant is Details again).
      const pages = checked === 1 ? Object.keys(PAGES).filter((p) => !p.includes("panel opened")) : [];
      for (const p of pages) {
        if (shows(pageOf(e, p), e.ctx)) problems.push(`${item.id}: marked missing but the page "${p}" shows it (state "${state}"): mark it elsewhere in frontend/test/phoneParity.js`);
      }
    }
    if (status === "elsewhere" && !shows(pageOf(e, page), e.ctx)) problems.push(`${item.id}: the page "${page}" does not show it (state "${state}")`);
  }
  return { problems, checked };
}

// --- the scenarios ---------------------------------------------------------------------

describe("Scenario: the desktop overview is fully accounted for", () => {
  test.each(Object.keys(STATES))("%s: every region, heading, button, link and alert maps to an item", (state) => {
    const { desktop } = overview(state);
    expect(unmapped(desktop)).toEqual([]);
  });

  test("every item has a unique id and says on_screen, elsewhere with its page and taps, or missing with a recommendation", () => {
    expect(new Set(ITEMS.map((i) => i.id)).size).toBe(ITEMS.length);
    for (const i of ITEMS) {
      expect([i.id, ["on_screen", "elsewhere", "missing"].includes(i.phone.status), Boolean(i.name && i.where)]).toEqual([i.id, true, true]);
      if (i.phone.status === "elsewhere") expect([i.id, i.phone.page in PAGES, i.phone.taps >= 1]).toEqual([i.id, true, true]);
      if (i.phone.status === "missing") expect([i.id, i.phone.recommend in OPTIONS, i.phone.why.length > 20]).toEqual([i.id, true, true]);
      for (const s of i.states ?? []) expect([i.id, s in STATES]).toEqual([i.id, true]);
    }
  });

  test("every landmark an item claims to cover renders in some state, so the inventory does not rot", () => {
    const left = ITEMS.flatMap((i) => (i.covers ?? []).map(([kind, re]) => ({ id: i.id, kind, re })));
    const seen = new Set();
    for (const state of Object.keys(STATES)) {
      const o = overview(state);
      const d = read(o.desktop);
      for (const c of left) if (d[c.kind](c.re)) seen.add(c);
      o.unmount();
    }
    expect(left.filter((c) => !seen.has(c)).map((c) => `${c.id}: ${c.kind} ${c.re}`)).toEqual([]);
  });
});

describe("Scenario: a new desktop item without a phone answer fails", () => {
  test.each([
    ["region", '<section aria-label="Funding paid"></section>'],
    ["heading", "<h2>Funding paid</h2>"],
    ["button", '<button type="button">Funding paid</button>'],
    ["link", '<a href="/funding">Funding paid</a>'],
    ["alert", '<div role="alert">Funding paid</div>'],
  ])("a new %s on the desktop overview is named", (kind, html) => {
    const { desktop } = overview("profit");
    desktop.insertAdjacentHTML("beforeend", html);
    expect(unmapped(desktop)).toEqual([`${kind} "Funding paid"`]);
  });
});

describe("Scenario: every claim holds on the rendered pages", () => {
  // One test per item, so a failure names it. Covers on_screen, elsewhere and missing.
  test.each(ITEMS.map((i) => [i.id, i.phone.status, i]))("%s is %s", (id, status, item) => {
    const { problems, checked } = checkItem(item);
    expect([id, checked > 0]).toEqual([id, true]); // the desktop shows it in some state
    expect(problems).toEqual([]);
  });

  /** The fewest taps from the phone overview to a page: 1 through a visible link, 2 behind the ☰ menu or a dropdown. */
  test("the taps of every elsewhere item are those of the overview's links and the menu bar", () => {
    const o = overview("profit");
    usePathname.mockReturnValue("/");
    useSearchParams.mockReturnValue(new URLSearchParams("bot=btc"));
    const menu = render(<MenuBar person={{ username: "ana", role: "viewer" }} />);
    const hrefs = () => [...menu.container.querySelectorAll("a[href]"), ...o.phone.querySelectorAll("a[href]")].map((a) => a.getAttribute("href").split("?")[0]);
    const direct = new Set(hrefs());
    const behind = new Set();
    for (const button of ["Operational ▾", "Help ▾"]) {
      fireEvent.click(screen.getByRole("button", { name: button }));
      hrefs().forEach((h) => behind.add(h));
    }
    const route = { Account: "/account", Activity: "/activity", "Details (pro)": "/details", Positions: "/positions" };
    const tapsTo = (href) => (direct.has(href) ? 1 : behind.has(href) ? 2 : null);
    const wanted = (page) => {
      if (page === "Details (pro): P&L panel opened") return tapsTo("/details") + 1;
      if (page === "Phone overview: other coin") return 1;
      return tapsTo(route[page]);
    };
    for (const i of ITEMS.filter((x) => x.phone.status === "elsewhere")) expect([i.id, i.phone.taps]).toEqual([i.id, wanted(i.phone.page)]);
  });
});

const item = (id) => ITEMS.find((i) => i.id === id);

describe("Scenario: a claimed phone location is checked", () => {
  test("an elsewhere item its page does not show fails naming the item and the page", () => {
    const claim = item("margin");
    const { problems } = checkItem({ ...claim, states: ["profit"], phone: { ...claim.phone, page: "Positions" } });
    expect(problems).toEqual(['margin: the page "Positions" does not show it (state "profit")']);
  });
});

describe("Scenario: a false missing claim fails", () => {
  test("a missing item another page shows fails naming the item and the page", () => {
    const claim = { ...item("footer"), states: ["profit"], phone: { status: "missing", recommend: "show", why: "claimed missing although Details states it", shows: (d) => d.has("refreshes every") } };
    const { problems } = checkItem(claim);
    expect(problems).toEqual(['footer: marked missing but the page "Details (pro)" shows it (state "profit"): mark it elsewhere in frontend/test/phoneParity.js']);
  });
});

describe("Scenario: a lost item fails", () => {
  test("an on_screen item the phone overview stops showing fails naming the item and the state", () => {
    const lose = ({ phone }) => phone.querySelector("[aria-label='Worst case right now']").remove();
    const { problems } = checkItem({ ...item("worst"), states: ["profit", "loss"] }, { damage: lose });
    expect(problems).toEqual(['worst: not on the phone overview in state "profit"', 'worst: not on the phone overview in state "loss"']);
  });
});

describe("Scenario: a fixed gap leaves the list", () => {
  test("a missing item the phone overview now shows fails asking for its entry to be updated", () => {
    const fix = ({ phone }) => phone.append("GEX 40s ago");
    const { problems } = checkItem({ ...item("gex-age"), states: ["profit"] }, { damage: fix });
    expect(problems).toEqual(['gex-age: marked missing but the phone overview now shows it (state "profit"): update its entry in frontend/test/phoneParity.js']);
  });

  test("text only a screen reader gets does not count as shown", () => {
    const { phone } = overview("profit");
    expect(phone.textContent).toContain("regime POSITIVE"); // the phone chart's sr-only caption
    expect(read(phone).has("POSITIVE")).toBe(false);
  });
});

/** Every source file under app/ and components/. */
function sources() {
  const out = {};
  const walk = (dir) => {
    for (const e of fs.readdirSync(path.join(__dirname, "..", dir), { withFileTypes: true })) {
      const rel = `${dir}/${e.name}`;
      if (e.isDirectory()) walk(rel);
      else if (/\.(js|jsx|css)$/.test(e.name)) out[rel] = fs.readFileSync(path.join(__dirname, "..", rel), "utf8");
    }
  };
  walk("app");
  walk("components");
  return out;
}

describe("Scenario: a new width-dependent branch is listed", () => {
  test("every width-dependent branch under app/ and components/ is listed with its parity status", () => {
    expect(widthProblems(sources())).toEqual([]);
    for (const b of WIDTH_BRANCHES) expect([b.file, Boolean(b.differs && b.status)]).toEqual([b.file, true]);
  });

  test.each([
    ["a new file hiding content below sm", "components/New.jsx", '<p className="hidden sm:block">x</p>', "sm:block ×1"],
    ["hidden above a breakpoint", "components/New.jsx", '<p className="md:hidden">x</p>', "md:hidden ×1"],
    ["a max- variant", "components/New.jsx", '<p className="max-sm:sr-only">x</p>', "max-sm:sr-only ×1"],
    ["a table-row", "components/New.jsx", '<tr className="hidden sm:table-row">x</tr>', "sm:table-row ×1"],
    ["sr-only to visible", "components/New.jsx", '<p className="sr-only sm:not-sr-only">x</p>', "sm:not-sr-only ×1"],
    ["invisible to visible", "components/New.jsx", '<p className="invisible sm:visible">x</p>', "sm:visible ×1"],
    ["an arbitrary min- breakpoint", "components/New.jsx", '<p className="hidden min-[640px]:block">x</p>', "min-[640px]:block ×1"],
    ["an arbitrary max- breakpoint", "components/New.jsx", '<p className="max-[600px]:hidden">x</p>', "max-[600px]:hidden ×1"],
    ["a CSS media query", "components/New.css", "@media (min-width: 640px) { .a { display: none } }", "@media (min-width ×1"],
    ["a media query in code", "components/New.jsx", 'window.matchMedia("(max-width: 639px)")', "matchMedia ×1"],
  ])("%s fails naming the file", (_, file, source, found) => {
    expect(widthProblems({ ...sources(), [file]: source })).toEqual([expect.stringContaining(`${file}: width-dependent code ${found}, listed none`)]);
  });

  test("one more branch in a listed file fails naming it", () => {
    const files = sources();
    files["components/Monitor.jsx"] += '\n<div className="sm:hidden" />';
    expect(widthProblems(files)).toEqual([expect.stringMatching(/^components\/Monitor\.jsx: .*sm:hidden ×2/)]);
  });

  test("layout-only classes are not branches", () => {
    expect(widthProblems({ "components/New.jsx": '<div className="grid sm:grid-cols-2 sm:flex-none overflow-hidden sm:p-4" />' }, [])).toEqual([]);
  });
});

describe("Scenario: the sheet matches the inventory", () => {
  test("the committed sheet is today's (UPDATE_PARITY_SHEET=1 rewrites it)", () => {
    const committed = fs.existsSync(SHEET) ? fs.readFileSync(SHEET, "utf8") : "";
    expect(committed === buildSheet() ? "up to date" : `${SHEET_PATH} is out of date with the inventory: regenerate it with ${UPDATE_COMMAND}`).toBe("up to date");
  });

  test("an inventory change shows in the sheet", () => {
    expect(buildSheet(ITEMS.filter((i) => i.id !== "gex-age"))).not.toBe(buildSheet());
  });

  test("missing items come first, the risk ones on top, and the metric counts them", () => {
    const sheet = buildSheet();
    expect(sheet.indexOf("## Missing on a phone")).toBeLessThan(sheet.indexOf("## Elsewhere"));
    const rows = sheet.split("## Missing on a phone")[1].split("## Elsewhere")[0].split("\n").filter((l) => /^\| .*\(`/.test(l));
    const risks = rows.map((l) => l.split(" | ")[1]);
    expect(risks).toEqual([...risks].sort().reverse()); // every "yes" before every "no"
    const n = counts();
    expect(rows).toHaveLength(n.missing);
    expect(sheet).toContain(`**Missing on a phone: ${n.missing}**, of which **risk items: ${n.riskMissing}**`);
  });
});
