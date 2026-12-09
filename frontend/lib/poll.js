/**
 * The monitor's one polling loop (#1029): `run` now, then again `intervalMs`
 * after each read ends, but never while the page is hidden.
 *
 * - Hidden (`document.visibilityState === "hidden"`): the waiting timer is
 *   cleared and nothing more is asked for; a read already on the wire ends
 *   normally, its next one waits.
 * - Visible again: `onResume()` first (the caller moves its staleness clock,
 *   so figures from before the pause show their age while the read is on the
 *   wire), then `run` at once (a fresh read), then the interval resumes.
 *   A page opened hidden reads first when it is shown.
 * - `run` handles its own errors; one that throws anyway does not stop the loop.
 *
 * Returns stop(): clears the timer and the listener (call it from the effect's
 * cleanup, after aborting the reads).
 */
export function pollWhileVisible(run, intervalMs, doc = typeof document === "undefined" ? null : document, { onResume } = {}) {
  let timer = null;
  let stopped = false;
  let running = false;
  let paused = false; // a read is due as soon as the page is shown

  const hidden = () => doc?.visibilityState === "hidden";

  const step = async () => {
    timer = null;
    if (stopped) return;
    if (hidden()) {
      paused = true;
      return;
    }
    running = true;
    try {
      await run();
    } catch {
      // run reports its own errors; the loop goes on
    } finally {
      running = false;
    }
    if (stopped) return;
    if (hidden()) paused = true;
    else timer = setTimeout(step, intervalMs);
  };

  const onChange = () => {
    if (stopped) return;
    if (hidden()) {
      clearTimeout(timer);
      timer = null;
      paused = true;
      return;
    }
    if (!paused) return; // already visible: nothing to resume
    try {
      onResume?.();
    } catch {
      // the caller's clock is its own business; the read still goes out
    }
    // Shown again: read at once, unless a read is already on the wire (its end schedules the next).
    paused = false;
    if (!running) step();
  };

  doc?.addEventListener?.("visibilitychange", onChange);
  step();
  return () => {
    stopped = true;
    clearTimeout(timer);
    doc?.removeEventListener?.("visibilitychange", onChange);
  };
}
