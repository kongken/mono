import { Component, lazy, Suspense, useState, type ReactNode } from "react";
import { webgl2Available } from "@kongken/map-core/webgl";
import type { CityPosition } from "@/lib/city-map";
import type { LineFilter } from "@kongken/map-core/geo-package";
import type { Line } from "@kongken/api-client/bff/metro/v1/catalog_pb";
import { MapFrame, MapNotice } from "./MapParts";

export interface CityMapSlotProps {
  cityName: string;
  /** The city's slug: the key the geographic package is indexed by. */
  slug: string;
  position: CityPosition;
  /** The city's catalog lines: the overlay's colours and names come from here, never from OpenStreetMap. */
  lines: readonly Line[];
  /** The codes this reader has ridden, or null when nobody is signed in or the records are unknown. */
  ridden: ReadonlySet<string> | null;
  riddenYearOf?: (code: string) => number | undefined;
  /** The city page's own filter, which the map reflects. */
  filter: LineFilter;
  onOpenLine?: (line: Line) => void;
  selected?: string | null;
  onSelect?: (code: string | null) => void;
}

/**
 * The geographic map's place on the city page. It holds no MapLibre: that chunk is fetched by the dynamic import
 * below, only when the reader opens the map and only when this browser can draw it. A build without
 * VITE_METRO_MAP_STYLE_URL never renders this and does not contain the map code at all (the constant is replaced
 * at build time and the import falls away with it).
 */
export function CityMapSlot(props: CityMapSlotProps) {
  if (__METRO_MAP_STYLE_URL__ === "") return null;
  return <EnabledSlot {...props} />;
}

function EnabledSlot(props: CityMapSlotProps) {
  // Without WebGL 2 nothing is imported and nothing is asked of the style, tile or package host.
  const [webgl] = useState(() => webgl2Available());
  if (webgl) return <LoadedMap {...props} />;
  return (
    <MapFrame cityName={props.cityName} state="unsupported">
      <MapNotice title="这个浏览器无法显示地图">
        无法使用 WebGL 2，所以没有加载地图，也没有向地图服务发出请求。线路列表不受影响。可以换用较新的浏览器，或开启硬件加速后刷新页面。
      </MapNotice>
    </MapFrame>
  );
}

const makeMap = () => lazy(() => import("./CityMap"));

function LoadedMap(props: CityMapSlotProps) {
  // A new lazy component per attempt: React keeps a failed dynamic import as failed, so a retry needs a fresh one.
  const [{ attempt, View }, setView] = useState(() => ({ attempt: 0, View: makeMap() }));
  return (
    <ChunkBoundary
      key={attempt}
      fallback={
        <MapFrame cityName={props.cityName} state="error">
          <MapNotice title="地图组件没有加载成功" alert onRetry={() => setView((v) => ({ attempt: v.attempt + 1, View: makeMap() }))}>
            地图脚本加载失败，可以重试。线路列表不受影响，也没有切换到任何其他地图。
          </MapNotice>
        </MapFrame>
      }
    >
      <Suspense fallback={<MapFrame cityName={props.cityName} state="loading"><MapNotice title="地图加载中…" /></MapFrame>}>
        <View {...props} />
      </Suspense>
    </ChunkBoundary>
  );
}

/** Catches the map chunk failing to load, so the rest of the city page stays on screen. */
class ChunkBoundary extends Component<{ children: ReactNode; fallback: ReactNode }, { failed: boolean }> {
  state = { failed: false };
  static getDerivedStateFromError() {
    return { failed: true };
  }
  render() {
    return this.state.failed ? this.props.fallback : this.props.children;
  }
}
