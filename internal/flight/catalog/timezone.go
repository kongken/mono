package catalog

import "slices"

// UnknownTimezone is written to the output when an airport has no verified
// IANA time zone mapping. It is never an offset or a guess from the country.
const UnknownTimezone = "unknown"

// Timezone source recorded in every output (see docs/flight/airport-catalog.md).
const (
	TimezoneSourceName    = "IANA Time Zone Database"
	TimezoneSourceURL     = "https://data.iana.org/time-zones/tzdb/zone1970.tab"
	TimezoneSourceVersion = "2026f"
)

// timezoneEntry is a reviewed airport-to-zone mapping. Country is the ISO 3166-1
// alpha-2 code the mapping was reviewed for: when the imported row says
// otherwise, the zone is not applied (the source data and the review disagree).
type timezoneEntry struct {
	Country string
	Zone    string
}

// verifiedTimezones maps an IATA code to its IANA zone. Every zone below was
// checked against tzdb 2026f zone1970.tab (the zone exists and lists the
// airport's country). Zones are assigned per airport, never per country or
// UTC offset: mainland China, for one, spans more than one zone name in tzdb.
// Add an airport here only after checking it against zone1970.tab.
var verifiedTimezones = map[string]timezoneEntry{
	"HKG": {Country: "HK", Zone: "Asia/Hong_Kong"}, // zone1970.tab: HK
	"SZX": {Country: "CN", Zone: "Asia/Shanghai"},  // zone1970.tab: CN, "Beijing Time"
	"CAN": {Country: "CN", Zone: "Asia/Shanghai"},  // zone1970.tab: CN, "Beijing Time"
	"SIN": {Country: "SG", Zone: "Asia/Singapore"}, // zone1970.tab: SG,AQ,MY
	"BKK": {Country: "TH", Zone: "Asia/Bangkok"},   // zone1970.tab: TH,CX,KH,LA,VN
	"TPE": {Country: "TW", Zone: "Asia/Taipei"},    // zone1970.tab: TW
}

// VerifiedTimezoneCodes lists the IATA codes that have a reviewed mapping.
func VerifiedTimezoneCodes() []string {
	out := make([]string, 0, len(verifiedTimezones))
	for code := range verifiedTimezones {
		out = append(out, code)
	}
	slices.Sort(out)
	return out
}

// lookupTimezone returns the verified zone for an airport, or UnknownTimezone
// plus the reason why there is none ("" when the zone is known).
func lookupTimezone(iata, country string) (zone, reason string) {
	entry, ok := verifiedTimezones[iata]
	if !ok {
		return UnknownTimezone, "no_verified_mapping"
	}
	if entry.Country != country {
		return UnknownTimezone, "country_mismatch"
	}
	return entry.Zone, ""
}
