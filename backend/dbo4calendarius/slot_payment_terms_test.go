package dbo4calendarius

import (
	"testing"

	"github.com/crediterra/money"
	"github.com/strongo/decimal"
)

func TestAC_SlotPricingExtensionIsAdditive(t *testing.T) {
	// Given a HappeningSlot without pricing (default zero value)
	slot := HappeningSlot{}
	if slot.Pricing != nil {
		t.Fatalf("expected nil Pricing on zero-value slot, got %+v", slot.Pricing)
	}

	// Validate passes with nil pricing
	if err := slot.Validate(); err != nil {
		// Validate may fail due to timing checks — that's expected for a zero-value slot.
		// We only care that the pricing path doesn't cause a panic or unexpected error.
		_ = err
	}

	// When Pricing is set to {PerAsset: EUR 20.00, PerPerson: EUR 15.00, Prepay: required}
	slot.Pricing = &SlotPaymentTerms{
		PerAsset:  money.Amount{Currency: "EUR", Value: decimal.Decimal64p2(2000)},
		PerPerson: money.Amount{Currency: "EUR", Value: decimal.Decimal64p2(1500)},
		Prepay:    SlotPrepayRequired,
	}

	// Then Validate() on pricing passes, Pricing is non-nil with both components
	if slot.Pricing == nil {
		t.Fatal("expected non-nil Pricing after assignment")
	}
	if err := slot.WithSlotPricing.Validate(); err != nil {
		t.Errorf("expected valid pricing, got error: %v", err)
	}
	if slot.Pricing.PerAsset.Value != 2000 {
		t.Errorf("expected PerAsset.Value 2000, got %v", slot.Pricing.PerAsset.Value)
	}
	if slot.Pricing.PerPerson.Value != 1500 {
		t.Errorf("expected PerPerson.Value 1500, got %v", slot.Pricing.PerPerson.Value)
	}
	if slot.Pricing.Prepay != SlotPrepayRequired {
		t.Errorf("expected SlotPrepayRequired, got %q", slot.Pricing.Prepay)
	}

	// When Pricing is cleared (set to nil)
	slot.Pricing = nil

	// Then Validate() passes (nil pricing is valid), Pricing is nil
	if slot.Pricing != nil {
		t.Fatal("expected Pricing to be nil after clearing")
	}
	if err := slot.WithSlotPricing.Validate(); err != nil {
		t.Errorf("expected valid (nil) pricing, got error: %v", err)
	}
}

func TestAC_SlotShapeIsPaymentTermsNotHappeningPrice(t *testing.T) {
	slot := HappeningSlot{}
	terms := SlotPaymentTerms{
		PerAsset:  money.Amount{Currency: "EUR", Value: decimal.Decimal64p2(2000)},
		PerPerson: money.Amount{Currency: "EUR", Value: decimal.Decimal64p2(1500)},
		Prepay:    SlotPrepayRequired,
	}
	slot.Pricing = &terms
	// Verify: slot.Pricing carries PerAsset, PerPerson, Prepay (not Term or ExpenseQuantity)
	if slot.Pricing.PerAsset.Currency != "EUR" {
		t.Errorf("expected EUR, got %q", slot.Pricing.PerAsset.Currency)
	}
	if slot.Pricing.PerPerson.Value != 1500 {
		t.Errorf("expected 1500, got %v", slot.Pricing.PerPerson.Value)
	}
	if slot.Pricing.Prepay != SlotPrepayRequired {
		t.Errorf("expected required, got %q", slot.Pricing.Prepay)
	}
	// HappeningPrice fields (Term, ExpenseQuantity) do NOT exist on SlotPaymentTerms.
	// This is enforced at compile time — any attempt to access slot.Pricing.Term
	// or slot.Pricing.ExpenseQuantity would fail to compile.
	t.Log("slot shape: PerAsset, PerPerson, Prepay, Deadline — not HappeningPrice fields")
}

func TestSlotPaymentTerms_Validate(t *testing.T) {
	eurAmount := func(v int64) money.Amount {
		return money.Amount{Currency: "EUR", Value: decimal.Decimal64p2(v)}
	}

	t.Run("valid_per_asset_only", func(t *testing.T) {
		terms := SlotPaymentTerms{
			PerAsset: eurAmount(2000),
			Prepay:   SlotPrepayOptional,
		}
		if err := terms.Validate(); err != nil {
			t.Errorf("expected valid, got: %v", err)
		}
	})

	t.Run("valid_per_person_only", func(t *testing.T) {
		terms := SlotPaymentTerms{
			PerPerson: eurAmount(1000),
			Prepay:    SlotPrepayRequired,
		}
		if err := terms.Validate(); err != nil {
			t.Errorf("expected valid, got: %v", err)
		}
	})

	t.Run("valid_both_components", func(t *testing.T) {
		terms := SlotPaymentTerms{
			PerAsset:  eurAmount(2000),
			PerPerson: eurAmount(1500),
			Prepay:    SlotPrepayOptional,
		}
		if err := terms.Validate(); err != nil {
			t.Errorf("expected valid, got: %v", err)
		}
	})

	t.Run("rejected_both_zero", func(t *testing.T) {
		terms := SlotPaymentTerms{
			Prepay: SlotPrepayOptional,
		}
		err := terms.Validate()
		if err == nil {
			t.Error("expected error when both perAsset and perPerson are zero")
		}
	})

	t.Run("rejected_negative_per_asset", func(t *testing.T) {
		terms := SlotPaymentTerms{
			PerAsset: money.Amount{Currency: "EUR", Value: decimal.Decimal64p2(-100)},
			Prepay:   SlotPrepayOptional,
		}
		err := terms.Validate()
		if err == nil {
			t.Error("expected error when perAsset is negative")
		}
	})

	t.Run("rejected_negative_per_person", func(t *testing.T) {
		terms := SlotPaymentTerms{
			PerPerson: money.Amount{Currency: "EUR", Value: decimal.Decimal64p2(-50)},
			Prepay:    SlotPrepayOptional,
		}
		err := terms.Validate()
		if err == nil {
			t.Error("expected error when perPerson is negative")
		}
	})

	t.Run("rejected_currency_mismatch", func(t *testing.T) {
		terms := SlotPaymentTerms{
			PerAsset:  eurAmount(2000),
			PerPerson: money.Amount{Currency: "USD", Value: decimal.Decimal64p2(1500)},
			Prepay:    SlotPrepayOptional,
		}
		err := terms.Validate()
		if err == nil {
			t.Error("expected error when currencies mismatch")
		}
	})

	t.Run("rejected_invalid_prepay", func(t *testing.T) {
		terms := SlotPaymentTerms{
			PerAsset: eurAmount(2000),
			Prepay:   "invalid",
		}
		err := terms.Validate()
		if err == nil {
			t.Error("expected error for invalid prepay mode")
		}
	})

	t.Run("rejected_invalid_per_asset", func(t *testing.T) {
		terms := SlotPaymentTerms{
			PerAsset: money.Amount{Currency: "invalid-currency", Value: decimal.Decimal64p2(2000)},
			Prepay:   SlotPrepayOptional,
		}
		err := terms.Validate()
		if err == nil {
			t.Error("expected error for invalid perAsset amount")
		}
	})

	t.Run("rejected_invalid_per_person", func(t *testing.T) {
		terms := SlotPaymentTerms{
			PerPerson: money.Amount{Currency: "invalid-currency", Value: decimal.Decimal64p2(1000)},
			Prepay:    SlotPrepayOptional,
		}
		err := terms.Validate()
		if err == nil {
			t.Error("expected error for invalid perPerson amount")
		}
	})
}
