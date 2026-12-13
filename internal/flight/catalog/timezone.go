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

	// East and Southeast Asia extension (kongken/mono#135). Each row names the
	// zone1970.tab row it was checked against; the rows are pinned in
	// testdata/zone1970.2026f.excerpt.tab and checked by TestVerifiedTimezonesMatchZone1970.
	"PEK": {Country: "CN", Zone: "Asia/Shanghai"},    // zone1970.tab: CN, "Beijing Time"
	"PKX": {Country: "CN", Zone: "Asia/Shanghai"},    // zone1970.tab: CN, "Beijing Time"
	"PVG": {Country: "CN", Zone: "Asia/Shanghai"},    // zone1970.tab: CN, "Beijing Time"
	"SHA": {Country: "CN", Zone: "Asia/Shanghai"},    // zone1970.tab: CN, "Beijing Time"
	"MFM": {Country: "MO", Zone: "Asia/Macau"},       // zone1970.tab: MO
	"KUL": {Country: "MY", Zone: "Asia/Singapore"},   // zone1970.tab: SG,AQ,MY "peninsular Malaysia" (Sabah and Sarawak are Asia/Kuching, not used here)
	"ICN": {Country: "KR", Zone: "Asia/Seoul"},       // zone1970.tab: KR
	"GMP": {Country: "KR", Zone: "Asia/Seoul"},       // zone1970.tab: KR
	"NRT": {Country: "JP", Zone: "Asia/Tokyo"},       // zone1970.tab: JP,AU
	"HND": {Country: "JP", Zone: "Asia/Tokyo"},       // zone1970.tab: JP,AU
	"KIX": {Country: "JP", Zone: "Asia/Tokyo"},       // zone1970.tab: JP,AU
	"MNL": {Country: "PH", Zone: "Asia/Manila"},      // zone1970.tab: PH
	"HAN": {Country: "VN", Zone: "Asia/Bangkok"},     // zone1970.tab: TH,CX,KH,LA,VN "north Vietnam"
	"SGN": {Country: "VN", Zone: "Asia/Ho_Chi_Minh"}, // zone1970.tab: VN "south Vietnam" (Vietnam is split across two rows)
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

// VerifiedTimezone returns the ISO 3166-1 country the reviewed mapping of an
// airport applies to and its IANA zone, or false when the airport has none.
func VerifiedTimezone(iata string) (country, zone string, ok bool) {
	entry, ok := verifiedTimezones[iata]
	return entry.Country, entry.Zone, ok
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
