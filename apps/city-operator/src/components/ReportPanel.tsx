import { MapPin, X } from "@phosphor-icons/react";
import { useState } from "react";
import { playerShops, profitRanking, ranking } from "../engine/game.ts";
import { START_CASH, TIERS, TYPES } from "../engine/params.ts";
import { PLAYER_ID, type City, type GameState } from "../engine/types.ts";
import { compactYen, signedYen, yen } from "../lib/format.ts";
import { TYPE_COLOR } from "../lib/heat.ts";
import { lastResult } from "../lib/cellView.ts";

type Tab = "shops" | "cash" | "rank";
const TABS: readonly { id: Tab; label: string }[] = [
  { id: "shops", label: "我的门店" },
  { id: "cash", label: "现金流" },
  { id: "rank", label: "排行榜" },
];

interface ReportPanelProps {
  city: City;
  game: GameState;
  onClose: () => void;
  onLocate: (cell: number) => void;
}

export function ReportPanel({ city, game, onClose, onLocate }: ReportPanelProps) {
  const [tab, setTab] = useState<Tab>("shops");
  return (
    <section className="report" aria-label="经营报表" data-testid="report">
      <div className="drawer-head">
        <div className="tabs" role="tablist" aria-label="报表">
          {TABS.map((t) => (
            <button key={t.id} type="button" role="tab" aria-selected={tab === t.id} className={`btn tab${tab === t.id ? " on" : ""}`} onClick={() => setTab(t.id)}>
              {t.label}
            </button>
          ))}
        </div>
        <button type="button" className="btn icon" aria-label="关闭报表" onClick={onClose}>
          <X size={20} />
        </button>
      </div>
      {tab === "shops" && <ShopsTab city={city} game={game} onLocate={onLocate} />}
      {tab === "cash" && <CashTab game={game} />}
      {tab === "rank" && <RankTab game={game} />}
    </section>
  );
}

function ShopsTab({ city, game, onLocate }: { city: City; game: GameState; onLocate: (cell: number) => void }) {
  const shops = playerShops(game);
  if (shops.length === 0) return <p className="empty">还没有门店。点击地图上的六边形，查看评分和开店试算。</p>;
  return (
    <div className="table-wrap">
      <table data-testid="shop-table">
        <thead>
          <tr>
            <th>门店</th>
            <th>片区</th>
            <th>定价</th>
            <th>昨日客流</th>
            <th>昨日净利</th>
            <th />
          </tr>
        </thead>
        <tbody>
          {shops.map((shop) => {
            const r = lastResult(game, shop.id);
            return (
              <tr key={shop.id}>
                <td>
                  <i className="dot" style={{ background: TYPE_COLOR[shop.type] }} />
                  {TYPES[shop.type].label} Lv{shop.level}
                </td>
                <td>{city.districts[city.cells[shop.cell].district]}</td>
                <td>{TIERS[shop.price].label}</td>
                <td>{r ? r.served : "—"}</td>
                <td className={r ? (r.net >= 0 ? "up" : "down") : ""}>{r ? signedYen(r.net) : "—"}</td>
                <td>
                  <button type="button" className="btn icon" aria-label={`定位${TYPES[shop.type].label}（${city.districts[city.cells[shop.cell].district]}）`} onClick={() => onLocate(shop.cell)}>
                    <MapPin size={18} />
                  </button>
                </td>
              </tr>
            );
          })}
        </tbody>
      </table>
    </div>
  );
}

function CashTab({ game }: { game: GameState }) {
  const days = game.reports.map((r) => ({ day: r.day, cash: r.companies[PLAYER_ID]?.cash ?? 0, net: r.companies[PLAYER_ID]?.net ?? 0 }));
  const mine = game.lastShops.filter((r) => game.shops.find((s) => s.id === r.shopId)?.owner === PLAYER_ID);
  const sum = (key: "revenue" | "cogs" | "labor" | "rent" | "maintenance" | "hq") => mine.reduce((a, r) => a + r[key], 0);
  return (
    <div>
      {days.length < 2 ? (
        <p className="empty">推进两天后出现现金流和日净利趋势图。</p>
      ) : (
        <>
          <Chart title="现金（含起始资金）" days={days.map((d) => d.day)} values={days.map((d) => d.cash)} baseline={START_CASH} kind="line" />
          <Chart title="日净利润" days={days.map((d) => d.day)} values={days.map((d) => d.net)} baseline={0} kind="bars" />
        </>
      )}
      {mine.length > 0 && (
        <div className="breakdown" data-testid="breakdown">
          <h3>昨日成本结构</h3>
          <dl>
            <div>
              <dt>营收</dt>
              <dd>{yen(sum("revenue"))}</dd>
            </div>
            <div>
              <dt>原料</dt>
              <dd>-{yen(sum("cogs"))}</dd>
            </div>
            <div>
              <dt>人工</dt>
              <dd>-{yen(sum("labor"))}</dd>
            </div>
            <div>
              <dt>租金</dt>
              <dd>-{yen(sum("rent"))}</dd>
            </div>
            <div>
              <dt>维护</dt>
              <dd>-{yen(sum("maintenance"))}</dd>
            </div>
            <div>
              <dt>总部管理费</dt>
              <dd>-{yen(sum("hq"))}</dd>
            </div>
          </dl>
        </div>
      )}
    </div>
  );
}

