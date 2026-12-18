import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { CityMap, type MapProblem } from "./CityMap.tsx";
import { CellDrawer } from "./components/CellDrawer.tsx";
import { Credits } from "./components/Credits.tsx";
import { HeatBar } from "./components/HeatBar.tsx";
import { Hud, type Speed } from "./components/Hud.tsx";
import { MenuPanel } from "./components/MenuPanel.tsx";
import { ReportPanel } from "./components/ReportPanel.tsx";
import { SummaryDialog } from "./components/SummaryDialog.tsx";
import { CityPanel } from "./components/CityPanel.tsx";
import { cityEntry, loadCity, type CityEntry } from "./data/cities.ts";
import type { City } from "./engine/types.ts";
import { advanceDay, closeShop, continueSandbox, createGame, openShop, setShopPrice, summaryDue, upgradeShop } from "./engine/game.ts";
import { TYPES } from "./engine/params.ts";
import type { GameState, PriceTier, Result, ShopType } from "./engine/types.ts";
import { parseStyleSetting } from "./lib/config.ts";
import type { HeatMode } from "./lib/heat.ts";
import { CITY_PARAM, chooseCity, cityAddress } from "./lib/cityChoice.ts";
import { browserStorage, clearGame, loadGame, rememberCity, saveGame } from "./lib/storage.ts";
import { yen } from "./lib/format.ts";

const STYLE = parseStyleSetting(import.meta.env.VITE_CITY_OPERATOR_STYLE_URL);
/** Milliseconds a game day takes at each speed. */
const DAY_MS: Record<Exclude<Speed, 0>, number> = { 1: 4000, 5: 900, 20: 250 };
const NARROW = "(max-width: 720px)";

function cellFromHash(city: City): number | null {
  const match = /^#cell=([0-9a-f]{15})$/.exec(window.location.hash);
  return match ? (city.indexOf.get(match[1]) ?? null) : null;
}

/**
 * The page: which city is being played. The city comes from the address (`?city=`), else the one played last, else
 * the default; choosing another one rewrites the address and gives that city a game of its own (its own map, its own
 * save), so nothing of the one that was open carries over.
 */
export function App() {
  const storage = useMemo(() => browserStorage(), []);
  const [entry, setEntry] = useState<CityEntry>(() => chooseCity(window.location.search, storage));
  useEffect(() => rememberCity(storage, entry.id), [storage, entry.id]);
  // The address always names the city, so the browser's history is a list of named cities and Back goes to the one before.
  useEffect(() => {
    if (new URLSearchParams(window.location.search).get(CITY_PARAM) !== entry.id) history.replaceState(history.state, "", `${cityAddress(window.location.pathname, entry.id)}${window.location.hash}`);
  }, [entry.id]);

  const choose = useCallback((id: string) => {
    const next = cityEntry(id);
    if (!next) return;
    history.pushState(null, "", cityAddress(window.location.pathname, next.id));
    setEntry(next);
  }, []);
  // The browser's back and forward buttons move between the cities that were opened.
  useEffect(() => {
    const onPop = () => setEntry(chooseCity(window.location.search, storage));
    window.addEventListener("popstate", onPop);
    return () => window.removeEventListener("popstate", onPop);
  }, [storage]);

  return <Game key={entry.id} entry={entry} storage={storage} onChooseCity={choose} />;
}

