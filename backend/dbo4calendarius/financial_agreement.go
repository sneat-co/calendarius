package dbo4calendarius

import (
	"strconv"
	"time"

	"github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/const4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-go-core/coretypes"
)

const (
	FinancialAgreementsCollection           = "financialAgreements"
	FinancialAgreementRevisionsCollection   = "revisions"
	FinancialAgreementOperationsCollection  = "operations"
	FinancialAgreementGrantsCollection      = "financialAgreementGrants"
	FinancialAgreementEnrollmentsCollection = "financialAgreementEnrollments"
	FinancialEnrollmentOperationsCollection = "financialEnrollmentOperations"
)

type FinancialAgreementEnrollmentSelectionDbo struct {
	AgreementID      string `json:"agreementID" firestore:"agreementID"`
	EffectiveFromISO string `json:"effectiveFromISO" firestore:"effectiveFromISO"`
	EffectiveToISO   string `json:"effectiveToISO,omitempty" firestore:"effectiveToISO,omitempty"`
}
type FinancialAgreementEnrollmentDbo struct {
	HappeningID    string                                     `json:"happeningID" firestore:"happeningID"`
	ScopeKind      string                                     `json:"scopeKind,omitempty" firestore:"scopeKind,omitempty"`
	SubjectRefs    []FinancialEnrollmentSubjectRefDbo         `json:"subjectRefs,omitempty" firestore:"subjectRefs,omitempty"`
	IdentityStatus string                                     `json:"identityStatus,omitempty" firestore:"identityStatus,omitempty"`
	CreatedAt      time.Time                                  `json:"createdAt,omitempty" firestore:"createdAt,omitempty"`
	CreatedBy      string                                     `json:"createdBy,omitempty" firestore:"createdBy,omitempty"`
	Selections     []FinancialAgreementEnrollmentSelectionDbo `json:"selections" firestore:"selections"`
}

type FinancialEnrollmentSubjectRefDbo struct {
	ExtensionID string `json:"extensionID" firestore:"extensionID"`
	EntityID    string `json:"entityID" firestore:"entityID"`
}

type FinancialEnrollmentOperationDbo struct {
	CommandVersion int       `json:"commandVersion" firestore:"commandVersion"`
	Fingerprint    string    `json:"fingerprint" firestore:"fingerprint"`
	EnrollmentID   string    `json:"enrollmentID" firestore:"enrollmentID"`
	CreatedAt      time.Time `json:"createdAt" firestore:"createdAt"`
}

type FinancialPartyRefDbo struct {
	Kind      string `json:"kind" firestore:"kind"`
	SpaceID   string `json:"spaceID" firestore:"spaceID"`
	ContactID string `json:"contactID,omitempty" firestore:"contactID,omitempty"`
}

type FinancialPartyShareDbo struct {
	Party       FinancialPartyRefDbo `json:"party" firestore:"party"`
	AmountMinor int64                `json:"amountMinor" firestore:"amountMinor"`
}

type FinancialAttributionDbo struct {
	ID          string `json:"id" firestore:"id"`
	AmountMinor int64  `json:"amountMinor" firestore:"amountMinor"`
}

type AcceptedFinancialPriceDbo struct {
	PriceID       string `json:"priceID" firestore:"priceID"`
	PriceRevision int64  `json:"priceRevision" firestore:"priceRevision"`
	AmountMinor   int64  `json:"amountMinor" firestore:"amountMinor"`
	Currency      string `json:"currency" firestore:"currency"`
	Quantity      int64  `json:"quantity" firestore:"quantity"`
	TermUnit      string `json:"termUnit" firestore:"termUnit"`
	TermLength    int64  `json:"termLength" firestore:"termLength"`
}

type FinancialConfirmationDbo struct {
	Party FinancialPartyRefDbo `json:"party" firestore:"party"`
	// ReportingSpaceID is the Space the confirming user acted from. For a
	// Space-kind party this always equals Party.SpaceID. For a Contact-kind
	// party (Party.SpaceID is the CONTACT's owning Space, storage addressing
	// only) this is the confirming user's own Space, chosen at confirm time --
	// the only place that binding is recorded.
	ReportingSpaceID string     `json:"reportingSpaceID" firestore:"reportingSpaceID"`
	TermsRevision    int64      `json:"termsRevision" firestore:"termsRevision"`
	ActorUserID      string     `json:"actorUserID" firestore:"actorUserID"`
	ConfirmedAt      time.Time  `json:"confirmedAt" firestore:"confirmedAt"`
	RevokedAt        *time.Time `json:"revokedAt,omitempty" firestore:"revokedAt,omitempty"`
}

type FinancialAgreementSnapshotDbo struct {
	OwnerSpaceID         string                     `json:"ownerSpaceID" firestore:"ownerSpaceID"`
	ReportingSpaceID     string                     `json:"reportingSpaceID" firestore:"reportingSpaceID"`
	EnrollmentID         string                     `json:"enrollmentID" firestore:"enrollmentID"`
	HappeningID          string                     `json:"happeningID" firestore:"happeningID"`
	TermsRevision        int64                      `json:"termsRevision" firestore:"termsRevision"`
	State                string                     `json:"state" firestore:"state"`
	ReportingSpaceSide   string                     `json:"reportingSpaceSide" firestore:"reportingSpaceSide"`
	ReportingAmountMinor int64                      `json:"reportingAmountMinor" firestore:"reportingAmountMinor"`
	Payers               []FinancialPartyShareDbo   `json:"payers" firestore:"payers"`
	Receivers            []FinancialPartyShareDbo   `json:"receivers" firestore:"receivers"`
	ContactAttributions  []FinancialAttributionDbo  `json:"contactAttributions" firestore:"contactAttributions"`
	AssetAttributions    []FinancialAttributionDbo  `json:"assetAttributions" firestore:"assetAttributions"`
	AcceptedPrice        AcceptedFinancialPriceDbo  `json:"acceptedPrice" firestore:"acceptedPrice"`
	EffectiveFromISO     string                     `json:"effectiveFromISO" firestore:"effectiveFromISO"`
	EffectiveToISO       string                     `json:"effectiveToISO,omitempty" firestore:"effectiveToISO,omitempty"`
	ExternallyRecorded   bool                       `json:"externallyRecorded,omitempty" firestore:"externallyRecorded,omitempty"`
	Confirmations        []FinancialConfirmationDbo `json:"confirmations" firestore:"confirmations"`
}

