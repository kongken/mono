package poc

import (
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode"
)

// Rejection codes: why a flight record was not analysed.
const (
	RejectInvalidAirport      = "invalid_airport"
	RejectSameAirport         = "same_airport"
	RejectInvalidCarrier      = "invalid_carrier"
	RejectInvalidFlightNo     = "invalid_flight_no"
	RejectUnsupportedSuffix   = "unsupported_operational_suffix"
	RejectMarketingIncomplete = "marketing_incomplete"
	RejectInvalidDeparture    = "invalid_departure"
)

var (
	flightDigitsRE = regexp.MustCompile(`^[0-9]{1,4}$`)
	flightSuffixRE = regexp.MustCompile(`^[0-9]{1,4}[A-Z]$`)
)

// rejectError is a record-level problem with a stable code.
type rejectError struct {
	code    string
	message string
}

func (e *rejectError) Error() string { return e.code + ": " + e.message }

func reject(code, format string, args ...any) *rejectError {
	return &rejectError{code: code, message: fmt.Sprintf(format, args...)}
}

// normalizeAirport trims, upper-cases and validates an IATA airport code.
func normalizeAirport(field, raw string) (string, *rejectError) {
	v := strings.ToUpper(strings.TrimSpace(raw))
	if !airportRE.MatchString(v) {
		return "", reject(RejectInvalidAirport, "%s %q is not an IATA airport code (three letters)", field, raw)
	}
	return v, nil
}

// normalizeCarrier trims, upper-cases and validates an IATA airline designator:
// two letters or digits with at least one letter (so a digit-only prefix can
// never be confused with the start of a flight number).
func normalizeCarrier(field, raw string) (string, *rejectError) {
	v := strings.ToUpper(strings.TrimSpace(raw))
	if !carrierRE.MatchString(v) || !strings.ContainsFunc(v, unicode.IsLetter) {
		return "", reject(RejectInvalidCarrier, "%s %q is not an IATA airline designator (two letters or digits, at least one letter)", field, raw)
	}
	return v, nil
}

// normalizeFlightNo returns carrier + number without spaces, in upper case and
// without leading zeros ("z1 0101" with carrier Z1 becomes "Z1101"). The number
// may repeat the carrier as a prefix. A trailing operational suffix letter is
// recognised but not supported yet, so it is rejected explicitly instead of
// being merged into the plain number.
func normalizeFlightNo(field, carrier, raw string) (string, *rejectError) {
	v := strings.ToUpper(strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, raw))
	v = strings.TrimPrefix(v, carrier)
	switch {
	case flightDigitsRE.MatchString(v):
		n := strings.TrimLeft(v, "0")
		if n == "" {
			return "", reject(RejectInvalidFlightNo, "%s %q has no flight number other than zero", field, raw)
		}
		return carrier + n, nil
	case flightSuffixRE.MatchString(v):
		return "", reject(RejectUnsupportedSuffix, "%s %q carries an operational suffix letter, which is not supported yet", field, raw)
	default:
		return "", reject(RejectInvalidFlightNo, "%s %q is not %s followed by one to four digits", field, raw, carrier)
	}
}

// normalizedFlight is a valid, normalised record.
type normalizedFlight struct {
	origin, dest string
	carrier      string
	number       string // carrier + digits
	marketing    string // carrier + digits; equals number when the row has none
	departure    time.Time
}

// normalizeRecord validates one raw row. On failure it returns the rejection and
// the airports when they are themselves valid, so the problem can be attached to
// the route it may hide an operator of.
func normalizeRecord(r FlightRecord) (nf normalizedFlight, route *routeKey, rej *rejectError) {
	origin, err := normalizeAirport("origin", r.Origin)
	if err != nil {
		return nf, nil, err
	}
	dest, err := normalizeAirport("dest", r.Dest)
	if err != nil {
		return nf, nil, err
	}
	if origin == dest {
		return nf, nil, reject(RejectSameAirport, "origin and dest are both %s", origin)
	}
	key := &routeKey{origin, dest}
	carrier, err := normalizeCarrier("operating_carrier", r.OperatingCarrier)
	if err != nil {
		return nf, key, err
	}
	number, err := normalizeFlightNo("operating_flight_no", carrier, r.OperatingFlightNo)
	if err != nil {
		return nf, key, err
	}
	marketing := number
	mCarrier := strings.TrimSpace(r.MarketingCarrier)
	mNo := strings.TrimSpace(r.MarketingFlightNo)
	switch {
	case mNo == "" && mCarrier == "":
	case mNo == "":
		return nf, key, reject(RejectMarketingIncomplete, "marketing_carrier %q has no marketing_flight_no", r.MarketingCarrier)
	default:
		mc := carrier
		if mCarrier != "" {
			if mc, err = normalizeCarrier("marketing_carrier", mCarrier); err != nil {
				return nf, key, err
			}
		}
		if marketing, err = normalizeFlightNo("marketing_flight_no", mc, mNo); err != nil {
			return nf, key, err
		}
	}
	dep, perr := time.Parse(time.RFC3339, strings.TrimSpace(r.Departure))
	if perr != nil {
		return nf, key, reject(RejectInvalidDeparture, "departure %q is not an RFC 3339 timestamp with an offset", r.Departure)
	}
	return normalizedFlight{origin, dest, carrier, number, marketing, dep}, key, nil
}