function RankTab({ game }: { game: GameState }) {
  const assets = ranking(game);
  const profit = profitRanking(game);
  const hasProfit = game.reports.length > 0;
  return (
    <div>
      <h3>资产榜</h3>
      <table data-testid="rank-assets">
        <thead>
          <tr>
            <th>#</th>
            <th>公司</th>
            <th>门店</th>
            <th>资产</th>
          </tr>
        </thead>
        <tbody>
          {assets.map((r) => (
            <tr key={r.id} className={r.id === PLAYER_ID ? "me" : ""}>
              <td>{r.rank}</td>
              <td>
                {r.name}
                {r.style && <span className="muted small"> {r.style}</span>}
              </td>
              <td>{r.shops}</td>
              <td>{yen(r.assets)}</td>
            </tr>
          ))}
        </tbody>
      </table>
      <h3>日净利榜 <span className="muted small">{hasProfit ? "昨日" : "尚无报表"}</span></h3>
      <table data-testid="rank-profit">
        <thead>
          <tr>
            <th>#</th>
            <th>公司</th>
            <th>日净利</th>
          </tr>
        </thead>
        <tbody>
          {profit.map((r) => (
            <tr key={r.id} className={r.id === PLAYER_ID ? "me" : ""}>
              <td>{r.rank}</td>
              <td>{r.name}</td>
              <td className={hasProfit ? (r.lastNet >= 0 ? "up" : "down") : ""}>{hasProfit ? signedYen(r.lastNet) : "—"}</td>
            </tr>
          ))}
        </tbody>
      </table>
      <h3>动态</h3>
      <ul className="log" data-testid="log">
        {game.log.length === 0 && <li className="muted">暂无动态</li>}
        {[...game.log].reverse().slice(0, 12).map((line, i) => (
          <li key={`${i}-${line}`}>{line}</li>
        ))}
      </ul>
    </div>
  );
}

/** A small SVG chart: a line with an area (cash) or bars around a zero line (daily profit). No chart library. */
function Chart({ title, days, values, baseline, kind }: { title: string; days: number[]; values: number[]; baseline: number; kind: "line" | "bars" }) {
  const width = 360;
  const height = 120;
  const pad = { l: 8, r: 8, t: 10, b: 18 };
  const min = Math.min(baseline, ...values);
  const max = Math.max(baseline, ...values);
  const span = max - min || 1;
  const x = (i: number) => pad.l + (values.length === 1 ? 0 : (i / (values.length - 1)) * (width - pad.l - pad.r));
  const y = (v: number) => pad.t + (1 - (v - min) / span) * (height - pad.t - pad.b);
  const zero = y(baseline);
  const barWidth = Math.max(2, ((width - pad.l - pad.r) / values.length) * 0.7);
  const last = values[values.length - 1];
  return (
    <figure className="chart" data-testid={kind === "line" ? "chart-cash" : "chart-net"}>
      <figcaption>
        {title} <b className={kind === "bars" ? (last >= 0 ? "up" : "down") : ""}>{kind === "bars" ? signedYen(last) : yen(last)}</b>
      </figcaption>
      <svg viewBox={`0 0 ${width} ${height}`} role="img" aria-label={`${title}趋势，第 ${days[0]} 天到第 ${days[days.length - 1]} 天`} preserveAspectRatio="none">
        <line x1={pad.l} x2={width - pad.r} y1={zero} y2={zero} className="axis" />
        {kind === "line" ? (
          <>
            <polyline className="area" points={`${x(0)},${zero} ${values.map((v, i) => `${x(i)},${y(v)}`).join(" ")} ${x(values.length - 1)},${zero}`} />
            <polyline className="line" points={values.map((v, i) => `${x(i)},${y(v)}`).join(" ")} />
          </>
        ) : (
          values.map((v, i) => <rect key={days[i]} x={x(i) - barWidth / 2} width={barWidth} y={Math.min(y(v), zero)} height={Math.max(1, Math.abs(y(v) - zero))} className={v >= 0 ? "bar up" : "bar down"} />)
        )}
        <text x={pad.l} y={height - 4} className="tick">
          第 {days[0]} 天
        </text>
        <text x={width - pad.r} y={height - 4} textAnchor="end" className="tick">
          第 {days[days.length - 1]} 天 · 峰值 {compactYen(max)}
        </text>
      </svg>
    </figure>
  );
}
