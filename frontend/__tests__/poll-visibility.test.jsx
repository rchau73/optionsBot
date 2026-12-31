/**
 * Phone data use (#1029): the monitor's pollers stop while the page is hidden
 * and read at once when it is shown again (lib/poll.js pollWhileVisible).
 */
import { act, renderHook } from "@testing-library/react";
import { pollWhileVisible } from "@/lib/poll";
import { useMonitor } from "@/hooks/useMonitor";
import { useBotSummary } from "@/hooks/useBotSummary";
import { usePayoff } from "@/hooks/usePayoff";
import { navigation } from "@/lib/api/http";
import { DATA_USE_CI_WINDOWS_MS, DATA_USE_STATES, DATA_USE_WINDOWS_MS, dataUsePages, dataUseReport, dataUseSample, dataUseTable, dataUseWindowsMs, summariseDataUse } from "@/e2e/dataUse";
import { menuItems } from "@/lib/menu";

/** A document stand-in whose visibility the test sets. */
function fakeDoc(state = "visible") {
  const listeners = new Set();
  return {
    get visibilityState() {
      return state;
    },
    addEventListener: (type, fn) => type === "visibilitychange" && listeners.add(fn),
    removeEventListener: (type, fn) => listeners.delete(fn),
    set(next) {
      state = next;
      listeners.forEach((fn) => fn());
    },
    listeners,
  };
}

/** Lets pending promise callbacks run (the loop awaits `run`). */
const flush = async () => {
  for (let i = 0; i < 5; i++) await Promise.resolve();
};

/** Sets the real document's visibility and tells the listeners. */
function setPageVisibility(state) {
  Object.defineProperty(document, "visibilityState", { configurable: true, get: () => state });
  act(() => {
    document.dispatchEvent(new Event("visibilitychange"));
  });
}

