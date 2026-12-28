import { useState } from "react";
import { MAX_QUERY_LENGTH, normalizeQuery } from "@/lib/airline-search";
import type { AirlineQuery } from "@/lib/query";
import { AirlineResults } from "./AirlineResults";
import { EntrySearchCard } from "./SearchCard";

/** The airline search box and its answer. The box keeps what was typed; the address keeps what was searched. */
export function AirlineSearchPage({ query, q, search, open }: { query: AirlineQuery; q: string; search: (text: string) => void; open: (code: string, replace: boolean) => void }) {
  const [text, setText] = useState(q);
  const [lastQ, setLastQ] = useState(q);
  // Back and Forward change the address; the box follows it.
  if (q !== lastQ) {
    setLastQ(q);
    setText(q);
  }
  return (
    <div>
      <EntrySearchCard
        title="查找航司"
        description="按代码或名称查找样本目录里的航司"
        label="搜索航司"
        placeholder="代码或航司名称，例如 CX、CPA、Cathay"
        hint="支持 IATA（2 位，如 CX）与 ICAO（3 位，如 CPA）代码，以及航司的英文名称。"
        text={text}
        setText={setText}
        maxLength={MAX_QUERY_LENGTH}
        onSubmit={() => search(normalizeQuery(text))}
      />
      <div className="mt-6">
        <AirlineResults query={query} q={q} open={open} onClear={() => search("")} />
      </div>
    </div>
  );
}
