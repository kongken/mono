import { useCallback, useEffect, useRef, useState } from "react";
import { createEpoch } from "@kongken/account/latest";

export type Loaded<T> = { kind: "loading" } | { kind: "ready"; value: T } | { kind: "failed"; error: unknown };

/**
 * Loads something for a page; only the newest answer counts. `reload` keeps what is shown until the
 * new answer is there, `put` shows a value a change has just returned.
 */
export function useLoad<T>(read: () => Promise<T>, deps: unknown[]): { state: Loaded<T>; reload: () => void; put: (value: T) => void } {
  const [state, setState] = useState<Loaded<T>>({ kind: "loading" });
  const [reads] = useState(createEpoch);
  const latest = useRef(read);
  latest.current = read;
  const load = useCallback(
    (fresh: boolean) => {
      const current = reads.begin();
      if (fresh) setState({ kind: "loading" });
      latest.current().then(
        (value) => current() && setState({ kind: "ready", value }),
        (error: unknown) => current() && setState({ kind: "failed", error }),
      );
    },
    [reads],
  );
  useEffect(() => {
    load(true);
    return () => reads.invalidate();
  }, [load, reads, ...deps]);
  const reload = useCallback(() => load(false), [load]);
  const put = useCallback(
    (value: T) => {
      reads.invalidate();
      setState({ kind: "ready", value });
    },
    [reads],
  );
  return { state, reload, put };
}
