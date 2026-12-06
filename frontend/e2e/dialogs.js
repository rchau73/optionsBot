// The dialogs a person opens on the monitor, and the routes the browser checks
// answer for them so nothing reaches a bot (#990): shared by the viewport check
// (phone.spec.js, their fit) and the headers check (headers.spec.js, #1006: no
// script-policy violation while each is open).
import { ANALYTICS_ROUTES } from "./analyticsFixture.js";
import { expect } from "./fixtures.js";
import { NOTIFICATIONS_VIEW } from "./notificationsFixture.js";
import { viewportPages } from "./phone.js";

// What the Rebalance dialog's preview shows: a canned dry run, so the
// dialog has its usual length (the demo serves no rebalance).
const DRY_RUN = {
  dry_run: true,
  done: true,
  limit_im_pct: 20,
  im_pct: 12.4,
  share_per_slot: 0.0124,
  margin_balance: 1.27,
  unit: "BTC",
  actions: [
    { strangle_id: "st-1", slot: "25d/0.16Δ", action: "top_up", call: "BTC-DEMO-110000-C", put: "BTC-DEMO-90000-P", qty: 0.1, target_qty: 0.4, detail: "slot short of its share by 0.1 (demo)" },
    { strangle_id: "st-2", slot: "45d/0.16Δ", action: "top_up", call: "BTC-DEMO-114000-C", put: "BTC-DEMO-87000-P", qty: 0.1, target_qty: 0.4, detail: "slot short of its share by 0.1 (demo)" },
    { strangle_id: "st-3", slot: "60d/0.18Δ", action: "kept", qty: 0, target_qty: 0.3, detail: "within its share (demo)" },
  ],
};

// The demo never enables Close (no regime-side block) nor Rebalance (its
// margin policy is frozen). To measure their dialogs, the browser's copy of
// the demo's answers is changed to enable them, and the dialogs' own POSTs are
// answered here: nothing reaches a bot. Every dialog is left with Escape.
export async function enableOrderDialogs(page) {
  await page.route("**/api/bots/btc/positions", async (route) => {
    const res = await route.fetch();
    const body = await res.json();
    const leg = body.strangles?.[0]?.legs?.[0];
    if (leg) leg.manual_close = { allowed: true, reason: "phone check: enabled to measure the dialog", after: "The slot keeps its other leg (demo).", rebuilt: false };
    await route.fulfill({ response: res, json: body });
  });
  await page.route("**/api/bots/btc/status", async (route) => {
    const res = await route.fetch();
    const body = await res.json();
    if (body.risk?.status) Object.assign(body.risk.status, { frozen: false, freeze_reason: "" });
    await route.fulfill({ response: res, json: body });
  });
  await page.route("**/api/bots/*/rebalance", (route) => route.fulfill({ json: DRY_RUN }));
  await page.route("**/api/bots/*/close", (route) => route.fulfill({ status: 403, json: { error: "phone check: nothing is sent" } }));
}

// The admin Analytics routes answer the fixed analytics fixture (#925), so the
// usage cards, the DORA tiles and the release train render and are measured.
// Only in this browser: the monitor itself keeps analytics off.
export async function serveAnalytics(page) {
  await page.route(
    (url) => Object.hasOwn(ANALYTICS_ROUTES, url.pathname),
    (route) => route.fulfill({ json: ANALYTICS_ROUTES[new URL(route.request().url()).pathname], headers: { "Cache-Control": "no-store" } }),
  );
}

// Routes answered in the browser for a while (#990): installed, then removed
// once `fn` is done, so the pages measured before and after see the demo's own answers.
export async function withRoutes(page, routes, fn) {
  for (const [url, handler] of routes) await page.route(url, handler);
  try {
    return await fn();
  } finally {
    for (const [url, handler] of routes) await page.unroute(url, handler);
  }
}

export const REFUSED = { status: 403, json: { error: "phone check: nothing is sent" } };

