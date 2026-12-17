import { X } from "@phosphor-icons/react";
import "./PoiExplorer.css";
import { categoryById, describeStatus, POI_CATEGORIES, POI_MIN_ZOOM, type PoiCategoryId } from "./lib/poi.ts";
import type { PoiState } from "./lib/poiLayer.ts";

type Props = {
  state: PoiState;
  onChoose: (category: PoiCategoryId | null) => void;
  onZoomIn: () => void;
  onClose: () => void;
};

/**
 * The panel that filters the map's places by category. One category at a time: choosing it draws its markers for
 * the current view, choosing it again (or closing the panel) removes them. The words under the buttons say what is
 * on the map and, always, that it is only what the visible tiles carry.
 */
export function PoiExplorer({ state, onChoose, onZoomIn, onClose }: Props) {
  const category = state.category ? categoryById(state.category) : null;
  return (
    <section className="poi-panel" aria-label="探索周边">
      <div className="panel-head">
        <strong>探索周边</strong>
        <button type="button" className="icon-button small" aria-label="关闭探索周边" onClick={onClose}>
          <X weight="bold" />
        </button>
      </div>
      <div className="poi-chips" role="group" aria-label="地点类别">
        {POI_CATEGORIES.map((item) => (
          <button key={item.id} type="button" className="poi-chip" aria-pressed={state.category === item.id} onClick={() => onChoose(state.category === item.id ? null : item.id)}>
            <span className="poi-swatch" style={{ background: item.color }} aria-hidden="true" />
            {item.label}
          </button>
        ))}
      </div>
      <p className="poi-status" role="status" data-testid="poi-status" data-state={state.status.kind}>
        {describeStatus(state.status, category)}
        {state.status.kind === "far" && (
          <button type="button" className="text-button" onClick={onZoomIn}>
            放大到 {POI_MIN_ZOOM} 级
          </button>
        )}
      </p>
      <p className="hint">只显示当前视野里已加载的 OpenStreetMap 数据，名称和类别以数据为准，不代表完整覆盖。</p>
    </section>
  );
}
