package facade4calendarius

import (
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	"testing"
)

func TestAllocateFinancialPartyWeightsConservesWithStableRemainder(t *testing.T) {
	weights := []calendariusmodels.FinancialPartyWeight{{Party: calendariusmodels.FinancialPartyRef{Kind: "space", SpaceID: "b"}, Shares: 1}, {Party: calendariusmodels.FinancialPartyRef{Kind: "space", SpaceID: "a"}, Shares: 1}}
	got, err := allocateFinancialPartyWeights(101, weights)
	if err != nil {
		t.Fatal(err)
	}
	if got[0].AmountMinor != 50 || got[1].AmountMinor != 51 {
		t.Fatalf("allocation=%+v", got)
	}
	if _, err = allocateFinancialPartyWeights(1, weights); err == nil {
		t.Fatal("zero share accepted")
	}

	t.Run("different_remainders", func(t *testing.T) {
		weightsDiff := []calendariusmodels.FinancialPartyWeight{
			{Party: calendariusmodels.FinancialPartyRef{Kind: "space", SpaceID: "a"}, Shares: 1},
			{Party: calendariusmodels.FinancialPartyRef{Kind: "space", SpaceID: "b"}, Shares: 2},
		}
		gotDiff, err := allocateFinancialPartyWeights(100, weightsDiff)
		if err != nil {
			t.Fatal(err)
		}
		if gotDiff[0].AmountMinor != 33 || gotDiff[1].AmountMinor != 67 {
			t.Fatalf("allocation=%+v", gotDiff)
		}
	})

	t.Run("invalid_total_and_weights", func(t *testing.T) {
		if _, err := allocateFinancialPartyWeights(0, weights); err == nil {
			t.Fatal("expected error for total=0")
		}
		if _, err := allocateFinancialPartyWeights(100, nil); err == nil {
			t.Fatal("expected error for empty weights")
		}
		badWeight := []calendariusmodels.FinancialPartyWeight{
			{Party: calendariusmodels.FinancialPartyRef{Kind: "space", SpaceID: "a"}, Shares: 0},
		}
		if _, err := allocateFinancialPartyWeights(100, badWeight); err == nil {
			t.Fatal("expected error for 0 shares")
		}
	})

	t.Run("allocate_financial_attribution_weights", func(t *testing.T) {
		if attr, err := allocateFinancialAttributionWeights(100, nil); err != nil || len(attr) != 0 {
			t.Fatalf("expected empty attributions, got %+v, %v", attr, err)
		}
		attrWeights := []calendariusmodels.FinancialAttributionWeight{
			{ID: "c1", Shares: 1},
			{ID: "c2", Shares: 2},
		}
		attrs, err := allocateFinancialAttributionWeights(100, attrWeights)
		if err != nil {
			t.Fatal(err)
		}
		if len(attrs) != 2 || attrs[0].AmountMinor != 33 || attrs[1].AmountMinor != 67 {
			t.Fatalf("attrs=%+v", attrs)
		}
		if _, err := allocateFinancialAttributionWeights(0, attrWeights); err == nil {
			t.Fatal("expected error for total=0 in allocateFinancialAttributionWeights")
		}
	})
}