describe("pollWhileVisible", () => {
  beforeEach(() => jest.useFakeTimers());
  afterEach(() => jest.useRealTimers());

  test("reads at once, then every interval while visible", async () => {
    const doc = fakeDoc();
    const run = jest.fn(async () => {});
    const stop = pollWhileVisible(run, 1000, doc);
    await flush();
    expect(run).toHaveBeenCalledTimes(1);
    jest.advanceTimersByTime(1000);
    await flush();
    expect(run).toHaveBeenCalledTimes(2);
    jest.advanceTimersByTime(1000);
    await flush();
    expect(run).toHaveBeenCalledTimes(3);
    stop();
  });

  test("hidden: nothing more is read, however long", async () => {
    const doc = fakeDoc();
    const run = jest.fn(async () => {});
    const stop = pollWhileVisible(run, 1000, doc);
    await flush();
    doc.set("hidden");
    jest.advanceTimersByTime(60 * 60 * 1000);
    await flush();
    expect(run).toHaveBeenCalledTimes(1);
    stop();
  });

  test("shown again: reads at once, then resumes the interval", async () => {
    const doc = fakeDoc();
    const run = jest.fn(async () => {});
    const stop = pollWhileVisible(run, 1000, doc);
    await flush();
    doc.set("hidden");
    jest.advanceTimersByTime(10_000);
    doc.set("visible");
    await flush();
    expect(run).toHaveBeenCalledTimes(2); // no wait for the interval
    jest.advanceTimersByTime(999);
    await flush();
    expect(run).toHaveBeenCalledTimes(2);
    jest.advanceTimersByTime(1);
    await flush();
    expect(run).toHaveBeenCalledTimes(3);
    stop();
  });

  test("a read on the wire when the page hides ends, and the next waits for the page", async () => {
    const doc = fakeDoc();
    let finish;
    const run = jest.fn(() => new Promise((resolve) => (finish = resolve)));
    const stop = pollWhileVisible(run, 1000, doc);
    doc.set("hidden");
    finish();
    await flush();
    jest.advanceTimersByTime(10_000);
    await flush();
    expect(run).toHaveBeenCalledTimes(1);
    doc.set("visible");
    await flush();
    expect(run).toHaveBeenCalledTimes(2);
    stop();
  });

  test("hidden and shown again during a read: one loop, not two", async () => {
    const doc = fakeDoc();
    let finish;
    const run = jest.fn(() => new Promise((resolve) => (finish = resolve)));
    const stop = pollWhileVisible(run, 1000, doc);
    doc.set("hidden");
    doc.set("visible");
    expect(run).toHaveBeenCalledTimes(1); // the read on the wire stands for the fresh one
    finish();
    await flush();
    jest.advanceTimersByTime(1000);
    await flush();
    expect(run).toHaveBeenCalledTimes(2);
    finish();
    await flush();
    jest.advanceTimersByTime(1000);
    await flush();
    expect(run).toHaveBeenCalledTimes(3);
    stop();
  });

  test("a page opened hidden reads first when shown", async () => {
    const doc = fakeDoc("hidden");
    const run = jest.fn(async () => {});
    const stop = pollWhileVisible(run, 1000, doc);
    jest.advanceTimersByTime(5000);
    await flush();
    expect(run).not.toHaveBeenCalled();
    doc.set("visible");
    await flush();
    expect(run).toHaveBeenCalledTimes(1);
    stop();
  });

  test("a read that throws does not stop the loop", async () => {
    const doc = fakeDoc();
    const run = jest.fn(async () => {
      throw new Error("boom");
    });
    const stop = pollWhileVisible(run, 1000, doc);
    await flush();
    jest.advanceTimersByTime(1000);
    await flush();
    expect(run).toHaveBeenCalledTimes(2);
    stop();
  });

  test("shown again: onResume runs before the fresh read, once per pause", async () => {
    const doc = fakeDoc();
    const order = [];
    const run = jest.fn(async () => order.push("run"));
    const stop = pollWhileVisible(run, 1000, doc, { onResume: () => order.push("resume") });
    await flush();
    doc.set("visible"); // already visible: nothing to resume
    await flush();
    expect(order).toEqual(["run"]);
    doc.set("hidden");
    jest.advanceTimersByTime(10_000);
    doc.set("visible");
    await flush();
    expect(order).toEqual(["run", "resume", "run"]);
    stop();
  });

  test("stop clears the timer and the listener", async () => {
    const doc = fakeDoc();
    const run = jest.fn(async () => {});
    const stop = pollWhileVisible(run, 1000, doc);
    await flush();
    stop();
    expect(doc.listeners.size).toBe(0);
    jest.advanceTimersByTime(5000);
    doc.set("hidden");
    doc.set("visible");
    await flush();
    expect(run).toHaveBeenCalledTimes(1);
  });
});

/** A fetch answering the monitor's API like one BTC bot; records every URL. */
function fakeApi({ events = [], gate = null } = {}) {
  const urls = [];
  const json = (body, status = 200, headers = {}) => ({ ok: status < 400, status, headers: new Headers(headers), json: async () => body });
  const fetch = jest.fn(async (url) => {
    urls.push(url);
    if (gate?.on && url.endsWith("/status")) await gate.until; // a read held on the wire
    if (url === "/api/bots") return json({ bots: [{ name: "btc" }], pollMs: 1000 });
    if (url.includes("/events?")) {
      // As the bot answers (internal/orders/recent.go since): the newest `limit` events after `since`.
      const params = new URL(url, "http://x").searchParams;
      const since = Number(params.get("since"));
      const limit = Math.min(Number(params.get("limit") ?? 50), 500);
      return json({ events: events.filter((e) => e.seq > since).slice(-limit) });
    }
    if (url.includes("/trades?")) return json({ trades: [] });
    if (url.endsWith("/status")) return json({ underlying: "BTC", event_counts: { fill: events.length } });
    return json({});
  });
  return { fetch, urls, botUrls: () => urls.filter((u) => u.startsWith("/api/bots/")) };
}