type FinancialAgreementDbo struct {
	FinancialAgreementSnapshotDbo
	Revision  int64     `json:"revision" firestore:"revision"`
	CreatedAt time.Time `json:"createdAt" firestore:"createdAt"`
	CreatedBy string    `json:"createdBy" firestore:"createdBy"`
	UpdatedAt time.Time `json:"updatedAt" firestore:"updatedAt"`
	UpdatedBy string    `json:"updatedBy" firestore:"updatedBy"`
}

type FinancialAgreementRevisionDbo struct {
	Revision    int64                          `json:"revision" firestore:"revision"`
	Before      *FinancialAgreementSnapshotDbo `json:"before,omitempty" firestore:"before,omitempty"`
	After       *FinancialAgreementSnapshotDbo `json:"after,omitempty" firestore:"after,omitempty"`
	ActorUserID string                         `json:"actorUserID" firestore:"actorUserID"`
	At          time.Time                      `json:"at" firestore:"at"`
	Reason      string                         `json:"reason,omitempty" firestore:"reason,omitempty"`
	OperationID string                         `json:"operationID" firestore:"operationID"`
}

type FinancialAgreementOperationDbo struct {
	CommandVersion int       `json:"commandVersion" firestore:"commandVersion"`
	Fingerprint    string    `json:"fingerprint" firestore:"fingerprint"`
	AgreementID    string    `json:"agreementID" firestore:"agreementID"`
	Revision       int64     `json:"revision" firestore:"revision"`
	UpdatedAt      time.Time `json:"updatedAt" firestore:"updatedAt"`
}

// FinancialAgreementGrantDbo is deliberately reference-only. The reporting
// Space receives no copied prices, schedule, contacts, enrollment or assets.
type FinancialAgreementGrantDbo struct {
	OwnerSpaceID     string `json:"ownerSpaceID" firestore:"ownerSpaceID"`
	AgreementID      string `json:"agreementID" firestore:"agreementID"`
	ReportingSpaceID string `json:"reportingSpaceID" firestore:"reportingSpaceID"`
	TermsRevision    int64  `json:"termsRevision" firestore:"termsRevision"`
	// Party is the exact party ref (Space or Contact) this grant stands for,
	// so the reporting Space's charge view can be resolved even when it was
	// granted through a Contact party whose own SpaceID (storage addressing
	// only) is the owner's Space, not this reporting Space.
	Party     FinancialPartyRefDbo `json:"party" firestore:"party"`
	GrantedAt time.Time            `json:"grantedAt" firestore:"grantedAt"`
	GrantedBy string               `json:"grantedBy" firestore:"grantedBy"`
	RevokedAt *time.Time           `json:"revokedAt,omitempty" firestore:"revokedAt,omitempty"`
}

func NewFinancialAgreementKey(spaceID coretypes.SpaceID, agreementID string) *record.Key {
	return dbo4spaceus.NewSpaceModuleItemKey(spaceID, const4calendarius.ExtensionID, FinancialAgreementsCollection, agreementID)
}

func NewFinancialAgreementRevisionRecord(spaceID coretypes.SpaceID, agreementID string, revision int64, data *FinancialAgreementRevisionDbo) record.Record {
	key := record.NewKeyWithParentAndID(NewFinancialAgreementKey(spaceID, agreementID), FinancialAgreementRevisionsCollection, strconv.FormatInt(revision, 10))
	return record.NewRecordWithData(key, data)
}

func NewFinancialAgreementOperationRecord(spaceID coretypes.SpaceID, agreementID, operationID string, data *FinancialAgreementOperationDbo) record.Record {
	key := record.NewKeyWithParentAndID(NewFinancialAgreementKey(spaceID, agreementID), FinancialAgreementOperationsCollection, operationID)
	return record.NewRecordWithData(key, data)
}

func NewFinancialAgreementGrantKey(reportingSpaceID coretypes.SpaceID, ownerSpaceID, agreementID string) *record.Key {
	grantID := ownerSpaceID + ":" + agreementID
	return dbo4spaceus.NewSpaceModuleItemKey(reportingSpaceID, const4calendarius.ExtensionID, FinancialAgreementGrantsCollection, grantID)
}

func NewFinancialAgreementEnrollmentRecord(spaceID coretypes.SpaceID, enrollmentID string, data *FinancialAgreementEnrollmentDbo) record.Record {
	return record.NewRecordWithData(dbo4spaceus.NewSpaceModuleItemKey(spaceID, const4calendarius.ExtensionID, FinancialAgreementEnrollmentsCollection, enrollmentID), data)
}

func NewFinancialEnrollmentOperationRecord(spaceID coretypes.SpaceID, operationID string, data *FinancialEnrollmentOperationDbo) record.Record {
	return record.NewRecordWithData(dbo4spaceus.NewSpaceModuleItemKey(spaceID, const4calendarius.ExtensionID, FinancialEnrollmentOperationsCollection, operationID), data)
}
