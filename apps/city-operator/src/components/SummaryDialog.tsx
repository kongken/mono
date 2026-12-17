import { summarize } from "../engine/game.ts";
import { ranking } from "../engine/game.ts";
import type { GameState } from "../engine/types.ts";
import { signedYen, yen } from "../lib/format.ts";

interface SummaryDialogProps {
  game: GameState;
  onContinue: () => void;
  onRestart: () => void;
}

/** The end-of-challenge summary: grade, assets, rank and the best and worst day. */
export function SummaryDialog({ game, onContinue, onRestart }: SummaryDialogProps) {
  const s = summarize(game);
  const rows = ranking(game);
  return (
    <div className="modal-backdrop">
      <div className="modal" role="dialog" aria-modal="true" aria-labelledby="summary-title" data-testid="summary">
        <h2 id="summary-title">{game.challengeDays} 天经营总结</h2>
        <div className="grade" data-grade={s.grade}>
          <strong aria-label={`评级 ${s.grade}`}>{s.grade}</strong>
          <span>{s.gradeText}</span>
        </div>
        <dl className="summary-grid">
          <div>
            <dt>最终资产</dt>
            <dd>{yen(s.assets)}</dd>
          </div>
          <div>
            <dt>累计盈亏</dt>
            <dd className={s.profit >= 0 ? "up" : "down"}>{signedYen(s.profit)}</dd>
          </div>
          <div>
            <dt>资产排名</dt>
            <dd>
              第 {s.rank} / {s.companies}
            </dd>
          </div>
          <div>
            <dt>在营门店</dt>
            <dd>{s.shops} 家</dd>
          </div>
          <div>
            <dt>最佳一日</dt>
            <dd>{s.bestDay ? `第 ${s.bestDay.day} 天 ${signedYen(s.bestDay.net)}` : "—"}</dd>
          </div>
          <div>
            <dt>最差一日</dt>
            <dd>{s.worstDay ? `第 ${s.worstDay.day} 天 ${signedYen(s.worstDay.net)}` : "—"}</dd>
          </div>
        </dl>
        <ol className="final-rank">
          {rows.map((r) => (
            <li key={r.id} className={r.id === "player" ? "me" : ""}>
              <span>{r.name}</span>
              <b>{yen(r.assets)}</b>
            </li>
          ))}
        </ol>
        <div className="actions">
          <button type="button" className="btn primary" onClick={onContinue}>
            继续自由沙盒
          </button>
          <button type="button" className="btn" onClick={onRestart}>
            重新开局
          </button>
        </div>
      </div>
    </div>
  );
}
