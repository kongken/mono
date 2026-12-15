import { Airplane, Buildings, MagnifyingGlass, X } from "@phosphor-icons/react";
import { useId, useMemo, useRef, useState, type KeyboardEvent } from "react";
import { CATALOG_INFO, searchCatalog } from "./lib/placeCatalog.ts";
import { KIND_LABEL, placeWhere, type Place } from "./lib/places.ts";
import { MAX_RESULTS } from "./lib/placeSearch.ts";

/**
 * The search box: city and airport names (Chinese or English), aliases and IATA/ICAO codes, answered from the
 * catalogue shipped with the page. Typing sends nothing anywhere; choosing a place only tells the map where to go.
 */
export function PlaceSearch({ onSelect, hidden = false }: { onSelect: (place: Place) => void; hidden?: boolean }) {
  const id = useId();
  const listId = `${id}-list`;
  const root = useRef<HTMLDivElement>(null);
  const input = useRef<HTMLInputElement>(null);
  const [query, setQuery] = useState("");
  const [open, setOpen] = useState(false);
  const [active, setActive] = useState(0);

  const { items, total } = useMemo(() => searchCatalog(query), [query]);
  const typed = query.trim() !== "";
  const scope = `${CATALOG_INFO.cities} 个常用城市和 ${CATALOG_INFO.airports} 个主要机场`;

  const choose = (place: Place) => {
    setQuery(place.name);
    setOpen(false);
    input.current?.blur();
    onSelect(place);
  };

  const onKeyDown = (event: KeyboardEvent<HTMLInputElement>) => {
    if (event.nativeEvent.isComposing) return;
    switch (event.key) {
      case "ArrowDown":
        event.preventDefault();
        if (!open) setOpen(true);
        else if (items.length > 0) setActive((active + 1) % items.length);
        break;
      case "ArrowUp":
        event.preventDefault();
        if (!open) setOpen(true);
        else if (items.length > 0) setActive((active - 1 + items.length) % items.length);
        break;
      case "Enter": {
        event.preventDefault();
        const place = items[Math.min(active, items.length - 1)];
        if (open && place) choose(place);
        else setOpen(true);
        break;
      }
      case "Escape":
        if (open) setOpen(false);
        else if (query) setQuery("");
        break;
    }
  };

  const message = !typed
    ? null
    : items.length === 0
      ? `没有找到“${query.trim()}”。目前只能搜索目录内的${scope}，不能搜索地址、酒店或景点；请试试中文或英文城市名、机场名，或三字码（如 PVG）。`
      : total > items.length
        ? `共 ${total} 个结果，只显示前 ${MAX_RESULTS} 个；输入更多字可缩小范围。`
        : null;

  return (
    <div
      ref={root}
      className="search"
      hidden={hidden}
      onBlur={(event) => {
        if (!root.current?.contains(event.relatedTarget as Node | null)) setOpen(false);
      }}
    >
      <div className="search-field">
        <MagnifyingGlass weight="bold" aria-hidden="true" />
        <input
          ref={input}
          type="text"
          role="combobox"
          aria-label="搜索城市或机场"
          aria-expanded={open}
          aria-controls={listId}
          aria-autocomplete="list"
          aria-activedescendant={open && items.length > 0 ? `${id}-${Math.min(active, items.length - 1)}` : undefined}
          placeholder="城市、机场或三字码"
          value={query}
          autoComplete="off"
          autoCapitalize="off"
          autoCorrect="off"
          spellCheck={false}
          enterKeyHint="search"
          onChange={(event) => {
            setQuery(event.target.value);
            setActive(0);
            setOpen(true);
          }}
          onFocus={(event) => {
            setOpen(true);
            event.currentTarget.select();
          }}
          onClick={() => setOpen(true)}
          onKeyDown={onKeyDown}
        />
        {query && (
          <button
            type="button"
            className="search-clear"
            aria-label="清除搜索"
            onMouseDown={(event) => event.preventDefault()}
            onClick={() => {
              setQuery("");
              setActive(0);
              setOpen(true);
              input.current?.focus();
            }}
          >
            <X weight="bold" />
          </button>
        )}
      </div>

      {open && (
        <div className="search-panel">
          {items.length > 0 && (
            <ul id={listId} role="listbox" aria-label="搜索结果">
              {items.map((place, index) => (
                <li
                  key={place.id}
                  id={`${id}-${index}`}
                  role="option"
                  aria-selected={index === Math.min(active, items.length - 1)}
                  data-kind={place.kind}
                  onMouseDown={(event) => event.preventDefault()}
                  onMouseMove={() => active !== index && setActive(index)}
                  onClick={() => choose(place)}
                >
                  <span className="result-icon" aria-hidden="true">
                    {place.kind === "airport" ? <Airplane weight="bold" /> : <Buildings weight="bold" />}
                  </span>
                  <span className="result-text">
                    <span className="result-name">
                      <span className="result-kind">{KIND_LABEL[place.kind]}</span> {place.name}
                      {place.iata && <span className="result-code">{place.iata}</span>}
                    </span>
                    <span className="result-sub">
                      {place.nameEn} · {placeWhere(place)}
                    </span>
                  </span>
                </li>
              ))}
            </ul>
          )}
          {message && (
            <p className={items.length === 0 ? "search-note empty" : "search-note"} role="status">
              {message}
            </p>
          )}
          <p className="search-scope">
            搜索范围：{scope}（中英文名、别名、IATA/ICAO 码），不是全球地址搜索。例如：上海、Tokyo、PVG。
          </p>
        </div>
      )}
    </div>
  );
}