function Game({ entry, storage, onChooseCity }: { entry: CityEntry; storage: ReturnType<typeof browserStorage>; onChooseCity: (id: string) => void }) {
  const CITY = loadCity(entry);
  const start = useRef<{ game: GameState; problem: string | null } | null>(null);
  if (start.current === null) {
    const loaded = loadGame(storage, CITY);
    start.current = { game: loaded.state ?? createGame(CITY), problem: loaded.problem };
  }

  const [game, setGame] = useState<GameState>(start.current.game);
  const [speed, setSpeed] = useState<Speed>(0);
  const [mode, setMode] = useState<HeatMode>("overall");
  const [selected, setSelected] = useState<number | null>(() => cellFromHash(CITY));
  const [focus, setFocus] = useState<{ cell: number; nonce: number } | null>(null);
  const [reportOpen, setReportOpen] = useState(false);
  const [menuOpen, setMenuOpen] = useState(false);
  const [cityOpen, setCityOpen] = useState(false);
  const [message, setMessage] = useState<{ text: string; error: boolean } | null>(null);
  const [toast, setToast] = useState<{ text: string; error: boolean } | null>(start.current.problem ? { text: start.current.problem, error: true } : null);
  const [problem, setProblem] = useState<MapProblem | null>(null);
  const [loading, setLoading] = useState(false);
  const [retryNonce, setRetryNonce] = useState(0);
  const toastTimer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);

  const say = useCallback((text: string, error = false) => {
    clearTimeout(toastTimer.current);
    setToast({ text, error });
    if (!error) toastTimer.current = setTimeout(() => setToast(null), 5000);
  }, []);

  // Progress is saved after every change; a storage that is full or off is said once and the game goes on.
  const saveProblem = useRef<string | null>(null);
  useEffect(() => {
    const failure = saveGame(storage, game);
    if (failure !== saveProblem.current) {
      saveProblem.current = failure;
      if (failure) say(failure, true);
    }
  }, [game, storage, say]);

  // The clock: one game day per tick; it stops itself when the 30-day summary is due.
  const due = summaryDue(game);
  useEffect(() => {
    if (due && speed !== 0) setSpeed(0);
  }, [due, speed]);
  useEffect(() => {
    if (speed === 0 || due) return;
    const timer = setInterval(() => setGame((g) => (summaryDue(g) ? g : advanceDay(g, CITY))), DAY_MS[speed]);
    return () => clearInterval(timer);
  }, [speed, due, CITY]);

  // The chosen cell is in the address (#cell=<h3>), so a link names it.
  useEffect(() => {
    const hash = selected === null ? "" : `#cell=${CITY.cells[selected].h3}`;
    if (window.location.hash !== hash) history.replaceState(history.state, "", `${window.location.pathname}${window.location.search}${hash}`);
  }, [selected, CITY]);
  useEffect(() => {
    const onHash = () => setSelected(cellFromHash(CITY));
    window.addEventListener("hashchange", onHash);
    return () => window.removeEventListener("hashchange", onHash);
  }, [CITY]);

  const narrow = useMemo(() => window.matchMedia(NARROW), []);
  const select = useCallback(
    (cell: number | null) => {
      setSelected(cell);
      setMessage(null);
      setMenuOpen(false);
      setCityOpen(false);
      if (cell !== null && narrow.matches) setReportOpen(false);
    },
    [narrow],
  );

  const run = (action: Result<GameState>, success?: string) => {
    if (action.ok) {
      setGame(action.value);
      setMessage(success ? { text: success, error: false } : null);
    } else {
      setMessage({ text: action.error, error: true });
    }
  };

  const onOpen = (type: ShopType, cell: number) => run(openShop(game, CITY, type, cell), `已开业：${TYPES[type].label}（-${yen(TYPES[type].buildCost)}）`);
  const onPrice = (shopId: string, tier: PriceTier) => run(setShopPrice(game, shopId, tier));
  const onUpgrade = (shopId: string) => run(upgradeShop(game, shopId), "升级完成。");
  const onCloseShop = (shopId: string) => run(closeShop(game, shopId), "已关店，残值已回收。");

  const restart = () => {
    setSpeed(0);
    setGame(createGame(CITY));
    setSelected(null);
    setMessage(null);
    setMenuOpen(false);
    setReportOpen(false);
  };
  const resetSave = () => {
    const failure = clearGame(storage, CITY.id);
    restart();
    say(failure ?? "存档已重置，已开始新局。", failure !== null);
  };

  const locate = (cell: number) => {
    setSelected(cell);
    setFocus((f) => ({ cell, nonce: (f?.nonce ?? 0) + 1 }));
    if (narrow.matches) setReportOpen(false);
  };

  const toggleMenu = () => {
    setMenuOpen((open) => !open);
    setCityOpen(false);
  };
  const toggleCity = () => {
    setCityOpen((open) => !open);
    setMenuOpen(false);
    if (narrow.matches) {
      setReportOpen(false);
      setSelected(null);
    }
  };

  const toggleReport = () => {
    setReportOpen((open) => !open);
    setMenuOpen(false);
    setCityOpen(false);
    if (narrow.matches) setSelected(null);
  };

  return (
    <div className="app">
      <CityMap city={CITY} box={entry.info.bounds} style={STYLE} game={game} mode={mode} selected={selected} focus={focus} onSelect={select} onProblem={setProblem} onLoading={setLoading} retryNonce={retryNonce} />

      <div className="top">
        <Hud city={CITY} game={game} speed={speed} onSpeed={setSpeed} onNextDay={() => setGame((g) => advanceDay(g, CITY))} reportOpen={reportOpen} onReport={toggleReport} menuOpen={menuOpen} onMenu={toggleMenu} cityName={entry.short} cityOpen={cityOpen} onCity={toggleCity} />
        <HeatBar mode={mode} onMode={setMode} />
        {selected === null && game.shops.every((s) => s.owner !== "player") && !problem?.fatal && <p className="hint">点击地图上的六边形，查看评分与开店试算。</p>}
        {loading && !problem && <p className="hint" role="status">地图加载中…</p>}
        {problem && !problem.fatal && (
          <div className="banner" role="alert">
            <span>{problem.text}</span>
            {problem.retry && (
              <button type="button" className="btn" onClick={() => setRetryNonce((n) => n + 1)}>
                重试
              </button>
            )}
          </div>
        )}
      </div>

      {problem?.fatal && (
        <div className="fatal" role="alert">
          <p>{problem.text}</p>
          {problem.retry && (
            <button type="button" className="btn primary" onClick={() => setRetryNonce((n) => n + 1)}>
              重试
            </button>
          )}
        </div>
      )}

      {menuOpen && <MenuPanel entry={entry} onRestart={restart} onReset={resetSave} onClose={() => setMenuOpen(false)} />}
      {cityOpen && (
        <CityPanel
          current={entry.id}
          storage={storage}
          onChoose={(id) => (id === entry.id ? setCityOpen(false) : onChooseCity(id))}
          onClose={() => setCityOpen(false)}
        />
      )}
      {reportOpen && <ReportPanel city={CITY} game={game} onClose={() => setReportOpen(false)} onLocate={locate} />}
      {selected !== null && !(reportOpen && narrow.matches) && (
        <CellDrawer city={CITY} game={game} cell={selected} onClose={() => select(null)} onOpen={onOpen} onPrice={onPrice} onUpgrade={onUpgrade} onCloseShop={onCloseShop} message={message} />
      )}

      {toast && (
        <div className={toast.error ? "toast error" : "toast"} role={toast.error ? "alert" : "status"}>
          <span>{toast.text}</span>
          <button type="button" className="btn icon" aria-label="关闭提示" onClick={() => setToast(null)}>
            ×
          </button>
        </div>
      )}
      {due && <SummaryDialog game={game} onContinue={() => setGame((g) => continueSandbox(g))} onRestart={restart} />}
      <Credits info={entry.info} />
    </div>
  );
}
