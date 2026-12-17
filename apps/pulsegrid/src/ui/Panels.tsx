import { ArrowClockwise, Play } from "@phosphor-icons/react";
import type { ReactNode } from "react";
import type { MatchSummary, SideSummary } from "../lib/hud.ts";
import { SIDE_LABEL } from "../lib/hud.ts";
import type { Problem } from "../lib/loadState.ts";
import type { Side } from "../engine/types.ts";
import type { AreaDef } from "../data/areas.ts";

function Overlay({ children, label, testid }: { children: ReactNode; label: string; testid: string }) {
  return (
    <div className="overlay" data-testid={testid}>
      <section className="card" role="dialog" aria-modal="false" aria-label={label}>
        {children}
      </section>
    </div>
  );
}

/**
 * The map choice. Picking a map is only offered where no match is running (the start and the end of a match); the
 * page then swaps in a fresh match on the other map.
 */
export function MapPicker({ areas, value, onPick }: { areas: readonly AreaDef[]; value: string; onPick: (id: string) => void }) {
  return (
    <div className="map-picker" role="radiogroup" aria-label="选择地图" data-testid="map-picker">
      {areas.map((area) => (
        <button
          key={area.id}
          type="button"
          role="radio"
          aria-checked={area.id === value}
          className="map-option"
          data-testid={`map-${area.id}`}
          onClick={() => area.id !== value && onPick(area.id)}
        >
          <b>{area.label}</b>
          <span>{area.place}</span>
        </button>
      ))}
    </div>
  );
}

export function StartPanel({ ready, area, areas, waterBridge, onPick, onStart }: { ready: boolean; area: AreaDef; areas: readonly AreaDef[]; waterBridge: string; onPick: (id: string) => void; onStart: () => void }) {
  return (
    <Overlay label="开始对局" testid="panel-start">
      <h1>
        城市脉搏 <span>PulseGrid</span>
      </h1>
      <MapPicker areas={areas} value={area.id} onPick={onPick} />
      <p className="lead" data-testid="start-lead">
        {area.lead}
      </p>
      <ul className="rules">
        <li>
          <b>信使</b>接单送货；<b>巡逻车</b>占领地标、拦截对手的信使。站在地标路口上才会占领。
        </li>
        <li>
          相连的己方地标组成<b>区域</b>，每秒产生分数；<b>枢纽站</b>产能量，也能互相跃迁。
        </li>
        <li>
          订单途经<b>{waterBridge}</b>或<b>公园绿道</b>送达，奖励 ×1.5；对手的巡逻车贴近你的信使会夺单。
        </li>
        <li>点击路口或地标派出所选单位；技能消耗能量。</li>
      </ul>
      <button type="button" className="primary" onClick={onStart} disabled={!ready} data-testid="start">
        <Play weight="fill" aria-hidden /> {ready ? "开始对局" : "地图加载中…"}
      </button>
    </Overlay>
  );
}

export function PausePanel({ onResume, onRestart }: { onResume: () => void; onRestart: () => void }) {
  return (
    <Overlay label="已暂停" testid="panel-paused">
      <h1>已暂停</h1>
      <div className="card-buttons">
        <button type="button" className="primary" onClick={onResume} data-testid="resume">
          <Play weight="fill" aria-hidden /> 继续
        </button>
        <button type="button" onClick={onRestart} data-testid="restart-paused">
          <ArrowClockwise weight="bold" aria-hidden /> 重新开始
        </button>
      </div>
    </Overlay>
  );
}

const HEADLINE = { player: "你赢了", ai: "对手获胜", draw: "平局" } as const;

function Column({ side, data, win }: { side: Side; data: SideSummary; win: boolean }) {
  return (
    <div className="result-col" data-side={side} data-win={win}>
      <h3>{SIDE_LABEL[side]}</h3>
      <dl>
        <dt>总分</dt>
        <dd data-testid={`end-total-${side}`}>{data.total}</dd>
        <dt>占领得分</dt>
        <dd data-testid={`end-control-${side}`}>{data.control}</dd>
        <dt>投递得分</dt>
        <dd data-testid={`end-delivery-${side}`}>{data.delivery}</dd>
        <dt>拦截次数</dt>
        <dd data-testid={`end-intercepts-${side}`}>{data.intercepts}</dd>
        <dt>控制地标</dt>
        <dd data-testid={`end-pois-${side}`}>{data.pois.length}</dd>
      </dl>
      <p className="result-pois">{data.pois.length > 0 ? data.pois.join("、") : "无"}</p>
    </div>
  );
}

export function EndPanel({ summary, area, areas, onPick, onAgain }: { summary: MatchSummary; area: AreaDef; areas: readonly AreaDef[]; onPick: (id: string) => void; onAgain: () => void }) {
  const winner = summary.winner ?? "draw";
  return (
    <Overlay label="对局结束" testid="panel-end">
      <h1 data-testid="end-headline" data-winner={winner}>
        {HEADLINE[winner]}
      </h1>
      <div className="result">
        <Column side="player" data={summary.player} win={winner === "player"} />
        <Column side="ai" data={summary.ai} win={winner === "ai"} />
      </div>
      <MapPicker areas={areas} value={area.id} onPick={onPick} />
      <button type="button" className="primary" onClick={onAgain} data-testid="again">
        <ArrowClockwise weight="bold" aria-hidden /> 再来一局
      </button>
    </Overlay>
  );
}

export function ProblemPanel({ problem, onRetry }: { problem: Problem; onRetry: () => void }) {
  return (
    <Overlay label="地图无法显示" testid="panel-problem">
      <h1>地图无法显示</h1>
      <p className="lead" role="alert" data-testid="problem-text" data-kind={problem.kind}>
        {problem.text}
      </p>
      {problem.retry && (
        <button type="button" className="primary" onClick={onRetry} data-testid="retry">
          <ArrowClockwise weight="bold" aria-hidden /> 重试
        </button>
      )}
    </Overlay>
  );
}
