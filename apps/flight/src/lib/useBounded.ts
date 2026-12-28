import { useCallback, useEffect, useRef, useState } from "react";
import { PROBE_TIMEOUT_MS } from "./directory.ts";

export type Bounded<T> = { status: "loading" } | { status: "done"; value: T } | { status: "failed"; reason: "timeout" | "error" };

/**
 * Something the airport entry waits for, for at most PROBE_TIMEOUT_MS: after that it counts as failed even when `load`
 * ignores its signal (a script download that hangs cannot be aborted), and a late answer is dropped. `load` runs when
 * `enabled` becomes true and on every `again()`, never twice at once; the last answer stays until the next one
 * arrives, so repeating it unmounts nothing. `busy` is true while an `again()` is being answered. `load` must be a
 * stable function.
 */
export function useBounded<T>(enabled: boolean, load: (signal: AbortSignal) => Promise<T>): { state: Bounded<T>; busy: boolean; again: () => void } {
  const [state, setState] = useState<Bounded<T>>({ status: "loading" });
  const [attempt, setAttempt] = useState(0);
  const [busy, setBusy] = useState(false);
  const inFlight = useRef(false);
  const again = useCallback(() => {
    if (inFlight.current) return;
    inFlight.current = true;
    // Said at once, not when the effect runs: a page that asks again because a read failed shows no failure in between.
    setBusy(true);
    setAttempt((n) => n + 1);
  }, []);
  useEffect(() => {
    if (!enabled) return;
    const controller = new AbortController();
    let settled = false;
    const finish = () => {
      settled = true;
      clearTimeout(timer);
      inFlight.current = false;
      setBusy(false);
    };
    const settle = (next: Bounded<T>) => {
      if (settled) return;
      finish();
      setState(next);
    };
    const timer = setTimeout(() => {
      settle({ status: "failed", reason: "timeout" });
      controller.abort();
    }, PROBE_TIMEOUT_MS);
    inFlight.current = true;
    load(controller.signal).then(
      (value) => settle({ status: "done", value }),
      () => settle({ status: "failed", reason: "error" }),
    );
    return () => {
      if (!settled) finish();
      controller.abort();
    };
  }, [enabled, load, attempt]);
  return { state, busy, again };
}
