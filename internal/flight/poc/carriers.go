package poc

import (
	"fmt"
	"strings"
)

// Operating models, the same values as the airline catalog
// (docs/flight/airline-catalog.md).
const (
	ModelLCC     = "LCC"
	ModelFSC     = "FSC"
	ModelHybrid  = "Hybrid"
	ModelOther   = "Other"
	ModelUnknown = "Unknown"
)

var operatingModels = []string{ModelLCC, ModelFSC, ModelHybrid, ModelOther, ModelUnknown}

// CarrierRecord states what is known about one operating carrier. Both facts are
// optional and nothing is ever inferred from brands, code-shares or the code
// itself: a carrier without a record, a null or blank group and a missing
// operating model are all unknown. A carrier known to belong to no group is given
// its own name as the group.
type CarrierRecord struct {
	Carrier        string `json:"carrier"`
	Group          string `json:"group"`
	OperatingModel string `json:"operating_model"`
}

// carrierProfile is the normalised record; an empty group is unknown.
type carrierProfile struct {
	group string
	model string
}

// normalizeCarrierRecord validates one record. Runs of white space in the group
// name collapse to one space.
func normalizeCarrierRecord(c CarrierRecord) (CarrierRecord, error) {
	code, rej := normalizeCarrier("carrier", c.Carrier)
	if rej != nil {
		return CarrierRecord{}, fmt.Errorf("%s", rej.message)
	}
	out := CarrierRecord{Carrier: code, Group: strings.Join(strings.Fields(c.Group), " ")}
	model := strings.TrimSpace(c.OperatingModel)
	if model == "" {
		model = ModelUnknown
	}
	for _, m := range operatingModels {
		if strings.EqualFold(m, model) {
			out.OperatingModel = m
			return out, nil
		}
	}
	return CarrierRecord{}, fmt.Errorf("operating_model %q is not one of %s", c.OperatingModel, strings.Join(operatingModels, ", "))
}

// normalizeCarriers validates the carrier records in place. Two spellings of one
// group that differ only in case are an error: compared as they are, they would
// turn one group into two and hide a group-exclusive route.
func normalizeCarriers(records []CarrierRecord) error {
	seen := map[string]bool{}
	spelling := map[string]string{}
	for i := range records {
		c, err := normalizeCarrierRecord(records[i])
		if err != nil {
			return fmt.Errorf("carriers[%d]: %w", i, err)
		}
		if seen[c.Carrier] {
			return fmt.Errorf("carriers[%d]: duplicate carrier %s", i, c.Carrier)
		}
		seen[c.Carrier] = true
		if c.Group != "" {
			key := strings.ToLower(c.Group)
			if prev, ok := spelling[key]; ok && prev != c.Group {
				return fmt.Errorf("carriers[%d]: group %q is also spelled %q", i, c.Group, prev)
			}
			spelling[key] = c.Group
		}
		records[i] = c
	}
	return nil
}

// carrierProfiles indexes the records for Analyze. ParseInput has validated
// them; a hand-built record that is not valid states nothing.
func carrierProfiles(records []CarrierRecord) map[string]carrierProfile {
	out := make(map[string]carrierProfile, len(records))
	for _, raw := range records {
		if c, err := normalizeCarrierRecord(raw); err == nil {
			out[c.Carrier] = carrierProfile{group: c.Group, model: c.OperatingModel}
		}
	}
	return out
}

// profileOf returns the unknown profile for a carrier without a record.
func profileOf(profiles map[string]carrierProfile, carrier string) carrierProfile {
	p, ok := profiles[carrier]
	if !ok {
		p.model = ModelUnknown
	}
	return p
}
