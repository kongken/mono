import { HEAT_LABEL, HEAT_LEGEND, HEAT_MODES, SCALE_CSS, TYPE_COLOR, type HeatMode } from "../lib/heat.ts";
import { TYPES } from "../engine/params.ts";
import { SHOP_TYPES } from "../engine/types.ts";

export function HeatBar({ mode, onMode }: { mode: HeatMode; onMode: (mode: HeatMode) => void }) {
  const [cold, hot] = HEAT_LEGEND[mode];
  return (
    <div className="heatbar">
      <div className="chips" role="group" aria-label="热力图视角">
        {HEAT_MODES.map((m) => (
          <button key={m} type="button" className={`chip${mode === m ? " on" : ""}`} aria-pressed={mode === m} onClick={() => onMode(m)}>
            {HEAT_LABEL[m]}
          </button>
        ))}
      </div>
      <div className="legend" aria-label="色阶图例" data-testid="legend">
        {mode === "mine" ? (
          <div className="legend-types">
            {SHOP_TYPES.map((t) => (
              <span key={t}>
                <i style={{ background: TYPE_COLOR[t] }} />
                {TYPES[t].label}
              </span>
            ))}
          </div>
        ) : (
          <>
            <span>{cold}</span>
            <i className="ramp" style={{ background: SCALE_CSS }} />
            <span>{hot}</span>
          </>
        )}
      </div>
    </div>
  );
}
