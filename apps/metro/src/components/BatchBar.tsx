import { useRef, useState } from "react";
import { Button } from "@kongken/ui/button";
import { Input } from "@kongken/ui/input";
import { FloppyDisk } from "@phosphor-icons/react";
import { parseYear, yearProblem } from "@/lib/format";
import { Alert, Field } from "./extras";

/**
 * What is done with the lines picked for one batch: a year for all of them, and saving. It stays at the bottom of the
 * screen while the list is in view and ends with it, so it covers neither the last card nor what follows the list.
 */
export function BatchBar({ count, hidden, error, busy, onSave, onCancel }: {
  count: number;
  /** How many of the picked lines the page's filter is hiding. */
  hidden: number;
  error?: string;
  busy: boolean;
  onSave: (year: number | undefined) => void;
  onCancel: () => void;
}) {
  const [value, setValue] = useState("");
  const [problem, setProblem] = useState<string>();
  const input = useRef<HTMLInputElement>(null);
  return (
    <form
      noValidate
      aria-label="批量标记"
      aria-busy={busy}
      data-testid="batch-bar"
      className="sticky bottom-[calc(4.5rem+env(safe-area-inset-bottom))] z-30 mt-4 grid gap-3 rounded-xl bg-surface-lowest p-4 shadow-float ring-1 ring-outline-variant md:bottom-4"
      onSubmit={(e) => {
        e.preventDefault();
        const year = parseYear(value);
        if (Number.isNaN(year)) {
          setProblem(yearProblem());
          input.current?.focus();
          return;
        }
        setProblem(undefined);
        onSave(year);
      }}
    >
      {error ? <Alert>{error}</Alert> : null}
      <div className="flex flex-wrap items-end gap-x-4 gap-y-2">
        <p role="status" className="min-w-0 flex-1 basis-full text-sm text-on-variant sm:basis-40 sm:self-center">
          <span className="font-headline text-base font-bold text-ink">已选 {count} 条</span>
          {hidden > 0 ? <span className="ml-2 sm:ml-0 sm:block">其中 {hidden} 条不在当前筛选中</span> : null}
        </p>
        <div className="flex min-w-0 flex-1 items-end gap-2 sm:flex-none">
          <div className="min-w-0 flex-1 sm:w-48">
            <Field label="乘坐年份（可选）" error={problem}>
              {(a) => <Input {...a} ref={input} inputMode="numeric" value={value} placeholder="对所选线路都生效" disabled={busy} className="h-11 bg-surface-low text-base" onChange={(e) => setValue(e.target.value)} />}
            </Field>
          </div>
          <Button type="button" variant="outline" className="min-h-11" disabled={busy} onClick={onCancel}>取消</Button>
          <Button type="submit" className="min-h-11" disabled={busy || count === 0}><FloppyDisk aria-hidden />{busy ? "正在保存…" : "保存"}</Button>
        </div>
      </div>
    </form>
  );
}
