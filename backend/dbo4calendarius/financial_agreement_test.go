package dbo4calendarius

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestFinancialAgreement_KeysAndRecords(t *testing.T) {
	t.Run("NewFinancialAgreementKey", func(t *testing.T) {
		k := NewFinancialAgreementKey("space1", "ag1")
		assert.NotNil(t, k)
		assert.Equal(t, "ag1", k.ID)
	})

	t.Run("NewFinancialAgreementRevisionRecord", func(t *testing.T) {
		data := &FinancialAgreementRevisionDbo{Revision: 1}
		r := NewFinancialAgreementRevisionRecord("space1", "ag1", 1, data)
		assert.NotNil(t, r)
		assert.Same(t, data, r.Data())
	})

	t.Run("NewFinancialAgreementOperationRecord", func(t *testing.T) {
		data := &FinancialAgreementOperationDbo{AgreementID: "ag1"}
		r := NewFinancialAgreementOperationRecord("space1", "ag1", "op1", data)
		assert.NotNil(t, r)
		assert.Same(t, data, r.Data())
	})

	t.Run("NewFinancialAgreementGrantKey", func(t *testing.T) {
		k := NewFinancialAgreementGrantKey("reportingSpace", "ownerSpace", "ag1")
		assert.NotNil(t, k)
		assert.Equal(t, "ownerSpace:ag1", k.ID)
	})

	t.Run("NewFinancialAgreementEnrollmentRecord", func(t *testing.T) {
		data := &FinancialAgreementEnrollmentDbo{HappeningID: "h1"}
		r := NewFinancialAgreementEnrollmentRecord("space1", "en1", data)
		assert.NotNil(t, r)
		assert.Same(t, data, r.Data())
	})

	t.Run("NewFinancialEnrollmentOperationRecord", func(t *testing.T) {
		data := &FinancialEnrollmentOperationDbo{EnrollmentID: "en1"}
		r := NewFinancialEnrollmentOperationRecord("space1", "op1", data)
		assert.NotNil(t, r)
		assert.Same(t, data, r.Data())
	})
}
