package facade4calendarius

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/dal-go/dalgo/dal"
	dalrecord "github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/const4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
)

type confirmEdgeMockTx struct {
	dal.ReadwriteTransaction
	failGet       func(key *dalrecord.Key) error
	mockGetRecord func(record dalrecord.Record) (bool, error)
	failGetMulti  func(records []dalrecord.Record) error
	failSet       func(record dalrecord.Record) error
	failInsert    func(record dalrecord.Record) error
}

func (tx confirmEdgeMockTx) Get(ctx context.Context, record dalrecord.Record) error {
	if tx.mockGetRecord != nil {
		if handled, err := tx.mockGetRecord(record); handled {
			return err
		}
	}
	if tx.failGet != nil {
		if err := tx.failGet(record.Key()); err != nil {
			return err
		}
	}
	return tx.ReadwriteTransaction.Get(ctx, record)
}

func (tx confirmEdgeMockTx) GetMulti(ctx context.Context, records []dalrecord.Record) error {
	if tx.failGetMulti != nil {
		if err := tx.failGetMulti(records); err != nil {
			return err
		}
	}
	return tx.ReadwriteTransaction.GetMulti(ctx, records)
}

func (tx confirmEdgeMockTx) Set(ctx context.Context, record dalrecord.Record) error {
	if tx.failSet != nil {
		if err := tx.failSet(record); err != nil {
			return err
		}
	}
	return tx.ReadwriteTransaction.Set(ctx, record)
}

func (tx confirmEdgeMockTx) Insert(ctx context.Context, record dalrecord.Record, opts ...dal.InsertOption) error {
	if tx.failInsert != nil {
		if err := tx.failInsert(record); err != nil {
			return err
		}
	}
	return tx.ReadwriteTransaction.Insert(ctx, record, opts...)
}

type confirmEdgeMockDB struct {
	dal.DB
	txWrapper func(tx dal.ReadwriteTransaction) dal.ReadwriteTransaction
}

func (m confirmEdgeMockDB) RunReadwriteTransaction(ctx context.Context, f dal.RWTxWorker, options ...dal.TransactionOption) error {
	return m.DB.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		wrapped := tx
		if m.txWrapper != nil {
			wrapped = m.txWrapper(tx)
		}
		return f(ctx, wrapped)
	}, options...)
}

func newFinancialAgreementRecord(spaceID coretypes.SpaceID, agreementID string, dbo *dbo4calendarius.FinancialAgreementDbo) dalrecord.Record {
	return dalrecord.NewRecordWithData(dbo4calendarius.NewFinancialAgreementKey(spaceID, agreementID), dbo)
}

type mockContactUserResolver struct {
	resolveFunc func(ctx context.Context, reader dal.ReadSession, spaceID coretypes.SpaceID, contactID string) (string, error)
}

func (m mockContactUserResolver) ResolveContactUserID(ctx context.Context, reader dal.ReadSession, spaceID coretypes.SpaceID, contactID string) (string, error) {
	if m.resolveFunc != nil {
		return m.resolveFunc(ctx, reader, spaceID, contactID)
	}
	return "", nil
}

func TestConfigureFinancialAgreementContactUserResolver(t *testing.T) {
	orig := defaultFinancialAgreementContactUserResolver
	defer ConfigureFinancialAgreementContactUserResolver(orig)

	ConfigureFinancialAgreementContactUserResolver(mockContactUserResolver{})
	if defaultFinancialAgreementContactUserResolver == nil {
		t.Fatal("expected resolver to be set")
	}
}

func TestFinancialAgreementOfferReadRequest_Validate(t *testing.T) {
	// 1. Invalid OwnerSpaceID
	req := FinancialAgreementOfferReadRequest{
		OwnerSpaceID: "",
		PartySpaceID: string(bilateralPartySpaceID),
		AgreementID:  bilateralAgreementID,
	}
	if err := req.Validate(); err == nil {
		t.Fatal("expected error for empty OwnerSpaceID")
	}

	// 2. Invalid PartySpaceID
	req = FinancialAgreementOfferReadRequest{
		OwnerSpaceID: string(bilateralOwnerSpaceID),
		PartySpaceID: "",
		AgreementID:  bilateralAgreementID,
	}
	if err := req.Validate(); err == nil {
		t.Fatal("expected error for empty PartySpaceID")
	}

	// 3. Invalid AgreementID
	req = FinancialAgreementOfferReadRequest{
		OwnerSpaceID: string(bilateralOwnerSpaceID),
		PartySpaceID: string(bilateralPartySpaceID),
		AgreementID:  "",
	}
	if err := req.Validate(); err == nil {
		t.Fatal("expected error for empty AgreementID")
	}
}

func TestFinancialAgreementService_Confirm_Revoke_Validation(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	service := newTestFinancialAgreementService(db)

	// Confirm empty user
	if _, err := service.Confirm(ctx, "", calendariusmodels.ConfirmFinancialAgreementRequest{}); !errors.Is(err, facade.ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized, got: %v", err)
	}

	// Confirm invalid request
	if _, err := service.Confirm(ctx, "u1", calendariusmodels.ConfirmFinancialAgreementRequest{}); err == nil {
		t.Fatal("expected validation error on Confirm")
	}

	// Revoke empty user
	if _, err := service.Revoke(ctx, "", calendariusmodels.RevokeFinancialAgreementGrantRequest{}); !errors.Is(err, facade.ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized, got: %v", err)
	}

	// Revoke invalid request
	if _, err := service.Revoke(ctx, "u1", calendariusmodels.RevokeFinancialAgreementGrantRequest{}); err == nil {
		t.Fatal("expected validation error on Revoke")
	}
}

