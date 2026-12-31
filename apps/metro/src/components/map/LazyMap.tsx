import { Component, lazy, Suspense, useState, type ComponentType, type ReactNode } from "react";
import { webgl2Available } from "@kongken/map-core/webgl";
import { MapFrame, MapNotice } from "./MapParts";

export interface LazyMapProps<P extends object> {
  /** Imports the map's own chunk. MapLibre is only ever behind this import. */
  load: () => Promise<{ default: ComponentType<P> }>;
  props: P;
  /** The frame shown while there is no map: the map's name, and what it would show. */
  frame: { label: string; testId?: string; note?: string };
  /** What on the page does not depend on the map, for example "线路列表". */
  unaffected: string;
}

/**
 * A map whose code is fetched when it is first shown, and only when this browser can draw it. Without WebGL 2
 * nothing is imported and nothing is asked of any map host.
 */
export function LazyMap<P extends object>(map: LazyMapProps<P>) {
  const [webgl] = useState(() => webgl2Available());
  if (webgl) return <LoadedMap {...map} />;
  return (
    <MapFrame {...map.frame} state="unsupported">
      <MapNotice title="这个浏览器无法显示地图">
        无法使用 WebGL 2，所以没有加载地图，也没有向地图服务发出请求。{map.unaffected}不受影响。可以换用较新的浏览器，或开启硬件加速后刷新页面。
      </MapNotice>
    </MapFrame>
  );
}

function LoadedMap<P extends object>({ load, props, frame, unaffected }: LazyMapProps<P>) {
  // A new lazy component per attempt: React keeps a failed dynamic import as failed, so a retry needs a fresh one.
  const [{ attempt, View }, setView] = useState(() => ({ attempt: 0, View: lazy(load) as ComponentType<P> }));
  return (
    <ChunkBoundary
      key={attempt}
      fallback={
        <MapFrame {...frame} state="error">
          <MapNotice title="地图组件没有加载成功" alert onRetry={() => setView((v) => ({ attempt: v.attempt + 1, View: lazy(load) as ComponentType<P> }))}>
            地图脚本加载失败，可以重试。{unaffected}不受影响，也没有切换到任何其他地图。
          </MapNotice>
        </MapFrame>
      }
    >
      <Suspense fallback={<MapFrame {...frame} state="loading"><MapNotice title="地图加载中…" /></MapFrame>}>
        <View {...props} />
      </Suspense>
    </ChunkBoundary>
  );
}

/** Catches the map chunk failing to load, so the rest of the page stays on screen. */
class ChunkBoundary extends Component<{ children: ReactNode; fallback: ReactNode }, { failed: boolean }> {
  state = { failed: false };
  static getDerivedStateFromError() {
    return { failed: true };
  }
  render() {
    return this.state.failed ? this.props.fallback : this.props.children;
  }
}
