import "maplibre-gl/dist/maplibre-gl.css";
import { useCallback, useEffect, useRef, useState } from "react";
import { AREAS, DEFAULT_AREA_ID, findArea, graphOf, type AreaDef } from "./data/areas.ts";
import { Game } from "./engine/game.ts";
import { planMove, unitById } from "./engine/sim.ts";
import type { Command, GameEvent, Unit } from "./engine/types.ts";
import { parseMapId, parseRunOptions, resolveStyleUrl } from "./lib/config.ts";
import { makeHud, makeSummary, type Hud as HudData } from "./lib/hud.ts";
import { PROBLEMS, type Problem } from "./lib/loadState.ts";
import { planLine, summarisePlan } from "./lib/route.ts";
import { chooseWarpTarget } from "./lib/warp.ts";
import { webgl2Available } from "./lib/webgl.ts";
import { Battlefield, type BoardView } from "./map/battlefield.ts";
import { Attribution } from "./ui/Attribution.tsx";
import { Dock, type RouteChip } from "./ui/Dock.tsx";
import { Hud } from "./ui/Hud.tsx";
import { TopOverlay, type Toast } from "./ui/Orders.tsx";
import { EndPanel, PausePanel, ProblemPanel, StartPanel } from "./ui/Panels.tsx";

const DEFAULT_UNIT = "p-courier";
const TOAST_MS = 4200;
const MAX_TOASTS = 3;

const randomSeed = () => Math.floor(Math.random() * 1e9);

function toastFor(event: GameEvent): Pick<Toast, "text" | "tone"> | null {
  if (event.type === "start" || event.type === "end") return null;
  if (event.side === null) return { text: event.text, tone: "info" };
  const mine = event.side === "player";
  const bad = event.type === "lost" || event.type === "expire";
  return { text: event.text, tone: mine ? (bad ? "bad" : "good") : bad ? "good" : "bad" };
}

/**
 * The page. It only holds which map is chosen; everything of a match (the game, the board, the camera, the
 * selection, the news) lives in `Match`, which is given the map as its key. Choosing another map therefore throws
 * the whole match away and builds a new one, so nothing of one map can be left on the other.
 */
export function App() {
  const [areaId, setAreaId] = useState(() => (findArea(parseMapId(window.location.search)) ?? findArea(DEFAULT_AREA_ID)!).id);
  const area = findArea(areaId)!;
  const pick = useCallback((id: string) => {
    if (!findArea(id)) return;
    const url = new URL(window.location.href);
    if (id === DEFAULT_AREA_ID) url.searchParams.delete("map");
    else url.searchParams.set("map", id);
    window.history.replaceState(null, "", url);
    setAreaId(id);
  }, []);
  return <Match key={area.id} area={area} onPick={pick} />;
}