// The bell's list (e2e/notificationsFixture.js): every GET and POST gets the fixed view.
export const NOTIFICATION_ROUTES = [["**/api/notifications**", (route) => route.fulfill({ json: NOTIFICATIONS_VIEW, headers: { "Cache-Control": "no-store" } })]];

// The consent notice shows while the answer is "never asked" (the throwaway admin's own answer too, #990);
// told so here, whatever the user database holds, while the overview is measured; an answer is refused, nothing is saved.
export const CONSENT_ROUTES = [
  ["**/api/consent", (route) => (route.request().method() === "GET" ? route.fulfill({ json: { consent: null }, headers: { "Cache-Control": "no-store" } }) : route.fulfill(REFUSED))],
];

// The futures hedge on, switchable, with a canned switch-off preview; the switch itself is refused.
const HEDGE_ROUTES = [
  [
    "**/api/bots/*/hedge**",
    (route) => {
      if (route.request().method() !== "GET") return route.fulfill(REFUSED);
      const preview = new URL(route.request().url()).searchParams.get("preview") === "true";
      return route.fulfill({ json: preview ? { hedge: HEDGE_STATE, switchable: true, preview: HEDGE_PREVIEW } : { hedge: HEDGE_STATE, switchable: true } });
    },
  ],
];

// The Users page with one manager besides the throwaway admin (its Reset link and Edit accounts
// are enabled) and two demo accounts; every change to a user is refused.
const USERS_ROUTES = [
  [
    "**/api/admin/users",
    async (route) => {
      if (route.request().method() !== "GET") return route.fulfill(REFUSED);
      const res = await route.fetch();
      const body = await res.json();
      body.users = [...(body.users ?? []), PHONE_MANAGER];
      body.accounts = PHONE_ACCOUNTS;
      return route.fulfill({ response: res, json: body });
    },
  ],
  ["**/api/admin/users/**", (route) => route.fulfill(REFUSED)],
];

// What the hedge routes answer: the shape of /api/hedge (#657), round demo figures.
const HEDGE_STATE = {
  available: true,
  enabled: true,
  since: "2026-11-30T10:00:00Z",
  by: "phonecheck",
  kill_switch: false,
  halted: false,
  underlying: "BTC",
  instrument: "BTC-PERPETUAL",
  perp_usd: -10000,
  perp_delta_coin: -0.1,
  options_delta_coin: 0.1,
  net_delta_coin: 0,
  band_coin: 0.05,
  orders_last_hour: 1,
  max_orders_per_hour: 12,
  shed_now: "",
  benchmark: { since: "2026-11-30T10:00:00Z", advantage_coin: 0, advantage_usd: 0, hedge_pnl_coin: 0, legs_coin: 0, real_trades: 1, virtual_trades: 0, legs: [], note: "An estimate (demo)." },
};
const HEDGE_PREVIEW = {
  underlying: "BTC",
  instrument: "BTC-PERPETUAL",
  perp_usd: -10000,
  unrealised_coin: -0.0004,
  unrealised_usd: -30,
  funding_coin: 0,
  close_fee_coin: 0.0001,
  close_fee_usd: 5,
  delta_now_coin: 0,
  delta_after_coin: 0.1,
  im_pct_now: 18,
  im_pct_after: 19,
  mm_pct_now: 14,
  mm_pct_after: 15,
  limit_im_pct: 20,
  max_mm_pct: 35,
  scenarios: [
    { move_pct: -10, pnl_coin: -0.05, pnl_usd: -4000 },
    { move_pct: -5, pnl_coin: -0.02, pnl_usd: -1500 },
    { move_pct: 5, pnl_coin: 0.01, pnl_usd: 800 },
    { move_pct: 10, pnl_coin: 0.01, pnl_usd: 700 },
  ],
  warnings: ["Without the hedge the options carry +0.1 BTC of delta (demo)."],
};
const PHONE_MANAGER = { id: 999999, username: "phonecheck-manager", role: "manager", email: null, created_at: "2026-11-01T10:00:00Z", last_sign_in_at: null, accounts: [] };
const PHONE_ACCOUNTS = [
  { account_id: "demo-btc", label: "Demo BTC", environment: "testnet" },
  { account_id: "demo-eth", label: "Demo ETH", environment: "testnet" },
];

