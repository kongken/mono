import type { Hud } from "../lib/hud.ts";
import { SIDE_LABEL } from "../lib/hud.ts";

export interface Toast {
  id: number;
  text: string;
  tone: "good" | "bad" | "info";
}

/** The orders on the board and the news of the match, stacked at the top of the map (never over each other). */
export function TopOverlay({ hud, toasts, warning, onRetry }: { hud: Hud; toasts: Toast[]; warning: { text: string; retry: boolean } | null; onRetry: () => void }) {
  return (
    <div className="top-overlay">
      <section className="orders" aria-label="当前订单" data-testid="orders">
        <h2>订单</h2>
        {hud.orders.length === 0 && (
          <p className="orders-empty" data-testid="orders-empty">
            {hud.preview ? `即将出现订单：${hud.preview.name}（${Math.ceil(hud.preview.inSeconds)} 秒）` : "暂无订单"}
          </p>
        )}
        <ul>
          {hud.orders.map((order) => (
            <li key={order.id} className="order" data-state={order.state} data-testid="order" data-order={order.id}>
              <span className="order-route">{order.label}</span>
              <span className="order-bonus" data-met={order.met}>
                {order.met ? "已达成：" : "加成："}
                {order.bonus}
              </span>
              <span className="order-meta">
                <b>{order.payout}</b> 分 · {order.state === "carried" ? `${order.carrier ? SIDE_LABEL[order.carrier] : ""}配送中` : "待接单"} · {Math.ceil(order.secondsLeft)} 秒
              </span>
            </li>
          ))}
        </ul>
      </section>
      <div className="side-overlay">
        {warning && (
          <div className="banner" role="status" data-testid="warning">
            <span>{warning.text}</span>
            {warning.retry && (
              <button type="button" onClick={onRetry}>
                重试
              </button>
            )}
          </div>
        )}
        <ul className="toasts" aria-live="polite" data-testid="toasts">
          {toasts.map((toast) => (
            <li key={toast.id} data-tone={toast.tone}>
              {toast.text}
            </li>
          ))}
        </ul>
      </div>
    </div>
  );
}
