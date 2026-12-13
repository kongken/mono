/** One searchable place of the offline catalogue: a city or an airport. Coordinates are WGS84 degrees. */
export type Place = {
  /** `city:<GeoNames id>` or `airport:<IATA code>`; unique. */
  id: string;
  kind: "city" | "airport";
  /** Simplified-Chinese name, the one shown first. */
  name: string;
  /** English (or local-script) name from the source. */
  nameEn: string;
  /** Other names people type: traditional forms, old names, short forms. */
  aliases: string[];
  /** ISO 3166-1 alpha-2 country or region code. */
  country: string;
  /** Written out only where two places would otherwise look the same (伦敦, 伯明翰). */
  region?: string;
  lat: number;
  lng: number;
  /** Airports only. */
  iata?: string;
  icao?: string;
  /** Airports only: the city it serves, in Chinese and in English. */
  cityZh?: string;
  cityEn?: string;
};

export type CatalogSource = { name: string; url: string; file: string; license: string; snapshotDate: string; retrievedAt: string; sha256: string };

export type CatalogInfo = {
  cities: number;
  airports: number;
  sources: { airports: CatalogSource; cities: CatalogSource };
};

const regionNames = (() => {
  try {
    return new Intl.DisplayNames(["zh-CN"], { type: "region" });
  } catch {
    return null;
  }
})();

/** The country's Chinese name, or its code when the browser cannot translate it. */
export function countryName(code: string): string {
  try {
    return regionNames?.of(code) ?? code;
  } catch {
    return code;
  }
}

/** "中国 · 安大略省": where the place is, enough to tell two places of one name apart. */
export function placeWhere(place: Place): string {
  return [countryName(place.country), place.region].filter(Boolean).join(" · ");
}

/** The coordinates panel and the result row both say what a place is. */
export const KIND_LABEL: Record<Place["kind"], string> = { city: "城市", airport: "机场" };
