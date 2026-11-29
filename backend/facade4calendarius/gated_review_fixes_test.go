// Copyright 2026 Sneat Co.
package facade4calendarius

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/dal-go/dalgo/dal"
	dalrecord "github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/calendarius/backend/dto4calendarius"
	"github.com/sneat-co/sneat-core-modules/linkage/contract4linkage"
	"github.com/sneat-co/sneat-ext-contracts/calendarius/calendariusmodels"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const reviewGate = "example.product"

// Finding 1: the generic linkage routes are ordinary Calendar writes.
func TestGenericLinkageRefusesGatedHome(t *testing.T) {
	for _, route := range linkageRoutes {
		for _, direction := range linkageDirections {
			t.Run(route.name+"/"+direction.name, func(t *testing.T) {
				ctx, db := linkageWorld(t, dbo4calendarius.HappeningShowRoles[0], grantsOptions{})
				setCalendarNamedTestGate(t, db, pricesTestSpaceID, reviewGate)
				before := ordinaryLinkSnapshot(t, ctx, db)
				source, command := direction.request(pricesTestHappeningID, grantsTarget, "ordinary-role", false)
				err := route.run(linkageAs(t, ctx, actorOwner), source, command)
				require.ErrorIs(t, err, facade.ErrUnauthorized)
				assert.Equal(t, before, ordinaryLinkSnapshot(t, ctx, db), "refusal must write nothing")
				// Removing the gate permits the same request.
				setCalendarNamedTestGate(t, db, pricesTestSpaceID, "")
				require.NoError(t, route.run(linkageAs(t, ctx, actorOwner), source, command))
			})
		}
	}
}

func ordinaryLinkSnapshot(t *testing.T, ctx context.Context, db dal.DB) string {
	t.Helper()
	return string(mustJSON(t, readHappening(t, ctx, db).Related))
}

func TestGenericLinkageRechecksGateOnRetry(t *testing.T) {
	for _, route := range linkageRoutes {
		for _, direction := range linkageDirections {
			t.Run(route.name+"/"+direction.name, func(t *testing.T) {
				ctx, db := linkageWorld(t, dbo4calendarius.HappeningShowRoles[0], grantsOptions{})
				retry := &recurringAuthRetryDB{DB: db, afterFirst: func() { setCalendarNamedTestGate(t, db, pricesTestSpaceID, reviewGate) }}
				retryCtx := facade.WithSneatDB(ctx, retry)
				before := ordinaryLinkSnapshot(t, ctx, db)
				source, command := direction.request(pricesTestHappeningID, grantsTarget, "ordinary-role", false)
				err := route.run(linkageAs(t, retryCtx, actorOwner), source, command)
				require.ErrorIs(t, err, facade.ErrUnauthorized)
				require.Equal(t, 2, retry.attempts)
				assert.Equal(t, before, ordinaryLinkSnapshot(t, ctx, db))
			})
		}
	}
}

func TestHappeningRelationshipPolicyGateFollowsTheLoadedSpace(t *testing.T) {
	ctx, db := linkageWorld(t, dbo4calendarius.HappeningShowRoles[0], grantsOptions{})
	setCalendarNamedTestGate(t, db, pricesTestSpaceID, reviewGate)
	err := authorizeBatch(ctx, db, contract4linkage.RelationshipMutationBatch{
		ActorUserID: grantsUser(actorOwner),
		Entities:    []contract4linkage.RelationshipEntityMutation{entryMutation(pricesTestSpaceID, pricesTestHappeningID, nil, nil)},
	})
	require.ErrorIs(t, err, facade.ErrUnauthorized)
}

// Finding 2: show writes in gated homes need an explicit product callback.
type showCall struct {
	actor string
	ref   ShowEntryRef
}

func gatedShowWorld(t *testing.T) (context.Context, dal.DB) {
	t.Helper()
	ctx, db := newShowDB(t)
	createShowEntry(t, ctx, db, NewShowEntries(testShowExt))
	setCalendarNamedTestGate(t, db, pricesTestSpaceID, reviewGate)
	return ctx, db
}

