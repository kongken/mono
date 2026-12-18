import { useLayoutEffect, useRef } from "react";
import { MAP_ATTRIBUTION } from "@kongken/map-core/attribution";
import type { PackInfo } from "../data/cities.ts";

/**
 * The credit the map and the data owe, bottom left and on screen in every state (errors included): the OpenFreeMap
 * tile service, the OpenMapTiles schema, the OpenStreetMap data (ODbL), and Kontur Population (CC BY 4.0) when the
 * city pack was built with it.
 *
 * The bar is one line on a wide screen and two or three on a phone, depending on the font. Every panel that sits
 * above it reads its height from `--credit-h`, so the bar publishes what it measures instead of a guess.
 */
export function Credits({ info }: { info: PackInfo }) {
  const bar = useRef<HTMLElement>(null);
  useLayoutEffect(() => {
    const el = bar.current;
    if (!el) return;
    const root = document.documentElement;
    const publish = () => root.style.setProperty("--credit-h", `${Math.ceil(el.getBoundingClientRect().height)}px`);
    publish();
    if (typeof ResizeObserver === "undefined") return;
    const observer = new ResizeObserver(publish);
    observer.observe(el);
    return () => {
      observer.disconnect();
      root.style.removeProperty("--credit-h");
    };
  }, []);
  return (
    <nav className="credits" aria-label="地图署名" ref={bar}>
      {MAP_ATTRIBUTION.map((link, i) => (
        <span key={link.id}>
          {i > 0 && <span aria-hidden="true"> · </span>}
          <a href={link.url} target="_blank" rel="noreferrer">
            {link.text}
          </a>
          {link.id === "openstreetmap" && " (ODbL)"}
        </span>
      ))}
      {info.kontur && (
        <span>
          <span aria-hidden="true"> · </span>Kontur Population (CC BY 4.0)
        </span>
      )}
    </nav>
  );
}
