package dbo4calendarius

import (
	"fmt"
	"time"

	"github.com/crediterra/money"
)

// SlotPrepayMode mirrors paymentus.PrepayMode: optional | required.
type SlotPrepayMode string

const (
	SlotPrepayOptional SlotPrepayMode = "optional"
	SlotPrepayRequired SlotPrepayMode = "required"
)

// SlotPaymentTerms carries the booking-terms shape for a HappeningSlot. It
// mirrors paymentus.PaymentTerms field-for-field (import decision: calendarius
// must not import paymentus to stay free of paymentus's dependency graph; field
// names and types are structurally identical so eventius/backend's resolution
// ladder can consume them as a unit).
//
// Vocabulary decision (spec 2026-07-16): slot pricing uses the paymentus
// vocabulary (PerAsset + PerPerson two-part price) rather than the existing
// HappeningPrice{Term, Amount, ExpenseQuantity} type. The two serve different
// purposes:
//   - HappeningPrice / WithHappeningPrices at the happening level captures
//     rental/duration cost-accounting terms (per-hour, per-day with a Term unit
//     and ExpenseQuantity). It is NOT removed or renamed.
//   - SlotPaymentTerms captures booking-commitment terms consumed by
//     eventius/asset-bookings and paymentus (PrepayCommitment). Aligning to
//     paymentus vocabulary keeps the resolution ladder single-typed end-to-end.
//
// Mapping from HappeningPrice to SlotPaymentTerms (when coercing a
// HappeningPrice entry from the happening level into the resolution ladder):
//
//	HappeningPrice.Amount → SlotPaymentTerms.PerAsset (duration price is
//	a per-asset price; PerPerson = 0)
//	Prepay defaults to SlotPrepayOptional
//	HappeningPrice.Term / ExpenseQuantity are advisory metadata; not booking semantics.
type SlotPaymentTerms struct {
	// PerAsset is the fixed per-booking component. May be zero.
	PerAsset money.Amount `json:"perAsset" firestore:"perAsset"`
	// PerPerson is the per-participant component. May be zero.
	PerPerson money.Amount `json:"perPerson" firestore:"perPerson"`
	// Prepay selects optional vs required prepay.
	Prepay SlotPrepayMode `json:"prepay" firestore:"prepay"`
	// Deadline is the optional deadline for prepay.
	Deadline *time.Time `json:"deadline,omitempty" firestore:"deadline,omitempty"`
}

// Validate checks: each amount >= 0, not both zero, same currency, valid Prepay.
func (t SlotPaymentTerms) Validate() error {
	if t.PerAsset.Value < 0 {
		return fmt.Errorf("slot payment terms: perAsset must not be negative: %v", t.PerAsset.Value)
	}
	if t.PerPerson.Value < 0 {
		return fmt.Errorf("slot payment terms: perPerson must not be negative: %v", t.PerPerson.Value)
	}
	if t.PerAsset.Value == 0 && t.PerPerson.Value == 0 {
		return fmt.Errorf("slot payment terms: both perAsset and perPerson are zero")
	}
	if t.PerAsset.Value != 0 {
		if err := t.PerAsset.Validate(); err != nil {
			return fmt.Errorf("slot payment terms: invalid perAsset: %w", err)
		}
	}
	if t.PerPerson.Value != 0 {
		if err := t.PerPerson.Validate(); err != nil {
			return fmt.Errorf("slot payment terms: invalid perPerson: %w", err)
		}
	}
	if t.PerAsset.Value != 0 && t.PerPerson.Value != 0 &&
		t.PerAsset.Currency != t.PerPerson.Currency {
		return fmt.Errorf("slot payment terms: perAsset currency %q != perPerson currency %q",
			t.PerAsset.Currency, t.PerPerson.Currency)
	}
	switch t.Prepay {
	case SlotPrepayOptional, SlotPrepayRequired:
	default:
		return fmt.Errorf("slot payment terms: invalid prepay: %q", t.Prepay)
	}
	return nil
}

// WithSlotPricing is an optional pricing mixin for HappeningSlot. When Pricing
// is non-nil it carries both price components as a unit (overriding both
// PerAsset and PerPerson together — no per-component inheritance mixing).
// Serialised with omitempty so existing slots without pricing are unaffected.
type WithSlotPricing struct {
	Pricing *SlotPaymentTerms `json:"pricing,omitempty" firestore:"pricing,omitempty"`
}

// Validate validates the pricing if set.
func (w WithSlotPricing) Validate() error {
	if w.Pricing != nil {
		return w.Pricing.Validate()
	}
	return nil
}
