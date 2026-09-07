package facade4calendarius

import (
	"context"
	"fmt"
	"reflect"

	"github.com/dal-go/dalgo/dal"
	dalrecord "github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/entityreferences"
	"github.com/sneat-co/sneat-go-core/facade"
)

const MaxFinancialAgreementHistory = 100

type FinancialAgreementReadRequest struct {
	OwnerSpaceID   string `json:"ownerSpaceID"`
	AgreementID    string `json:"agreementID"`
	HistoryLimit   int    `json:"historyLimit"`
	BeforeRevision int64  `json:"beforeRevision,omitempty"`
}

func (r FinancialAgreementReadRequest) Validate() error {
	if err := (entityreferences.ValidationRequest{SpaceID: coretypes.SpaceID(r.OwnerSpaceID), IDs: []string{r.AgreementID}}).Validate(); err != nil {
		return err
	}
	if r.HistoryLimit < 1 || r.HistoryLimit > MaxFinancialAgreementHistory || r.BeforeRevision < 0 || r.BeforeRevision > calendariusmodels.MaxJavaScriptSafeInteger {
		return fmt.Errorf("invalid financial agreement read request")
	}
	return nil
}

type FinancialAgreementRevisionView struct {
	Revision    int64                                     `json:"revision"`
	Before      *calendariusmodels.FinancialAgreementFact `json:"before,omitempty"`
	After       *calendariusmodels.FinancialAgreementFact `json:"after,omitempty"`
	ActorUserID string                                    `json:"actorUserID"`
	At          string                                    `json:"at"`
	Reason      string                                    `json:"reason,omitempty"`
	OperationID string                                    `json:"operationID"`
}
type FinancialAgreementReadResponse struct {
	Agreement          calendariusmodels.FinancialAgreementFact `json:"agreement"`
	Revisions          []FinancialAgreementRevisionView         `json:"revisions"`
	HistoryComplete    bool                                     `json:"historyComplete"`
	NextBeforeRevision int64                                    `json:"nextBeforeRevision,omitempty"`
}

func (s *FinancialAgreementService) Read(ctx context.Context, userID string, request FinancialAgreementReadRequest) (result FinancialAgreementReadResponse, err error) {
	if userID == "" {
		return result, facade.ErrUnauthorized
	}
	if err = request.Validate(); err != nil {
		return result, err
	}
	userCtx := facade.NewContextWithUserID(facade.WithSneatDB(ctx, s.db), userID)
	err = dal4calendarius.RunCalendariusSpaceWorker(userCtx, dto4spaceus.SpaceRequest{SpaceID: coretypes.SpaceID(request.OwnerSpaceID)}, func(txCtx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *dal4calendarius.CalendariusSpaceWorkerParams) error {
		current := &dbo4calendarius.FinancialAgreementDbo{}
		currentRecord := dalrecord.NewRecordWithData(dbo4calendarius.NewFinancialAgreementKey(coretypes.SpaceID(request.OwnerSpaceID), request.AgreementID), current)
		if err := params.GetRecords(txCtx, tx, currentRecord); err != nil {
			return err
		}
		if !currentRecord.Exists() {
			return ErrFinancialAgreementNotFound
		}
		result.Agreement = financialAgreementFact(request.AgreementID, *current)
		if err := result.Agreement.Validate(); err != nil {
			return fmt.Errorf("invalid persisted financial agreement: %w", err)
		}
		parent := dbo4calendarius.NewFinancialAgreementKey(coretypes.SpaceID(request.OwnerSpaceID), request.AgreementID)
		collection := dal.NewCollectionRef(dbo4calendarius.FinancialAgreementRevisionsCollection, "", parent)
		queryBuilder := dal.From(collection).NewQuery().OrderBy(dal.Descending(dal.Field("revision"))).Limit(request.HistoryLimit + 1)
		if request.BeforeRevision > 0 {
			queryBuilder = queryBuilder.WhereField("revision", dal.LessThen, request.BeforeRevision)
		}
		query := queryBuilder.SelectIntoRecord(func() dalrecord.Record {
			return dalrecord.NewRecordWithIncompleteKey(dbo4calendarius.FinancialAgreementRevisionsCollection, reflect.String, new(dbo4calendarius.FinancialAgreementRevisionDbo))
		})
		records, queryErr := dal.ExecuteQueryAndReadAllToRecords(txCtx, query, tx)
		if queryErr != nil {
			return queryErr
		}
		result.HistoryComplete = len(records) <= request.HistoryLimit
		if len(records) > request.HistoryLimit {
			records = records[:request.HistoryLimit]
			result.NextBeforeRevision = records[len(records)-1].Data().(*dbo4calendarius.FinancialAgreementRevisionDbo).Revision
		}
		result.Revisions = make([]FinancialAgreementRevisionView, len(records))
		for i, record := range records {
			revision := record.Data().(*dbo4calendarius.FinancialAgreementRevisionDbo)
			result.Revisions[i] = financialAgreementRevisionView(request, revision)
			if result.Revisions[i].Before != nil {
				if err := result.Revisions[i].Before.Validate(); err != nil {
					return fmt.Errorf("invalid financial agreement history before snapshot: %w", err)
				}
			}
			if result.Revisions[i].After != nil {
				if err := result.Revisions[i].After.Validate(); err != nil {
					return fmt.Errorf("invalid financial agreement history after snapshot: %w", err)
				}
			}
		}
		return nil
	})
	return result, err
}

func financialAgreementRevisionView(request FinancialAgreementReadRequest, revision *dbo4calendarius.FinancialAgreementRevisionDbo) FinancialAgreementRevisionView {
	result := FinancialAgreementRevisionView{Revision: revision.Revision, ActorUserID: revision.ActorUserID, At: revision.At.UTC().Format("2006-01-02T15:04:05Z07:00"), Reason: revision.Reason, OperationID: revision.OperationID}
	if revision.Before != nil {
		value := dbo4calendarius.FinancialAgreementDbo{FinancialAgreementSnapshotDbo: *revision.Before, Revision: revision.Revision - 1}
		fact := financialAgreementFact(request.AgreementID, value)
		result.Before = &fact
	}
	if revision.After != nil {
		value := dbo4calendarius.FinancialAgreementDbo{FinancialAgreementSnapshotDbo: *revision.After, Revision: revision.Revision}
		fact := financialAgreementFact(request.AgreementID, value)
		result.After = &fact
	}
	return result
}