func TestFinancialAgreementService_ReadOffer_EdgeCases(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	request := seedBilateralOffer(t, ctx, db)
	service := newTestFinancialAgreementService(db)

	validReq := FinancialAgreementOfferReadRequest{
		OwnerSpaceID: request.OwnerSpaceID,
		PartySpaceID: string(bilateralPartySpaceID),
		AgreementID:  request.AgreementID,
	}

	// 1. Empty userID
	if _, err := service.ReadOffer(ctx, "", validReq); !errors.Is(err, facade.ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized, got: %v", err)
	}

	// 2. Invalid request
	if _, err := service.ReadOffer(ctx, bilateralPartyUserID, FinancialAgreementOfferReadRequest{}); err == nil {
		t.Fatal("expected validation error")
	}

	// 3. Agreement tx.Get fails
	outage := errors.New("outage")
	mockDB := confirmEdgeMockDB{
		DB: db,
		txWrapper: func(tx dal.ReadwriteTransaction) dal.ReadwriteTransaction {
			return confirmEdgeMockTx{
				ReadwriteTransaction: tx,
				failGet: func(key *dalrecord.Key) error {
					if key.Collection() == dbo4calendarius.FinancialAgreementsCollection {
						return outage
					}
					return nil
				},
			}
		},
	}
	mockService := newTestFinancialAgreementService(mockDB)
	if _, err := mockService.ReadOffer(ctx, bilateralPartyUserID, validReq); !errors.Is(err, outage) {
		t.Fatalf("expected outage, got: %v", err)
	}

	// 4. Agreement state is neither Offered nor Confirmed (e.g. Ended)
	endedReq := validReq
	endedReq.AgreementID = "agreement-ended"
	endedAgreement := newFinancialAgreementRecord(coretypes.SpaceID(request.OwnerSpaceID), "agreement-ended", &dbo4calendarius.FinancialAgreementDbo{
		FinancialAgreementSnapshotDbo: dbo4calendarius.FinancialAgreementSnapshotDbo{
			OwnerSpaceID: request.OwnerSpaceID,
			State:        calendariusmodels.FinancialAgreementStateEnded,
			HappeningID:  pricesTestHappeningID,
			Payers:       []dbo4calendarius.FinancialPartyShareDbo{{Party: dbo4calendarius.FinancialPartyRefDbo{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: string(bilateralOwnerSpaceID)}, AmountMinor: 1}},
			Receivers:    []dbo4calendarius.FinancialPartyShareDbo{{Party: dbo4calendarius.FinancialPartyRefDbo{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: string(bilateralPartySpaceID)}, AmountMinor: 1}},
		},
	})
	if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, endedAgreement)
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := service.ReadOffer(ctx, bilateralPartyUserID, endedReq); !errors.Is(err, ErrFinancialAgreementNotFound) {
		t.Fatalf("expected ErrFinancialAgreementNotFound for ended state, got: %v", err)
	}

	// 5. Caller resolver returns error
	resolverErr := errors.New("resolver error")
	serviceWithFailingResolver := &FinancialAgreementService{
		db: db,
		ContactUserResolver: mockContactUserResolver{
			resolveFunc: func(ctx context.Context, reader dal.ReadSession, spaceID coretypes.SpaceID, contactID string) (string, error) {
				return "", resolverErr
			},
		},
	}
	// Agreement where party is a Contact
	contactAgreement := newFinancialAgreementRecord(coretypes.SpaceID(request.OwnerSpaceID), "agreement-contact", &dbo4calendarius.FinancialAgreementDbo{
		FinancialAgreementSnapshotDbo: dbo4calendarius.FinancialAgreementSnapshotDbo{
			OwnerSpaceID: request.OwnerSpaceID,
			State:        calendariusmodels.FinancialAgreementStateOffered,
			HappeningID:  pricesTestHappeningID,
			Payers:       []dbo4calendarius.FinancialPartyShareDbo{{Party: dbo4calendarius.FinancialPartyRefDbo{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: string(bilateralOwnerSpaceID)}, AmountMinor: 1}},
			Receivers:    []dbo4calendarius.FinancialPartyShareDbo{{Party: dbo4calendarius.FinancialPartyRefDbo{Kind: calendariusmodels.FinancialPartyKindContact, SpaceID: string(bilateralPartySpaceID), ContactID: "c1"}, AmountMinor: 1}},
		},
	})
	if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, contactAgreement)
	}); err != nil {
		t.Fatal(err)
	}
	contactOfferReq := FinancialAgreementOfferReadRequest{
		OwnerSpaceID: request.OwnerSpaceID,
		PartySpaceID: string(bilateralPartySpaceID),
		AgreementID:  "agreement-contact",
	}
	if _, err := serviceWithFailingResolver.ReadOffer(ctx, bilateralPartyUserID, contactOfferReq); !errors.Is(err, resolverErr) {
		t.Fatalf("expected resolverErr, got: %v", err)
	}

	// 6. ContactUserResolver is nil with contact party -> unauthorized
	serviceNilResolver := &FinancialAgreementService{db: db}
	if _, err := serviceNilResolver.ReadOffer(ctx, bilateralPartyUserID, contactOfferReq); !errors.Is(err, facade.ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized when ContactUserResolver is nil, got: %v", err)
	}

	// 7. Happening tx.Get fails
	mockDBHappeningFail := confirmEdgeMockDB{
		DB: db,
		txWrapper: func(tx dal.ReadwriteTransaction) dal.ReadwriteTransaction {
			return confirmEdgeMockTx{
				ReadwriteTransaction: tx,
				failGet: func(key *dalrecord.Key) error {
					if key.Collection() == const4calendarius.HappeningsCollection {
						return outage
					}
					return nil
				},
			}
		},
	}
	serviceHappeningFail := newTestFinancialAgreementService(mockDBHappeningFail)
	if _, err := serviceHappeningFail.ReadOffer(ctx, bilateralPartyUserID, validReq); !errors.Is(err, outage) {
		t.Fatalf("expected outage on happening Get, got: %v", err)
	}

	// 8. Happening doesn't exist
	mockDBNoHappening := confirmEdgeMockDB{
		DB: db,
		txWrapper: func(tx dal.ReadwriteTransaction) dal.ReadwriteTransaction {
			return confirmEdgeMockTx{
				ReadwriteTransaction: tx,
				mockGetRecord: func(record dalrecord.Record) (bool, error) {
					if record.Key().Collection() == const4calendarius.HappeningsCollection {
						record.SetError(dalrecord.ErrRecordNotFound)
						return true, nil
					}
					return false, nil
				},
			}
		},
	}
	serviceNoHappening := newTestFinancialAgreementService(mockDBNoHappening)
	if _, err := serviceNoHappening.ReadOffer(ctx, bilateralPartyUserID, validReq); !errors.Is(err, ErrFinancialAgreementNotFound) {
		t.Fatalf("expected ErrFinancialAgreementNotFound when happening !Exists, got: %v", err)
	}

	// 9. fact.Validate() fails: invalid persisted agreement
	corruptReq := validReq
	corruptReq.AgreementID = "agreement-corrupt"
	corruptAgreement := newFinancialAgreementRecord(coretypes.SpaceID(request.OwnerSpaceID), "agreement-corrupt", &dbo4calendarius.FinancialAgreementDbo{
		FinancialAgreementSnapshotDbo: dbo4calendarius.FinancialAgreementSnapshotDbo{
			OwnerSpaceID: request.OwnerSpaceID,
			State:        calendariusmodels.FinancialAgreementStateOffered,
			HappeningID:  pricesTestHappeningID,
			Payers:       nil, // missing payers -> invalid
			Receivers:    []dbo4calendarius.FinancialPartyShareDbo{{Party: dbo4calendarius.FinancialPartyRefDbo{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: string(bilateralPartySpaceID)}, AmountMinor: 1}},
		},
	})
	if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, corruptAgreement)
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := service.ReadOffer(ctx, bilateralPartyUserID, corruptReq); err == nil || !strings.Contains(err.Error(), "invalid persisted financial agreement") {
		t.Fatalf("expected invalid persisted financial agreement error, got: %v", err)
	}
}

