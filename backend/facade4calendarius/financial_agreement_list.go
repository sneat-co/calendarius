package facade4calendarius

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"sort"

	"github.com/dal-go/dalgo/dal"
	"github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/const4calendarius"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-core-modules/spaceus/dto4spaceus"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/facade"
)

const maxTargetedFinancialAgreements = 512

var ErrFinancialAgreementListCursor = errors.New("invalid financial agreement list cursor")

type financialAgreementListCursor struct {
	OwnerSpaceID string `json:"ownerSpaceID"`
	HappeningID  string `json:"happeningID"`
	Offset       int    `json:"offset"`
	Digest       string `json:"digest"`
}

func (s *FinancialAgreementService) List(ctx context.Context, userID string, request calendariusmodels.FinancialAgreementListRequest) (result calendariusmodels.FinancialAgreementResult, err error) {
	result.Agreements = []calendariusmodels.FinancialAgreementFact{}
	if userID == "" {
		return result, facade.ErrUnauthorized
	}
	if err = request.Validate(); err != nil {
		return result, err
	}
	userCtx := facade.NewContextWithUserID(facade.WithSneatDB(ctx, s.db), userID)
	err = dal4calendarius.RunCalendariusSpaceWorker(userCtx, dto4spaceus.SpaceRequest{SpaceID: coretypes.SpaceID(request.OwnerSpaceID)}, func(txCtx facade.ContextWithUser, tx dal.ReadwriteTransaction, params *dal4calendarius.CalendariusSpaceWorkerParams) error {
		// The runner checks membership only before the transaction: check it again here.
		if err := params.GetRecords(txCtx, tx); err != nil {
			return err
		}
		parent := dbo4spaceus.NewSpaceModuleKey(coretypes.SpaceID(request.OwnerSpaceID), const4calendarius.ExtensionID)
		collection := dal.NewCollectionRef(dbo4calendarius.FinancialAgreementsCollection, "", parent)
		query := dal.From(collection).NewQuery().WhereField("happeningID", dal.Equal, request.HappeningID).Limit(maxTargetedFinancialAgreements + 1).SelectIntoRecord(func() record.Record {
			return record.NewRecordWithIncompleteKey(dbo4calendarius.FinancialAgreementsCollection, reflect.String, new(dbo4calendarius.FinancialAgreementDbo))
		})
		records, queryErr := dal.ExecuteQueryAndReadAllToRecords(txCtx, query, tx)
		if queryErr != nil {
			return fmt.Errorf("list financial agreements: %w", queryErr)
		}
		if len(records) > maxTargetedFinancialAgreements {
			result.SnapshotConsistent = false
			result.IncompleteReason = "query_limit"
			return result.Validate()
		}
		all := make([]calendariusmodels.FinancialAgreementFact, 0, len(records))
		for _, item := range records {
			id, ok := item.Key().ID.(string)
			if !ok || id == "" {
				return errors.New("financial agreement has invalid ID")
			}
			fact := financialAgreementFact(id, *item.Data().(*dbo4calendarius.FinancialAgreementDbo))
			if fact.OwnerSpaceID != request.OwnerSpaceID || fact.HappeningID != request.HappeningID {
				return errors.New("financial agreement escaped targeted query scope")
			}
			if err := fact.Validate(); err != nil {
				return fmt.Errorf("invalid persisted financial agreement %s: %w", id, err)
			}
			all = append(all, fact)
		}
		sort.Slice(all, func(i, j int) bool { return all[i].AgreementID < all[j].AgreementID })
		payload, _ := json.Marshal(all)
		sum := sha256.Sum256(payload)
		digest := hex.EncodeToString(sum[:])
		offset, cursorErr := decodeFinancialAgreementListCursor(request, digest)
		if cursorErr != nil {
			return cursorErr
		}
		if offset > len(all) {
			return ErrFinancialAgreementListCursor
		}
		end := min(offset+request.PageSize, len(all))
		result.Agreements = append(result.Agreements, all[offset:end]...)
		result.SnapshotConsistent = true
		if end < len(all) {
			result.HasMore = true
			result.NextCursor = encodeFinancialAgreementListCursor(request, end, digest)
			result.SnapshotConsistent = false
			result.IncompleteReason = "source_collection_mutable_between_pages"
		}
		return result.Validate()
	})
	return result, err
}

func encodeFinancialAgreementListCursor(request calendariusmodels.FinancialAgreementListRequest, offset int, digest string) string {
	payload, _ := json.Marshal(financialAgreementListCursor{OwnerSpaceID: request.OwnerSpaceID, HappeningID: request.HappeningID, Offset: offset, Digest: digest})
	return base64.RawURLEncoding.EncodeToString(payload)
}

func decodeFinancialAgreementListCursor(request calendariusmodels.FinancialAgreementListRequest, digest string) (int, error) {
	if request.Cursor == "" {
		return 0, nil
	}
	payload, err := base64.RawURLEncoding.DecodeString(request.Cursor)
	if err != nil {
		return 0, ErrFinancialAgreementListCursor
	}
	var cursor financialAgreementListCursor
	if json.Unmarshal(payload, &cursor) != nil || cursor.OwnerSpaceID != request.OwnerSpaceID || cursor.HappeningID != request.HappeningID || cursor.Digest != digest || cursor.Offset < 1 {
		return 0, ErrFinancialAgreementListCursor
	}
	return cursor.Offset, nil
}
