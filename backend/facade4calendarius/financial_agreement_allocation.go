package facade4calendarius

import (
	"fmt"
	"math/big"
	"sort"

	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
)

func allocateFinancialPartyWeights(total int64, weights []calendariusmodels.FinancialPartyWeight) ([]calendariusmodels.FinancialPartyShare, error) {
	if total < 1 || total > calendariusmodels.MaxJavaScriptSafeInteger || len(weights) == 0 {
		return nil, fmt.Errorf("invalid financial allocation")
	}
	totalWeight := new(big.Int)
	for _, weight := range weights {
		if weight.Shares < 1 {
			return nil, fmt.Errorf("invalid financial allocation weight")
		}
		totalWeight.Add(totalWeight, big.NewInt(weight.Shares))
	}
	type row struct {
		index     int
		remainder *big.Int
	}
	result := make([]calendariusmodels.FinancialPartyShare, len(weights))
	remainders := make([]row, len(weights))
	allocated := int64(0)
	for i, weight := range weights {
		quotient, remainder := new(big.Int), new(big.Int)
		quotient.QuoRem(new(big.Int).Mul(big.NewInt(total), big.NewInt(weight.Shares)), totalWeight, remainder)
		amount := quotient.Int64()
		allocated += amount
		result[i] = calendariusmodels.FinancialPartyShare{Party: weight.Party, AmountMinor: amount}
		remainders[i] = row{index: i, remainder: remainder}
	}
	sort.SliceStable(remainders, func(i, j int) bool {
		if c := remainders[i].remainder.Cmp(remainders[j].remainder); c != 0 {
			return c > 0
		}
		return partyAllocationKey(result[remainders[i].index].Party) < partyAllocationKey(result[remainders[j].index].Party)
	})
	for i := int64(0); i < total-allocated; i++ {
		result[remainders[i].index].AmountMinor++
	}
	for _, share := range result {
		if share.AmountMinor < 1 {
			return nil, fmt.Errorf("financial allocation produces a zero share")
		}
	}
	return result, nil
}

func partyAllocationKey(p calendariusmodels.FinancialPartyRef) string {
	return p.Kind + "\x00" + p.SpaceID + "\x00" + p.ContactID
}

func allocateFinancialAttributionWeights(total int64, weights []calendariusmodels.FinancialAttributionWeight) ([]calendariusmodels.FinancialAttribution, error) {
	if len(weights) == 0 {
		return []calendariusmodels.FinancialAttribution{}, nil
	}
	partyWeights := make([]calendariusmodels.FinancialPartyWeight, len(weights))
	for i, weight := range weights {
		partyWeights[i] = calendariusmodels.FinancialPartyWeight{Party: calendariusmodels.FinancialPartyRef{Kind: calendariusmodels.FinancialPartyKindContact, SpaceID: "allocation", ContactID: weight.ID}, Shares: weight.Shares}
	}
	shares, err := allocateFinancialPartyWeights(total, partyWeights)
	if err != nil {
		return nil, err
	}
	result := make([]calendariusmodels.FinancialAttribution, len(shares))
	for i, share := range shares {
		result[i] = calendariusmodels.FinancialAttribution{ID: weights[i].ID, AmountMinor: share.AmountMinor}
	}
	return result, nil
}