func TestFinancialAgreementService_MutateConfirmation_PartyKindAndConflicts(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	request := seedBilateralOffer(t, ctx, db)
	service := newTestFinancialAgreementService(db)

	baseReq := confirmRequest(request, bilateralPartySpaceID, "op-test-party", 1)

	// 1. Space party: SpaceID != ReportingSpaceID
	badPartySpaceReq := baseReq
	badPartySpaceReq.Party.SpaceID = "other-space"
	badPartySpaceReq.ReportingSpaceID = string(bilateralPartySpaceID)
	otherSpaceAgreement := newFinancialAgreementRecord(coretypes.SpaceID(request.OwnerSpaceID), "agreement-party-mismatch", &dbo4calendarius.FinancialAgreementDbo{
		Revision: 1,
		FinancialAgreementSnapshotDbo: dbo4calendarius.FinancialAgreementSnapshotDbo{
			OwnerSpaceID:     request.OwnerSpaceID,
			ReportingSpaceID: string(bilateralPartySpaceID),
			State:            calendariusmodels.FinancialAgreementStateOffered,
			HappeningID:      pricesTestHappeningID,
			TermsRevision:    1,
			Payers:           []dbo4calendarius.FinancialPartyShareDbo{{Party: dbo4calendarius.FinancialPartyRefDbo{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: string(bilateralOwnerSpaceID)}, AmountMinor: 1}},
			Receivers:        []dbo4calendarius.FinancialPartyShareDbo{{Party: dbo4calendarius.FinancialPartyRefDbo{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: "other-space"}, AmountMinor: 1}},
		},
	})
	if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, otherSpaceAgreement)
	}); err != nil {
		t.Fatal(err)
	}
	badPartySpaceReq.AgreementID = "agreement-party-mismatch"
	if _, err := service.Confirm(ctx, bilateralPartyUserID, badPartySpaceReq); !errors.Is(err, ErrFinancialAgreementPartyConflict) {
		t.Fatalf("expected ErrFinancialAgreementPartyConflict for SpaceID != ReportingSpaceID, got: %v", err)
	}

	// 2. Space party: OwnerSpaceID != ReportingSpaceID && agreement.ReportingSpaceID != ReportingSpaceID
	mismatchReportingAgreement := newFinancialAgreementRecord(coretypes.SpaceID(request.OwnerSpaceID), "agreement-reporting-mismatch", &dbo4calendarius.FinancialAgreementDbo{
		Revision: 1,
		FinancialAgreementSnapshotDbo: dbo4calendarius.FinancialAgreementSnapshotDbo{
			OwnerSpaceID:     request.OwnerSpaceID,
			ReportingSpaceID: "third-space", // mismatch!
			State:            calendariusmodels.FinancialAgreementStateOffered,
			HappeningID:      pricesTestHappeningID,
			TermsRevision:    1,
			Payers:           []dbo4calendarius.FinancialPartyShareDbo{{Party: dbo4calendarius.FinancialPartyRefDbo{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: string(bilateralOwnerSpaceID)}, AmountMinor: 1}},
			Receivers:        []dbo4calendarius.FinancialPartyShareDbo{{Party: dbo4calendarius.FinancialPartyRefDbo{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: string(bilateralPartySpaceID)}, AmountMinor: 1}},
		},
	})
	if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, mismatchReportingAgreement)
	}); err != nil {
		t.Fatal(err)
	}
	mismatchReportingReq := baseReq
	mismatchReportingReq.AgreementID = "agreement-reporting-mismatch"
	if _, err := service.Confirm(ctx, bilateralPartyUserID, mismatchReportingReq); !errors.Is(err, ErrFinancialAgreementPartyConflict) {
		t.Fatalf("expected ErrFinancialAgreementPartyConflict for ReportingSpaceID mismatch, got: %v", err)
	}

	// 3. Contact party:
	contactAgreementDbo := newFinancialAgreementRecord(coretypes.SpaceID(request.OwnerSpaceID), "agreement-contact-party", &dbo4calendarius.FinancialAgreementDbo{
		Revision: 1,
		FinancialAgreementSnapshotDbo: dbo4calendarius.FinancialAgreementSnapshotDbo{
			OwnerSpaceID:     request.OwnerSpaceID,
			ReportingSpaceID: string(bilateralPartySpaceID),
			State:            calendariusmodels.FinancialAgreementStateOffered,
			HappeningID:      pricesTestHappeningID,
			TermsRevision:    1,
			Payers:           []dbo4calendarius.FinancialPartyShareDbo{{Party: dbo4calendarius.FinancialPartyRefDbo{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: string(bilateralOwnerSpaceID)}, AmountMinor: 1}},
			Receivers:        []dbo4calendarius.FinancialPartyShareDbo{{Party: dbo4calendarius.FinancialPartyRefDbo{Kind: calendariusmodels.FinancialPartyKindContact, SpaceID: string(bilateralPartySpaceID), ContactID: "contact-1"}, AmountMinor: 1}},
		},
	})
	if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, contactAgreementDbo)
	}); err != nil {
		t.Fatal(err)
	}
	contactPartyReq := baseReq
	contactPartyReq.AgreementID = "agreement-contact-party"
	contactPartyReq.Party = calendariusmodels.FinancialPartyRef{Kind: calendariusmodels.FinancialPartyKindContact, SpaceID: string(bilateralPartySpaceID), ContactID: "contact-1"}

	// 3a. ContactUserResolver is nil
	if _, err := service.Confirm(ctx, bilateralPartyUserID, contactPartyReq); !errors.Is(err, errFinancialAgreementContactResolverUnavailable) {
		t.Fatalf("expected errFinancialAgreementContactResolverUnavailable, got: %v", err)
	}

	// 3b. ContactUserResolver returns error
	resolverErr := errors.New("resolver error")
	serviceWithFailingResolver := &FinancialAgreementService{
		db: db,
		ContactUserResolver: mockContactUserResolver{
			resolveFunc: func(ctx context.Context, reader dal.ReadSession, spaceID coretypes.SpaceID, contactID string) (string, error) {
				return "", resolverErr
			},
		},
	}
	if _, err := serviceWithFailingResolver.Confirm(ctx, bilateralPartyUserID, contactPartyReq); !errors.Is(err, resolverErr) {
		t.Fatalf("expected resolverErr, got: %v", err)
	}

	// 3c. ContactUserResolver returns empty or mismatched userID
	serviceWithMismatchUserResolver := &FinancialAgreementService{
		db: db,
		ContactUserResolver: mockContactUserResolver{
			resolveFunc: func(ctx context.Context, reader dal.ReadSession, spaceID coretypes.SpaceID, contactID string) (string, error) {
				return "other-user", nil
			},
		},
	}
	if _, err := serviceWithMismatchUserResolver.Confirm(ctx, bilateralPartyUserID, contactPartyReq); !errors.Is(err, ErrFinancialAgreementPartyConflict) {
		t.Fatalf("expected ErrFinancialAgreementPartyConflict for user mismatch, got: %v", err)
	}

	// 4. Unknown Party Kind (default branch)
	alienPartyAgreement := newFinancialAgreementRecord(coretypes.SpaceID(request.OwnerSpaceID), "agreement-alien-party", &dbo4calendarius.FinancialAgreementDbo{
		Revision: 1,
		FinancialAgreementSnapshotDbo: dbo4calendarius.FinancialAgreementSnapshotDbo{
			OwnerSpaceID:     request.OwnerSpaceID,
			ReportingSpaceID: string(bilateralPartySpaceID),
			State:            calendariusmodels.FinancialAgreementStateOffered,
			HappeningID:      pricesTestHappeningID,
			TermsRevision:    1,
			Payers:           []dbo4calendarius.FinancialPartyShareDbo{{Party: dbo4calendarius.FinancialPartyRefDbo{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: string(bilateralOwnerSpaceID)}, AmountMinor: 1}},
			Receivers:        []dbo4calendarius.FinancialPartyShareDbo{{Party: dbo4calendarius.FinancialPartyRefDbo{Kind: "alien", SpaceID: string(bilateralPartySpaceID), ContactID: "x"}, AmountMinor: 1}},
		},
	})
	if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, alienPartyAgreement)
	}); err != nil {
		t.Fatal(err)
	}
	alienReq := baseReq
	alienReq.AgreementID = "agreement-alien-party"
	alienReq.Party = calendariusmodels.FinancialPartyRef{Kind: "alien", SpaceID: string(bilateralPartySpaceID), ContactID: "x"}
	if _, err := service.mutateConfirmation(ctx, bilateralPartyUserID, alienReq, false); !errors.Is(err, ErrFinancialAgreementPartyConflict) {
		t.Fatalf("expected ErrFinancialAgreementPartyConflict for alien kind, got: %v", err)
	}

	// 5. !revoke && agreement.State != StateOffered
	endedAgreement := newFinancialAgreementRecord(coretypes.SpaceID(request.OwnerSpaceID), "agreement-ended-confirm", &dbo4calendarius.FinancialAgreementDbo{
		Revision: 1,
		FinancialAgreementSnapshotDbo: dbo4calendarius.FinancialAgreementSnapshotDbo{
			OwnerSpaceID:     request.OwnerSpaceID,
			ReportingSpaceID: string(bilateralPartySpaceID),
			State:            calendariusmodels.FinancialAgreementStateEnded,
			HappeningID:      pricesTestHappeningID,
			TermsRevision:    1,
			Payers:           []dbo4calendarius.FinancialPartyShareDbo{{Party: dbo4calendarius.FinancialPartyRefDbo{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: string(bilateralOwnerSpaceID)}, AmountMinor: 1}},
			Receivers:        []dbo4calendarius.FinancialPartyShareDbo{{Party: dbo4calendarius.FinancialPartyRefDbo{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: string(bilateralPartySpaceID)}, AmountMinor: 1}},
		},
	})
	if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, endedAgreement)
	}); err != nil {
		t.Fatal(err)
	}
	endedReq := baseReq
	endedReq.AgreementID = "agreement-ended-confirm"
	if _, err := service.Confirm(ctx, bilateralPartyUserID, endedReq); !errors.Is(err, ErrFinancialAgreementConflict) {
		t.Fatalf("expected ErrFinancialAgreementConflict on Confirm when state != Offered, got: %v", err)
	}

	// 6. revoke && agreement.State != StateConfirmed && State != StateOffered
	revokeEndedReq := calendariusmodels.RevokeFinancialAgreementGrantRequest{
		ReportingSpaceID: string(bilateralPartySpaceID),
		OwnerSpaceID:     request.OwnerSpaceID,
		AgreementID:      "agreement-ended-confirm",
		ExpectedRevision: 1,
		TermsRevision:    1,
		OperationID:      "op-revoke-ended",
		Party:            baseReq.Party,
	}
	if _, err := service.Revoke(ctx, bilateralPartyUserID, revokeEndedReq); !errors.Is(err, ErrFinancialAgreementConflict) {
		t.Fatalf("expected ErrFinancialAgreementConflict on Revoke when state == Ended, got: %v", err)
	}

	// 7. OwnerSpaceID mismatch on agreementRecord -> line 194
	ownerMismatchReq := baseReq
	ownerMismatchReq.AgreementID = "agreement-owner-mismatch"
	ownerMismatchAgreement := newFinancialAgreementRecord(coretypes.SpaceID(request.OwnerSpaceID), "agreement-owner-mismatch", &dbo4calendarius.FinancialAgreementDbo{
		Revision: 1,
		FinancialAgreementSnapshotDbo: dbo4calendarius.FinancialAgreementSnapshotDbo{
			OwnerSpaceID:     "different-owner", // mismatch with request.OwnerSpaceID
			ReportingSpaceID: string(bilateralPartySpaceID),
			State:            calendariusmodels.FinancialAgreementStateOffered,
			HappeningID:      pricesTestHappeningID,
			TermsRevision:    1,
			Payers:           []dbo4calendarius.FinancialPartyShareDbo{{Party: dbo4calendarius.FinancialPartyRefDbo{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: string(bilateralOwnerSpaceID)}, AmountMinor: 1}},
			Receivers:        []dbo4calendarius.FinancialPartyShareDbo{{Party: dbo4calendarius.FinancialPartyRefDbo{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: string(bilateralPartySpaceID)}, AmountMinor: 1}},
		},
	})
	if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, ownerMismatchAgreement)
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Confirm(ctx, bilateralPartyUserID, ownerMismatchReq); !errors.Is(err, ErrFinancialAgreementNotFound) {
		t.Fatalf("expected ErrFinancialAgreementNotFound on OwnerSpaceID mismatch, got: %v", err)
	}

	// 8. nextFact.Validate() failure when TermsRevision > nextRevision -> line 276
	invalidFactAgreement := newFinancialAgreementRecord(coretypes.SpaceID(request.OwnerSpaceID), "agreement-invalid-fact", &dbo4calendarius.FinancialAgreementDbo{
		Revision: 1,
		FinancialAgreementSnapshotDbo: dbo4calendarius.FinancialAgreementSnapshotDbo{
			OwnerSpaceID:     request.OwnerSpaceID,
			ReportingSpaceID: string(bilateralPartySpaceID),
			State:            calendariusmodels.FinancialAgreementStateOffered,
			HappeningID:      pricesTestHappeningID,
			TermsRevision:    999, // invalid when nextRevision is 2!
			Payers:           []dbo4calendarius.FinancialPartyShareDbo{{Party: dbo4calendarius.FinancialPartyRefDbo{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: string(bilateralOwnerSpaceID)}, AmountMinor: 1}},
			Receivers:        []dbo4calendarius.FinancialPartyShareDbo{{Party: dbo4calendarius.FinancialPartyRefDbo{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: string(bilateralPartySpaceID)}, AmountMinor: 1}},
		},
	})
	if err := db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Set(ctx, invalidFactAgreement)
	}); err != nil {
		t.Fatal(err)
	}
	invalidFactReq := baseReq
	invalidFactReq.AgreementID = "agreement-invalid-fact"
	invalidFactReq.TermsRevision = 999
	invalidFactReq.ExpectedRevision = 1
	if _, err := service.mutateConfirmation(ctx, bilateralPartyUserID, invalidFactReq, false); err == nil || !strings.Contains(err.Error(), "resolved confirmation is invalid") {
		t.Fatalf("expected resolved confirmation is invalid error, got: %v", err)
	}
}

