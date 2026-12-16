import { MAP_ATTRIBUTION } from "@kongken/map-core/attribution";
import { SHANGHAI_INFO } from "../data/shanghai-core.generated.ts";

/**
 * The credit the map and the data owe, bottom left and on screen in every state (errors included): the OpenFreeMap
 * tile service, the OpenMapTiles schema, the OpenStreetMap data (ODbL), and Kontur Population (CC BY 4.0) when the
 * city pack was built with it.
 */
export function Credits() {
  return (
    <nav className="credits" aria-label="地图署名">
      {MAP_ATTRIBUTION.map((link, i) => (
        <span key={link.id}>
          {i > 0 && <span aria-hidden="true"> · </span>}
          <a href={link.url} target="_blank" rel="noreferrer">
            {link.text}
          </a>
          {link.id === "openstreetmap" && " (ODbL)"}
        </span>
      ))}
      {SHANGHAI_INFO.kontur && (
        <span>
          <span aria-hidden="true"> · </span>Kontur Population (CC BY 4.0)
        </span>
      )}
    </nav>
  );
}
