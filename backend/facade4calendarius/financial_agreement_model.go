package facade4calendarius

import (
	"time"

	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
)

func financialAgreementFact(id string, value dbo4calendarius.FinancialAgreementDbo) calendariusmodels.FinancialAgreementFact {
	return calendariusmodels.FinancialAgreementFact{
		OwnerSpaceID: value.OwnerSpaceID, ReportingSpaceID: value.ReportingSpaceID, AgreementID: id,
		EnrollmentID: value.EnrollmentID, HappeningID: value.HappeningID, Revision: value.Revision,
		TermsRevision: value.TermsRevision, State: value.State, ReportingSpaceSide: value.ReportingSpaceSide,
		ReportingAmountMinor: value.ReportingAmountMinor, Payers: financialPartyShares(value.Payers),
		Receivers: financialPartyShares(value.Receivers), ContactAttributions: financialAttributions(value.ContactAttributions),
		AssetAttributions: financialAttributions(value.AssetAttributions), AcceptedPrice: calendariusmodels.AcceptedPriceTerms{
			PriceID: value.AcceptedPrice.PriceID, PriceRevision: value.AcceptedPrice.PriceRevision,
			AmountMinor: value.AcceptedPrice.AmountMinor, Currency: value.AcceptedPrice.Currency,
			Quantity: value.AcceptedPrice.Quantity, Term: calendariusmodels.FinancialCommitmentTerm{Unit: value.AcceptedPrice.TermUnit, Length: value.AcceptedPrice.TermLength},
		}, EffectiveFromISO: value.EffectiveFromISO, EffectiveToISO: value.EffectiveToISO,
		ExternallyRecorded: value.ExternallyRecorded, Confirmations: financialConfirmations(value.Confirmations),
	}
}

func financialPartyShares(values []dbo4calendarius.FinancialPartyShareDbo) []calendariusmodels.FinancialPartyShare {
	result := make([]calendariusmodels.FinancialPartyShare, len(values))
	for i, value := range values {
		result[i] = calendariusmodels.FinancialPartyShare{Party: financialPartyRef(value.Party), AmountMinor: value.AmountMinor}
	}
	return result
}

func financialPartyRef(value dbo4calendarius.FinancialPartyRefDbo) calendariusmodels.FinancialPartyRef {
	return calendariusmodels.FinancialPartyRef{Kind: value.Kind, SpaceID: value.SpaceID, ContactID: value.ContactID}
}

func financialAttributions(values []dbo4calendarius.FinancialAttributionDbo) []calendariusmodels.FinancialAttribution {
	result := make([]calendariusmodels.FinancialAttribution, len(values))
	for i, value := range values {
		result[i] = calendariusmodels.FinancialAttribution{ID: value.ID, AmountMinor: value.AmountMinor}
	}
	return result
}

func financialConfirmations(values []dbo4calendarius.FinancialConfirmationDbo) []calendariusmodels.FinancialConfirmation {
	result := make([]calendariusmodels.FinancialConfirmation, len(values))
	for i, value := range values {
		result[i] = calendariusmodels.FinancialConfirmation{Party: financialPartyRef(value.Party), TermsRevision: value.TermsRevision, ActorUserID: value.ActorUserID, ConfirmedAt: value.ConfirmedAt.UTC().Format(time.RFC3339)}
		if value.RevokedAt != nil {
			result[i].RevokedAt = value.RevokedAt.UTC().Format(time.RFC3339)
		}
	}
	return result
}
