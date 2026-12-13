// The read model of the airline lookup sample the pages render: this app's own type, mapped from the browser
// contract `bff.flight.v1.AirlineService` by `bff-airline-query.ts`. Values the catalogue does not carry stay
// unset (a missing code, no group, no evidence, no applicable date) or `Unknown`; nothing is inferred.

/** Where a statement comes from. `asOf` is the date the source says the statement applies to, never a review date. */
export interface Evidence {
  /** `airline_official`, `group_disclosure`, `regulator` or `airport_official`. */
  kind: string;
  sourceUrl: string;
  /** Unset when the source gives no applicable date. */
  asOf?: string;
  /** The date a person checked the page. */
  reviewedAt: string;
}

/** A value with the official source it rests on. `evidence` is unset exactly when the value is `Unknown`. */
export interface Claim {
  value: string;
  evidence?: Evidence;
}

export interface Airline {
  /** Wikidata entity id such as `Q32141`. */
  wikidataId: string;
  name: string;
  /** Unset when Wikidata has none; never invented. */
  iataCode?: string;
  icaoCode?: string;
  wikidataReviewedAt: string;
  pilotBasis: Claim;
  /** `LCC`, `FSC`, `Hybrid`, `Other` or `Unknown`. */
  operatingModel: Claim;
  /** Unset when the group is unknown. */
  group?: Claim;
  /** Empty when the hubs are unknown. */
  hubs: Claim[];
}

/** The seed an answer came from, with what the sample is and what it does not represent. */
export interface AirlineCatalogInfo {
  sourceName: string;
  sourceUrl: string;
  license: string;
  licenseUrl: string;
  iataProperty: string;
  icaoProperty: string;
  /** `explicit` or `undetermined`. */
  scopeStatus: string;
  /** What the sample is and what it does not claim. */
  scopeBasis: string;
  scopeReviewedAt: string;
  airlineCount: number;
}

export interface AirlineAnswer {
  airline: Airline;
  catalog: AirlineCatalogInfo;
}

export interface AirlineList {
  airlines: Airline[];
  /** Matches before the result cap. */
  totalMatches: number;
  truncated: boolean;
  catalog: AirlineCatalogInfo;
}

/** The label the pages show for each evidence kind. An unknown kind is shown as it is, never dressed up. */
export function evidenceKindLabel(kind: string): string {
  switch (kind) {
    case "airline_official":
      return "航司官网";
    case "group_disclosure":
      return "集团披露";
    case "regulator":
      return "监管机构";
    case "airport_official":
      return "机场官方资料";
    default:
      return kind;
  }
}

/** The Wikidata page of an entity id, or null for anything that is not a plain item id. */
export function wikidataUrl(id: string): string | null {
  return /^Q[1-9][0-9]*$/.test(id) ? `https://www.wikidata.org/wiki/${id}` : null;
}

/** An https address safe to link to, or null. */
export function safeHttpsUrl(raw: string): string | null {
  try {
    const url = new URL(raw);
    return url.protocol === "https:" && !url.username && !url.password ? url.href : null;
  } catch {
    return null;
  }
}
