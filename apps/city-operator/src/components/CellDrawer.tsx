import { X } from "@phosphor-icons/react";
import { salvageValue, upgradeCost } from "../engine/actions.ts";
import { cellAppeal, overallScore } from "../engine/city.ts";
import { dailyRent } from "../engine/economy.ts";
import { STYLE_LABEL } from "../engine/ai.ts";
import { MAX_LEVEL, MAX_SHOPS_PER_CELL, TIERS, TYPES } from "../engine/params.ts";
import { DIMENSIONS, PLAYER_ID, PRICE_TIERS, type City, type Dimension, type GameState, type PriceTier, type Shop } from "../engine/types.ts";
import { countMine, countRivals, estimateAll, lastResult, tradeArea } from "../lib/cellView.ts";
import { signedYen, yen } from "../lib/format.ts";
import { scaleColor, TYPE_COLOR } from "../lib/heat.ts";

const DIM_LABEL: Record<Dimension, string> = { population: "人口", traffic: "交通", commercial: "商业", office: "办公", tourism: "旅游" };

interface CellDrawerProps {
  city: City;
  game: GameState;
  cell: number;
  onClose: () => void;
  onOpen: (type: Shop["type"], cell: number) => void;
  onPrice: (shopId: string, tier: PriceTier) => void;
  onUpgrade: (shopId: string) => void;
  onCloseShop: (shopId: string) => void;
  message: { text: string; error: boolean } | null;
}

