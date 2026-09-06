package facade4calendarius

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/dal-go/dalgo/dal"
	dalrecord "github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/entityreferences"
	"github.com/sneat-co/sneat-go-core/facade"
)

const (
	financialEnrollmentCommandVersion = 1
	// Identity schema is independent of command encoding so a receipt-version
	// change cannot create a second enrollment for the same domain scope.
	financialEnrollmentIdentitySchemaVersion = 1
	financialEnrollmentIdentityVerified      = "verified"
)

var ErrFinancialEnrollmentConflict = errors.New("financial enrollment conflict")

func (s *FinancialAgreementService) ResolveEnrollment(ctx context.Context, userID string, request calendariusmodels.ResolveFinancialEnrollmentRequest) (result calendariusmodels.ResolveFinancialEnrollmentResponse, err error) {
	if userID == "" {
		return result, facade.ErrUnauthorized
	}
	if err = request.Validate(); err != nil {
		return result, fmt.Errorf("%w: %v", ErrFinancialAgreementInvalidRequest, err)
	}
	request.Scope = request.Scope.Canonical()
	fingerprint, enrollmentID, err := financialEnrollmentFingerprints(request)
	if err != nil {
		return result, err
	}
	userCtx := facade.NewContextWithUserID(facade.WithSneatDB(ctx, s.db), userID)
	happeningRequest := dto4calendarius.HappeningRequest{SpaceRequest: dto4spaceus.SpaceRequest{SpaceID: coretypes.SpaceID(request.OwnerSpaceID)}, HappeningID: request.HappeningID}
	err = dal4calendarius.RunHappeningSpaceWorker(userCtx, happeningRequest, func(txCtx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *dal4calendarius.HappeningWorkerParams) error {
		enrollment := new(dbo4calendarius.FinancialAgreementEnrollmentDbo)
		enrollmentRecord := dbo4calendarius.NewFinancialAgreementEnrollmentRecord(coretypes.SpaceID(request.OwnerSpaceID), enrollmentID, enrollment)
		receipt := new(dbo4calendarius.FinancialEnrollmentOperationDbo)
		receiptRecord := dbo4calendarius.NewFinancialEnrollmentOperationRecord(coretypes.SpaceID(request.OwnerSpaceID), request.OperationID, receipt)
		if getErr := params.GetRecords(txCtx, tx, enrollmentRecord, receiptRecord); getErr != nil {
			return getErr
		}
		if receiptRecord.Exists() {
			if receipt.CommandVersion != financialEnrollmentCommandVersion || receipt.Fingerprint != fingerprint {
				return ErrFinancialEnrollmentConflict
			}
			if !enrollmentRecord.Exists() || receipt.EnrollmentID != enrollmentID {
				return fmt.Errorf("financial enrollment receipt is inconsistent")
			}
			result = financialEnrollmentResponse(receipt.EnrollmentID, enrollment)
			return nil
		}
		if !params.Happening.Record.Exists() {
			return ErrFinancialAgreementNotFound
		}
		if err = s.validateEnrollmentSubjects(txCtx, tx, request); err != nil {
			return err
		}
		if enrollmentRecord.Exists() {
			if !financialEnrollmentMatches(enrollment, request) {
				return ErrFinancialEnrollmentConflict
			}
			result = financialEnrollmentResponse(enrollmentID, enrollment)
		} else {
			now := params.Started.UTC()
			*enrollment = dbo4calendarius.FinancialAgreementEnrollmentDbo{HappeningID: request.HappeningID, ScopeKind: request.Scope.Kind, SubjectRefs: financialEnrollmentSubjectDbos(request.Scope.Subjects), IdentityStatus: financialEnrollmentIdentityVerified, CreatedAt: now, CreatedBy: userID, Selections: []dbo4calendarius.FinancialAgreementEnrollmentSelectionDbo{}}
			if err = tx.Insert(txCtx, dalrecord.NewRecordWithData(enrollmentRecord.Key(), enrollment)); err != nil {
				return err
			}
			result = financialEnrollmentResponse(enrollmentID, enrollment)
		}
		receipt = &dbo4calendarius.FinancialEnrollmentOperationDbo{CommandVersion: financialEnrollmentCommandVersion, Fingerprint: fingerprint, EnrollmentID: enrollmentID, CreatedAt: params.Started.UTC()}
		return tx.Insert(txCtx, dbo4calendarius.NewFinancialEnrollmentOperationRecord(coretypes.SpaceID(request.OwnerSpaceID), request.OperationID, receipt))
	})
	return result, err
}

