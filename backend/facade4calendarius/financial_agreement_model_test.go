package facade4calendarius

import (
	"testing"
	"time"

	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
)

func TestFinancialAgreementFactConvertsPersistedSnapshotWithoutLosingEvidence(t *testing.T) {
	confirmedAt := time.Date(2026, 9, 6, 12, 0, 0, 0, time.UTC)
	revokedAt := confirmedAt.Add(time.Hour)
	party := dbo4calendarius.FinancialPartyRefDbo{Kind: "space", SpaceID: "family"}
	value := dbo4calendarius.FinancialAgreementDbo{FinancialAgreementSnapshotDbo: dbo4calendarius.FinancialAgreementSnapshotDbo{
		OwnerSpaceID: "school", ReportingSpaceID: "family", EnrollmentID: "enrolment", HappeningID: "lesson", TermsRevision: 1,
		State: "offered", ReportingSpaceSide: "payer", ReportingAmountMinor: 4000,
		Payers:              []dbo4calendarius.FinancialPartyShareDbo{{Party: party, AmountMinor: 4000}},
		Receivers:           []dbo4calendarius.FinancialPartyShareDbo{{Party: dbo4calendarius.FinancialPartyRefDbo{Kind: "space", SpaceID: "school"}, AmountMinor: 4000}},
		ContactAttributions: []dbo4calendarius.FinancialAttributionDbo{{ID: "child", AmountMinor: 4000}}, AssetAttributions: []dbo4calendarius.FinancialAttributionDbo{},
		AcceptedPrice:    dbo4calendarius.AcceptedFinancialPriceDbo{PriceID: "monthly", PriceRevision: 0, AmountMinor: 4000, Currency: "EUR", Quantity: 1, TermUnit: "month", TermLength: 1},
		EffectiveFromISO: "2026-09-01", Confirmations: []dbo4calendarius.FinancialConfirmationDbo{{Party: party, TermsRevision: 1, ActorUserID: "u1", ConfirmedAt: confirmedAt, RevokedAt: &revokedAt}},
	}, Revision: 1}
	fact := financialAgreementFact("agreement", value)
	if fact.OwnerSpaceID != "school" || fact.AcceptedPrice.PriceRevision != 0 || len(fact.ContactAttributions) != 1 || fact.Confirmations[0].RevokedAt != revokedAt.Format(time.RFC3339) {
		t.Fatalf("fact=%+v", fact)
	}
}