export const enabled = (page, name) => page.getByRole("button", { name, exact: true }).and(page.locator(":enabled")).first();

// A page's path by its key (lib/menu.js, or a page off the menu bar), never typed here.
export const pathOf = (key) => viewportPages().find((p) => p.name === key && !p.assistant).path;

// The person's menu is the signed-in name ▾ (UserMenu): open it, pick an item.
const fromUserMenu = (item) => async (page) => {
  await page.getByRole("button", { name: `${process.env.PHONE_ADMIN_USERNAME} ▾`, exact: true }).click();
  await page.getByRole("menuitem", { name: item, exact: true }).click();
};

// Each dialog (phone.js DIALOG_NAMES) with the page it opens from, the control
// that shows the page is ready, how it opens, the routes it needs answered in
// the browser (nothing reaches a bot), and `self` when role=dialog is its own box.
// Delete my account is measured on its first screen only: it is never confirmed.
export const DIALOGS = {
  close: { page: "details", ready: (page) => enabled(page, "Close…"), open: (page) => enabled(page, "Close…").click() },
  rebalance: {
    page: "account",
    ready: (page) => enabled(page, "Rebalance"),
    open: async (page) => {
      await enabled(page, "Rebalance").click();
      await expect(page.getByRole("dialog").getByText(/Would send|Nothing to send/)).toBeVisible();
    },
  },
  change_password: { page: "details", ready: (page) => enabled(page, "Close…"), open: fromUserMenu("Change password") },
  active_sessions: {
    page: "details",
    ready: (page) => enabled(page, "Close…"),
    open: async (page) => {
      await fromUserMenu("Active sessions")(page);
      await expect(page.getByRole("dialog").getByText("Loading your sessions…")).toHaveCount(0, { timeout: 10_000 });
    },
  },
  download_my_data: { page: "details", ready: (page) => enabled(page, "Close…"), open: fromUserMenu("Download my data") },
  delete_account: { page: "details", ready: (page) => enabled(page, "Close…"), open: fromUserMenu("Delete my account") },
  payoff: {
    page: "details",
    ready: (page) => page.locator('button[aria-haspopup="dialog"][title*="payoff chart"]').first(),
    open: (page) => page.locator('button[aria-haspopup="dialog"][title*="payoff chart"]').first().click(),
    self: true,
  },
  hedge_switch_off: {
    page: "account",
    routes: HEDGE_ROUTES,
    ready: (page) => enabled(page, "Switch off…"),
    open: async (page) => {
      await enabled(page, "Switch off…").click();
      await expect(page.getByRole("dialog").getByTestId("hedge-preview")).toBeVisible();
    },
  },
  reset_link: {
    page: "users",
    routes: USERS_ROUTES,
    ready: (page) => page.getByTestId(`user-${PHONE_MANAGER.username}`).getByRole("button", { name: "Reset link", exact: true }),
    open: (page) => page.getByTestId(`user-${PHONE_MANAGER.username}`).getByRole("button", { name: "Reset link", exact: true }).click(),
  },
  account_links: {
    page: "users",
    routes: USERS_ROUTES,
    ready: (page) => enabled(page, `Edit accounts of ${PHONE_MANAGER.username}`),
    open: (page) => enabled(page, `Edit accounts of ${PHONE_MANAGER.username}`).click(),
  },
  notification_bell: {
    page: "details",
    routes: NOTIFICATION_ROUTES,
    ready: (page) => page.getByRole("button", { name: /^Notifications/ }).first(),
    open: (page) => page.getByRole("button", { name: /^Notifications/ }).first().click(),
    self: true,
  },
};