func showWrites(port *ShowEntries) map[string]func(ctx context.Context, tx dal.ReadwriteTransaction) error {
	return map[string]func(ctx context.Context, tx dal.ReadwriteTransaction) error{
		"title": func(ctx context.Context, tx dal.ReadwriteTransaction) error {
			return port.UpdateShowEntryTitle(ctx, tx, pricesTestUserID, testShowRef, "renamed")
		},
		"schedule": func(ctx context.Context, tx dal.ReadwriteTransaction) error {
			s := testShowSched
			s.Time = "19:00"
			return port.UpdateShowEntrySchedule(ctx, tx, pricesTestUserID, testShowRef, s)
		},
		"cancel": func(ctx context.Context, tx dal.ReadwriteTransaction) error {
			return port.CancelShowEntry(ctx, tx, pricesTestUserID, testShowRef, "cancelled_before_live")
		},
		"delete": func(ctx context.Context, tx dal.ReadwriteTransaction) error {
			return port.DeleteShowEntry(ctx, tx, pricesTestUserID, testShowRef)
		},
	}
}

func TestShowWritesInGatedHomeWithoutCallbackAreRefused(t *testing.T) {
	for name := range showWrites(nil) {
		t.Run(name, func(t *testing.T) {
			ctx, db := gatedShowWorld(t)
			for label, port := range map[string]*ShowEntries{"none": NewShowEntries(testShowExt), "nil callback": NewShowEntries(testShowExt).WithWriteAuthorization(nil)} {
				before := readShowEntry(t, ctx, db)
				callerWrote := false
				err := inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
					if err := showWrites(port)[name](ctx, tx); err != nil {
						return err // CancelShow-style callers abort their whole transaction
					}
					callerWrote = true
					return nil
				})
				require.ErrorIs(t, err, facade.ErrUnauthorized, label)
				assert.False(t, callerWrote)
				assert.Equal(t, before, readShowEntry(t, ctx, db), label)
			}
		})
	}
}

func TestShowWritesInGatedHomeWithCallback(t *testing.T) {
	ctx, db := gatedShowWorld(t)
	var calls []showCall
	port := NewShowEntries(testShowExt).WithWriteAuthorization(func(_ context.Context, _ dal.ReadwriteTransaction, actor string, ref ShowEntryRef) error {
		calls = append(calls, showCall{actor, ref})
		return nil
	})
	require.NoError(t, inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return port.UpdateShowEntryTitle(ctx, tx, pricesTestUserID, testShowRef, "renamed")
	}))
	assert.Equal(t, []showCall{{pricesTestUserID, testShowRef}}, calls)
	assert.Equal(t, "renamed", readShowEntry(t, ctx, db).Title)

	// Cancel through the authorized path.
	require.NoError(t, inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return port.CancelShowEntry(ctx, tx, pricesTestUserID, testShowRef, "cancelled_before_live")
	}))
	assert.Equal(t, dbo4calendarius.HappeningStatusCanceled, readShowEntry(t, ctx, db).Status)
}

func TestShowWritesInGatedHomeCallbackRefusing(t *testing.T) {
	ctx, db := gatedShowWorld(t)
	deny := errors.New("product denies")
	port := NewShowEntries(testShowExt).WithWriteAuthorization(func(context.Context, dal.ReadwriteTransaction, string, ShowEntryRef) error { return deny })
	before := readShowEntry(t, ctx, db)
	err := inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return port.CancelShowEntry(ctx, tx, pricesTestUserID, testShowRef, "cancelled_before_live")
	})
	require.ErrorIs(t, err, deny)
	assert.Equal(t, before, readShowEntry(t, ctx, db))
}

func TestShowWritesCallbackRunsOnlyInGatedHomesAndEveryAttempt(t *testing.T) {
	// Ungated: the callback is never consulted.
	ctx, db := newShowDB(t)
	createShowEntry(t, ctx, db, NewShowEntries(testShowExt))
	calls := 0
	port := NewShowEntries(testShowExt).WithWriteAuthorization(func(context.Context, dal.ReadwriteTransaction, string, ShowEntryRef) error {
		calls++
		return errors.New("must not be asked")
	})
	require.NoError(t, inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return port.UpdateShowEntryTitle(ctx, tx, pricesTestUserID, testShowRef, "ungated")
	}))
	assert.Zero(t, calls)

	// Retry: the first attempt is ungated and succeeds then aborts; the gate
	// appears; the second attempt asks the callback in its own transaction.
	retry := &recurringAuthRetryDB{DB: db, afterFirst: func() { setCalendarNamedTestGate(t, db, pricesTestSpaceID, reviewGate) }}
	port = NewShowEntries(testShowExt).WithWriteAuthorization(func(context.Context, dal.ReadwriteTransaction, string, ShowEntryRef) error {
		calls++
		return errors.New("revoked")
	})
	err := inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error { return nil })
	require.NoError(t, err)
	err = retry.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return port.UpdateShowEntryTitle(ctx, tx, pricesTestUserID, testShowRef, "retried")
	})
	require.ErrorContains(t, err, "revoked")
	assert.Equal(t, 2, retry.attempts)
	assert.Equal(t, 1, calls)
	assert.Equal(t, "ungated", readShowEntry(t, ctx, db).Title)
}

