import { MagnifyingGlass } from "@phosphor-icons/react";
import { useState, type FormEvent } from "react";
import { Button } from "@kongken/ui/button";
import { Input } from "@kongken/ui/input";
import { MAX_QUERY_LENGTH, normalizeQuery } from "@/lib/airline-search";
import type { AirlineQuery } from "@/lib/query";
import { AirlineResults } from "./AirlineResults";

/** The airline search box and its answer. The box keeps what was typed; the address keeps what was searched. */
export function AirlineSearchPage({ query, q, search, open }: { query: AirlineQuery; q: string; search: (text: string) => void; open: (code: string, replace: boolean) => void }) {
  const [text, setText] = useState(q);
  const [lastQ, setLastQ] = useState(q);
  // Back and Forward change the address; the box follows it.
  if (q !== lastQ) {
    setLastQ(q);
    setText(q);
  }
  const submit = (event: FormEvent) => {
    event.preventDefault();
    search(normalizeQuery(text));
  };
  return (
    <div>
      <form onSubmit={submit} role="search" className="flex gap-2">
        <div className="relative min-w-0 flex-1">
          <MagnifyingGlass className="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground" aria-hidden />
          <Input
            value={text}
            onChange={(event) => setText(event.target.value)}
            maxLength={MAX_QUERY_LENGTH}
            className="h-11 pl-9"
            placeholder="代码或航司名称，例如 CX、CPA、Cathay"
            aria-label="搜索航司"
            enterKeyHint="search"
            autoCapitalize="none"
            autoCorrect="off"
            spellCheck={false}
          />
        </div>
        <Button type="submit" className="h-11 px-5">
          查找
        </Button>
      </form>
      <p className="mt-2 text-xs text-muted-foreground">支持 IATA（2 位，如 CX）与 ICAO（3 位，如 CPA）代码，以及航司的英文名称。</p>
      <div className="mt-5">
        <AirlineResults query={query} q={q} open={open} onClear={() => search("")} />
      </div>
    </div>
  );
}
