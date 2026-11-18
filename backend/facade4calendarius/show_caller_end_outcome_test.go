package facade4calendarius

import (
	"context"
	"errors"
	"fmt"
	"github.com/dal-go/dalgo/dal"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-ext-contracts/contactus/contactusmodels/briefs4contactus"
	"github.com/sneat-co/sneat-ext-contracts/contactus/contactusmodels/const4contactus"
	"github.com/sneat-co/sneat-ext-contracts/contactus/dal4contactus"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestCallerEndOutcomeIdentityFactsAndProof(t *testing.T) {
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
					proof := &callerProof{tx: strict}
					if failProof {
						proof.err = ErrShowCallerDenied
					}
					got, err := port.PrepareEndCallerOutcomeInTx(ctx, strict, testShowRef, outsiderUser, proof)
					require.Equal(t, 1, proof.calls)
					assert.Zero(t, strict.writes)
					if failProof {
						require.ErrorIs(t, err, ErrShowCallerDenied)
						assert.Equal(t, ShowCallerEndOutcome{}, got)
					} else {
						require.NoError(t, err)
						assert.Equal(t, mode != "valid", got.IdentityUnavailable)
						if mode == "valid" {
							require.NotNil(t, got.Plan)
						} else {
							assert.Nil(t, got.Plan)
						}
					}
					plan, legacyErr := port.PrepareEndCallerInTx(ctx, strict, testShowRef, outsiderUser, proof)
					if failProof || mode != "valid" {
						require.ErrorIs(t, legacyErr, ErrShowCallerDenied)
						assert.Nil(t, plan)
					} else {
						require.NoError(t, legacyErr)
						require.NotNil(t, plan)
					}
					assert.Zero(t, strict.writes)
					return nil
				}))
				assert.Equal(t, before, readShowEntry(t, ctx, db))
			})
		}
	}
}

func TestCallerEndOutcomeReadFailuresAreNotIdentityFacts(t *testing.T) {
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
					proof := &callerProof{tx: broken}
					got, err := port.PrepareEndCallerOutcomeInTx(ctx, broken, testShowRef, outsiderUser, proof)
					require.ErrorIs(t, err, fault)
					assert.Equal(t, ShowCallerEndOutcome{}, got)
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

func TestCallerEndOutcomeRejectsMissingCapabilityAndCaller(t *testing.T) {
	ctx, db, port := outsiderShow(t)
	require.NoError(t, inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		for _, uid := range []string{"", outsiderUser} {
			proof := &callerProof{tx: tx}
			var verifier CallerEndVerifier = proof
			if uid != "" {
				verifier = nil
			}
			got, err := port.PrepareEndCallerOutcomeInTx(ctx, tx, testShowRef, uid, verifier)
			require.ErrorIs(t, err, ErrShowCallerDenied)
			assert.Equal(t, ShowCallerEndOutcome{}, got)
			assert.Zero(t, proof.calls)
		}
		return nil
	}))
}