type failFirstSpaceGetTx struct {
	dal.ReadwriteTransaction
	gets int
}

func (tx *failFirstSpaceGetTx) Get(ctx context.Context, r dalrecord.Record) error {
	if r.Key().Collection() == "spaces" {
		tx.gets++
		if tx.gets == 1 {
			return errors.New("simulated space read error")
		}
	}
	return tx.ReadwriteTransaction.Get(ctx, r)
}

func TestShowWritesAuthorizerPassesThroughStorageErrors(t *testing.T) {
	ctx, db := gatedShowWorld(t)
	port := NewShowEntries(testShowExt).WithWriteAuthorization(func(context.Context, dal.ReadwriteTransaction, string, ShowEntryRef) error {
		t.Fatal("storage error must not be offered to the product callback")
		return nil
	})
	err := inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return port.UpdateShowEntryTitle(ctx, &failFirstSpaceGetTx{ReadwriteTransaction: tx}, pricesTestUserID, testShowRef, "x")
	})
	require.ErrorContains(t, err, "simulated space read error")
}

func TestRunHappeningSpaceWorkerTxWithWriteAuthorizationGuards(t *testing.T) {
	ctx, db := newShowDB(t)
	user := facade.NewContextWithUserID(ctx, pricesTestUserID)
	noop := func(facade.ContextWithUser, dal.ReadwriteTransaction, *dal4calendarius.HappeningWorkerParams) error {
		return nil
	}
	allow := func(context.Context, dal.ReadwriteTransaction) error { return nil }
	require.NoError(t, inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		err := dal4calendarius.RunHappeningSpaceWorkerTxWithWriteAuthorization(user, tx, showEntryRequest(testShowRef), nil, noop)
		require.ErrorIs(t, err, facade.ErrUnauthorized)
		err = dal4calendarius.RunHappeningSpaceWorkerTxWithWriteAuthorization(user, tx, dto4calendarius.HappeningRequest{}, allow, noop)
		require.Error(t, err)
		return nil
	}))
}

// Finding 3: listing is a read, so a gated home member can still list.
func TestListFinancialOccurrencesInGatedHomeStillReads(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedRecurringHappeningWithParticipant(t, ctx, db)
	provider := NewFinancialOccurrenceProvider(db)
	query := calendariusmodels.FinancialOccurrenceQuery{SpaceID: string(pricesTestSpaceID), FromDate: "2026-09-01", ToDate: "2026-09-30"}
	spaceWide, err := provider.ListFinancialOccurrences(ctx, pricesTestUserID, query)
	require.NoError(t, err)
	query.HappeningID = pricesTestHappeningID
	filtered, err := provider.ListFinancialOccurrences(ctx, pricesTestUserID, query)
	require.NoError(t, err)

	setCalendarNamedTestGate(t, db, pricesTestSpaceID, reviewGate)
	query.HappeningID = ""
	gatedSpaceWide, err := provider.ListFinancialOccurrences(ctx, pricesTestUserID, query)
	require.NoError(t, err)
	query.HappeningID = pricesTestHappeningID
	gatedFiltered, err := provider.ListFinancialOccurrences(ctx, pricesTestUserID, query)
	require.NoError(t, err)
	assert.Equal(t, spaceWide, gatedSpaceWide)
	assert.Equal(t, filtered, gatedFiltered)
	assert.NotEmpty(t, gatedFiltered)

	// Membership is still required.
	_, err = provider.ListFinancialOccurrences(ctx, "stranger", query)
	require.ErrorIs(t, err, calendariusmodels.ErrFinancialOccurrenceUnauthorized)
}

