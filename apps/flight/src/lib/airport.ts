// The read model the pages render. It follows the semantics of the browser contract planned in
// kongken/mono#140 (`bff.flight.v1.AirportService`), but it is this app's own type: no generated code is copied
// here. When the generated `@kongken/api-client` client lands, a new implementation of the `AirportQuery` port
// (query.ts) maps the wire messages onto these types; the pages do not change.

/** One catalogue airport. Values the catalogue does not have stay unset or `unknown`; nothing is inferred. */
export interface Airport {
  /**
   * The upstream (OurAirports) id: the same number the global directory publishes as `sourceId`, and the only key
   * the two catalogues can be joined on (names and codes are not reliable). Empty only if the source gave none.
   */
  sourceId: string;
  iataCode: string;
  icaoCode: string;
  name: string;
  /** The city the airport serves; empty when the source has none. */
  serviceCity: string;
  /** ISO 3166-1 alpha-2 country or region code. */
  countryCode: string;
  latitudeDeg: number;
  longitudeDeg: number;
  /** A reviewed IANA zone name, or `unknown`. */
  timezone: string;
}

/** The snapshot an answer came from. Dates the import was not given are `undefined`, never invented. */
export interface CatalogInfo {
  sourceName: string;
  sourceUrl: string;
  license: string;
  sourceVersion?: string;
  /** Date (YYYY-MM-DD) the upstream data represents. */
  snapshotDate?: string;
  /** Date (YYYY-MM-DD) the file was downloaded. It is not the date the airport data took effect. */
  retrievedAt?: string;
  timezoneSourceName: string;
  timezoneSourceVersion: string;
  airportCount: number;
}

export interface AirportAnswer {
  airport: Airport;
  catalog: CatalogInfo;
}

export interface AirportList {
  airports: Airport[];
  /** Matches before the limit was applied. */
  totalMatches: number;
  truncated: boolean;
  catalog: CatalogInfo;
}
