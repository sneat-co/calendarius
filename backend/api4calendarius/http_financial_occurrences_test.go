package api4calendarius

import (
	"encoding/json"
	"testing"
)

func TestFinancialOccurrenceResponseAlwaysUsesArrayAndHonestCompletion(t *testing.T) {
	tests := []struct {
		name     string
		hasMore  bool
		expected string
	}{
		{name: "complete empty space", expected: `{"hasMore":false,"occurrences":[]}`},
		{name: "source cap", hasMore: true, expected: `{"hasMore":true,"incompleteReason":"query_limit","occurrences":[]}`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			encoded, err := json.Marshal(financialOccurrenceResponse(nil, tt.hasMore))
			if err != nil {
				t.Fatal(err)
			}
			if string(encoded) != tt.expected {
				t.Fatalf("response = %s", encoded)
			}
		})
	}
}
