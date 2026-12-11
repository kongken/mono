// A short, hand-checked list of official departures pages. The app only links to them: it does not fetch,
// embed or summarise the page and shows no live flight information. An airport that is not listed here shows
// no link at all; nothing is guessed from a name or a domain.

export interface OfficialLink {
  /** Page title shown to the reader. */
  label: string;
  url: string;
  /** Who runs the page. */
  operator: string;
  /** The day a person opened the page and saw the departures board. */
  checkedOn: string;
}

/** Keyed by IATA code. Add an entry only after opening the page and confirming it is the airport's own. */
export const OFFICIAL_DEPARTURES: Readonly<Record<string, OfficialLink>> = {
  HKG: {
    label: "香港国际机场 · 客运航班出港",
    url: "https://www.hongkongairport.com/en/flights/departures/passenger.page",
    operator: "香港机场管理局",
    checkedOn: "2026-12-10",
  },
};

export function officialDeparturesFor(iataCode: string): OfficialLink | null {
  return Object.hasOwn(OFFICIAL_DEPARTURES, iataCode) ? OFFICIAL_DEPARTURES[iataCode] : null;
}