describe("the monitor's pollers while hidden (#1029)", () => {
  const realFetch = global.fetch;
  beforeEach(() => jest.useFakeTimers());
  afterEach(() => {
    jest.useRealTimers();
    global.fetch = realFetch;
    delete document.visibilityState;
  });

  /** Runs timers and promises for `ms`. */
  const elapse = async (ms) => {
    await act(async () => {
      jest.advanceTimersByTime(ms);
      await flush();
    });
  };

  test("Scenario: hidden page — no further bot data requests are sent (useMonitor)", async () => {
    const api = fakeApi();
    global.fetch = api.fetch;
    const { unmount } = renderHook(() => useMonitor());
    await elapse(0);
    await elapse(3000);
    expect(api.botUrls().length).toBeGreaterThan(0);
    setPageVisibility("hidden");
    await elapse(1000); // a read already on the wire ends
    const before = api.urls.length;
    await elapse(10 * 60 * 1000);
    expect(api.urls.length).toBe(before);
    unmount();
  });

  test("Scenario: return — read at once, and every journal event from the pause comes in", async () => {
    const events = [{ seq: 1, type: "fill", ts: "2026-12-09T00:00:00Z" }];
    const api = fakeApi({ events });
    global.fetch = api.fetch;
    const { result, unmount } = renderHook(() => useMonitor());
    await elapse(0);
    await elapse(1000);
    setPageVisibility("hidden");
    await elapse(1000);
    // The bot journals while the page is away.
    events.push({ seq: 2, type: "fill", ts: "2026-12-09T00:01:00Z" }, { seq: 3, type: "fill", ts: "2026-12-09T00:02:00Z" });
    const before = api.urls.length;
    await elapse(5 * 60 * 1000);
    expect(api.urls.length).toBe(before);
    setPageVisibility("visible");
    await elapse(0);
    const fresh = api.urls.slice(before);
    expect(fresh).toContain("/api/bots/btc/status");
    expect(fresh).toContain("/api/bots/btc/events?since=1&limit=500");
    expect(result.current.bots[0].stale).toBe(false);
    unmount();
  });

  test("Scenario: return — the old figures show STALE while the fresh read is on the wire", async () => {
    let release;
    const gate = { on: false, until: new Promise((resolve) => (release = resolve)) };
    const api = fakeApi({ gate });
    global.fetch = api.fetch;
    const { result, unmount } = renderHook(() => useMonitor());
    await elapse(0);
    await elapse(1000);
    expect(result.current.bots[0].stale).toBe(false);
    setPageVisibility("hidden");
    await elapse(1000);
    await elapse(4 * 60 * 60 * 1000); // four hours away
    gate.on = true; // the return read hangs on a slow phone network
    setPageVisibility("visible");
    await elapse(0);
    expect(result.current.bots[0].stale).toBe(true);
    gate.on = false;
    await act(async () => {
      release();
      await flush();
    });
    await elapse(0);
    expect(result.current.bots[0].stale).toBe(false);
    unmount();
  });

  test("Scenario: return — a pause with more than 200 journal events loses none of them", async () => {
    const events = [{ seq: 1, type: "fill", ts: "2026-12-09T00:00:00Z" }];
    const api = fakeApi({ events });
    global.fetch = api.fetch;
    const { result, unmount } = renderHook(() => useMonitor());
    await elapse(0);
    await elapse(1000);
    setPageVisibility("hidden");
    await elapse(1000);
    for (let seq = 2; seq <= 351; seq++) events.push({ seq, event: "hedge", data: { change: "opened" }, ts: "2026-12-09T01:00:00Z" });
    await elapse(60 * 60 * 1000);
    setPageVisibility("visible");
    await elapse(0);
    const seqs = (result.current.hedgeEvents.btc ?? []).map((e) => e.seq);
    expect(seqs[0]).toBe(2);
    expect(seqs).toHaveLength(350);
    unmount();
  });

  test("bot discovery retries only while visible, and stops once found", async () => {
    let up = false;
    const api = fakeApi();
    global.fetch = jest.fn(async (url, init) => {
      if (url === "/api/bots" && !up) throw new Error("offline");
      return api.fetch(url, init);
    });
    const discoveries = () => global.fetch.mock.calls.filter(([u]) => u === "/api/bots").length;
    const { result, unmount } = renderHook(() => useMonitor());
    await elapse(0);
    expect(result.current.error).toMatch(/monitor server/);
    await elapse(2000);
    await elapse(2000);
    expect(discoveries()).toBe(3);
    setPageVisibility("hidden");
    await elapse(10 * 60 * 1000);
    expect(discoveries()).toBe(3);
    up = true;
    setPageVisibility("visible");
    await elapse(0);
    expect(discoveries()).toBe(4);
    expect(result.current.names).toEqual(["btc"]);
    await elapse(60 * 1000);
    expect(discoveries()).toBe(4);
    unmount();
  });

  test("Scenario: no false alarm — a pause sends no analytics event", async () => {
    const api = fakeApi();
    global.fetch = api.fetch;
    const { unmount } = renderHook(() => useMonitor());
    await elapse(0);
    setPageVisibility("hidden");
    await elapse(60 * 1000);
    setPageVisibility("visible");
    await elapse(0);
    expect(api.urls.filter((u) => u.startsWith("/api/events"))).toEqual([]);
    unmount();
  });

  test("Scenario: session ended while away — the return shows the sign-in page", async () => {
    const api = fakeApi();
    let expired = false;
    global.fetch = jest.fn(async (url, init) => {
      if (expired && url === "/api/auth/refresh") return { ok: false, status: 401, headers: new Headers(), json: async () => ({}) };
      if (expired) return { ok: false, status: 401, headers: new Headers({ "x-monitor-session": "required" }), json: async () => ({}) };
      return api.fetch(url, init);
    });
    const assign = jest.spyOn(navigation, "assign").mockImplementation(() => {});
    const { unmount } = renderHook(() => useBotSummary("btc"));
    await elapse(0);
    setPageVisibility("hidden");
    expired = true;
    await elapse(60 * 60 * 1000);
    expect(assign).not.toHaveBeenCalled();
    setPageVisibility("visible");
    await elapse(0);
    expect(assign).toHaveBeenCalledWith(expect.stringMatching(/^\/login\?next=/));
    assign.mockRestore();
    unmount();
  });

  test("usePayoff pauses while hidden too", async () => {
    const api = fakeApi();
    global.fetch = api.fetch;
    const { unmount } = renderHook(() => usePayoff("btc"));
    await elapse(0);
    setPageVisibility("hidden");
    await elapse(1000);
    const before = api.botUrls().length;
    await elapse(10 * 60 * 1000);
    expect(api.botUrls().length).toBe(before);
    setPageVisibility("visible");
    await elapse(0);
    expect(api.botUrls().length).toBeGreaterThan(before);
    unmount();
  });
});

