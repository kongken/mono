import { useId, useState, type ReactNode } from "react";
import { useRunner } from "@kongken/account/ui";
import type { Loaded } from "@kongken/mail-core/load";
import { Spinner } from "./Layout";
import { Problem } from "./mail";

/** One group of settings. */
export function Card({ title, hint, children }: { title: string; hint?: string; children: ReactNode }) {
  const id = useId();
  return (
    <section aria-labelledby={id} className="grid min-w-0 grid-cols-[minmax(0,1fr)] content-start gap-3 rounded-lg border bg-card p-4">
      <h2 id={id} className="font-semibold">{title}</h2>
      {hint ? <p className="text-sm leading-relaxed text-muted-foreground">{hint}</p> : null}
      {children}
    </section>
  );
}

/** What a card shows while it loads and when it cannot: a setting that is unavailable leaves the others alone. */
export function CardState<T>({ state, retry, texts, children }: { state: Loaded<T>; retry: () => void; texts?: Record<string, string>; children: (value: T) => ReactNode }) {
  if (state.kind === "loading") return <Spinner />;
  if (state.kind === "failed") return <Problem error={state.error} retry={retry} texts={texts} />;
  return children(state.value);
}

/** One change at a time, with its failure and its success message. */
export function useChange() {
  const { pending, run } = useRunner();
  const [error, setError] = useState<unknown>();
  const [done, setDone] = useState("");
  const change = (message: string, action: () => Promise<void>) =>
    void run(async () => {
      setError(undefined);
      setDone("");
      try {
        await action();
        setDone(message);
      } catch (e) {
        setError(e);
      }
    });
  return { pending, error, done, change };
}
