package osmgeo

import (
	"fmt"
	"slices"
	"strings"
)

// Severities of a Diagnostic. An error stops the package from being published;
// a warning is reported and the package is still complete.
const (
	SeverityError   = "error"
	SeverityWarning = "warning"
)

// Diagnostic codes. Every code says what happened, not what to do about it.
const (
	CodeBindingsInvalid      = "bindings_invalid"
	CodeCatalogLineUnbound   = "catalog_line_unbound"
	CodeCatalogLineUnknown   = "catalog_line_unknown"
	CodeCatalogCityMismatch  = "catalog_city_mismatch"
	CodeCatalogNameMismatch  = "catalog_name_mismatch"
	CodeMasterMissing        = "master_missing"
	CodeRouteMissing         = "route_missing"
	CodeLineWithoutRoute     = "line_without_route"
	CodeLineWithoutGeometry  = "line_without_geometry"
	CodeLineWithoutStations  = "line_without_stations"
	CodeWikidataDrift        = "wikidata_drift"
	CodeWikidataMissing      = "wikidata_missing"
	CodeConstructionKept     = "construction_route_kept"
	CodeConstructionSkipped  = "construction_route_skipped"
	CodeProposedSkipped      = "proposed_route_skipped"
	CodeModeUnsupported      = "route_mode_unsupported"
	CodeModeMissing          = "route_mode_missing"
	CodeModeMismatch         = "mode_mismatch"
	CodeMasterIsRoute        = "master_is_route"
	CodeRouteSetChanged      = "route_set_changed"
	CodeRelationMerged       = "relation_merged"
	CodeWayConflict          = "way_conflict"
	CodeNodeConflict         = "node_conflict"
	CodeWayWithoutGeometry   = "way_without_geometry"
	CodeStationCountDiffers  = "station_count_differs"
	CodeSnapshotMismatch     = "snapshot_mismatch"
	CodeSnapshotUnknown      = "snapshot_unknown"
	CodeNestedMemberSkipped  = "nested_relation_member_skipped"
	CodeNoOperatingRoute     = "no_operating_route"
	CodeCityWithoutLines     = "city_without_lines"
	CodeDuplicateBinding     = "duplicate_binding"
	CodeUnknownMemberType    = "unknown_member_type"
	CodePlatformDesignator   = "platform_designator_dropped"
	CodeUnnamedStation       = "unnamed_station_dropped"
	CodeGeometryPointDropped = "geometry_point_dropped"
)

// Diagnostic is one finding about the input or the extraction. City and Line
// are Metro catalog keys; they are empty when the finding is not about a line.
type Diagnostic struct {
	Code     string `json:"code"`
	Severity string `json:"severity"`
	City     string `json:"city,omitempty"`
	Line     string `json:"line,omitempty"`
	Detail   string `json:"detail"`
}

// Diagnostics collects findings in the order they are produced and returns them
// sorted, so the same input always gives the same report.
type Diagnostics struct {
	items []Diagnostic
}

// Errorf records an error finding.
func (d *Diagnostics) Errorf(code, detail string, args ...any) {
	d.items = append(d.items, Diagnostic{Code: code, Severity: SeverityError, Detail: fmt.Sprintf(detail, args...)})
}

// Warnf records a warning finding.
func (d *Diagnostics) Warnf(code, detail string, args ...any) {
	d.items = append(d.items, Diagnostic{Code: code, Severity: SeverityWarning, Detail: fmt.Sprintf(detail, args...)})
}

// ErrorFor records an error finding about one line.
func (d *Diagnostics) ErrorFor(city, line, code, detail string, args ...any) {
	d.items = append(d.items, Diagnostic{Code: code, Severity: SeverityError, City: city, Line: line, Detail: fmt.Sprintf(detail, args...)})
}

// WarnFor records a warning finding about one line.
func (d *Diagnostics) WarnFor(city, line, code, detail string, args ...any) {
	d.items = append(d.items, Diagnostic{Code: code, Severity: SeverityWarning, City: city, Line: line, Detail: fmt.Sprintf(detail, args...)})
}

// Items returns the findings sorted: errors first, then by code, city, line and
// detail.
func (d *Diagnostics) Items() []Diagnostic {
	out := slices.Clone(d.items)
	slices.SortStableFunc(out, func(a, b Diagnostic) int {
		if a.Severity != b.Severity {
			if a.Severity == SeverityError {
				return -1
			}
			return 1
		}
		return cmpDiagnostic(a, b)
	})
	return out
}

func cmpDiagnostic(a, b Diagnostic) int {
	for _, pair := range [][2]string{{a.Code, b.Code}, {a.City, b.City}, {a.Line, b.Line}, {a.Detail, b.Detail}} {
		if c := strings.Compare(pair[0], pair[1]); c != 0 {
			return c
		}
	}
	return 0
}

// HasErrors reports whether any finding is an error.
func (d *Diagnostics) HasErrors() bool {
	for _, item := range d.items {
		if item.Severity == SeverityError {
			return true
		}
	}
	return false
}

// Count returns how many findings carry the severity.
func (d *Diagnostics) Count(severity string) int {
	n := 0
	for _, item := range d.items {
		if item.Severity == severity {
			n++
		}
	}
	return n
}
