// Copyright 2026 Sneat.co
package facade4calendarius

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/dal-go/dalgo/dal"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-ext-contracts/contactus/contactusmodels/briefs4contactus"
	"github.com/sneat-co/sneat-ext-contracts/contactus/contactusmodels/const4contactus"
	"github.com/sneat-co/sneat-ext-contracts/contactus/dal4contactus"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestQueuedCallerRemovalIdentityFactsAndProof(t *testing.T) {
	for _, mode := range []string{"valid", "missing", "duplicate", "rebound", "contradictory brief"} {
		for _, failProof := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/proof-fails=%v", mode, failProof), func(t *testing.T) {
				ctx, db, port := outsiderShow(t)
				switch mode {
				case "missing":
					require.NoError(t, inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
						return tx.Delete(ctx, dal4contactus.NewContactKey(testShowRef.SpaceID, outsiderContact))
					}))
				case "duplicate", "rebound":
					id, uid := "orphan", outsiderUser
					if mode == "rebound" {
						id, uid = outsiderContact, "anotheruser"
					}
					require.NoError(t, inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
						return seedContactDoc(ctx, tx, id, uid, "active")
					}))
				case "contradictory brief":
					rewriteContacts(t, ctx, db, func(b map[string]*briefs4contactus.ContactBrief) { b[outsiderContact].UserID = "anotheruser" }, nil)
				}
				before := readShowEntry(t, ctx, db)
				require.NoError(t, inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
					strict := &callerPlanTx{ReadwriteTransaction: tx}
					proof := &invitationRemovalProof{tx: strict}
					if failProof {
						proof.err = ErrShowCallerDenied
					}
					got, err := port.PrepareRemoveCallerInvitationOutcomeInTx(ctx, strict, testShowRef, outsiderUser, proof)
					require.Equal(t, 1, proof.calls)
					assert.Zero(t, strict.writes)
					if failProof {
						require.ErrorIs(t, err, ErrShowCallerDenied)
						assert.Equal(t, ShowCallerInvitationRemovalOutcome{}, got)
					} else {
						require.NoError(t, err)
						assert.Equal(t, mode != "valid", got.IdentityUnavailable)
						if mode == "valid" {
							require.NotNil(t, got.Plan)
						} else {
							assert.Nil(t, got.Plan)
						}
					}
					assert.Zero(t, strict.writes)
					return nil
				}))
				assert.Equal(t, before, readShowEntry(t, ctx, db))
			})
		}
	}
}

func TestQueuedCallerRemovalReadFailuresAreNotIdentityFacts(t *testing.T) {
	for _, fault := range []error{errors.New("storage failed"), ErrShowCallerDenied, fmt.Errorf("wrapped: %w", ErrShowCallerDenied)} {
		for _, where := range []string{"entry", "space", "module", "query"} {
			t.Run(where+"/"+fault.Error(), func(t *testing.T) {
				ctx, db, port := outsiderShow(t)
				before := readShowEntry(t, ctx, db)
				require.NoError(t, inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
					strict := &callerPlanTx{ReadwriteTransaction: tx}
					broken := failedCallerTx{ReadwriteTransaction: strict, failure: fault}
					switch where {
					case "entry":
						broken.failKey = dbo4calendarius.NewHappeningKey(testShowRef.SpaceID, testShowRef.ShowID).String()
					case "space":
						broken.failKey = coretypes.NewSpaceKey(testShowRef.SpaceID).String()
					case "module":
						broken.failKey = coretypes.NewSpaceModuleKey(testShowRef.SpaceID, const4contactus.ExtensionID).String()
					case "query":
						broken.queryFailure = true
					}
					proof := &invitationRemovalProof{tx: broken}
					got, err := port.PrepareRemoveCallerInvitationOutcomeInTx(ctx, broken, testShowRef, outsiderUser, proof)
					require.ErrorIs(t, err, fault)
					assert.Equal(t, ShowCallerInvitationRemovalOutcome{}, got)
					assert.Zero(t, strict.writes)
					if where == "module" || where == "query" {
						assert.Equal(t, 1, proof.calls)
					} else {
						assert.Zero(t, proof.calls)
					}
					return nil
				}))
				assert.Equal(t, before, readShowEntry(t, ctx, db))
			})
		}
	}
}

func TestQueuedCallerRemovalRejectsMissingCapabilityAndCaller(t *testing.T) {
	ctx, db, port := outsiderShow(t)
	require.NoError(t, inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		for _, uid := range []string{"", outsiderUser} {
			proof := &invitationRemovalProof{tx: tx}
			var verifier CallerInvitationRemovalVerifier = proof
			if uid != "" {
				verifier = nil
			}
			got, err := port.PrepareRemoveCallerInvitationOutcomeInTx(ctx, tx, testShowRef, uid, verifier)
			require.ErrorIs(t, err, ErrShowCallerDenied)
			assert.Equal(t, ShowCallerInvitationRemovalOutcome{}, got)
			assert.Zero(t, proof.calls)
		}
		return nil
	}))
}

// Separate method prevents an exact-turn proof being passed as invitation proof.
type invitationRemovalProof struct {
	tx    dal.ReadwriteTransaction
	err   error
	calls int
}

func (p *invitationRemovalProof) VerifyCallerInvitationRemoval(_ context.Context, tx dal.ReadwriteTransaction, ref ShowEntryRef, uid string) error {
	p.calls++
	if tx != p.tx || ref != testShowRef || uid != outsiderUser {
		return errors.New("wrong invitation verification context")
	}
	return p.err
}

