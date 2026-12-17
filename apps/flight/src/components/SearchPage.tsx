import { useState } from "react";
import { MAX_QUERY_LENGTH, normalizeQuery } from "@/lib/search";
import type { AirportQuery } from "@/lib/query";
import { AirportResults } from "./AirportResults";
import { SearchCard } from "./SearchCard";

/** The search box and its answer. The box keeps what was typed; the address keeps what was searched. */
export function SearchPage({ query, q, search, open }: { query: AirportQuery; q: string; search: (text: string) => void; open: (iata: string, replace: boolean) => void }) {
  const [text, setText] = useState(q);
  const [lastQ, setLastQ] = useState(q);
  // Back and Forward change the address; the box follows it.
  if (q !== lastQ) {
    setLastQ(q);
    setText(q);
  }
  return (
    <div>
      <SearchCard
        title="查找机场"
        description="按代码、名称或城市查找试点机场"
        label="搜索机场"
        placeholder="代码、机场名称或城市，例如 HKG、VHHH、Hong Kong"
        hint="支持 IATA（如 HKG）与 ICAO（如 VHHH）代码，以及英文的机场名称或服务城市。只收录少量试点机场。"
        text={text}
        setText={setText}
        maxLength={MAX_QUERY_LENGTH}
        onSubmit={() => search(normalizeQuery(text))}
      />
      <div className="mt-6">
        <AirportResults query={query} q={q} open={open} onClear={() => search("")} />
      </div>
    </div>
  );
}