func TestFinancialAgreementService_ReConfirm_AfterRevoke(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	request := seedBilateralOffer(t, ctx, db)
	service := newTestFinancialAgreementService(db)

	// Party confirms
	partyConfirmResp, err := service.Confirm(ctx, bilateralPartyUserID, confirmRequest(request, bilateralPartySpaceID, "op-c1", 1))
	if err != nil {
		t.Fatal(err)
	}

	// Party revokes
	revokeReq := calendariusmodels.RevokeFinancialAgreementGrantRequest{
		ReportingSpaceID: string(bilateralPartySpaceID),
		OwnerSpaceID:     request.OwnerSpaceID,
		AgreementID:      request.AgreementID,
		ExpectedRevision: partyConfirmResp.Revision,
		TermsRevision:    1,
		OperationID:      "op-r1",
		Party:            calendariusmodels.FinancialPartyRef{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: string(bilateralPartySpaceID)},
	}
	revokeResp, err := service.Revoke(ctx, bilateralPartyUserID, revokeReq)
	if err != nil {
		t.Fatal(err)
	}

	// Party re-confirms! (covers confirmationIndex >= 0 branch in line 265)
	reConfirmReq := confirmRequest(request, bilateralPartySpaceID, "op-c2", revokeResp.Revision)
	reConfirmResp, err := service.Confirm(ctx, bilateralPartyUserID, reConfirmReq)
	if err != nil {
		t.Fatalf("re-confirm failed: %v", err)
	}
	if reConfirmResp.State != calendariusmodels.FinancialAgreementStateOffered {
		t.Fatalf("expected offered state, got: %v", reConfirmResp.State)
	}
}

