import { MAP_ATTRIBUTION } from "@kongken/map-core/attribution";

const link = (id: string) => MAP_ATTRIBUTION.find((entry) => entry.id === id)!;

/**
 * The credit the map's data asks for. It is part of the board and stays on screen in every state, including the
 * error panels and the end of a match. The road network is derived from OpenStreetMap too (ODbL).
 */
export function Attribution() {
  const free = link("openfreemap");
  const tiles = link("openmaptiles");
  const osm = link("openstreetmap");
  return (
    <footer className="attribution" aria-label="地图署名" data-testid="attribution">
      <a href={free.url} target="_blank" rel="noopener noreferrer">
        {free.text}
      </a>{" "}
      <a href={tiles.url} target="_blank" rel="noopener noreferrer">
        {tiles.text}
      </a>{" "}
      Data from{" "}
      <a href={osm.url} target="_blank" rel="noopener noreferrer">
        OpenStreetMap
      </a>{" "}
      (
      <a href="https://opendatacommons.org/licenses/odbl/1.0/" target="_blank" rel="noopener noreferrer">
        ODbL
      </a>
      )
    </footer>
  );
}
