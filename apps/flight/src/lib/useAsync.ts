import { useCallback, useEffect, useRef, useState } from "react";

export type Async<T> = { status: "loading" } | { status: "done"; value: T } | { status: "failed"; error: unknown };

/**
 * Runs `load` again whenever `key` changes or `retry()` is called; a slower older answer never replaces a newer
 * one (the older request is aborted and its result ignored). While the answer for the current key and attempt has
 * not arrived the state is `loading`, whatever an earlier key returned.
 */
export function useAsync<T>(key: string, load: (signal: AbortSignal) => Promise<T>) {
  const [attempt, setAttempt] = useState(0);
  const token = `${key}#${attempt}`;
  const [settled, setSettled] = useState<{ token: string; result: Async<T> } | null>(null);
  const loadRef = useRef(load);
  useEffect(() => {
    loadRef.current = load;
  });

  useEffect(() => {
    const controller = new AbortController();
    loadRef.current(controller.signal).then(
      (value) => {
        if (!controller.signal.aborted) setSettled({ token, result: { status: "done", value } });
      },
      (error: unknown) => {
        if (!controller.signal.aborted) setSettled({ token, result: { status: "failed", error } });
      },
    );
    return () => controller.abort();
  }, [token]);

  const retry = useCallback(() => setAttempt((n) => n + 1), []);
  const state: Async<T> = settled && settled.token === token ? settled.result : { status: "loading" };
  return { state, retry };
}
