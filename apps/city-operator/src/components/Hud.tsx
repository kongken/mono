import { CaretDoubleRight, ChartLine, List, Pause, Play, SkipForward } from "@phosphor-icons/react";
import { activeEvent, isWeekend, ranking, weekdayName } from "../engine/game.ts";
import { eventAffects } from "../engine/events.ts";
import { TYPES } from "../engine/params.ts";
import { PLAYER_ID, type GameState } from "../engine/types.ts";
import { signedYen, yen } from "../lib/format.ts";

export type Speed = 0 | 1 | 5 | 20;
export const SPEEDS: readonly { speed: Speed; label: string; name: string }[] = [
  { speed: 0, label: "暂停", name: "暂停" },
  { speed: 1, label: "1×", name: "1 倍速" },
  { speed: 5, label: "5×", name: "5 倍速" },
  { speed: 20, label: "20×", name: "20 倍速" },
];

interface HudProps {
  game: GameState;
  speed: Speed;
  onSpeed: (speed: Speed) => void;
  onNextDay: () => void;
  reportOpen: boolean;
  onReport: () => void;
  menuOpen: boolean;
  onMenu: () => void;
}

export function Hud({ game, speed, onSpeed, onNextDay, reportOpen, onReport, menuOpen, onMenu }: HudProps) {
  const me = game.companies.find((c) => c.id === PLAYER_ID)!;
  const last = game.reports[game.reports.length - 1];
  const lastNet = last?.companies[PLAYER_ID]?.net ?? null;
  const rank = ranking(game).find((r) => r.id === PLAYER_ID)!.rank;
  const event = activeEvent(game);
  const affects = event ? eventAffects(event) : null;
  const over = game.day > game.challengeDays;
  const progress = over ? `沙盒 · 第 ${game.day} 天` : `第 ${game.day} / ${game.challengeDays} 天`;

  return (
    <header className="hud" aria-label="经营面板">
      <div className="hud-stats">
        <div className="stat day" data-testid="hud-day">
          <span className="label">{progress}</span>
          <strong>
            {weekdayName(game.day)} <em className={isWeekend(game.day) ? "weekend" : "weekday"}>{isWeekend(game.day) ? "周末" : "工作日"}</em>
          </strong>
        </div>
        <div className="stat" data-testid="hud-cash">
          <span className="label">可用现金</span>
          <strong>{yen(me.cash)}</strong>
        </div>
        <div className="stat" data-testid="hud-profit">
          <span className="label">昨日净利润</span>
          <strong className={lastNet === null ? "" : lastNet >= 0 ? "up" : "down"}>{lastNet === null ? "—" : signedYen(lastNet)}</strong>
        </div>
        <div className="stat" data-testid="hud-rank">
          <span className="label">资产排名</span>
          <strong>
            第 {rank} / {game.companies.length}
          </strong>
        </div>
      </div>
      <div className="hud-controls">
        <div className="speeds" role="group" aria-label="时间流速">
          {SPEEDS.map((s) => (
            <button key={s.speed} type="button" className={`btn speed${speed === s.speed ? " on" : ""}`} aria-pressed={speed === s.speed} aria-label={s.name} onClick={() => onSpeed(s.speed)}>
              {s.speed === 0 ? <Pause size={18} weight="fill" /> : s.speed === 1 ? <Play size={18} weight="fill" /> : <CaretDoubleRight size={18} weight="bold" />}
              <span>{s.label}</span>
            </button>
          ))}
          <button type="button" className="btn" aria-label="推进下一日" onClick={onNextDay} disabled={over && !game.sandbox}>
            <SkipForward size={18} weight="fill" />
            <span>下一日</span>
          </button>
        </div>
        <div className="hud-buttons">
          <button type="button" className={`btn${reportOpen ? " on" : ""}`} aria-pressed={reportOpen} onClick={onReport}>
            <ChartLine size={18} />
            <span>经营报表</span>
          </button>
          <button type="button" className={`btn icon${menuOpen ? " on" : ""}`} aria-label="菜单" aria-pressed={menuOpen} onClick={onMenu}>
            <List size={20} />
          </button>
        </div>
      </div>
      {event && affects && (
        <div className="event-banner" role="status" data-testid="hud-event">
          <strong>{event.name}</strong>
          <span>
            {event.text}（{affects.where} · {affects.types.map((t) => TYPES[t].label).join("、")}）
          </span>
        </div>
      )}
    </header>
  );
}