func TestQueuedCallerRemovalPreservesRolesAndRollsBack(t *testing.T) {
	for _, mode := range []string{"caller", "speaker", "both", "none", "archived", "canceled", "write-failure", "rollback"} {
		t.Run(mode, func(t *testing.T) {
			ctx, db, port := outsiderShow(t)
			rewriteShowEntry(t, ctx, db, func(e *dbo4calendarius.HappeningDbo) {
				item := e.Related["contactus"]["contacts"][outsiderContact]
				stamp := item.RolesOfItem["speaker"]
				if stamp == nil {
					for _, s := range item.RolesOfItem {
						stamp = s
						break
					}
				}
				require.NotNil(t, stamp)
				item.RolesOfItem["host"] = stamp
				item.RolesOfItem["moderator"] = stamp
				item.RolesOfItem["unrelated"] = stamp
				item.RolesOfItem["caller"] = stamp
				item.RolesOfItem["speaker"] = stamp
				item.Note = "preserve relationship"
				if mode == "caller" {
					delete(item.RolesOfItem, "speaker")
				}
				if mode == "speaker" {
					delete(item.RolesOfItem, "caller")
				}
				if mode == "none" {
					delete(item.RolesOfItem, "caller")
					delete(item.RolesOfItem, "speaker")
				}
			})
			if mode == "canceled" {
				require.NoError(t, inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
					return port.CancelShowEntryBySystem(ctx, tx, testShowRef, "no_start")
				}))
			}
			if mode == "archived" {
				rewriteContacts(t, ctx, db, func(b map[string]*briefs4contactus.ContactBrief) { delete(b, outsiderContact) }, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
					return seedContactDoc(ctx, tx, outsiderContact, outsiderUser, "archived")
				})
			}
			before := readShowEntry(t, ctx, db)
			fault := errors.New("final transaction failure")
			err := inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
				strict := &callerPlanTx{ReadwriteTransaction: tx, fail: mode == "write-failure"}
				got, err := port.PrepareRemoveCallerInvitationOutcomeInTx(ctx, strict, testShowRef, outsiderUser, &invitationRemovalProof{tx: strict})
				require.NoError(t, err)
				require.False(t, got.IdentityUnavailable)
				require.NotNil(t, got.Plan)
				require.Zero(t, strict.writes)
				first := got.Plan.Apply(ctx)
				n := strict.writes
				second := got.Plan.Apply(ctx)
				require.Equal(t, first, second)
				require.Equal(t, n, strict.writes)
				if first != nil {
					return first
				}
				if mode == "rollback" {
					return fault
				}
				return nil
			})
			after := readShowEntry(t, ctx, db)
			if mode == "write-failure" || mode == "rollback" {
				require.Error(t, err)
				require.Equal(t, before, after)
				return
			}
			require.NoError(t, err)
			item := after.Related["contactus"]["contacts"][outsiderContact]
			require.Nil(t, item.RolesOfItem["caller"])
			require.Nil(t, item.RolesOfItem["speaker"])
			for _, role := range []string{"host", "moderator", "unrelated"} {
				require.Equal(t, before.Related["contactus"]["contacts"][outsiderContact].RolesOfItem[role], item.RolesOfItem[role])
			}
			require.Equal(t, before.UserIDs, after.UserIDs)
			require.Equal(t, before.RelatedIDs, after.RelatedIDs)
			require.Equal(t, "preserve relationship", item.Note)
			require.NoError(t, inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
				got, err := port.PrepareRemoveCallerInvitationOutcomeInTx(ctx, tx, testShowRef, outsiderUser, &invitationRemovalProof{tx: tx})
				if err != nil {
					return err
				}
				return got.Plan.Apply(ctx)
			}))
			require.Equal(t, after, readShowEntry(t, ctx, db))
		})
	}
}

func TestQueuedCallerRemovalOwningBoundary(t *testing.T) {
	for _, mode := range []string{"nil tx", "unregistered", "missing entry", "wrong ref"} {
		t.Run(mode, func(t *testing.T) {
			ctx, db, port := outsiderShow(t)
			if mode == "unregistered" {
				port = NewShowEntries(dal4calendarius.ManagingExtension{ID: "unregistered", Title: "Unregistered"})
			}
			if mode == "missing entry" {
				require.NoError(t, inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
					return tx.Delete(ctx, dbo4calendarius.NewHappeningKey(testShowRef.SpaceID, testShowRef.ShowID))
				}))
			}
			require.NoError(t, inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
				strict := &callerPlanTx{ReadwriteTransaction: tx}
				var supplied dal.ReadwriteTransaction = strict
				if mode == "nil tx" {
					supplied = nil
				}
				ref := testShowRef
				if mode == "wrong ref" {
					ref.ShowID = "sh_bbbbbbbbbbbbbbbbbbbb"
				}
				proof := &invitationRemovalProof{tx: supplied}
				got, err := port.PrepareRemoveCallerInvitationOutcomeInTx(ctx, supplied, ref, outsiderUser, proof)
				require.Error(t, err)
				require.Equal(t, ShowCallerInvitationRemovalOutcome{}, got)
				require.Zero(t, strict.writes)
				require.Zero(t, proof.calls)
				return nil
			}))
		})
	}
}
