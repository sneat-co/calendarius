package facade4calendarius

import (
	"errors"
	"testing"

	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
)

func TestFinancialAgreementChargeDirection(t *testing.T) {
	space := dbo4calendarius.FinancialPartyRefDbo{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: "space1"}
	contact := dbo4calendarius.FinancialPartyRefDbo{Kind: calendariusmodels.FinancialPartyKindContact, SpaceID: "space1", ContactID: "vendor"}
	tests := []struct {
		name              string
		confirmations     []dbo4calendarius.FinancialConfirmationDbo
		payers, receivers []dbo4calendarius.FinancialPartyShareDbo
		want              string
		wantErr           error
	}{
		{"expense", nil, []dbo4calendarius.FinancialPartyShareDbo{{Party: space, AmountMinor: 4000}}, []dbo4calendarius.FinancialPartyShareDbo{{Party: contact, AmountMinor: 4000}}, financialChargeDirectionExpense, nil},
		{"income", nil, []dbo4calendarius.FinancialPartyShareDbo{{Party: contact, AmountMinor: 4000}}, []dbo4calendarius.FinancialPartyShareDbo{{Party: space, AmountMinor: 4000}}, financialChargeDirectionIncome, nil},
		{"pure transfer", nil, []dbo4calendarius.FinancialPartyShareDbo{{Party: space, AmountMinor: 4000}}, []dbo4calendarius.FinancialPartyShareDbo{{Party: space, AmountMinor: 4000}}, financialChargeDirectionTransfer, nil},
		{"mixed", nil, []dbo4calendarius.FinancialPartyShareDbo{{Party: space, AmountMinor: 2000}, {Party: contact, AmountMinor: 2000}}, []dbo4calendarius.FinancialPartyShareDbo{{Party: space, AmountMinor: 1000}, {Party: contact, AmountMinor: 3000}}, "", errAmbiguousFinancialAgreementSides},
		{"contact confirmed as reporting space", []dbo4calendarius.FinancialConfirmationDbo{{Party: contact, ReportingSpaceID: "space1"}}, []dbo4calendarius.FinancialPartyShareDbo{{Party: contact, AmountMinor: 4000}}, []dbo4calendarius.FinancialPartyShareDbo{{Party: space, AmountMinor: 4000}}, financialChargeDirectionTransfer, nil},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := financialAgreementChargeDirection(dbo4calendarius.FinancialAgreementSnapshotDbo{
				OwnerSpaceID:     "owner",
				ReportingSpaceID: "space1",
				Confirmations:    test.confirmations,
				Payers:           test.payers,
				Receivers:        test.receivers,
			})
			if got != test.want || !errors.Is(err, test.wantErr) {
				t.Fatalf("got=(%q,%v)", got, err)
			}
		})
	}
}

func TestFinancialAgreementTemporalBasis(t *testing.T) {
	tests := []struct {
		unit   string
		length int64
		want   string
		ok     bool
	}{{"single", 1, financialChargeBasisOccurrenceService, true}, {"month", 1, financialChargeBasisContractPeriod, true}, {"month", 3, financialChargeBasisNormalizedService, true}, {"week", 1, financialChargeBasisNormalizedService, true}, {"quarter", 1, financialChargeBasisNormalizedService, true}, {"year", 1, financialChargeBasisNormalizedService, true}, {"single", 2, "", false}, {"day", 1, "", false}}
	for _, test := range tests {
		got, ok := financialAgreementTemporalBasis(dbo4calendarius.AcceptedFinancialPriceDbo{TermUnit: test.unit, TermLength: test.length})
		if got != test.want || ok != test.ok {
			t.Fatalf("%s/%d got=(%q,%v)", test.unit, test.length, got, ok)
		}
	}
}
