package facade4calendarius

import (
	"errors"

	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
)

const (
	financialChargeDirectionExpense  = "expense"
	financialChargeDirectionIncome   = "income"
	financialChargeDirectionTransfer = "transfer"

	financialChargeBasisOccurrenceService = "occurrence_service_cost"
	financialChargeBasisContractPeriod    = "contract_period_cost"
	financialChargeBasisNormalizedService = "normalized_service_cost"
)

var errAmbiguousFinancialAgreementSides = errors.New("reporting Space appears on mixed financial sides")

func financialAgreementChargeDirection(value dbo4calendarius.FinancialAgreementSnapshotDbo) (string, error) {
	payerShare, payerCount := reportingSpacePartyShare(value, value.Payers)
	receiverShare, receiverCount := reportingSpacePartyShare(value, value.Receivers)
	switch {
	case payerCount == 1 && receiverCount == 0:
		return financialChargeDirectionExpense, nil
	case payerCount == 0 && receiverCount == 1:
		return financialChargeDirectionIncome, nil
	case payerCount == 1 && receiverCount == 1 && len(value.Payers) == 1 && len(value.Receivers) == 1 && payerShare == receiverShare:
		return financialChargeDirectionTransfer, nil
	default:
		return "", errAmbiguousFinancialAgreementSides
	}
}

// reportingSpacePartyShare sums the shares on one side that belong to
// snapshot.ReportingSpaceID: a Space-kind party matches by its own SpaceID;
// a Contact-kind party matches when an unrevoked-or-just-revoked confirmation
// recorded ReportingSpaceID for it (its own SpaceID is storage addressing
// only, never the reporting Space).
func reportingSpacePartyShare(snapshot dbo4calendarius.FinancialAgreementSnapshotDbo, values []dbo4calendarius.FinancialPartyShareDbo) (amount int64, count int) {
	for _, value := range values {
		switch value.Party.Kind {
		case calendariusmodels.FinancialPartyKindSpace:
			if value.Party.SpaceID == snapshot.ReportingSpaceID {
				amount += value.AmountMinor
				count++
			}
		case calendariusmodels.FinancialPartyKindContact:
			if snapshot.ReportingSpaceID != "" && financialAgreementConfirmedReportingSpace(snapshot.Confirmations, value.Party) == snapshot.ReportingSpaceID {
				amount += value.AmountMinor
				count++
			}
		}
	}
	return amount, count
}

func financialAgreementTemporalBasis(price dbo4calendarius.AcceptedFinancialPriceDbo) (string, bool) {
	switch price.TermUnit {
	case "single":
		if price.TermLength == 1 {
			return financialChargeBasisOccurrenceService, true
		}
	case "month":
		if price.TermLength == 1 {
			return financialChargeBasisContractPeriod, true
		}
		if price.TermLength > 1 {
			return financialChargeBasisNormalizedService, true
		}
	case "week", "quarter", "year":
		if price.TermLength > 0 {
			return financialChargeBasisNormalizedService, true
		}
	}
	return "", false
}
