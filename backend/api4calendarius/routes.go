package api4calendarius

import (
	"net/http"

	"github.com/sneat-co/sneat-go-core/extension"
)

// RegisterHttpRoutes register calendarius routes
func RegisterHttpRoutes(handle extension.HTTPHandleFunc) {
	handle(http.MethodGet, "/v0/happenings/agenda", httpGetAgenda)
	handle(http.MethodPost, "/v0/happenings/calendar_file", httpCalendarFile)
	handle(http.MethodPost, "/v0/happenings/create_happening", httpPostCreateHappening)
	handle(http.MethodGet, "/v0/happenings/edit_details", httpGetHappeningEdit)
	handle(http.MethodPost, "/v0/happenings/review_edit", httpPreviewHappeningEdit)
	handle(http.MethodPost, "/v0/happenings/save_edit", httpSaveHappeningEdit)
	handle(http.MethodGet, "/v0/happenings/slot_timing", httpGetSlotTiming)
	handle(http.MethodPost, "/v0/happenings/slot_timing", httpSaveSlotTiming)
	handle(http.MethodPost, "/v0/happenings/update_happening_texts", httpUpdateHappeningTexts)
	handle(http.MethodDelete, "/v0/happenings/delete_happening", httpDeleteHappening)
	handle(http.MethodDelete, "/v0/happenings/delete_slot", httpDeleteSlot)
	handle(http.MethodPost, "/v0/happenings/cancel_happening", httpCancelHappening)
	handle(http.MethodPost, "/v0/happenings/revoke_happening_cancellation", httpRevokeHappeningCancellation)
	handle(http.MethodPost, "/v0/happenings/add_participants", httpAddParticipantsToHappening)
	handle(http.MethodPost, "/v0/happenings/remove_participants", httpRemoveParticipantsFromHappening)

	handle(http.MethodPost, "/v0/happenings/add_slot", httpAddSlot)
	handle(http.MethodPost, "/v0/happenings/update_slot", httpUpdateSlot)

	//  temporary changes slot (for example, time changed for a specific date, or first class has been canceled)
	handle(http.MethodPost, "/v0/happenings/adjust_slot", httpAdjustSlot)
	handle(http.MethodPost, "/v0/happenings/cancel_adjustment", httpCancelAdjustment)

	handle(http.MethodPost, "/v0/happenings/set_prices", httpSetHappeningPrices)
	handle(http.MethodPost, "/v0/happenings/delete_prices", httpDeleteHappeningPrices)
	handle(http.MethodPost, "/v0/happenings/financial_occurrences", httpListFinancialOccurrences)
	handle(http.MethodPost, "/v0/happenings/financial_agreements_save", httpSaveFinancialAgreement)
	handle(http.MethodPost, "/v0/happenings/financial_agreements_offer_read", httpReadFinancialAgreementOffer)
	handle(http.MethodPost, "/v0/happenings/financial_agreements_confirm", httpConfirmFinancialAgreement)
	handle(http.MethodPost, "/v0/happenings/financial_agreements_revoke", httpRevokeFinancialAgreement)
	handle(http.MethodPost, "/v0/happenings/financial_agreements_read", httpReadFinancialAgreement)
	handle(http.MethodPost, "/v0/happenings/financial_agreements_list", httpListFinancialAgreements)
	handle(http.MethodPost, "/v0/happenings/financial_enrollments_resolve", httpResolveFinancialEnrollment)
	handle(http.MethodPost, "/v0/happenings/financial_agreement_charges", httpListFinancialAgreementCharges)
	handle(http.MethodPost, "/v0/responsibilities/create", httpCreateScheduledResponsibility)
	handle(http.MethodGet, "/v0/responsibilities/occurrences", httpListResponsibilityOccurrences)
	handle(http.MethodPost, "/v0/responsibilities/complete", httpCompleteResponsibilityOccurrence)
}