describe("the phone run's data use report (e2e/dataUse.js)", () => {
  test("measures every menu page, visible a minute then hidden", () => {
    expect(dataUsePages().map((p) => p.name)).toEqual(menuItems("/").map((i) => i.key));
    // Opened as the menu's links open them once a bot is chosen: the bot pages read only then.
    expect(dataUsePages().find((p) => p.name === "activity").path).toBe("/activity?bot=btc");
    expect(DATA_USE_STATES).toEqual(["visible", "hidden"]);
    expect(DATA_USE_WINDOWS_MS.visible).toBe(60_000);
    // CI counts the full minute too (#1116): the phone ratchet compares the visible figures with the baseline.
    expect(dataUseWindowsMs(false)).toBe(DATA_USE_WINDOWS_MS);
    expect(dataUseWindowsMs(true)).toEqual({ visible: 60_000, hidden: 15_000 });
    expect(dataUseReport({}, "2026-12-09T00:00:00Z", DATA_USE_CI_WINDOWS_MS).window_sec).toEqual({ visible: 60, hidden: 15 });
  });

  test("a response counts as bot data, another /api call or an asset, with its headers and body", () => {
    expect(dataUseSample("http://127.0.0.1:3290/api/bots/btc/status", { responseHeadersSize: 200, responseBodySize: 1000 })).toEqual({ kind: "bot", bytes: 1200, path: "/api/bots/btc/status" });
    expect(dataUseSample("/api/notifications?bot=btc", { responseHeadersSize: 100, responseBodySize: 50 })).toEqual({ kind: "api", bytes: 150, path: "/api/notifications" });
    expect(dataUseSample("/_next/static/chunks/app.js", { responseHeadersSize: 10, responseBodySize: 90 })).toEqual({ kind: "asset", bytes: 100, path: "/_next/static/chunks/app.js" });
    // A failed request or sizes the browser could not tell count as no bytes.
    expect(dataUseSample("/api/bots/btc/events", null)).toEqual({ kind: "bot", bytes: 0, path: "/api/bots/btc/events" });
    expect(dataUseSample("/api/bots/btc/events", { responseHeadersSize: -1, responseBodySize: undefined })).toEqual({ kind: "bot", bytes: 0, path: "/api/bots/btc/events" });
  });

  test("a window's samples become per-minute figures", () => {
    const samples = [
      { kind: "bot", bytes: 1000, path: "/api/bots/btc/summary" },
      { kind: "bot", bytes: 500, path: "/api/bots/btc/summary" },
      { kind: "api", bytes: 100, path: "/api/notifications" },
    ];
    // Two endpoints: one more poll of each could add at most 1000 + 100 bytes to the window.
    expect(summariseDataUse(samples, 15_000)).toEqual({ requests: 3, bot_requests: 2, api_requests: 1, bytes: 1600, window_sec: 15, requests_per_min: 12, bytes_per_min: 6400, endpoints: 2, largest_bytes: 1100 });
    expect(summariseDataUse([], 60_000)).toEqual({ requests: 0, bot_requests: 0, api_requests: 0, bytes: 0, window_sec: 60, requests_per_min: 0, bytes_per_min: 0, endpoints: 0, largest_bytes: 0 });
  });

  test("the report ranks the heaviest page first and counts bot requests while hidden", () => {
    const quiet = summariseDataUse([], 15_000);
    const pages = {
      income: { visible: summariseDataUse([{ kind: "bot", bytes: 2048 }], 60_000), hidden: quiet },
      overview: { visible: summariseDataUse([{ kind: "bot", bytes: 10_240 }, { kind: "bot", bytes: 10_240 }], 60_000), hidden: quiet },
      activity: { visible: summariseDataUse([{ kind: "bot", bytes: 2048 }], 60_000), hidden: summariseDataUse([{ kind: "bot", bytes: 10 }], 15_000) },
    };
    const report = dataUseReport(pages, "2026-12-09T00:00:00Z");
    expect(report.ranked.map((r) => r.page)).toEqual(["overview", "activity", "income"]); // a tie goes by name
    expect(report.hidden_bot_requests).toBe(1);
    expect(report.window_sec).toEqual({ visible: 60, hidden: 15 });
    expect(dataUseTable(report)).toEqual([
      "| Page | Requests/min visible | KB/min visible | Requests/min hidden | Bot requests hidden |",
      "| --- | --- | --- | --- | --- |",
      "| overview | 2 | 20.0 | 0 | 0 |",
      "| activity | 1 | 2.0 | 4 | 1 |",
      "| income | 1 | 2.0 | 0 | 0 |",
    ]);
  });

  test("the table's rows never start with a number, so the baseline doc's findings tables do not read them", () => {
    const report = dataUseReport({ overview: { visible: summariseDataUse([], 60_000), hidden: summariseDataUse([], 15_000) } }, "2026-12-09T00:00:00Z");
    for (const line of dataUseTable(report)) expect(line).not.toMatch(/^\| \d+ \|/);
  });
});