export function CellDrawer({ city, game, cell, onClose, onOpen, onPrice, onUpgrade, onCloseShop, message }: CellDrawerProps) {
  const c = city.cells[cell];
  const area = tradeArea(city, game, cell);
  const estimates = estimateAll(city, game, cell);
  const mine = area.here.filter((s) => s.owner === PLAYER_ID);
  const f = c.features;
  const cash = game.companies.find((x) => x.id === PLAYER_ID)!.cash;
  const pushed = dailyRent(c.rent, "convenience", Math.max(1, area.here.length));

  const facts: [string, number][] = [
    ["地铁站", f.subway],
    ["公交站", f.bus],
    ["办公楼", f.office],
    ["商铺", f.retail],
    ["餐饮", f.food],
    ["景点", f.attractions],
    ["酒店", f.hotels],
    ["公园", f.parks],
    ["居住楼", f.residential],
  ];

  return (
    <aside className="drawer" aria-label="格子详情" data-testid="drawer">
      <div className="drawer-head">
        <div>
          <h2>{city.districts[c.district]}</h2>
          <code className="h3" data-testid="drawer-h3">
            {c.h3}
          </code>
        </div>
        <button type="button" className="btn icon" aria-label="关闭详情" onClick={onClose}>
          <X size={20} />
        </button>
      </div>

      <section aria-label="评分">
        <h3>
          片区评分 <span className="muted">综合 {overallScore(c)}</span>
        </h3>
        <ul className="scores">
          {DIMENSIONS.map((d) => (
            <li key={d}>
              <span className="k">{DIM_LABEL[d]}</span>
              <span className="bar">
                <i style={{ width: `${c.scores[d]}%`, background: scaleColor(c.scores[d]) }} />
              </span>
              <span className="v">{c.scores[d]}</span>
            </li>
          ))}
        </ul>
        <p className="facts" aria-label="地理明细">
          {facts.map(([k, v]) => (
            <span key={k} className={v === 0 ? "zero" : ""}>
              {k} <b>{v}</b>
            </span>
          ))}
        </p>
        <p className="muted small">评分来自这个格子内的真实 OSM 要素（上面的数量），并与相邻格子略作平滑。</p>
      </section>

      <section aria-label="商圈竞争">
        <h3>商圈竞争</h3>
        <p className="trade" data-testid="trade-area">
          本格 {area.here.length} 家门店（我 {countMine(area.here)} · 对手 {countRivals(area.here)}），相邻商圈 {area.around.length} 家（我 {countMine(area.around)} · 对手 {countRivals(area.around)}）。
        </p>
        <p className="muted small">
          基础地租 {yen(c.rent)} / 天 · 本格每多一家门店，地租上浮 20%（现在 {area.here.length} 家，便利店日租约 {yen(pushed)}）。
        </p>
        {area.here.some((s) => s.owner !== PLAYER_ID) && (
          <ul className="rivals">
            {area.here
              .filter((s) => s.owner !== PLAYER_ID)
              .map((s) => {
                const co = game.companies.find((x) => x.id === s.owner)!;
                return (
                  <li key={s.id}>
                    <i style={{ background: TYPE_COLOR[s.type] }} />
                    {co.name} · {TYPES[s.type].label} Lv{s.level} · {TIERS[s.price].label}
                    {co.style ? <span className="muted"> ({STYLE_LABEL[co.style]})</span> : null}
                  </li>
                );
              })}
          </ul>
        )}
      </section>

      {mine.length > 0 && (
        <section aria-label="我的门店">
          <h3>我在这里的门店</h3>
          {mine.map((shop) => {
            const r = lastResult(game, shop.id);
            const cost = shop.level < MAX_LEVEL ? upgradeCost(shop.type, shop.level + 1) : null;
            return (
              <div className="shop-card" key={shop.id} data-testid={`shop-${shop.type}`}>
                <div className="shop-title">
                  <i style={{ background: TYPE_COLOR[shop.type] }} />
                  <strong>{TYPES[shop.type].label}</strong> Lv{shop.level}
                  {shop.lossStreak >= 2 && <span className="warn">连续 {shop.lossStreak} 天亏损</span>}
                </div>
                {r ? (
                  <p className="small">
                    昨日 客流 {r.served}/{r.capacity} · 营收 {yen(r.revenue)} · 净利 <b className={r.net >= 0 ? "up" : "down"}>{signedYen(r.net)}</b>
                  </p>
                ) : (
                  <p className="small muted">还没有营业记录，推进一天后出报表。</p>
                )}
                <div className="seg" role="group" aria-label={`${TYPES[shop.type].label}定价`}>
                  {PRICE_TIERS.map((tier) => (
                    <button key={tier} type="button" className={`btn seg-btn${shop.price === tier ? " on" : ""}`} aria-pressed={shop.price === tier} onClick={() => onPrice(shop.id, tier)}>
                      {TIERS[tier].label}
                    </button>
                  ))}
                </div>
                <div className="actions">
                  <button type="button" className="btn" disabled={cost === null || cash < cost} onClick={() => onUpgrade(shop.id)} aria-label={`升级${TYPES[shop.type].label}`}>
                    {cost === null ? "已满级" : `升级到 Lv${shop.level + 1} · ${yen(cost)}`}
                  </button>
                  <button type="button" className="btn danger" onClick={() => onCloseShop(shop.id)} aria-label={`关闭${TYPES[shop.type].label}`}>
                    关店止损 · 回收 {yen(salvageValue(shop))}
                  </button>
                </div>
              </div>
            );
          })}
        </section>
      )}

      <section aria-label="开店试算">
        <h3>开店试算 <span className="muted">典型日 · 标准定价 · Lv1</span></h3>
        {message && (
          <p className={message.error ? "msg error" : "msg"} role={message.error ? "alert" : "status"}>
            {message.text}
          </p>
        )}
        <div className="estimates">
          {estimates.map((e) => (
            <article className="estimate" key={e.type} data-testid={`estimate-${e.type}`}>
              <header>
                <i style={{ background: TYPE_COLOR[e.type] }} />
                <strong>{TYPES[e.type].label}</strong>
                <span className="muted small">匹配度 {Math.round(cellAppeal(c, e.type) * 100)}</span>
              </header>
              <dl>
                <div>
                  <dt>日客流</dt>
                  <dd>{e.day.served}</dd>
                </div>
                <div>
                  <dt>日营收</dt>
                  <dd>{yen(e.day.revenue)}</dd>
                </div>
                <div>
                  <dt>租金</dt>
                  <dd>-{yen(e.day.rent)}</dd>
                </div>
                <div>
                  <dt>原料</dt>
                  <dd>-{yen(e.day.cogs)}</dd>
                </div>
                <div>
                  <dt>人工 + 维护</dt>
                  <dd>-{yen(e.day.labor + e.day.maintenance)}</dd>
                </div>
                <div>
                  <dt>管理费</dt>
                  <dd>-{yen(e.day.hq)}</dd>
                </div>
                <div className="net">
                  <dt>预估日净利</dt>
                  <dd className={e.day.net >= 0 ? "up" : "down"}>{signedYen(e.day.net)}</dd>
                </div>
                <div>
                  <dt>回本</dt>
                  <dd>{e.payback === null ? "无法回本" : `约 ${e.payback} 天`}</dd>
                </div>
              </dl>
              <button type="button" className="btn primary" disabled={e.blocker !== null} title={e.blocker ?? undefined} onClick={() => onOpen(e.type, cell)} aria-label={`开店 ${TYPES[e.type].label}`}>
                开{TYPES[e.type].label} · {yen(e.buildCost)}
              </button>
              {e.blocker && <p className="muted small">{e.blocker}</p>}
            </article>
          ))}
        </div>
        <p className="muted small">每格最多 {MAX_SHOPS_PER_CELL} 家门店；试算含同业竞争与总部管理费，不含城市事件。</p>
      </section>
    </aside>
  );
}