func TestListFinancialOccurrencesKeepsEntryGuards(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedRecurringHappeningWithParticipant(t, ctx, db)
	provider := NewFinancialOccurrenceProvider(db)
	query := calendariusmodels.FinancialOccurrenceQuery{SpaceID: string(pricesTestSpaceID), HappeningID: pricesTestHappeningID, FromDate: "2026-09-01", ToDate: "2026-09-30"}
	mutate := func(f func(*dbo4calendarius.HappeningDbo)) {
		entry := dbo4calendarius.NewHappeningEntry(pricesTestSpaceID, pricesTestHappeningID)
		require.NoError(t, db.Get(ctx, entry.Record))
		f(entry.Data)
		require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error { return tx.Set(ctx, entry.Record) }))
	}
	linked := linkedDateTaskRequest("list-guard", "2026-09-30", 0, calendariusmodels.SourceLinkedDateTaskActive)
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		plan, err := NewSourceLinkedDateTaskProvider().PlanSourceLinkedDateTask(ctx, tx, pricesTestUserID, linked)
		if err != nil {
			return err
		}
		return plan.Apply(ctx, tx)
	}))
	_, linkedID := sourceLinkedDateTaskFingerprint(linked)
	linkedQuery := query
	linkedQuery.HappeningID = linkedID
	_, err := provider.ListFinancialOccurrences(ctx, pricesTestUserID, linkedQuery)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "source-linked")
	mutate(func(h *dbo4calendarius.HappeningDbo) {
		h.Ext = map[coretypes.ExtID]any{testShowExt.ID: map[string]any{"kind": dal4calendarius.ManagedShowKind}}
	})
	dal4calendarius.RegisterManagingExtension(testShowExt)
	_, err = provider.ListFinancialOccurrences(ctx, pricesTestUserID, query)
	require.Error(t, err)
	assert.True(t, isManagedEntryError(err))
	_, err = provider.ListFinancialOccurrences(ctx, pricesTestUserID, calendariusmodels.FinancialOccurrenceQuery{SpaceID: query.SpaceID, HappeningID: pricesTestHappeningID + "-absent", FromDate: query.FromDate, ToDate: query.ToDate})
	require.ErrorIs(t, err, calendariusmodels.ErrFinancialOccurrenceNotFound)
}

