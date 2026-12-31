// Phone data use (#1029), report-only: what an open monitor page costs in
// requests and bytes. The phone run (e2e/datause.spec.js) opens each menu page
// at 360 px, counts every response over a fixed window while the page is
// visible, then over a fixed window while it is hidden, and writes
// e2e/data-use-report.json (git-ignored). Nothing here fails a run: changing
// the visible refresh interval is a later decision from these figures.
// Pure helpers: no browser, no file system; Jest tests them directly.
import { menuItems } from "../lib/menu.js";

/** The phone the pages are measured on. */
export const DATA_USE_VIEWPORT = { width: 360, height: 800 };

/**
 * The two states, in the order they are measured, each counted over its own
 * window: visible a full minute (the slowest pollers, Income and the bell,
 * refresh once a minute), hidden 15 s (it should send nothing at all).
 */
export const DATA_USE_WINDOWS_MS = { visible: 60_000, hidden: 15_000 };
export const DATA_USE_STATES = Object.keys(DATA_USE_WINDOWS_MS);

/**
 * CI counts the full minute too since #1116: the phone ratchet
 * (e2e/ratchet.js) compares each page's visible requests and bytes with
 * e2e/phone-baseline.json, and a 10 s window (about 50 s less per phone job,
 * #1029) is too short to tell a regression from a poller's timing.
 */
export const DATA_USE_CI_WINDOWS_MS = DATA_USE_WINDOWS_MS;

/** The windows of this run: CI's short ones when `ci`, else the full ones. */
export function dataUseWindowsMs(ci) {
  return ci ? DATA_USE_CI_WINDOWS_MS : DATA_USE_WINDOWS_MS;
}

/** The bot chosen while measuring: the menu carries it, and Income, Activity, Worst case and How it works read only once one is chosen. */
export const DATA_USE_BOT = "btc";

/** The pages measured: every page of the menu (lib/menu.js), in its order, as its links open them with the bot chosen. */
export function dataUsePages() {
  return menuItems("/", { bot: DATA_USE_BOT }).map((item) => ({ name: item.key, path: item.href }));
}

/**
 * What one finished response counts as: { kind, bytes, path }. kind is "bot" for the
 * bots' data (/api/bots/…, what the pollers read), "api" for any other /api
 * call of the monitor, else "asset" (scripts, styles, images). bytes = the
 * response's headers and body as sent (Playwright's request.sizes()); missing
 * sizes count 0. path is the address without its query: one poller's endpoint.
 */
export function dataUseSample(url, sizes) {
  const pathname = new URL(url, "http://localhost").pathname;
  const kind = pathname.startsWith("/api/bots/") ? "bot" : pathname.startsWith("/api/") ? "api" : "asset";
  const bytes = Math.max(0, Number(sizes?.responseHeadersSize) || 0) + Math.max(0, Number(sizes?.responseBodySize) || 0);
  return { kind, bytes, path: pathname };
}

const perMinute = (n, windowMs) => Math.round((n * 60_000) / windowMs);

/**
 * One page in one state: { requests, bot_requests, api_requests, bytes,
 * requests_per_min, bytes_per_min, endpoints, largest_bytes } from the
 * window's samples. endpoints = the distinct paths read, largest_bytes = the
 * sum of each path's largest response: what one more poll of each endpoint
 * can add to a window when the pollers' timing shifts, the phone ratchet's
 * allowance (#1116).
 */
export function summariseDataUse(samples, windowMs) {
  const requests = samples.length;
  const bytes = samples.reduce((sum, s) => sum + s.bytes, 0);
  const largest = new Map();
  for (const s of samples) if (s.path) largest.set(s.path, Math.max(largest.get(s.path) ?? 0, s.bytes));
  return {
    requests,
    bot_requests: samples.filter((s) => s.kind === "bot").length,
    api_requests: samples.filter((s) => s.kind === "api").length,
    bytes,
    window_sec: windowMs / 1000,
    requests_per_min: perMinute(requests, windowMs),
    bytes_per_min: perMinute(bytes, windowMs),
    endpoints: largest.size,
    largest_bytes: [...largest.values()].reduce((sum, b) => sum + b, 0),
  };
}

/**
 * The report: per page its visible and hidden summaries, `ranked` the pages
 * by visible bytes per minute (heaviest first, ties by name), and
 * `hidden_bot_requests`, the bot data requests sent while hidden over all
 * pages (the metric: 0).
 */
export function dataUseReport(pages, generatedAt, windowsMs = DATA_USE_WINDOWS_MS) {
  const ranked = Object.entries(pages)
    .map(([page, p]) => ({
      page,
      visible_bytes_per_min: p.visible?.bytes_per_min ?? 0,
      visible_requests_per_min: p.visible?.requests_per_min ?? 0,
      hidden_requests_per_min: p.hidden?.requests_per_min ?? 0,
    }))
    .sort((a, b) => b.visible_bytes_per_min - a.visible_bytes_per_min || a.page.localeCompare(b.page));
  const hiddenBot = Object.values(pages).reduce((sum, p) => sum + (p.hidden?.bot_requests ?? 0), 0);
  return {
    generated_at: generatedAt,
    source: "cmd/monitor-demo (BTC, ETH), simulated data",
    viewport: `${DATA_USE_VIEWPORT.width} px`,
    window_sec: Object.fromEntries(DATA_USE_STATES.map((s) => [s, windowsMs[s] / 1000])),
    pages,
    ranked,
    hidden_bot_requests: hiddenBot,
  };
}

/**
 * The ranking as the Markdown table of docs/product/responsive-a11y-baseline.md, heaviest first.
 * A row starts with the page, never a number: rows starting "| <n> |" are the doc's accessibility findings (a11y-tokens.test.js).
 */
export function dataUseTable(report) {
  const kb = (bytes) => (bytes / 1024).toFixed(1);
  const rows = report.ranked.map((r) => {
    const p = report.pages[r.page];
    return `| ${r.page} | ${p.visible.requests_per_min} | ${kb(p.visible.bytes_per_min)} | ${p.hidden.requests_per_min} | ${p.hidden.bot_requests} |`;
  });
  return ["| Page | Requests/min visible | KB/min visible | Requests/min hidden | Bot requests hidden |", "| --- | --- | --- | --- | --- |", ...rows];
}
