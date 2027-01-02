import type { ReactNode } from "react";
import type { AirportQuery } from "@/lib/query";
import { MAX_QUERY_LENGTH } from "@/lib/search";
import { AirportResults } from "./AirportResults";
import { EntrySearchCard } from "./SearchCard";

/**
 * The 20-station pilot's answer to the one search box. The box itself is owned by the airport entry (App.tsx) and
 * handed in, so a re-check that keeps the entry on the pilot never clears or overwrites what the reader typed.
 */
export function SearchPage({
  query,
  q,
  text,
  setText,
  search,
  open,
  notice,
}: {
  query: AirportQuery;
  q: string;
  text: string;
  setText: (text: string) => void;
  search: (text: string) => void;
  open: (iata: string, replace: boolean) => void;
  /** Why the pilot answers and not the directory: read between the question and its answer. */
  notice: ReactNode;
}) {
  return (
    <div>
      <EntrySearchCard
        title="查找机场"
        description="按代码、名称或城市查找试点机场"
        placeholder="代码、机场名称或城市，例如 HKG、VHHH、Hong Kong"
        hint="支持 IATA（如 HKG）与 ICAO（如 VHHH）代码，以及英文的机场名称或服务城市。只收录少量试点机场。"
        text={text}
        setText={setText}
        maxLength={MAX_QUERY_LENGTH}
        onSubmit={() => search(text.trim().replace(/\s+/g, " "))}
      />
      {notice}
      <div className="mt-8">
        <AirportResults query={query} q={q} open={open} onClear={() => search("")} />
      </div>
    </div>
  );
}
