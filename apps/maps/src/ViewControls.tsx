import { ArrowClockwise, ArrowCounterClockwise, Cube } from "@phosphor-icons/react";
import { compassLabel, MAX_PITCH } from "./lib/buildings3d.ts";
import type { ViewModeState } from "./useViewMode.ts";
import "./ViewControls.css";

type Actions = {
  toggle: () => void;
  resetNorth: () => void;
  reset2D: () => void;
  tilt: (direction: 1 | -1) => void;
  /** 1 turns the map clockwise, -1 counter-clockwise. */
  turn: (direction: 1 | -1) => void;
};

/**
 * The 3D switch sits in the toolbar next to the theme switch, so the column of map buttons on the right keeps its
 * length (and the taps that were free before stay free). Gestures once 3D is on: right-button or Ctrl-drag, and
 * Shift with the arrow keys, on a desktop; a two-finger twist to turn and a two-finger drag up or down to tilt,
 * on a touch screen.
 */
export function ViewToggle({ state, actions }: { state: ViewModeState; actions: Actions }) {
  return (
    <button type="button" className="view-toggle" aria-pressed={state.enabled} aria-label="3D 建筑" title="3D 建筑：立体建筑，可倾斜、旋转" onClick={actions.toggle}>
      <Cube weight="bold" aria-hidden="true" />
      <span aria-hidden="true">3D</span>
    </button>
  );
}

/**
 * What goes with 3D while it is on, at the bottom of the column of map buttons (two buttons wide, three rows, so
 * it never reaches the panels under the search box): the compass (which also turns north up) and the way
 * back to the flat map, buttons to tilt and turn for visitors who cannot or do not want to use the gestures.
 */
export function ViewPad({ state, actions }: { state: ViewModeState; actions: Actions }) {
  if (!state.enabled) return null;
  return (
    <div className="view-pad" role="group" aria-label="视角控制" data-extruded={state.extruded ?? undefined}>
      <button type="button" className="icon-button compass" aria-label={compassLabel(state.bearing)} title="指南针：点按恢复正北朝上" onClick={actions.resetNorth}>
        <svg viewBox="0 0 24 24" width="26" height="26" aria-hidden="true" style={{ transform: `rotate(${-state.bearing}deg)` }}>
          <circle cx="12" cy="12" r="10" fill="none" stroke="currentColor" strokeWidth="2" />
          <path d="M12 4 16 12H8Z" fill="#c0392b" />
          <path d="M12 20 8 12h8Z" fill="currentColor" opacity="0.55" />
        </svg>
      </button>
      <button type="button" className="view-step view-reset" aria-label="恢复 2D" title="恢复 2D：回到平面地图，正北朝上" onClick={actions.reset2D}>
        2D
      </button>
      <button type="button" className="view-step" aria-label="更斜（增加倾斜）" title="增加倾斜" disabled={state.pitch >= MAX_PITCH} onClick={() => actions.tilt(1)}>
        更斜
      </button>
      <button type="button" className="view-step" aria-label="更平（减少倾斜）" title="减少倾斜" disabled={state.pitch <= 0} onClick={() => actions.tilt(-1)}>
        更平
      </button>
      <button type="button" className="icon-button" aria-label="逆时针旋转地图" title="逆时针旋转地图" onClick={() => actions.turn(-1)}>
        <ArrowCounterClockwise weight="bold" aria-hidden="true" />
      </button>
      <button type="button" className="icon-button" aria-label="顺时针旋转地图" title="顺时针旋转地图" onClick={() => actions.turn(1)}>
        <ArrowClockwise weight="bold" aria-hidden="true" />
      </button>
    </div>
  );
}
