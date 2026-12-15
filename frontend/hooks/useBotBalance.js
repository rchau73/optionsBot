"use client";

import { useEffect, useState } from "react";
import { fetchBotBalance } from "@/lib/api/bots";
import { BALANCE_POLL_MS } from "@/lib/balance";
import { pollWhileVisible } from "@/lib/poll";

/**
 * Polls one bot's /api/balance (#1082). Returns { data, error, at }: data = the
 * latest answer, kept on a failed read (the card then shows its age, so an old
 * figure is never shown as current); error = why the last read failed; at = when it was read (ms).
 */
export function useBotBalance(bot) {
  const [state, setState] = useState({ data: null, error: null, at: null });

  useEffect(() => {
    if (!bot) return undefined;
    let stopped = false;
    const controller = new AbortController();
    const tick = async () => {
      try {
        const data = await fetchBotBalance(bot, controller.signal);
        if (!stopped) setState({ data, error: null, at: Date.now() });
      } catch (e) {
        if (!stopped && e?.name !== "AbortError") setState((s) => ({ data: s.data, error: e.message, at: Date.now() }));
      }
    };
    const stop = pollWhileVisible(tick, BALANCE_POLL_MS);
    return () => {
      stopped = true;
      controller.abort();
      stop();
    };
  }, [bot]);

  return state;
}