func TestFinancialAgreementService_MutateConfirmation_StorageErrors(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	request := seedBilateralOffer(t, ctx, db)
	outage := errors.New("outage")

	baseReq := confirmRequest(request, bilateralPartySpaceID, "op-storage-test", 1)

	// 1. tx.GetMulti fails
	mockDBGetMultiFail := confirmEdgeMockDB{
		DB: db,
		txWrapper: func(tx dal.ReadwriteTransaction) dal.ReadwriteTransaction {
			return confirmEdgeMockTx{
				ReadwriteTransaction: tx,
				failGetMulti: func(records []dalrecord.Record) error {
					if len(records) > 0 && records[0].Key().Collection() == dbo4calendarius.FinancialAgreementsCollection {
						return outage
					}
					return nil
				},
			}
		},
	}
	serviceGetMultiFail := newTestFinancialAgreementService(mockDBGetMultiFail)
	if _, err := serviceGetMultiFail.Confirm(ctx, bilateralPartyUserID, baseReq); !errors.Is(err, outage) {
		t.Fatalf("expected outage from GetMulti, got: %v", err)
	}

	// 2. loadFinancialAgreementGrantRecords: tx.GetMulti fails on grant records
	// Party confirms first
	service := newTestFinancialAgreementService(db)
	partyResp, err := service.Confirm(ctx, bilateralPartyUserID, confirmRequest(request, bilateralPartySpaceID, "op-party-ready", 1))
	if err != nil {
		t.Fatal(err)
	}
	// Now Owner confirming will reach StateConfirmed and call loadFinancialAgreementGrantRecords
	ownerConfirmReq := confirmRequest(request, bilateralOwnerSpaceID, "op-owner-ready", partyResp.Revision)

	mockDBGrantGetMultiFail := confirmEdgeMockDB{
		DB: db,
		txWrapper: func(tx dal.ReadwriteTransaction) dal.ReadwriteTransaction {
			return confirmEdgeMockTx{
				ReadwriteTransaction: tx,
				failGetMulti: func(records []dalrecord.Record) error {
					if len(records) > 0 && records[0].Key().Collection() == dbo4calendarius.FinancialAgreementGrantsCollection {
						return outage
					}
					return nil
				},
			}
		},
	}
	serviceGrantGetMultiFail := newTestFinancialAgreementService(mockDBGrantGetMultiFail)
	if _, err := serviceGrantGetMultiFail.Confirm(ctx, bilateralOwnerUserID, ownerConfirmReq); !errors.Is(err, outage) {
		t.Fatalf("expected outage from grant GetMulti, got: %v", err)
	}

	// 3. tx.Set(agreementRecord) fails
	mockDBSetAgreementFail := confirmEdgeMockDB{
		DB: db,
		txWrapper: func(tx dal.ReadwriteTransaction) dal.ReadwriteTransaction {
			return confirmEdgeMockTx{
				ReadwriteTransaction: tx,
				failSet: func(record dalrecord.Record) error {
					if record.Key().Collection() == dbo4calendarius.FinancialAgreementsCollection {
						return outage
					}
					return nil
				},
			}
		},
	}
	serviceSetAgreementFail := newTestFinancialAgreementService(mockDBSetAgreementFail)
	if _, err := serviceSetAgreementFail.Confirm(ctx, bilateralOwnerUserID, ownerConfirmReq); !errors.Is(err, outage) {
		t.Fatalf("expected outage on agreement Set, got: %v", err)
	}

	// 4. tx.Insert(history) fails
	mockDBInsertHistoryFail := confirmEdgeMockDB{
		DB: db,
		txWrapper: func(tx dal.ReadwriteTransaction) dal.ReadwriteTransaction {
			return confirmEdgeMockTx{
				ReadwriteTransaction: tx,
				failInsert: func(record dalrecord.Record) error {
					if record.Key().Collection() == dbo4calendarius.FinancialAgreementRevisionsCollection {
						return outage
					}
					return nil
				},
			}
		},
	}
	serviceInsertHistoryFail := newTestFinancialAgreementService(mockDBInsertHistoryFail)
	if _, err := serviceInsertHistoryFail.Confirm(ctx, bilateralOwnerUserID, ownerConfirmReq); !errors.Is(err, outage) {
		t.Fatalf("expected outage on history Insert, got: %v", err)
	}

	// 5. tx.Insert(operation) fails
	mockDBInsertOpFail := confirmEdgeMockDB{
		DB: db,
		txWrapper: func(tx dal.ReadwriteTransaction) dal.ReadwriteTransaction {
			return confirmEdgeMockTx{
				ReadwriteTransaction: tx,
				failInsert: func(record dalrecord.Record) error {
					if record.Key().Collection() == dbo4calendarius.FinancialAgreementOperationsCollection {
						return outage
					}
					return nil
				},
			}
		},
	}
	serviceInsertOpFail := newTestFinancialAgreementService(mockDBInsertOpFail)
	if _, err := serviceInsertOpFail.Confirm(ctx, bilateralOwnerUserID, ownerConfirmReq); !errors.Is(err, outage) {
		t.Fatalf("expected outage on operation Insert, got: %v", err)
	}

	// 6. writeFinancialAgreementGrants: tx.Insert fails when !record.Exists()
	mockDBInsertGrantFail := confirmEdgeMockDB{
		DB: db,
		txWrapper: func(tx dal.ReadwriteTransaction) dal.ReadwriteTransaction {
			return confirmEdgeMockTx{
				ReadwriteTransaction: tx,
				failInsert: func(record dalrecord.Record) error {
					if record.Key().Collection() == dbo4calendarius.FinancialAgreementGrantsCollection {
						return outage
					}
					return nil
				},
			}
		},
	}
	serviceInsertGrantFail := newTestFinancialAgreementService(mockDBInsertGrantFail)
	if _, err := serviceInsertGrantFail.Confirm(ctx, bilateralOwnerUserID, ownerConfirmReq); !errors.Is(err, outage) {
		t.Fatalf("expected outage on grant Insert, got: %v", err)
	}

	// 7. writeFinancialAgreementGrants: tx.Set fails when record.Exists()
	ownerResp, err := service.Confirm(ctx, bilateralOwnerUserID, ownerConfirmReq)
	if err != nil {
		t.Fatal(err)
	}
	if ownerResp.State != calendariusmodels.FinancialAgreementStateConfirmed {
		t.Fatalf("expected confirmed state, got: %v", ownerResp.State)
	}

	// Now party revokes
	partyRevokeReq := calendariusmodels.RevokeFinancialAgreementGrantRequest{
		ReportingSpaceID: string(bilateralPartySpaceID),
		OwnerSpaceID:     request.OwnerSpaceID,
		AgreementID:      request.AgreementID,
		ExpectedRevision: ownerResp.Revision,
		TermsRevision:    1,
		OperationID:      "op-party-revoke-for-grants",
		Party:            calendariusmodels.FinancialPartyRef{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: string(bilateralPartySpaceID)},
	}

	// 8. revokeFinancialAgreementGrants: tx.Set fails on grant record
	mockDBRevokeGrantSetFail := confirmEdgeMockDB{
		DB: db,
		txWrapper: func(tx dal.ReadwriteTransaction) dal.ReadwriteTransaction {
			return confirmEdgeMockTx{
				ReadwriteTransaction: tx,
				failSet: func(record dalrecord.Record) error {
					if record.Key().Collection() == dbo4calendarius.FinancialAgreementGrantsCollection {
						return outage
					}
					return nil
				},
			}
		},
	}
	serviceRevokeGrantSetFail := newTestFinancialAgreementService(mockDBRevokeGrantSetFail)
	if _, err := serviceRevokeGrantSetFail.Revoke(ctx, bilateralPartyUserID, partyRevokeReq); !errors.Is(err, outage) {
		t.Fatalf("expected outage on revoke grant Set, got: %v", err)
	}

	// Let party revoke cleanly
	partyRevokeResp, err := service.Revoke(ctx, bilateralPartyUserID, partyRevokeReq)
	if err != nil {
		t.Fatal(err)
	}

	// Now re-confirm party. Since grant records already exist in DB, writeFinancialAgreementGrants calls tx.Set!
	partyReConfirmReq := confirmRequest(request, bilateralPartySpaceID, "op-party-reconfirm-fail", partyRevokeResp.Revision)
	mockDBGrantSetFail := confirmEdgeMockDB{
		DB: db,
		txWrapper: func(tx dal.ReadwriteTransaction) dal.ReadwriteTransaction {
			return confirmEdgeMockTx{
				ReadwriteTransaction: tx,
				failSet: func(record dalrecord.Record) error {
					if record.Key().Collection() == dbo4calendarius.FinancialAgreementGrantsCollection {
						return outage
					}
					return nil
				},
			}
		},
	}
	serviceGrantSetFail := newTestFinancialAgreementService(mockDBGrantSetFail)
	if _, err := serviceGrantSetFail.Confirm(ctx, bilateralPartyUserID, partyReConfirmReq); !errors.Is(err, outage) {
		t.Fatalf("expected outage on grant Set during re-confirmation, got: %v", err)
	}
}

