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
}
