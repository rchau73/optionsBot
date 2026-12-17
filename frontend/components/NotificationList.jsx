"use client";

import clsx from "clsx";
import { useEffect, useState } from "react";
import { useAssistant } from "./AssistantProvider";
import { ENGAGEMENT_KIND } from "@/lib/engagementAlert";
import { GROUPS, LISTED_KEY, newlyListed, rememberListed } from "@/lib/notifications";
import { formatDateTime } from "@/lib/format";
import { track } from "@/lib/track";

// The bell's list (#447), in its dropdown and on the /notifications page:
// Needs you, then Updates, newest first. Unread is a dot and bold text (never
// colour alone). Following an item marks it read; "Mark all read" marks the
// whole list, on every device of the person (read marks live in auth.db).

const TARGET = "inline-flex min-h-11 items-center rounded-md px-3 text-sm focus-visible:outline focus-visible:outline-2 focus-visible:outline-testnet";
const LINK = clsx(TARGET, "border border-line text-testnet hover:border-muted");

const EMPTY = {
  needs_you: "Nothing needs you.",
  updates: "No updates in the last 90 days.",
};

function readListed() {
  try {
    const ids = JSON.parse(window.localStorage.getItem(LISTED_KEY) ?? "[]");
    return Array.isArray(ids) ? ids.filter((id) => typeof id === "string") : [];
  } catch {
    return [];
  }
}

/**
 * needs_you_listed (#1099): once per Needs you item per browser, its kind
 * only. An id is remembered only when the event was sent (track is false
 * without the person's yes), so a later yes still reports it.
 */
function reportListed(items) {
  const reported = readListed();
  const sent = newlyListed(items, reported)
    .filter((item) => track("needs_you_listed", { kind: item.kind }))
    .map((item) => item.id);
  if (!sent.length) return;
  try {
    window.localStorage.setItem(LISTED_KEY, JSON.stringify(rememberListed(reported, sent)));
  } catch {
    // Storage full or blocked: the item may be reported again, counted once a week anyway.
  }
}

export default function NotificationList({ notifications, onFollow = () => {} }) {
  const { view, error, loading, markRead, markAllRead } = notifications;
  const [actionError, setActionError] = useState(null);
  const items = view?.items;
  useEffect(() => {
    if (items) reportListed(items);
  }, [items]);

  if (loading && !view) return <p className="px-3 py-2 text-sm text-muted">Loading your notifications…</p>;
  if (!view) {
    return (
      <p role="alert" className="px-3 py-2 text-sm text-warn">
        Your notifications could not be read: {error}.
      </p>
    );
  }

  const run = async (fn) => {
    setActionError(null);
    try {
      await fn();
    } catch (e) {
      setActionError(e.message);
    }
  };
  const anyUnread = view.items.some((i) => !i.read);
  const follow = (item) => {
    track("notification_followed", { kind: item.kind });
    if (!item.read) run(() => markRead([item.id]));
    onFollow(item);
  };

  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-center gap-2 px-3">
        <button type="button" disabled={!anyUnread} onClick={() => run(markAllRead)} className={clsx(TARGET, "ml-auto border border-line disabled:opacity-50")}>
          Mark all read
        </button>
      </div>
      {error ? (
        <p role="status" className="px-3 text-xs text-warn">
          Not refreshed: {error}. This is the last list read.
        </p>
      ) : null}
      {view.errors?.bot_events ? (
        <p role="status" className="px-3 text-xs text-warn">
          The bot&apos;s events could not be read ({view.errors.bot_events}); the rest is listed.
        </p>
      ) : null}
      {view.errors?.account_changes ? (
        <p role="status" className="px-3 text-xs text-warn">
          The changes to your account could not be read; the rest is listed.
        </p>
      ) : null}
      {actionError ? (
        <p role="alert" className="px-3 text-xs text-warn">
          Not saved: {actionError}.
        </p>
      ) : null}
      {GROUPS.map(([group, label]) => {
        const items = view.items.filter((i) => i.group === group);
        const unread = items.filter((i) => !i.read).length;
        return (
          <section key={group} aria-labelledby={`notifications-${group}`} className="space-y-1">
            <h3 id={`notifications-${group}`} className="px-3 text-xs font-semibold uppercase tracking-wide text-muted">
              {label}
              {group === "needs_you" && unread ? ` (${unread})` : ""}
            </h3>
            {items.length ? (
              <ul className="divide-y divide-line">
                {items.map((item) => (
                  <NotificationItem key={item.id} item={item} onFollow={follow} />
                ))}
              </ul>
            ) : (
              <p className="px-3 py-1 text-sm text-muted">{EMPTY[group]}</p>
            )}
          </section>
        );
      })}
    </div>
  );
}

/** One item: dot and bold while unread, its time, its text and what it leads to. */
function NotificationItem({ item, onFollow }) {
  return (
    <li className="flex gap-2 px-3 py-2 text-sm">
      <span aria-hidden="true" className={clsx("mt-1.5 h-2 w-2 shrink-0 rounded-full", item.read ? "bg-transparent" : "bg-testnet")} />
      <div className="min-w-0 flex-1 space-y-1">
        <p className={clsx(item.read ? "font-normal text-muted" : "font-semibold text-white")}>
          {item.read ? null : <span className="sr-only">Unread: </span>}
          {item.title}
        </p>
        <p className="text-xs text-muted">{formatDateTime(item.ts)}</p>
        {item.text ? <p className="break-words">{item.text}</p> : null}
        <FollowAction item={item} onFollow={onFollow} />
      </div>
    </li>
  );
}

/**
 * What an item leads to: the survey and "needs more" open the assistant
 * panel (the question, My requests), an accepted request its public issue,
 * a bot update the assistant's Why? (the facts of /api/explain), an admin's
 * engagement alert the Analytics page on its report (#1113). Nothing
 * outside the assistant's provider, except those two links.
 */
function FollowAction({ item, onFollow }) {
  const assistant = useAssistant();
  if (item.kind === ENGAGEMENT_KIND && item.href) {
    return (
      <a href={item.href} onClick={() => onFollow(item)} className={LINK}>
        Open Analytics
      </a>
    );
  }
  if (item.href) {
    return (
      <a href={item.href} target="_blank" rel="noreferrer" onClick={() => onFollow(item)} className={LINK}>
        The public issue
      </a>
    );
  }
  if (!assistant) return null;
  const action = actionOf(item, assistant);
  if (!action) return null;
  return (
    <button
      type="button"
      aria-label={action.name}
      onClick={(e) => {
        const from = e.currentTarget;
        onFollow(item);
        action.run(from);
      }}
      className={LINK}
    >
      {action.label}
    </button>
  );
}

/** The assistant action an item leads to: { label, name, run(from) }, or null (a What's new note says it all). */
function actionOf(item, assistant) {
  if (item.kind === "survey") return { label: "Open the question", name: "Open the question", run: (from) => assistant.openPanel({ from }) };
  if (item.kind === "request_needs_info" || item.kind === "request_status") {
    return { label: "Open My requests", name: "Open My requests", run: (from) => assistant.openPanel({ from, tab: "requests" }) };
  }
  if (item.kind === "bot_event" && item.why) return { label: "Why?", name: `Why? ${item.title}`, run: (from) => assistant.askWhy(item.why, from) };
  return null;
}