// Finding 4: the owner Space's gate is not an oracle for non-parties.
func TestConfirmationDoesNotRevealForeignOwnerGate(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	input := seedBilateralOffer(t, ctx, db)
	service := newTestFinancialAgreementService(db)
	probe := func(owner coretypes.SpaceID, agreementID string, party calendariusmodels.FinancialPartyRef) string {
		request := confirmRequest(input, bilateralPartySpaceID, "probe-"+string(owner), 1)
		request.OwnerSpaceID, request.AgreementID, request.Party = string(owner), agreementID, party
		_, err := service.Confirm(ctx, bilateralPartyUserID, request)
		require.Error(t, err)
		return err.Error()
	}
	own := calendariusmodels.FinancialPartyRef{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: string(bilateralPartySpaceID)}
	// A nonexistent agreement, and a real agreement the caller's party ref does not match.
	for _, target := range []struct {
		name        string
		agreementID string
		party       calendariusmodels.FinancialPartyRef
	}{
		{"nonexistent agreement", "no-such-agreement", own},
		{"real agreement, not its party", input.AgreementID, calendariusmodels.FinancialPartyRef{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: "unrelated-space"}},
	} {
		t.Run(target.name, func(t *testing.T) {
			ungated := probe(bilateralOwnerSpaceID, target.agreementID, target.party)
			absent := probe("absentownerspace", target.agreementID, target.party)
			setCalendarNamedTestGate(t, db, bilateralOwnerSpaceID, reviewGate)
			gated := probe(bilateralOwnerSpaceID, target.agreementID, target.party)
			setCalendarNamedTestGate(t, db, bilateralOwnerSpaceID, "")
			if target.name == "nonexistent agreement" {
				assert.Equal(t, ungated, absent)
			}
			assert.Equal(t, ungated, gated, "a gated owner must look like an ungated one to a non-party")
		})
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	raw, err := json.Marshal(v)
	require.NoError(t, err)
	return raw
}

type failHappeningGetTx struct{ dal.ReadwriteTransaction }

func (tx failHappeningGetTx) Get(ctx context.Context, r dalrecord.Record) error {
	if r.Key().Collection() == "happenings" {
		return errors.New("happening outage")
	}
	return tx.ReadwriteTransaction.Get(ctx, r)
}

func TestListFinancialOccurrencesReportsHappeningReadErrors(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	seedSpaceForPrices(t, ctx, db)
	seedRecurringHappeningWithParticipant(t, ctx, db)
	wrapped := financialOccurrenceMockTxDB{DB: db, txWrapper: func(tx dal.ReadwriteTransaction) dal.ReadwriteTransaction { return failHappeningGetTx{tx} }}
	_, err := NewFinancialOccurrenceProvider(wrapped).ListFinancialOccurrences(ctx, pricesTestUserID, calendariusmodels.FinancialOccurrenceQuery{SpaceID: string(pricesTestSpaceID), HappeningID: pricesTestHappeningID, FromDate: "2026-09-01", ToDate: "2026-09-30"})
	require.ErrorContains(t, err, "happening outage")
}

// Round 2: the owner gate is revealed only to a caller who HOLDS a real party,
// not to anyone who merely names one.
func TestConfirmationGateIsNotAnOracleForUnrelatedCallerNamingARealParty(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	input := seedBilateralOffer(t, ctx, db)
	thirdSpace, thirdUser := coretypes.SpaceID("space3"), "user3"
	seedNamedSpace(t, ctx, db, thirdSpace, thirdUser)
	contactAgreement := newFinancialAgreementRecord(coretypes.SpaceID(input.OwnerSpaceID), "agreement-oracle-contact", &dbo4calendarius.FinancialAgreementDbo{
		Revision: 1,
		FinancialAgreementSnapshotDbo: dbo4calendarius.FinancialAgreementSnapshotDbo{
			OwnerSpaceID: input.OwnerSpaceID, ReportingSpaceID: string(bilateralPartySpaceID),
			State: calendariusmodels.FinancialAgreementStateOffered, HappeningID: pricesTestHappeningID, TermsRevision: 1,
			Payers:    []dbo4calendarius.FinancialPartyShareDbo{{Party: dbo4calendarius.FinancialPartyRefDbo{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: string(bilateralOwnerSpaceID)}, AmountMinor: 1}},
			Receivers: []dbo4calendarius.FinancialPartyShareDbo{{Party: dbo4calendarius.FinancialPartyRefDbo{Kind: calendariusmodels.FinancialPartyKindContact, SpaceID: string(bilateralPartySpaceID), ContactID: "contact-1"}, AmountMinor: 1}},
		},
	})
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error { return tx.Set(ctx, contactAgreement) }))
	linked := "someone-else"
	service := &FinancialAgreementService{db: db, ContactUserResolver: mockContactUserResolver{
		resolveFunc: func(context.Context, dal.ReadSession, coretypes.SpaceID, string) (string, error) { return linked, nil },
	}}
	spaceParty := calendariusmodels.FinancialPartyRef{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: string(bilateralOwnerSpaceID)}
	contactParty := calendariusmodels.FinancialPartyRef{Kind: calendariusmodels.FinancialPartyKindContact, SpaceID: string(bilateralPartySpaceID), ContactID: "contact-1"}
	cases := []struct {
		name        string
		agreementID string
		party       calendariusmodels.FinancialPartyRef
	}{
		{"real Space party, unrelated reporting Space", input.AgreementID, spaceParty},
		{"real Contact party, not the linked user", "agreement-oracle-contact", contactParty},
	}
	for _, revoke := range []bool{false, true} {
		for _, c := range cases {
			t.Run(c.name, func(t *testing.T) {
				call := func() error {
					request := confirmRequest(input, thirdSpace, "oracle-op", 1)
					request.AgreementID, request.Party = c.agreementID, c.party
					var err error
					if revoke {
						_, err = service.Revoke(ctx, thirdUser, calendariusmodels.RevokeFinancialAgreementGrantRequest{ReportingSpaceID: request.ReportingSpaceID, OwnerSpaceID: request.OwnerSpaceID, AgreementID: request.AgreementID, ExpectedRevision: request.ExpectedRevision, TermsRevision: request.TermsRevision, OperationID: request.OperationID, Party: request.Party})
					} else {
						_, err = service.Confirm(ctx, thirdUser, request)
					}
					return err
				}
				setCalendarNamedTestGate(t, db, bilateralOwnerSpaceID, "")
				ungated := call()
				setCalendarNamedTestGate(t, db, bilateralOwnerSpaceID, reviewGate)
				gated := call()
				setCalendarNamedTestGate(t, db, bilateralOwnerSpaceID, "")
				require.ErrorIs(t, ungated, ErrFinancialAgreementPartyConflict)
				require.Error(t, gated)
				assert.Equal(t, ungated.Error(), gated.Error())
			})
		}
	}

	// The real holder of the Contact party does reach the gate.
	linked = thirdUser
	setCalendarNamedTestGate(t, db, bilateralOwnerSpaceID, reviewGate)
	request := confirmRequest(input, thirdSpace, "holder-op", 1)
	request.AgreementID, request.Party = "agreement-oracle-contact", contactParty
	_, err := service.Confirm(ctx, thirdUser, request)
	require.ErrorIs(t, err, facade.ErrUnauthorized)
}

