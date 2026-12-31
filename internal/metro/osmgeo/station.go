package osmgeo

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// stopRole and platformRole are the two member roles a station is read from.
// A route's stop members are the stops it calls at; platform members are the
// boarding positions, which a route may carry instead of, or as well as, stops.
const (
	roleStop     = "stop"
	rolePlatform = "platform"
)

// roleKind classifies a relation member role. OpenStreetMap has both "stop" and
// "stop_entry_only"/"stop_exit_only", so the role is matched by prefix; anything
// else is not a station.
func roleKind(role string) string {
	switch {
	case strings.HasPrefix(role, roleStop):
		return roleStop
	case strings.HasPrefix(role, rolePlatform):
		return rolePlatform
	}
	return ""
}

// isPlatformDesignator reports whether a name is a bare platform number or
// letter rather than a station name: "1", "12", "A", "B2". The Hong Kong MTR
// tags its platform members that way, and using them would put a station called
// "2" on the map next to the real one.
func isPlatformDesignator(name string) bool {
	name = strings.TrimSpace(name)
	if name == "" {
		return false
	}
	n := 0
	for _, r := range name {
		switch {
		case unicode.IsDigit(r):
		case unicode.IsLetter(r) && utf8.RuneLen(r) == 1 && r < utf8.RuneSelf:
			// A single Latin letter is a platform label ("A", "B").
		default:
			return false
		}
		n++
		if n > 2 {
			// "1A" and "12" are designators; three or more characters are not.
			return false
		}
	}
	return true
}

// stationName returns the name to use for a member, and whether it is usable.
// A name that is only whitespace, or that is a platform designator, is not.
func stationName(name string) (string, bool) {
	name = strings.TrimSpace(name)
	if name == "" || isPlatformDesignator(name) {
		return "", false
	}
	return name, true
}
