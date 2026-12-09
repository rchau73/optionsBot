/**
 * The monitor's one polling loop (#1029): `run` now, then again `intervalMs`
 * after each read ends, but never while the page is hidden.
 *
 * - Hidden (`document.visibilityState === "hidden"`): the waiting timer is
 *   cleared and nothing more is asked for; a read already on the wire ends
 *   normally, its next one waits.
 * - Visible again: `run` at once (a fresh read), then the interval resumes.
 *   A page opened hidden reads first when it is shown.
 * - `run` handles its own errors; one that throws anyway does not stop the loop.
 *
 * Returns stop(): clears the timer and the listener (call it from the effect's
 * cleanup, after aborting the reads).
 */
export function pollWhileVisible(run, intervalMs, doc = typeof document === "undefined" ? null : document) {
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
    // Shown again: read at once, unless a read is already on the wire (its end schedules the next).
    if (paused && !running) {
      paused = false;
      step();
    } else if (running) {
      paused = false;
    }
  };

  doc?.addEventListener?.("visibilitychange", onChange);
  step();
  return () => {
    stopped = true;
    clearTimeout(timer);
    doc?.removeEventListener?.("visibilitychange", onChange);
  };
}