// Round 3: a Contact resolver error aborts; it is never "not held".
func TestConfirmationContactResolverErrorAbortsAndResolvesOncePerAttempt(t *testing.T) {
	ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
	input := seedBilateralOffer(t, ctx, db)
	contactAgreement := newFinancialAgreementRecord(coretypes.SpaceID(input.OwnerSpaceID), "agreement-resolver-once", &dbo4calendarius.FinancialAgreementDbo{
		Revision: 1,
		FinancialAgreementSnapshotDbo: dbo4calendarius.FinancialAgreementSnapshotDbo{
			OwnerSpaceID: input.OwnerSpaceID, ReportingSpaceID: string(bilateralPartySpaceID),
			State: calendariusmodels.FinancialAgreementStateOffered, HappeningID: pricesTestHappeningID, TermsRevision: 1,
			Payers:    []dbo4calendarius.FinancialPartyShareDbo{{Party: dbo4calendarius.FinancialPartyRefDbo{Kind: calendariusmodels.FinancialPartyKindSpace, SpaceID: string(bilateralOwnerSpaceID)}, AmountMinor: 1}},
			Receivers: []dbo4calendarius.FinancialPartyShareDbo{{Party: dbo4calendarius.FinancialPartyRefDbo{Kind: calendariusmodels.FinancialPartyKindContact, SpaceID: string(bilateralPartySpaceID), ContactID: "contact-1"}, AmountMinor: 1}},
		},
	})
	require.NoError(t, db.RunReadwriteTransaction(ctx, func(ctx context.Context, tx dal.ReadwriteTransaction) error { return tx.Set(ctx, contactAgreement) }))
	outage := errors.New("resolver outage")
	calls := 0
	failOnce := func() *FinancialAgreementService {
		calls = 0
		return &FinancialAgreementService{db: db, ContactUserResolver: mockContactUserResolver{
			resolveFunc: func(context.Context, dal.ReadSession, coretypes.SpaceID, string) (string, error) {
				calls++
				if calls == 1 {
					return "", outage
				}
				return bilateralPartyUserID, nil
			},
		}}
	}
	party := calendariusmodels.FinancialPartyRef{Kind: calendariusmodels.FinancialPartyKindContact, SpaceID: string(bilateralPartySpaceID), ContactID: "contact-1"}
	snapshot := func() string {
		agreement := getFinancialAgreement(t, ctx, db, bilateralOwnerSpaceID, "agreement-resolver-once")
		op := dbo4calendarius.NewFinancialAgreementOperationRecord(bilateralOwnerSpaceID, "agreement-resolver-once", "resolver-op", new(dbo4calendarius.FinancialAgreementOperationDbo))
		exists, err := db.Exists(ctx, op.Key())
		require.NoError(t, err)
		_, g1 := getFinancialAgreementGrant(ctx, db, bilateralOwnerSpaceID, string(bilateralOwnerSpaceID), "agreement-resolver-once")
		_, g2 := getFinancialAgreementGrant(ctx, db, bilateralPartySpaceID, string(bilateralOwnerSpaceID), "agreement-resolver-once")
		return string(mustJSON(t, []any{agreement, exists, g1, g2}))
	}
	var messages []string
	for _, gate := range []string{"", reviewGate} {
		setCalendarNamedTestGate(t, db, bilateralOwnerSpaceID, gate)
		before := snapshot()
		request := confirmRequest(input, bilateralPartySpaceID, "resolver-op", 1)
		request.AgreementID, request.Party = "agreement-resolver-once", party
		_, err := failOnce().Confirm(ctx, bilateralPartyUserID, request)
		require.ErrorIs(t, err, outage, "a resolver error aborts; it is never 'not held'")
		assert.Equal(t, 1, calls, "one resolution per attempt")
		assert.Equal(t, before, snapshot(), "refusal writes no agreement, revision, receipt or grant")
		messages = append(messages, err.Error())
	}
	assert.Equal(t, messages[0], messages[1], "gated and ungated owners abort identically")
}
