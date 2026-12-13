package catalog

import "slices"

// Names of the airport presets of cmd/flight-import-airports.
const (
	// PresetPilot is the original six-airport pilot range and the importer's default.
	PresetPilot = "pilot"
	// PresetAsia extends the pilot range with common East and Southeast Asian
	// international hubs.
	PresetAsia = "asia"
)

// pilotAirports is the original pilot range. It is the default of the importer
// and must stay as it is: existing catalogs, scripts and golden files rely on it.
var pilotAirports = []string{"HKG", "SZX", "CAN", "SIN", "BKK", "TPE"}

// asiaExtraAirports are added to the pilot range by PresetAsia. Every one has a
// reviewed time zone in verifiedTimezones (TestPresetsHaveVerifiedTimezones).
// Membership says nothing about whether any route to or from them exists.
var asiaExtraAirports = []string{
	"PEK", "PKX", "PVG", "SHA", // Beijing x2, Shanghai x2
	"KUL",        // Kuala Lumpur
	"ICN", "GMP", // Seoul x2
	"NRT", "HND", "KIX", // Tokyo x2, Osaka
	"MNL",        // Manila
	"SGN", "HAN", // Ho Chi Minh City, Hanoi
	"MFM", // Macau
}

// PresetAirports returns the IATA codes of a named preset, sorted, or false for
// an unknown name. The result is a copy.
func PresetAirports(name string) ([]string, bool) {
	var codes []string
	switch name {
	case PresetPilot:
		codes = slices.Clone(pilotAirports)
	case PresetAsia:
		codes = append(slices.Clone(pilotAirports), asiaExtraAirports...)
	default:
		return nil, false
	}
	slices.Sort(codes)
	return codes, true
}

// PresetNames lists the known preset names.
func PresetNames() []string { return []string{PresetPilot, PresetAsia} }
