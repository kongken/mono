import { ArrowUUpLeft, Crosshair, Trash } from "@phosphor-icons/react";
import "./MeasurePanel.css";
import { formatDistance, MAX_POINTS, measurePath } from "./lib/measure.ts";
import type { Pin } from "./lib/pinHash.ts";

type Props = {
  points: readonly Pin[];
  /** True while the browser is being asked for the position the visitor chose to start from. */
  locating: boolean;
  onUndo: () => void;
  onClear: () => void;
  onExit: () => void;
  /** Ask for the current position and make it the first point. Only ever called by the visitor's own press. */
  onStartHere: () => void;
};

/**
 * The measuring panel: the total, every segment with the running total, and the ways out. Distances are
 * straight lines over the surface of the Earth, and the panel says so, since a route on roads is longer.
 */
export function MeasurePanel({ points, locating, onUndo, onClear, onExit, onStartHere }: Props) {
  const { legs, totalMeters } = measurePath(points);
  return (
    <section className="panel measure" aria-label="测距">
      <div className="panel-head">
        <strong>测距</strong>
      </div>
      <p className="measure-total" role="status" data-testid="measure-total">
        <span className="measure-label">总距离</span> <strong>{formatDistance(totalMeters)}</strong>
        <span className="measure-count">已选 {points.length} 个点</span>
      </p>
      {points.length === 0 && <p className="hint">点地图添加起点，再点添加下一个点。也可以用当前位置作起点（只在你点下面的按钮后才定位）。</p>}
      {points.length === 1 && <p className="hint">再点地图添加下一个点。</p>}
      {legs.length > 0 && (
        <ol className="measure-legs" aria-label="分段距离">
          {legs.map((leg, index) => (
            <li key={index} data-testid="measure-leg">
              <span className="measure-leg-name">
                {index + 1} → {index + 2}
              </span>
              <span className="measure-leg-length">{formatDistance(leg.meters)}</span>
              <span className="measure-leg-total">累计 {formatDistance(leg.cumulativeMeters)}</span>
            </li>
          ))}
        </ol>
      )}
      {points.length >= MAX_POINTS && <p className="hint">最多 {MAX_POINTS} 个点，先撤销或清空再继续。</p>}
      <div className="measure-actions">
        {points.length === 0 && (
          <button type="button" className="primary-button" disabled={locating} aria-busy={locating} onClick={onStartHere}>
            <Crosshair weight="bold" aria-hidden="true" /> {locating ? "定位中…" : "用当前位置作起点"}
          </button>
        )}
        <button type="button" className="secondary-button" disabled={points.length === 0} onClick={onUndo}>
          <ArrowUUpLeft weight="bold" aria-hidden="true" /> 撤销
        </button>
        <button type="button" className="secondary-button" disabled={points.length === 0} onClick={onClear}>
          <Trash weight="bold" aria-hidden="true" /> 清空
        </button>
        <button type="button" className="secondary-button" onClick={onExit}>
          退出测距
        </button>
      </div>
      <p className="hint">地表直线距离（球面近似），不是导航路程；实际道路更长。</p>
    </section>
  );
}
