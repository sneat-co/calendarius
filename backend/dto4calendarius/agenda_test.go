package dto4calendarius

import (
	"testing"

	"github.com/strongo/validation"
)

func TestAgendaRequestValidate(t *testing.T) {
	valid := AgendaRequest{From: "2027-01-01", To: "2027-03-04", TimeZone: "Europe/Dublin", Limit: AgendaMaxLimit}
	valid.SpaceID = "space1"
	if err := valid.Validate(); err != nil {
		t.Fatalf("62 days apart must be valid: %v", err)
	}
	for name, change := range map[string]func(v *AgendaRequest){
		"no space":       func(v *AgendaRequest) { v.SpaceID = "" },
		"no from":        func(v *AgendaRequest) { v.From = "" },
		"no to":          func(v *AgendaRequest) { v.To = "" },
		"not a date":     func(v *AgendaRequest) { v.From = "2027-02-30" },
		"before 1900":    func(v *AgendaRequest) { v.From, v.To = "0001-01-01", "0001-01-02" },
		"after 2199":     func(v *AgendaRequest) { v.From, v.To = "9999-12-30", "9999-12-31" },
		"to before from": func(v *AgendaRequest) { v.To = "2026-12-31" },
		"63 days apart":  func(v *AgendaRequest) { v.To = "2027-03-05" },
		"time zone":      func(v *AgendaRequest) { v.TimeZone = "Mars/Base" },
		"negative limit": func(v *AgendaRequest) { v.Limit = -1 },
		"large limit":    func(v *AgendaRequest) { v.Limit = AgendaMaxLimit + 1 },
	} {
		t.Run(name, func(t *testing.T) {
			request := valid
			change(&request)
			if err := request.Validate(); !validation.IsValidationError(err) {
				t.Errorf("got %v", err)
			}
		})
	}
}
