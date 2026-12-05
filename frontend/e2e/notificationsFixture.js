// The bell's list the phone check answers in the browser (#990): the demo has
// no request, survey or release of its own, so Notifications and the bell's
// dropdown would be measured on an empty list. Fixed items of every group, in
// the shape GET /api/notifications answers (lib/notifications.js
// buildNotifications): two that need the person (one unread), two updates.
// Only in the browser: the monitor's own list is not touched, and the
// browser's POSTs (mark read, settings) are answered with this same view.

/** The fixed items, newest first, as the server sends them (group and read set). */
export const NOTIFICATION_ITEMS = [
  {
    id: "survey:nps:never",
    kind: "survey",
    ts: "2026-11-30T10:00:00Z",
    title: "A short question from the team is waiting",
    text: "One optional question in Ask. Answer it, or choose Don't ask me again.",
    group: "needs_you",
    read: false,
  },
  {
    id: "request:R-0001:needs_info:1764410400000",
    kind: "request_needs_info",
    ts: "2026-11-29T10:00:00Z",
    request: "R-0001",
    title: "Your request R-0001 needs more",
    text: 'The reviewer asked for more about "A chart gap". Which bot was it on?',
    group: "needs_you",
    read: true,
  },
  {
    id: "bot:btc:42",
    kind: "bot_event",
    ts: "2026-11-28T10:00:00Z",
    title: "BTC · Stop-loss",
    text: "Bought back the put at the stop-loss.",
    why: { bot: "btc", seq: 42, kind: "close", instrument: "BTC-27NOV26-60000-P", at: "2026-11-28T10:00:00Z", question: null },
    group: "updates",
    read: false,
  },
  {
    id: "release:v0.3.0",
    kind: "whats_new",
    ts: "2026-11-20T10:00:00Z",
    title: "What's new in v0.3.0: The bell",
    text: "A bell in the menu bar lists what needs you and what changed.",
    group: "updates",
    read: true,
  },
];

/** The whole answer: the items, the badge's count (unread Needs you), every setting on, no error. */
export const NOTIFICATIONS_VIEW = {
  items: NOTIFICATION_ITEMS,
  needs_you: NOTIFICATION_ITEMS.filter((i) => i.group === "needs_you" && !i.read).length,
  settings: { bot_event: true, request_status: true, whats_new: true },
  errors: {},
};
