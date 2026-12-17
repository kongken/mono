import { classifyMapError, isSlowLoad, tilesUnavailable, type MapErrorEvent } from "@kongken/map-core/errors";

/**
 * What is wrong with the map, in words for the player. A `fatal` problem replaces the board (nothing can be drawn);
 * the others are a banner over a board that still works: the road network and the match are drawn by the page
 * itself, so a base map that is slow or missing does not stop play.
 */
export interface Problem {
  kind: "config" | "webgl" | "style" | "tiles" | "resource" | "slow";
  text: string;
  retry: boolean;
  fatal: boolean;
}

export const PROBLEMS = {
  config: (detail: string): Problem => ({ kind: "config", text: `地图样式地址配置无效：${detail}`, retry: false, fatal: true }),
  webgl: (): Problem => ({ kind: "webgl", text: "此浏览器或设备无法使用 WebGL 2，地图无法显示。请更换或升级浏览器，或开启硬件加速后刷新。", retry: false, fatal: true }),
  style: (): Problem => ({ kind: "style", text: "地图样式加载失败。请检查网络连接，稍后重试。", retry: true, fatal: true }),
  tiles: (): Problem => ({ kind: "tiles", text: "地图瓦片加载失败，底图暂时无法显示；路网和对局不受影响。", retry: true, fatal: false }),
  resource: (): Problem => ({ kind: "resource", text: "部分地图资源（字体）没有加载，地名可能不完整。", retry: true, fatal: false }),
  slow: (): Problem => ({ kind: "slow", text: "地图加载很慢，或样式、瓦片服务暂时不可用。仍在尝试加载。", retry: true, fatal: false }),
};

/** Follows one load of the map (a style, then its vector tiles) and says when it is ready and what went wrong. */
export class LoadTracker {
  styleReady = false;
  tiles = { ok: 0, failed: 0 };
  private started = 0;

  reset(now: number): void {
    this.styleReady = false;
    this.tiles = { ok: 0, failed: 0 };
    this.started = now;
  }

  styleLoaded(): void {
    this.styleReady = true;
  }

  /** A vector tile arrived. */
  tileLoaded(): void {
    this.tiles.ok++;
  }

  /** A map `error` event: a problem to show, or null when the event is nothing the player can act on. */
  error(event: MapErrorEvent): Problem | null {
    const kind = classifyMapError(event, { styleReady: this.styleReady });
    if (kind === "tile") {
      this.tiles.failed++;
      return tilesUnavailable(this.tiles) ? PROBLEMS.tiles() : null;
    }
    if (kind === "style" || kind === "source") return kind === "style" ? PROBLEMS.style() : null;
    if (kind === "resource") return PROBLEMS.resource();
    return null;
  }

  /** The map went idle: everything it asked for has settled. */
  idle(): { ready: boolean; problem: Problem | null } {
    if (!this.styleReady) return { ready: false, problem: null };
    return { ready: true, problem: tilesUnavailable(this.tiles, { settled: true }) ? PROBLEMS.tiles() : null };
  }

  /** The base map can be shown: the style is in and a tile has arrived. */
  get drawn(): boolean {
    return this.styleReady && this.tiles.ok > 0;
  }

  /** Slow-load check, called from a timer. */
  slow(now: number): Problem | null {
    return isSlowLoad({ styleReady: this.styleReady, tilesOk: this.tiles.ok, elapsedMs: now - this.started }) ? PROBLEMS.slow() : null;
  }
}
