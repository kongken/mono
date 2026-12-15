import { Component, lazy, Suspense, useState, type ReactNode } from "react";
import { webgl2Available } from "@kongken/map-core/webgl";
import { hasMapPosition } from "@/lib/airport-map";
import type { Airport } from "@/lib/airport";
import { MapNotice, MapSection } from "./MapParts";

/**
 * The optional airport map on the detail page. It is the only part of the map that is always in the page's own
 * bundle, and it holds no MapLibre: a build without VITE_FLIGHT_MAP_STYLE_URL renders nothing here and (the
 * constant is replaced at build time) does not contain the map code at all, so a page, the search and the
 * airline pages make no map request. In a build with a style address, the MapLibre chunk is fetched with the
 * dynamic import below, only when an airport page is opened, and only when this browser can draw it.
 */
export function AirportMapSlot({ airport }: { airport: Airport }) {
  if (__FLIGHT_MAP_STYLE_URL__ === "") return null;
  if (!hasMapPosition(airport)) return null;
  return <EnabledSlot airport={airport} />;
}

function EnabledSlot({ airport }: { airport: Airport }) {
  // Without WebGL 2 nothing is imported and nothing is asked of the style or tile host: the text above is the page.
  const [webgl] = useState(() => webgl2Available());
  if (!webgl) {
    return (
      <MapSection airport={airport} state="unsupported">
        <MapNotice title="这个浏览器无法显示地图">
          无法使用 WebGL 2，所以没有加载地图，也没有向地图服务发出请求。上面的机场资料不受影响。可以换用较新的浏览器，或开启硬件加速后刷新页面。
        </MapNotice>
      </MapSection>
    );
  }
  return <LoadedMap airport={airport} />;
}

const makeMapComponent = () => lazy(() => import("./AirportMap"));

function LoadedMap({ airport }: { airport: Airport }) {
  // A new lazy component per attempt: React keeps a failed dynamic import as failed, so a retry needs a fresh one.
  const [attempt, setAttempt] = useState(0);
  const [MapView, setMapView] = useState(makeMapComponent);
  return (
    <ChunkBoundary
      key={attempt}
      fallback={
        <MapSection airport={airport} state="error">
          <MapNotice title="地图组件没有加载成功" alert onRetry={() => {
              setMapView(makeMapComponent);
              setAttempt((n) => n + 1);
            }}>
            地图脚本加载失败，可以重试。上面的机场资料不受影响，也没有切换到任何其他地图。
          </MapNotice>
        </MapSection>
      }
    >
      <Suspense
        fallback={
          <MapSection airport={airport} state="loading">
            <MapNotice title="地图加载中…" />
          </MapSection>
        }
      >
        <MapView airport={airport} />
      </Suspense>
    </ChunkBoundary>
  );
}

/** Catches the map chunk failing to load (or the map failing to start) so the text details stay on screen. */
class ChunkBoundary extends Component<{ children: ReactNode; fallback: ReactNode }, { failed: boolean }> {
  state = { failed: false };
  static getDerivedStateFromError() {
    return { failed: true };
  }
  render() {
    return this.state.failed ? this.props.fallback : this.props.children;
  }
}