func (s *FinancialAgreementService) validateEnrollmentSubjects(ctx context.Context, reader dal.ReadSession, request calendariusmodels.ResolveFinancialEnrollmentRequest) error {
	groups := map[string][]string{calendariusmodels.FinancialEnrollmentSubjectContactus: {}, calendariusmodels.FinancialEnrollmentSubjectAssetus: {}}
	for _, subject := range request.Scope.Subjects {
		groups[subject.ExtensionID] = append(groups[subject.ExtensionID], subject.EntityID)
	}
	for extensionID, ids := range groups {
		if len(ids) == 0 {
			continue
		}
		validator := s.ContactReferences
		if extensionID == calendariusmodels.FinancialEnrollmentSubjectAssetus {
			validator = s.AssetReferences
		}
		if validator == nil {
			return fmt.Errorf("%s reference validator is unavailable", extensionID)
		}
		if err := validator.ValidateExisting(ctx, reader, entityreferences.ValidationRequest{SpaceID: coretypes.SpaceID(request.OwnerSpaceID), IDs: ids}); err != nil {
			return err
		}
	}
	return nil
}

func financialEnrollmentFingerprints(request calendariusmodels.ResolveFinancialEnrollmentRequest) (fingerprint, enrollmentID string, err error) {
	canonical := struct {
		Version      int                                        `json:"version"`
		OwnerSpaceID string                                     `json:"ownerSpaceID"`
		HappeningID  string                                     `json:"happeningID"`
		Scope        calendariusmodels.FinancialEnrollmentScope `json:"scope"`
	}{financialEnrollmentIdentitySchemaVersion, request.OwnerSpaceID, request.HappeningID, request.Scope.Canonical()}
	scopeJSON, err := json.Marshal(canonical)
	if err != nil {
		return "", "", err
	}
	scopeHash := sha256.Sum256(scopeJSON)
	enrollmentID = "enrollment-" + hex.EncodeToString(scopeHash[:16])
	commandJSON, err := json.Marshal(struct {
		Version int                                                 `json:"version"`
		Request calendariusmodels.ResolveFinancialEnrollmentRequest `json:"request"`
	}{financialEnrollmentCommandVersion, request})
	if err != nil {
		return "", "", err
	}
	commandHash := sha256.Sum256(commandJSON)
	return hex.EncodeToString(commandHash[:]), enrollmentID, nil
}

func financialEnrollmentMatches(value *dbo4calendarius.FinancialAgreementEnrollmentDbo, request calendariusmodels.ResolveFinancialEnrollmentRequest) bool {
	if value.HappeningID != request.HappeningID || value.ScopeKind != request.Scope.Kind || value.IdentityStatus != financialEnrollmentIdentityVerified || len(value.SubjectRefs) != len(request.Scope.Subjects) {
		return false
	}
	for i, subject := range request.Scope.Subjects {
		if value.SubjectRefs[i].ExtensionID != subject.ExtensionID || value.SubjectRefs[i].EntityID != subject.EntityID {
			return false
		}
	}
	return true
}

func financialEnrollmentSubjectDbos(values []calendariusmodels.FinancialEnrollmentSubjectRef) []dbo4calendarius.FinancialEnrollmentSubjectRefDbo {
	result := make([]dbo4calendarius.FinancialEnrollmentSubjectRefDbo, len(values))
	for i, value := range values {
		result[i] = dbo4calendarius.FinancialEnrollmentSubjectRefDbo{ExtensionID: value.ExtensionID, EntityID: value.EntityID}
	}
	return result
}

func financialEnrollmentResponse(id string, value *dbo4calendarius.FinancialAgreementEnrollmentDbo) calendariusmodels.ResolveFinancialEnrollmentResponse {
	subjects := make([]calendariusmodels.FinancialEnrollmentSubjectRef, len(value.SubjectRefs))
	for i, subject := range value.SubjectRefs {
		subjects[i] = calendariusmodels.FinancialEnrollmentSubjectRef{ExtensionID: subject.ExtensionID, EntityID: subject.EntityID}
	}
	return calendariusmodels.ResolveFinancialEnrollmentResponse{EnrollmentID: id, Scope: calendariusmodels.FinancialEnrollmentScope{Kind: value.ScopeKind, Subjects: subjects}, IdentityStatus: value.IdentityStatus, CreatedAt: value.CreatedAt.UTC().Format(time.RFC3339)}
}