func TestFinancialAgreement_GrantTargets_And_Grants_Helpers(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())

	// 1. Contact party with empty ReportingSpaceID in confirmations -> line 469 continue
	snap := dbo4calendarius.FinancialAgreementSnapshotDbo{
		Payers: []dbo4calendarius.FinancialPartyShareDbo{{Party: dbo4calendarius.FinancialPartyRefDbo{Kind: calendariusmodels.FinancialPartyKindContact, SpaceID: "s1", ContactID: "c1"}, AmountMinor: 1}},
		Confirmations: []dbo4calendarius.FinancialConfirmationDbo{
			{
				Party:            dbo4calendarius.FinancialPartyRefDbo{Kind: calendariusmodels.FinancialPartyKindContact, SpaceID: "s1", ContactID: "c1"},
				ReportingSpaceID: "", // empty!
			},
		},
	}
	targets := financialAgreementGrantTargets(snap)
	if len(targets) != 0 {
		t.Fatalf("expected 0 targets when reportingSpaceID is empty, got: %d", len(targets))
	}

	// 2. loadFinancialAgreementGrantRecords when targets is empty -> line 492
	_ = db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		grants, err := loadFinancialAgreementGrantRecords(ctx, tx, "space1", "agr-1", snap)
		if err != nil {
			t.Fatalf("expected nil error on empty targets, got: %v", err)
		}
		if len(grants.targets) != 0 {
			t.Fatalf("expected 0 targets, got: %d", len(grants.targets))
		}
		return nil
	})

	// 3. revokeFinancialAgreementGrants: !record.Exists() -> line 520 continue
	nonExistentGrants := financialAgreementGrantRecords{
		ownerSpaceID: "space1",
		agreementID:  "agr-1",
		targets: []financialAgreementGrantTarget{
			{spaceID: "space2", party: dbo4calendarius.FinancialPartyRefDbo{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: "space2"}},
		},
		records: map[string]dalrecord.Record{
			"space2": dalrecord.NewRecordWithData(
				dbo4calendarius.NewFinancialAgreementGrantKey("space2", "space1", "agr-1"),
				new(dbo4calendarius.FinancialAgreementGrantDbo),
			),
		},
	}
	_ = db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		if err := revokeFinancialAgreementGrants(ctx, tx, nonExistentGrants, time.Now()); err != nil {
			t.Fatalf("expected nil for non-existent grant revoke, got: %v", err)
		}
		return nil
	})
}
