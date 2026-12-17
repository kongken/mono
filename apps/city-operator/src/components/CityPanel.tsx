import { X } from "@phosphor-icons/react";
import { CITIES, loadCity, type CityEntry } from "../data/cities.ts";
import { savedProgress } from "../lib/cityChoice.ts";
import type { StorageLike } from "../lib/storage.ts";

interface CityPanelProps {
  current: string;
  storage: StorageLike | null;
  onChoose: (id: string) => void;
  onClose: () => void;
}

/**
 * The chooser: one card per city, with where it is, how big, and how far the saved game there has got. Choosing a
 * city opens its own game; the other city's save is left exactly as it is.
 */
export function CityPanel({ current, storage, onChoose, onClose }: CityPanelProps) {
  return (
    <section className="menu cities" aria-label="选择城市" data-testid="city-panel">
      <div className="drawer-head">
        <h2>选择城市</h2>
        <button type="button" className="btn icon" aria-label="关闭选择城市" onClick={onClose}>
          <X size={20} />
        </button>
      </div>
      <ul className="city-list">
        {CITIES.map((entry) => (
          <CityCard key={entry.id} entry={entry} on={entry.id === current} progress={savedProgress(storage, entry)} onChoose={() => onChoose(entry.id)} />
        ))}
      </ul>
      <p className="muted small">每座城市有自己的地图、数据和存档，互不覆盖；切换后各自从上次的进度继续。</p>
    </section>
  );
}

function CityCard({ entry, on, progress, onChoose }: { entry: CityEntry; on: boolean; progress: string | null; onChoose: () => void }) {
  const city = loadCity(entry);
  return (
    <li>
      <button type="button" className={`city-card${on ? " on" : ""}`} aria-pressed={on} data-city={entry.id} onClick={onChoose}>
        <strong>
          {city.name}
          {on && <em>当前</em>}
        </strong>
        <span className="muted small">{entry.blurb}</span>
        <span className="small">
          {city.cells.length} 个 H3 格子 · {progress ?? "尚未开局"}
        </span>
      </button>
    </li>
  );
}
