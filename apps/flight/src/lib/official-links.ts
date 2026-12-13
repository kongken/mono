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
  SIN: {
    label: "新加坡樟宜机场 · 出港航班",
    url: "https://www.changiairport.com/en/fly/flight-information/departures.html",
    operator: "樟宜机场集团",
    checkedOn: "2026-12-13",
  },
  NRT: {
    label: "成田国际机场 · 出港航班",
    url: "https://www.narita-airport.jp/en/flight/dep-search/",
    operator: "成田国际空港株式会社",
    checkedOn: "2026-12-13",
  },
  TPE: {
    label: "桃园国际机场 · 客机起飞（繁体中文页面）",
    url: "https://www.taoyuan-airport.com/flight_depart",
    operator: "桃园国际机场股份有限公司",
    checkedOn: "2026-12-13",
  },
  MFM: {
    label: "澳门国际机场 · 实时出港航班",
    url: "https://www.macau-airport.com/en/flights/real-time/departures",
    operator: "澳门国际机场专营股份有限公司",
    checkedOn: "2026-12-13",
  },
};

export function officialDeparturesFor(iataCode: string): OfficialLink | null {
  return Object.hasOwn(OFFICIAL_DEPARTURES, iataCode) ? OFFICIAL_DEPARTURES[iataCode] : null;
}
