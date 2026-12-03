"use client";

import { useCallback, useEffect, useState } from "react";
import { securitySummary } from "@/lib/api/auth";
import { ACCESS_ERROR, ACCESS_LOADING, ACCESS_TITLE, accessWords } from "@/lib/accountAccess";

/**
 * Account › Accounts you can act on (#968): the exchange accounts the
 * signed-in person may act on — every account for an admin and an unlinked
 * manager, a linked manager's accounts, none for a user — so a refused close
 * or rebalance is no surprise. Read from the person's own
 * GET /api/auth/security-summary (`access`); a failed read says so and lists
 * no account. Shows nothing else: no token, no credential.
 */
export default function AccountAccessCard() {
  const [state, setState] = useState({ status: "loading" });
  const [attempt, setAttempt] = useState(0);

  useEffect(() => {
    const controller = new AbortController();
    securitySummary(controller.signal)
      .then((s) => {
        if (controller.signal.aborted) return;
        const words = accessWords(s?.access);
        setState(words ? { status: "ok", words } : { status: "error" });
      })
      .catch(() => {
        if (!controller.signal.aborted) setState({ status: "error" });
      });
    return () => controller.abort();
  }, [attempt]);

  const retry = useCallback(() => {
    setState({ status: "loading" });
    setAttempt((n) => n + 1);
  }, []);
  return <AccountAccessView state={state} onRetry={retry} />;
}

/** The card for one state: { status: "loading" | "error" } or { status: "ok", words } (accessWords). */
export function AccountAccessView({ state, onRetry }) {
  return (
    <section aria-label={ACCESS_TITLE} className="min-w-0 rounded-lg border border-line bg-panel p-3">
      <h2 className="mb-2 text-sm font-semibold uppercase tracking-wide text-muted">{ACCESS_TITLE}</h2>
      {state.status === "loading" ? <p className="text-sm text-muted">{ACCESS_LOADING}</p> : null}
      {state.status === "error" ? (
        <div role="alert" className="flex flex-wrap items-center gap-2 text-sm">
          <p>{ACCESS_ERROR}</p>
          <button
            type="button"
            onClick={onRetry}
            className="inline-flex min-h-11 items-center rounded border border-line px-3 hover:bg-line/40 focus-visible:outline focus-visible:outline-2 focus-visible:outline-testnet"
          >
            Try again
          </button>
        </div>
      ) : null}
      {state.status === "ok" ? (
        <div className="space-y-2 text-sm">
          {state.words.accounts.length > 0 ? (
            <ul aria-label="Your accounts" className="list-disc space-y-1 pl-5">
              {state.words.accounts.map((name) => (
                <li key={name} className="break-words">
                  {name}
                </li>
              ))}
            </ul>
          ) : null}
          {state.words.lines.map((line) => (
            <p key={line} className="break-words">
              {line}
            </p>
          ))}
        </div>
      ) : null}
    </section>
  );
}
