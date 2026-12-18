import { X } from "@phosphor-icons/react";
import { useState } from "react";
import type { CityEntry } from "../data/cities.ts";

interface MenuPanelProps {
  entry: CityEntry;
  onRestart: () => void;
  onReset: () => void;
  onClose: () => void;
}

/** Restart, reset the save, and the short rules and data notes. A destructive choice asks once more. */
export function MenuPanel({ entry, onRestart, onReset, onClose }: MenuPanelProps) {
  const [confirm, setConfirm] = useState<"restart" | "reset" | null>(null);
  return (
    <section className="menu" aria-label="菜单" data-testid="menu">
      <div className="drawer-head">
        <h2>菜单</h2>
        <button type="button" className="btn icon" aria-label="关闭菜单" onClick={onClose}>
          <X size={20} />
        </button>
      </div>
      {confirm === null ? (
        <div className="actions">
          <button type="button" className="btn" onClick={() => setConfirm("restart")}>
            重新开局
          </button>
          <button type="button" className="btn danger" onClick={() => setConfirm("reset")}>
            重置存档
          </button>
        </div>
      ) : (
        <div className="confirm" role="alertdialog" aria-label="确认">
          <p>{confirm === "restart" ? "重新开局会丢弃当前进度。" : `重置存档会清除浏览器里保存的${entry.short}进度并开始新局（其他城市的存档不受影响）。`}确定吗？</p>
          <div className="actions">
            <button type="button" className="btn danger" onClick={confirm === "restart" ? onRestart : onReset}>
              确定
            </button>
            <button type="button" className="btn" onClick={() => setConfirm(null)}>
              取消
            </button>
          </div>
        </div>
      )}
      <h3>玩法</h3>
      <ul className="rules">
        <li>点击六边形（H3 Res 9，边长约 174 米）查看评分，在咖啡店、便利店、餐厅、精品酒店里选一个开店。</li>
        <li>同业态门店共享商圈：本格权重 1.0，相邻 6 格权重 0.45。同格门店越多，地租越高；门店超过 3 家后总部管理费上涨。</li>
        <li>用平价、标准、精品三档定价，把常客的店升级到 Lv3，连续亏损就关店止损（回收 40% 建设成本）。</li>
        <li>30 个经营日后给出评级，也可以继续自由沙盒。进度只保存在这个浏览器里。</li>
      </ul>
      <h3>数据</h3>
      <p className="muted small">
        {entry.pack.name} {entry.info.cells} 个 H3 格子，评分由 OpenStreetMap（{entry.info.osm.dataAsOf?.slice(0, 10)} 导出）离线聚合，运行时不请求任何数据服务，只向地图样式主机取底图瓦片。
      </p>
    </section>
  );
}
