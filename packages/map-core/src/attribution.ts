export interface AttributionLink {
  id: "openfreemap" | "openmaptiles" | "openstreetmap";
  /** The text shown to the reader, exactly as the data's licences ask for it to read. */
  text: string;
  url: string;
}

/**
 * The credit a map drawn from OpenFreeMap tiles has to show: the tile service, the OpenMapTiles schema and the
 * OpenStreetMap data (ODbL 1.0, attribution only for a map drawn from it). It stays on screen in every state,
 * including errors and degraded ones.
 */
export const MAP_ATTRIBUTION: readonly AttributionLink[] = [
  { id: "openfreemap", text: "OpenFreeMap", url: "https://openfreemap.org" },
  { id: "openmaptiles", text: "© OpenMapTiles", url: "https://www.openmaptiles.org/" },
  { id: "openstreetmap", text: "Data from OpenStreetMap", url: "https://www.openstreetmap.org/copyright" },
];

/** The credit as one line of plain text, for places that cannot hold links. (A function, so that importing the credit list alone stays free of module-level work a bundler cannot drop.) */
export function attributionText(links: readonly AttributionLink[] = MAP_ATTRIBUTION): string {
  return links.map((link) => link.text).join(" · ");
}
