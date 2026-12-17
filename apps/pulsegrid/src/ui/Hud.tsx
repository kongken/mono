import { ArrowClockwise, Pause, Play } from "@phosphor-icons/react";
import { ENERGY_MAX } from "../engine/constants.ts";
import { SIDE_LABEL, type Hud as HudData } from "../lib/hud.ts";
import type { Side } from "../engine/types.ts";

function ScoreCard({ side, hud }: { side: Side; hud: HudData }) {
  return (
    <section className="score" data-side={side} aria-label={`${SIDE_LABEL[side]}得分`} data-testid={`score-${side}`}>
      <span className="score-name">{SIDE_LABEL[side]}</span>
      <strong className="score-total" data-testid={`total-${side}`}>
        {hud.total[side]}
      </strong>
      <span className="score-rate" data-testid={`rate-${side}`}>
        +{hud.rate[side].toFixed(1)}/秒
      </span>
      <span className="score-meta">
        地标 {hud.owned[side]} · 区域 {hud.zone[side]}
      </span>
    </section>
  );
}

export function Hud({ hud, onPause, onRestart }: { hud: HudData; onPause: () => void; onRestart: () => void }) {
  const running = hud.status === "running";
  const canPause = running || hud.status === "paused";
  const energy = Math.floor(hud.energy);
  return (
    <header className="hud">
      <div className="hud-row">
        <ScoreCard side="player" hud={hud} />
        <div className="clock-box">
          <time className="clock" data-testid="clock" aria-label="剩余时间">
            {hud.clock}
          </time>
          <div className="clock-buttons">
            <button type="button" className="icon-button" onClick={onPause} disabled={!canPause} aria-label={running ? "暂停" : "继续"} data-testid="pause">
              {running ? <Pause weight="fill" aria-hidden /> : <Play weight="fill" aria-hidden />}
            </button>
            <button type="button" className="icon-button" onClick={onRestart} aria-label="重新开始" data-testid="restart">
              <ArrowClockwise weight="bold" aria-hidden />
            </button>
          </div>
        </div>
        <ScoreCard side="ai" hud={hud} />
      </div>
      <div className="energy" data-testid="energy" role="meter" aria-label="能量" aria-valuemin={0} aria-valuemax={ENERGY_MAX} aria-valuenow={energy}>
        <span className="energy-label">能量</span>
        <span className="energy-track">
          <span className="energy-fill" style={{ width: `${Math.min(100, hud.energy)}%` }} />
        </span>
        <span className="energy-value" data-testid="energy-value">
          {energy}
        </span>
      </div>
    </header>
  );
}