function Match({ area, onPick }: { area: AreaDef; onPick: (id: string) => void }) {
  const graph = graphOf(area);
  const [options] = useState(() => parseRunOptions(window.location.search));
  const [debug] = useState(() => new URLSearchParams(window.location.search).has("debug"));
  // A page that cannot draw a map at all (bad configuration, no WebGL) never creates one and never asks a map server.
  const [[style, blocked]] = useState((): [string, Problem | null] => {
    const resolved = resolveStyleUrl(import.meta.env.VITE_PULSEGRID_STYLE_URL);
    if (!resolved.ok) return ["", PROBLEMS.config(resolved.error)];
    if (!webgl2Available()) return [resolved.url, PROBLEMS.webgl()];
    return [resolved.url, null];
  });

  const container = useRef<HTMLDivElement>(null);
  // One match object for the life of the page; `restart` swaps its state, so every callback can hold on to it.
  const [game] = useState(() => new Game(graph, { seed: options.seed ?? randomSeed() }));
  const board = useRef<Battlefield | null>(null);
  const selectedRef = useRef<string>(DEFAULT_UNIT);
  const hoverRef = useRef<number | null>(null);
  const viewRef = useRef<BoardView>({ selected: DEFAULT_UNIT, preview: null, hover: null });
  const readyRef = useRef(false);
  const toastId = useRef(0);
  const eventCursor = useRef<{ state: unknown; index: number }>({ state: null, index: 0 });
  const refreshRef = useRef<() => void>(() => undefined);
  const noticeTimer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);

  const [problem, setProblem] = useState<Problem | null>(blocked);
  const [mapReady, setMapReady] = useState(false);
  const [hud, setHud] = useState<HudData>(() => makeHud(graph, game.state));
  const [selected, setSelected] = useState(DEFAULT_UNIT);
  const [chip, setChip] = useState<RouteChip | null>(null);
  const [toasts, setToasts] = useState<Toast[]>([]);
  const [notice, setNotice] = useState<string | null>(null);

  const say = useCallback((text: string) => {
    setNotice(text);
    clearTimeout(noticeTimer.current);
    noticeTimer.current = setTimeout(() => setNotice(null), 2600);
  }, []);

  const pushToast = useCallback((toast: Pick<Toast, "text" | "tone">) => {
    const id = ++toastId.current;
    setToasts((current) => [...current.slice(-(MAX_TOASTS - 1)), { id, ...toast }]);
    setTimeout(() => setToasts((current) => current.filter((item) => item.id !== id)), TOAST_MS);
  }, []);

  /** Recompute everything the page shows from the match: the HUD, the route preview and the news. */
  const refresh = useCallback(() => {
    const state = game.state;
    const unit: Unit | undefined = unitById(state, selectedRef.current);
    let preview: BoardView["preview"] = null;
    let nextChip: RouteChip | null = null;
    if (unit && state.status === "running") {
      const target = hoverRef.current;
      const hovering = target !== null && target !== unit.node && target !== unit.dest;
      const dest = hovering ? target : unit.dest;
      const plan = dest !== null && dest !== undefined ? planMove(graph, unit, dest) : null;
      if (plan && plan.mode !== "stay") {
        const summary = summarisePlan(graph, state, unit, plan);
        nextChip = { mode: hovering ? "preview" : "route", summary };
        if (hovering) preview = { line: planLine(graph, unit, plan), bonus: summary.bonus.state === "earned" || summary.bonus.state === "met" };
      }
    }
    viewRef.current = { selected: selectedRef.current, preview, hover: state.status === "running" ? hoverRef.current : null };
    setChip(nextChip);
    setHud(makeHud(graph, state, unit));
    // News of the match.
    if (eventCursor.current.state !== state) eventCursor.current = { state, index: 0 };
    for (; eventCursor.current.index < state.events.length; eventCursor.current.index++) {
      const toast = toastFor(state.events[eventCursor.current.index]);
      if (toast) pushToast(toast);
    }
  }, [game, graph, pushToast]);
  useEffect(() => {
    refreshRef.current = refresh;
  }, [refresh]);

  const select = useCallback((id: string) => {
    selectedRef.current = id;
    setSelected(id);
    refreshRef.current();
  }, []);

  const run = useCallback(
    (command: Command): boolean => {
      const result = game.command(command);
      if (!result.ok) say(result.reason);
      refreshRef.current();
      return result.ok;
    },
    [game, say],
  );

  const moveTo = useCallback(
    (node: number) => {
      if (game.status !== "running") return;
      run({ type: "move", unitId: selectedRef.current, node });
    },
    [game, run],
  );

  const castSkill = useCallback(
    (skill: "jam" | "boost" | "warp") => {
      if (game.status !== "running") return;
      const unit = unitById(game.state, selectedRef.current);
      const hudNow = makeHud(graph, game.state, unit);
      const state = hudNow.skills[skill];
      if (!state.ready) {
        say(state.reason ?? "暂时无法使用");
        return;
      }
      if (skill === "jam") run({ type: "jam", side: "player" });
      else if (skill === "boost" && unit) run({ type: "boost", side: "player", unitId: unit.id });
      else if (skill === "warp" && unit) {
        const target = chooseWarpTarget(graph, game.state, unit);
        if (target === null) say("没有可跃迁的己方枢纽");
        else run({ type: "warp", side: "player", unitId: unit.id, poi: target });
      }
    },
    [game, graph, run, say],
  );

  const start = useCallback(() => {
    game.start();
    refreshRef.current();
  }, [game]);

  const togglePause = useCallback(() => {
    if (game.status === "running") game.pause(true);
    else if (game.status === "paused") game.pause(false);
    refreshRef.current();
  }, [game]);

  const restart = useCallback(
    (andStart: boolean) => {
      game.restart(options.seed ?? randomSeed());
      selectedRef.current = DEFAULT_UNIT;
      hoverRef.current = null;
      setSelected(DEFAULT_UNIT);
      setToasts([]);
      if (andStart && readyRef.current) game.start();
      refreshRef.current();
    },
    [game, options.seed],
  );

  const retry = useCallback(() => {
    setProblem(null);
    void board.current?.load();
  }, []);

  // The board: created once, on the element this page renders.
  useEffect(() => {
    if (blocked || !container.current) return;
    let battlefield: Battlefield;
    try {
      battlefield = new Battlefield(container.current, style, graph, {
        onReady: () => {
          readyRef.current = true;
          setMapReady(true);
        },
        onProblem: (next) => setProblem((current) => (current?.fatal && !next.fatal ? current : next)),
        onCleared: (kind) => setProblem((current) => (current && !current.fatal && current.kind === kind ? null : current)),
        onNode: (node) => moveTo(node),
        onHover: (node) => {
          if (hoverRef.current === node) return;
          hoverRef.current = node;
          refreshRef.current();
        },
        onPoi: (poi) => moveTo(graph.pois[poi].node),
        onUnit: (id) => select(id),
      });
    } catch {
      setProblem(PROBLEMS.webgl());
      return;
    }
    board.current = battlefield;
    if (debug) {
      (window as unknown as Record<string, unknown>).__pulsegrid = {
        game,
        graph,
        area: area.id,
        nodeScreen: (node: number) => battlefield.nodeScreen(node),
        map: battlefield.map,
      };
    }
    let raf = 0;
    let last = performance.now();
    let alpha = 0;
    let shown = { tick: -1, status: "", state: null as unknown };
    const frame = (now: number) => {
      const dt = Math.min(0.1, (now - last) / 1000);
      last = now;
      if (game.status === "running") alpha = game.advance(dt * options.speed);
      battlefield.render(game, alpha, viewRef.current);
      if (game.state.tick !== shown.tick || game.status !== shown.status || game.state !== shown.state) {
        shown = { tick: game.state.tick, status: game.status, state: game.state };
        refreshRef.current();
      }
      raf = requestAnimationFrame(frame);
    };
    raf = requestAnimationFrame(frame);
    // A match does not run behind a hidden tab.
    const onHidden = () => {
      if (document.hidden && game.status === "running") {
        game.pause(true);
        refreshRef.current();
      }
    };
    document.addEventListener("visibilitychange", onHidden);
    return () => {
      cancelAnimationFrame(raf);
      document.removeEventListener("visibilitychange", onHidden);
      battlefield.destroy();
      board.current = null;
    };
  }, [blocked, debug, game, graph, moveTo, options.speed, select, style]);

  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if (event.ctrlKey || event.metaKey || event.altKey) return;
      const key = event.key.toLowerCase();
      const units = game.state.units.filter((unit) => unit.side === "player");
      if (key === "1" || key === "2") select(units[Number(key) - 1].id);
      else if (key === "q") castSkill("jam");
      else if (key === "w") castSkill("boost");
      else if (key === "e") castSkill("warp");
      else if (key === " " && !(event.target instanceof HTMLButtonElement)) {
        event.preventDefault();
        togglePause();
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [game, select, togglePause, castSkill]);
  const playerUnits = game.state.units.filter((unit) => unit.side === "player");
  const warning = problem && !problem.fatal ? problem : null;
  const fatal = problem && problem.fatal ? problem : null;

  return (
    <div className="app" data-status={hud.status} data-area={area.id}>
      {!blocked && <Hud hud={hud} onPause={togglePause} onRestart={() => restart(false)} />}
      {blocked && (
        <header className="hud hud-plain">
          <strong>城市脉搏 PulseGrid</strong>
        </header>
      )}
      <main className="stage" data-testid="stage">
        {!blocked && <div className="map" ref={container} data-testid="map" data-ready={mapReady} />}
        {!fatal && !blocked && <TopOverlay hud={hud} toasts={toasts} warning={warning} onRetry={retry} />}
        {fatal && <ProblemPanel problem={fatal} onRetry={retry} />}
        {!fatal && hud.status === "ready" && <StartPanel ready={mapReady} area={area} areas={AREAS} waterBridge={graph.rules.waterBridge} onPick={onPick} onStart={start} />}
        {!fatal && hud.status === "paused" && <PausePanel onResume={togglePause} onRestart={() => restart(false)} />}
        {!fatal && hud.status === "over" && <EndPanel summary={makeSummary(graph, game.state)} area={area} areas={AREAS} onPick={onPick} onAgain={() => restart(true)} />}
        <Attribution />
      </main>
      {!blocked && <Dock hud={hud} units={playerUnits} selected={selected} chip={chip} notice={notice} disabled={hud.status !== "running"} onSelect={select} onSkill={castSkill} />}
    </div>
  );
}
