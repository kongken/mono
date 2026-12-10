import { MagnifyingGlass } from "@phosphor-icons/react";
import { useState, type FormEvent } from "react";
import { Button } from "@kongken/ui/button";
import { Input } from "@kongken/ui/input";
import { MAX_QUERY_LENGTH, normalizeQuery } from "@/lib/search";
import type { AirportQuery } from "@/lib/query";
import { AirportResults } from "./AirportResults";

/** The search box and its answer. The box keeps what was typed; the address keeps what was searched. */
export function SearchPage({ query, q, search, open }: { query: AirportQuery; q: string; search: (text: string) => void; open: (iata: string, replace: boolean) => void }) {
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
            placeholder="代码、机场名称或城市，例如 HKG、VHHH、Hong Kong"
            aria-label="搜索机场"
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
      <p className="mt-2 text-xs text-muted-foreground">支持 IATA（如 HKG）与 ICAO（如 VHHH）代码，以及英文的机场名称或服务城市。只收录少量试点机场。</p>
      <div className="mt-5">
        <AirportResults query={query} q={q} open={open} onClear={() => search("")} />
      </div>
    </div>
  );
}
