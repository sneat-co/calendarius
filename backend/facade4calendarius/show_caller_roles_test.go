package facade4calendarius

import (
	"context"
	"errors"
	"reflect"
	"testing"

	"github.com/dal-go/dalgo/dal"
	"github.com/dal-go/record"
	"github.com/dal-go/record/update"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-core-modules/linkage/dbo4linkage"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-ext-contracts/contactus/contactusmodels/briefs4contactus"
	"github.com/sneat-co/sneat-ext-contracts/contactus/contactusmodels/const4contactus"
	"github.com/sneat-co/sneat-ext-contracts/contactus/dal4contactus"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type callerProof struct {
	tx    dal.ReadwriteTransaction
	err   error
	calls int
}

func (p *callerProof) verify(tx dal.ReadwriteTransaction, ref ShowEntryRef, uid string) error {
	p.calls++
	if tx != p.tx || ref != testShowRef || uid != outsiderUser {
		return errors.New("wrong verification context")
	}
	return p.err
}
func (p *callerProof) VerifyCallerInvitation(_ context.Context, tx dal.ReadwriteTransaction, ref ShowEntryRef, uid string) error {
	return p.verify(tx, ref, uid)
}
func (p *callerProof) VerifyCallerEnd(_ context.Context, tx dal.ReadwriteTransaction, ref ShowEntryRef, uid string) error {
	return p.verify(tx, ref, uid)
}

type callerPlanTx struct {
	dal.ReadwriteTransaction
	writes int
	fail   bool
}

func (x *callerPlanTx) Get(ctx context.Context, r record.Record) error {
	if x.writes > 0 {
		panic("read after write")
	}
	return x.ReadwriteTransaction.Get(ctx, r)
}
func (x *callerPlanTx) ExecuteQueryToRecordsReader(ctx context.Context, q dal.Query) (dal.RecordsReader, error) {
	if x.writes > 0 {
		panic("query after write")
	}
	return x.ReadwriteTransaction.ExecuteQueryToRecordsReader(ctx, q)
}
func (x *callerPlanTx) Update(ctx context.Context, k *record.Key, u []update.Update, p ...dal.Precondition) error {
	x.writes++
	if x.fail {
		return errors.New("write failed")
	}
	return x.ReadwriteTransaction.Update(ctx, k, u, p...)
}

func TestPreparedCallerLifecyclePreservesRolesAndStamps(t *testing.T) {
	ctx, db, port := newReaderShow(t)
	addBoundContact(t, ctx, db, outsiderContact, outsiderUser)
	grantShowRoles(t, ctx, roleOf(readerHost, "host"))
	run := func(prepare func(dal.ReadwriteTransaction) (*PreparedShowCaller, error)) {
		require.NoError(t, inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
			strict := &callerPlanTx{ReadwriteTransaction: tx}
			plan, err := prepare(strict)
			require.NoError(t, err)
			require.Equal(t, 0, strict.writes)
			require.NoError(t, plan.Apply(ctx))
			writes := strict.writes
			require.NoError(t, plan.Apply(ctx))
			require.Equal(t, writes, strict.writes)
			return nil
		}))
	}
	run(func(tx dal.ReadwriteTransaction) (*PreparedShowCaller, error) {
		return port.PrepareShowCallerInTx(ctx, tx, testShowRef, readerUser(readerHost), outsiderUser)
	})
	original := readShowEntry(t, ctx, db).Related["contactus"]["contacts"][outsiderContact].RolesOfItem["caller"]
	require.NotNil(t, original)
	run(func(tx dal.ReadwriteTransaction) (*PreparedShowCaller, error) {
		return port.PrepareShowCallerInTx(ctx, tx, testShowRef, readerUser(readerHost), outsiderUser)
	})
	assert.Equal(t, original, readShowEntry(t, ctx, db).Related["contactus"]["contacts"][outsiderContact].RolesOfItem["caller"])
	run(func(tx dal.ReadwriteTransaction) (*PreparedShowCaller, error) {
		return port.PrepareAcceptCallerInTx(ctx, tx, testShowRef, outsiderUser, &callerProof{tx: tx})
	})
	roles, err := port.ShowEntryRoles(ctx, db, testShowRef, outsiderUser)
	require.NoError(t, err)
	assert.Empty(t, roles, "ordinary member reader retains its member-only scope")
	outsider, err := port.ReadShowOutsiderRoomAccess(ctx, db, testShowRef, outsiderUser)
	require.NoError(t, err)
	require.True(t, outsider.Outsider)
	assert.Equal(t, []string{"caller", "speaker"}, outsider.Roles)
	// Unrelated relationship data is preserved, even when it belongs to this caller.
	rewriteShowEntry(t, ctx, db, func(e *dbo4calendarius.HappeningDbo) {
		item := e.Related["contactus"]["contacts"][outsiderContact]
		item.Note = "retain"
		item.RolesOfItem["host"] = item.RolesOfItem["caller"]
		item.RolesOfItem["moderator"] = item.RolesOfItem["caller"]
		item.RolesOfItem["follow-upper"] = item.RolesOfItem["caller"]
		item.RolesOfItem["participant"] = item.RolesOfItem["caller"]
	})
	before := readShowEntry(t, ctx, db)
	run(func(tx dal.ReadwriteTransaction) (*PreparedShowCaller, error) {
		return port.PrepareEndCallerInTx(ctx, tx, testShowRef, outsiderUser, &callerProof{tx: tx})
	})
	after := readShowEntry(t, ctx, db)
	item := after.Related["contactus"]["contacts"][outsiderContact]
	require.NotNil(t, item)
	assert.Equal(t, "retain", item.Note)
	assert.Nil(t, item.RolesOfItem["caller"])
	assert.Nil(t, item.RolesOfItem["speaker"])
	for _, role := range []string{"host", "moderator", "follow-upper", "participant"} {
		assert.Equal(t, before.Related["contactus"]["contacts"][outsiderContact].RolesOfItem[role], item.RolesOfItem[role])
	}
	assert.Equal(t, before.RelatedIDs, after.RelatedIDs)
	assert.Equal(t, before.UserIDs, after.UserIDs)
	run(func(tx dal.ReadwriteTransaction) (*PreparedShowCaller, error) {
		return port.PrepareEndCallerInTx(ctx, tx, testShowRef, outsiderUser, &callerProof{tx: tx})
	})
	assert.Equal(t, after, readShowEntry(t, ctx, db))
}

func TestPreparedCallerEndRetainsLastRelationship(t *testing.T) {
	ctx, db, port := outsiderShow(t)
	require.NoError(t, inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		plan, err := port.PrepareEndCallerInTx(ctx, tx, testShowRef, outsiderUser, &callerProof{tx: tx})
		if err != nil {
			return err
		}
		return plan.Apply(ctx)
	}))
	item := readShowEntry(t, ctx, db).Related["contactus"]["contacts"][outsiderContact]
	require.NotNil(t, item)
	assert.Empty(t, item.RolesOfItem)
}

func TestPreparedCallerAuthorization(t *testing.T) {
	for _, mode := range []string{"member host", "outsider host", "owner", "moderator", "spectator", "orphan actor", "orphan target", "split target", "no caller", "proof failure", "nil proof", "canceled"} {
		t.Run(mode, func(t *testing.T) {
			ctx, db, port := newReaderShow(t)
			addBoundContact(t, ctx, db, outsiderContact, outsiderUser)
			actor := readerUser(readerHost)
			switch mode {
			case "owner":
				actor = pricesTestUserID
			case "moderator":
				grantShowRoles(t, ctx, roleOf(readerHost, "moderator"))
			case "spectator":
			case "outsider host":
				addBoundContact(t, ctx, db, "externalhost", "externalhostuser")
				actor = "externalhostuser"
				grantShowRoles(t, ctx, roleOf("externalhost", "caller"))
				rewriteShowEntry(t, ctx, db, func(e *dbo4calendarius.HappeningDbo) {
					e.UserIDs = append(e.UserIDs, actor)
					r := e.Related["contactus"]["contacts"]["externalhost"].RolesOfItem
					r["host"] = r["caller"]
				})
			default:
				grantShowRoles(t, ctx, roleOf(readerHost, "host"))
			}
			switch mode {
			case "orphan actor":
				require.NoError(t, inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
					return seedContactDoc(ctx, tx, "orphan", actor, "active", "member")
				}))
			case "orphan target":
				require.NoError(t, inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
					return seedContactDoc(ctx, tx, "orphan", outsiderUser, "active")
				}))
			case "split target":
				rewriteContacts(t, ctx, db, func(b map[string]*briefs4contactus.ContactBrief) { b[outsiderContact].UserID = "someoneelse" }, nil)
			case "canceled":
				require.NoError(t, inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
					return port.CancelShowEntryBySystem(ctx, tx, testShowRef, "no_start")
				}))
			}
			before := readShowEntry(t, ctx, db)
			err := inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
				var plan *PreparedShowCaller
				var err error
				if mode == "no caller" || mode == "proof failure" || mode == "nil proof" {
					proof := &callerProof{tx: tx, err: errors.New("unsafe invitation")}
					if mode == "nil proof" {
						plan, err = port.PrepareAcceptCallerInTx(ctx, tx, testShowRef, outsiderUser, nil)
					} else {
						plan, err = port.PrepareAcceptCallerInTx(ctx, tx, testShowRef, outsiderUser, proof)
					}
				} else {
					plan, err = port.PrepareShowCallerInTx(ctx, tx, testShowRef, actor, outsiderUser)
				}
				if err != nil {
					return err
				}
				return plan.Apply(ctx)
			})
			allowed := mode == "member host" || mode == "outsider host" || mode == "owner"
			if allowed {
				require.NoError(t, err)
			} else {
				require.Error(t, err)
				assert.Equal(t, before, readShowEntry(t, ctx, db))
			}
		})
	}
}

func TestPreparedCallerRollbackAndApplyFailure(t *testing.T) {
	for _, op := range []string{"prompt", "accept", "end"} {
		for _, fail := range []bool{false, true} {
			t.Run(op+fmtBool(fail), func(t *testing.T) {
				ctx, db, port := outsiderShow(t)
				if op == "accept" {
					rewriteShowEntry(t, ctx, db, func(e *dbo4calendarius.HappeningDbo) {
						delete(e.Related["contactus"]["contacts"][outsiderContact].RolesOfItem, "speaker")
					})
				}
				before := readShowEntry(t, ctx, db)
				err := inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
					strict := &callerPlanTx{ReadwriteTransaction: tx, fail: fail}
					var plan *PreparedShowCaller
					var err error
					switch op {
					case "prompt":
						plan, err = port.PrepareShowCallerInTx(ctx, strict, testShowRef, pricesTestUserID, readerUser(readerMember))
					case "accept":
						// The fixture has caller entitlement only, so this writes speaker.
						plan, err = port.PrepareAcceptCallerInTx(ctx, strict, testShowRef, outsiderUser, &callerProof{tx: strict})
					default:
						plan, err = port.PrepareEndCallerInTx(ctx, strict, testShowRef, outsiderUser, &callerProof{tx: strict})
					}
					if err != nil {
						return err
					}
					first := plan.Apply(ctx)
					second := plan.Apply(ctx)
					require.Equal(t, first, second)
					if first != nil {
						return first
					}
					return strict.Update(ctx, dbo4calendarius.NewHappeningKey(testShowRef.SpaceID, "missing"), []update.Update{update.ByFieldName("title", "not persisted")})
				})
				require.Error(t, err)
				assert.True(t, reflect.DeepEqual(before, readShowEntry(t, ctx, db)))
			})
		}
	}
}
func fmtBool(v bool) string {
	if v {
		return "/apply"
	}
	return "/later"
}

func TestPreparedCallerProofFailureWithEntitlement(t *testing.T) {
	ctx, db, port := outsiderShow(t)
	before := readShowEntry(t, ctx, db)
	for _, end := range []bool{false, true} {
		err := inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
			proof := &callerProof{tx: tx, err: errors.New("stale product state")}
			var err error
			if end {
				_, err = port.PrepareEndCallerInTx(ctx, tx, testShowRef, outsiderUser, proof)
			} else {
				_, err = port.PrepareAcceptCallerInTx(ctx, tx, testShowRef, outsiderUser, proof)
			}
			assert.Equal(t, 1, proof.calls)
			return err
		})
		require.Error(t, err)
	}
	assert.Equal(t, before, readShowEntry(t, ctx, db))
}

func TestPreparedCallerConcurrentDemotion(t *testing.T) {
	ctx, db, port := newReaderShow(t)
	addBoundContact(t, ctx, db, outsiderContact, outsiderUser)
	grantShowRoles(t, ctx, roleOf(readerHost, "host"))
	concurrentCtx := ctx
	attempts := 0
	err := inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		attempts++
		plan, err := port.PrepareShowCallerInTx(ctx, tx, testShowRef, readerUser(readerHost), outsiderUser)
		if err != nil {
			return err
		}
		if attempts == 1 {
			rewriteShowEntry(t, concurrentCtx, db, func(e *dbo4calendarius.HappeningDbo) {
				delete(e.Related["contactus"]["contacts"][readerHost].RolesOfItem, "host")
			})
		}
		return plan.Apply(ctx)
	})
	require.ErrorIs(t, err, ErrShowCallerDenied)
	assert.GreaterOrEqual(t, attempts, 2)
	assert.NotContains(t, readShowEntry(t, ctx, db).UserIDs, outsiderUser)
}

func TestPreparedCallerConcurrentOrphan(t *testing.T) {
	ctx, db, port := newReaderShow(t)
	addBoundContact(t, ctx, db, outsiderContact, outsiderUser)
	concurrentCtx := ctx
	attempts := 0
	err := inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		attempts++
		plan, err := port.PrepareShowCallerInTx(ctx, tx, testShowRef, pricesTestUserID, outsiderUser)
		if err != nil {
			return err
		}
		if attempts == 1 {
			require.NoError(t, inTx(concurrentCtx, db, func(ctx context.Context, other dal.ReadwriteTransaction) error {
				return seedContactDoc(ctx, other, "neworphan", outsiderUser, "active")
			}))
		}
		return plan.Apply(ctx)
	})
	require.ErrorIs(t, err, ErrShowCallerDenied)
	assert.GreaterOrEqual(t, attempts, 2)
	assert.NotContains(t, readShowEntry(t, ctx, db).UserIDs, outsiderUser)
}

type failedCallerTx struct {
	dal.ReadwriteTransaction
	failKey      string
	failure      error
	queryFailure bool
}

func (x failedCallerTx) Get(ctx context.Context, r record.Record) error {
	if r.Key().String() == x.failKey {
		return x.failure
	}
	return x.ReadwriteTransaction.Get(ctx, r)
}
func (x failedCallerTx) ExecuteQueryToRecordsReader(ctx context.Context, q dal.Query) (dal.RecordsReader, error) {
	if x.queryFailure {
		return nil, x.failure
	}
	return x.ReadwriteTransaction.ExecuteQueryToRecordsReader(ctx, q)
}

func TestPreparedCallerReadFailures(t *testing.T) {
	for _, op := range []string{"prompt", "accept", "end"} {
		for _, key := range []string{"entry", "space", "module", "contact", "query"} {
			t.Run(op+"/"+key, func(t *testing.T) {
				ctx, db, port := outsiderShow(t)
				before := readShowEntry(t, ctx, db)
				failure := errors.New("read unavailable")
				err := inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
					keys := map[string]string{"entry": dbo4calendarius.NewHappeningKey(testShowRef.SpaceID, testShowRef.ShowID).String(), "space": dbo4spaceus.NewSpaceKey(testShowRef.SpaceID).String(), "module": coretypes.NewSpaceModuleKey(testShowRef.SpaceID, const4contactus.ExtensionID).String(), "contact": dal4contactus.NewContactKey(testShowRef.SpaceID, outsiderContact).String()}
					failed := failedCallerTx{ReadwriteTransaction: tx, failKey: keys[key], failure: failure, queryFailure: key == "query" || (op == "end" && key == "contact")}
					switch op {
					case "prompt":
						_, err := port.PrepareShowCallerInTx(ctx, failed, testShowRef, pricesTestUserID, outsiderUser)
						return err
					case "accept":
						_, err := port.PrepareAcceptCallerInTx(ctx, failed, testShowRef, outsiderUser, &callerProof{tx: failed})
						return err
					default:
						_, err := port.PrepareEndCallerInTx(ctx, failed, testShowRef, outsiderUser, &callerProof{tx: failed})
						return err
					}
				})
				require.ErrorIs(t, err, failure)
				assert.Equal(t, before, readShowEntry(t, ctx, db))
			})
		}
	}
}

func TestPreparedCallerInvalidIdentityAndBoundary(t *testing.T) {
	for _, mode := range []string{"empty actor", "empty target", "duplicate brief", "bad contact key", "inactive", "split document", "member brief missingrole", "member document missingrole", "excluded outsider", "stale member outsider", "missing entry", "unregistered", "canceled accept", "end nil proof", "end missing identity"} {
		t.Run(mode, func(t *testing.T) {
			ctx, db, port := outsiderShow(t)
			actor, target := pricesTestUserID, outsiderUser
			switch mode {
			case "empty actor":
				actor = ""
			case "empty target", "end missing identity":
				target = ""
			case "duplicate brief":
				addBoundContact(t, ctx, db, "another", outsiderUser)
			case "bad contact key":
				rewriteContacts(t, ctx, db, func(b map[string]*briefs4contactus.ContactBrief) {
					b["bad-contact"] = b[outsiderContact]
					delete(b, outsiderContact)
				}, nil)
			case "inactive", "split document", "member document missingrole", "stale member outsider":
				id, uid, status := outsiderContact, outsiderUser, "active"
				var roles []string
				switch mode {
				case "inactive":
					status = "archived"
				case "split document":
					uid = "anotheruser"
				case "member document missingrole":
					id = "cowner"
					uid = pricesTestUserID
				case "stale member outsider":
					roles = []string{"member"}
				}
				require.NoError(t, inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
					return seedContactDoc(ctx, tx, id, uid, status, roles...)
				}))
			case "member brief missingrole":
				rewriteContacts(t, ctx, db, func(b map[string]*briefs4contactus.ContactBrief) { b["cowner"].Roles = nil }, nil)
			case "excluded outsider":
				rewriteContacts(t, ctx, db, func(b map[string]*briefs4contactus.ContactBrief) { b[outsiderContact].Roles = []string{"excluded"} }, nil)
			case "missing entry":
				require.NoError(t, inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
					return tx.Delete(ctx, dbo4calendarius.NewHappeningKey(testShowRef.SpaceID, testShowRef.ShowID))
				}))
			case "unregistered":
				port = NewShowEntries(dal4calendarius.ManagingExtension{ID: "unregistered", Title: "Unregistered"})
			case "canceled accept":
				require.NoError(t, inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
					return port.CancelShowEntryBySystem(ctx, tx, testShowRef, "no_start")
				}))
			}
			err := inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
				switch mode {
				case "canceled accept":
					_, err := port.PrepareAcceptCallerInTx(ctx, tx, testShowRef, target, &callerProof{tx: tx})
					return err
				case "end nil proof":
					_, err := port.PrepareEndCallerInTx(ctx, tx, testShowRef, target, nil)
					return err
				case "end missing identity":
					_, err := port.PrepareEndCallerInTx(ctx, tx, testShowRef, target, &callerProof{tx: tx})
					return err
				default:
					_, err := port.PrepareShowCallerInTx(ctx, tx, testShowRef, actor, target)
					return err
				}
			})
			require.Error(t, err)
		})
	}
	ctx, _, port := newReaderShow(t)
	_, err := port.PrepareShowCallerInTx(ctx, nil, testShowRef, "host", "caller")
	require.Error(t, err)
	var nilPlan *PreparedShowCaller
	require.Error(t, nilPlan.Apply(ctx))
	require.Error(t, (&PreparedShowCaller{}).Apply(ctx))
}

func TestPreparedCallerInvalidLinkageCommand(t *testing.T) {
	ctx, db, port := outsiderShow(t)
	before := readShowEntry(t, ctx, db)
	err := inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		prepared, err := port.readShowRoleContext(ctx, tx, testShowRef, ErrShowCallerDenied, true)
		if err != nil {
			return err
		}
		_, err = prepared.plan(ctx, tx, outsiderUser, outsiderUser, outsiderContact, " caller", false)
		return err
	})
	require.Error(t, err)
	assert.Equal(t, before, readShowEntry(t, ctx, db))
}

func TestReadShowCallerAccess(t *testing.T) {
	for _, mode := range []string{"caller", "host", "moderator", "owner", "unlisted", "demoted", "rebound", "orphan", "read error"} {
		t.Run(mode, func(t *testing.T) {
			ctx, db, port := outsiderShow(t)
			uid := outsiderUser
			switch mode {
			case "host", "moderator":
				rewriteShowEntry(t, ctx, db, func(e *dbo4calendarius.HappeningDbo) {
					r := e.Related["contactus"]["contacts"][outsiderContact].RolesOfItem
					r[mode] = r["caller"]
				})
			case "owner":
				uid = pricesTestUserID
			case "unlisted":
				rewriteShowEntry(t, ctx, db, func(e *dbo4calendarius.HappeningDbo) { e.UserIDs = []string{pricesTestUserID} })
			case "demoted":
				uid = readerUser(readerHost)
				grantShowRoles(t, ctx, roleOf(readerHost, "host"))
				rewriteShowEntry(t, ctx, db, func(e *dbo4calendarius.HappeningDbo) {
					delete(e.Related["contactus"]["contacts"][readerHost].RolesOfItem, "host")
				})
			case "rebound":
				require.NoError(t, inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
					return seedContactDoc(ctx, tx, outsiderContact, "someoneelse", "active")
				}))
			case "orphan":
				require.NoError(t, inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
					return seedContactDoc(ctx, tx, "orphan", outsiderUser, "active")
				}))
			}
			before := readShowEntry(t, ctx, db)
			err := db.RunReadonlyTransaction(ctx, func(ctx context.Context, tx dal.ReadTransaction) error {
				var getter dal.ReadSession = tx
				if mode == "read error" {
					getter = &failingGetter{ReadSession: tx, failOn: dbo4calendarius.NewHappeningKey(testShowRef.SpaceID, testShowRef.ShowID).String(), err: errors.New("read failed")}
				}
				access, err := port.ReadShowCallerAccess(ctx, getter, testShowRef, uid)
				denied := mode == "unlisted" || mode == "rebound" || mode == "orphan" || mode == "read error"
				if denied {
					require.Error(t, err)
					assert.Empty(t, access.ContactID)
					return nil
				}
				require.NoError(t, err)
				assert.NotEmpty(t, access.ContactID)
				assert.Equal(t, mode == "host" || mode == "owner", access.CanHost)
				if mode == "caller" {
					assert.Equal(t, []string{"caller", "speaker"}, access.Roles)
				}
				return nil
			})
			require.NoError(t, err)
			assert.Equal(t, before, readShowEntry(t, ctx, db))
		})
	}
}

func TestPreparedCallerEndArchiveFacts(t *testing.T) {
	for _, mode := range []string{"archived", "deleted status", "excluded", "inactive brief", "active missing brief", "rebound", "contradictory brief", "duplicate actual", "duplicate brief", "missing actual", "missing relation"} {
		t.Run(mode, func(t *testing.T) {
			ctx, db, port := outsiderShow(t)
			if mode == "archived" || mode == "deleted status" || mode == "active missing brief" {
				status := "archived"
				if mode == "deleted status" {
					status = "deleted"
				}
				if mode == "active missing brief" {
					status = "active"
				}
				// Owning set_contact_status.go removes the brief on Archived/Deleted,
				// retaining the actual document and user binding. Reproduce those facts.
				rewriteContacts(t, ctx, db, func(b map[string]*briefs4contactus.ContactBrief) { delete(b, outsiderContact) }, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
					return seedContactDoc(ctx, tx, outsiderContact, outsiderUser, status)
				})
			}
			switch mode {
			case "excluded":
				rewriteContacts(t, ctx, db, func(b map[string]*briefs4contactus.ContactBrief) { b[outsiderContact].Roles = []string{"excluded"} }, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
					return seedContactDoc(ctx, tx, outsiderContact, outsiderUser, "active", "excluded")
				})
			case "inactive brief":
				require.NoError(t, inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
					return seedContactDoc(ctx, tx, outsiderContact, outsiderUser, "archived")
				}))
			case "rebound":
				require.NoError(t, inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
					return seedContactDoc(ctx, tx, outsiderContact, "anotheruser", "active")
				}))
			case "contradictory brief":
				rewriteContacts(t, ctx, db, func(b map[string]*briefs4contactus.ContactBrief) { b[outsiderContact].UserID = "anotheruser" }, nil)
			case "duplicate actual":
				require.NoError(t, inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
					return seedContactDoc(ctx, tx, "orphan", outsiderUser, "active")
				}))
			case "duplicate brief":
				rewriteContacts(t, ctx, db, func(b map[string]*briefs4contactus.ContactBrief) { copy := *b[outsiderContact]; b["another"] = &copy }, nil)
			case "missing actual":
				require.NoError(t, inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
					return tx.Delete(ctx, dal4contactus.NewContactKey(testShowRef.SpaceID, outsiderContact))
				}))
			case "missing relation":
				rewriteShowEntry(t, ctx, db, func(e *dbo4calendarius.HappeningDbo) {
					delete(e.Related["contactus"]["contacts"], outsiderContact)
					dbo4linkage.UpdateRelatedIDs(testShowRef.SpaceID, &e.WithRelated, &e.WithRelatedIDs)
				})
			}
			before := readShowEntry(t, ctx, db)
			err := inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
				plan, err := port.PrepareEndCallerInTx(ctx, tx, testShowRef, outsiderUser, &callerProof{tx: tx})
				if err != nil {
					return err
				}
				return plan.Apply(ctx)
			})
			allowed := mode == "archived" || mode == "deleted status" || mode == "excluded" || mode == "inactive brief"
			if allowed {
				require.NoError(t, err)
				item := readShowEntry(t, ctx, db).Related["contactus"]["contacts"][outsiderContact]
				require.NotNil(t, item)
				assert.Empty(t, item.RolesOfItem)
				_, err = port.ReadShowCallerAccess(ctx, db, testShowRef, outsiderUser)
				require.Error(t, err, "removal evidence grants no access")
			} else {
				require.Error(t, err)
				assert.Equal(t, before, readShowEntry(t, ctx, db))
			}
		})
	}
}

type endQueryTx struct {
	dal.ReadwriteTransaction
	row record.Record
}

func (x endQueryTx) ExecuteQueryToRecordsReader(context.Context, dal.Query) (dal.RecordsReader, error) {
	return dal.NewRecordsReader([]record.Record{x.row}), nil
}
func TestPreparedCallerEndRejectsMalformedQueryIdentity(t *testing.T) {
	for _, mode := range []string{"bad id", "wrong user", "wrong space"} {
		t.Run(mode, func(t *testing.T) {
			ctx, db, port := outsiderShow(t)
			err := inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
				id, uid, space := outsiderContact, outsiderUser, testShowRef.SpaceID
				switch mode {
				case "bad id":
					id = "bad-contact"
				case "wrong user":
					uid = "anotheruser"
				case "wrong space":
					space = "otherspace"
				}
				key := record.NewKeyWithParentAndID(coretypes.NewSpaceModuleKey(space, const4contactus.ExtensionID), const4contactus.ContactsCollection, id)
				wrapped := endQueryTx{ReadwriteTransaction: tx, row: record.NewRecordWithData(key, &contactDocProjection{UserID: uid})}
				_, err := port.PrepareEndCallerInTx(ctx, wrapped, testShowRef, outsiderUser, &callerProof{tx: wrapped})
				return err
			})
			require.ErrorIs(t, err, ErrShowCallerDenied)
		})
	}
}

func TestCallerAccessStopsWhenOriginalSpaceClosesButConsentCleanupCanFinish(t *testing.T) {
	for _, status := range []string{"archived", "deleted"} {
		for _, operation := range []string{"turn end", "withdrawn invitation"} {
			t.Run(status+"/"+operation, func(t *testing.T) {
				ctx, db, port := outsiderShow(t)
				require.NoError(t, inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
					return tx.Update(ctx, dbo4spaceus.NewSpaceEntry(testShowRef.SpaceID).Key, []update.Update{update.ByFieldName("status", status)})
				}))
				require.NoError(t, inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
					_, err := port.ReadShowRoomRoster(ctx, tx, testShowRef)
					require.ErrorIs(t, err, ErrShowCallerDenied)
					_, err = port.ReadShowCallerAccess(ctx, tx, testShowRef, outsiderUser)
					require.ErrorIs(t, err, ErrShowCallerDenied)
					_, err = port.PrepareShowCallerInTx(ctx, tx, testShowRef, pricesTestUserID, outsiderUser)
					require.ErrorIs(t, err, ErrShowCallerDenied)
					_, err = port.PrepareAcceptCallerInTx(ctx, tx, testShowRef, outsiderUser, &callerProof{tx: tx})
					require.ErrorIs(t, err, ErrShowCallerDenied)
					if operation == "turn end" {
						out, err := port.PrepareEndCallerOutcomeInTx(ctx, tx, testShowRef, outsiderUser, &callerProof{tx: tx})
						require.NoError(t, err)
						require.NotNil(t, out.Plan)
						return out.Plan.Apply(ctx)
					}
					out, err := port.PrepareRemoveCallerInvitationOutcomeInTx(ctx, tx, testShowRef, outsiderUser, &invitationRemovalProof{tx: tx})
					require.NoError(t, err)
					require.NotNil(t, out.Plan)
					return out.Plan.Apply(ctx)
				}))
				item := readShowEntry(t, ctx, db).Related["contactus"]["contacts"][outsiderContact]
				require.NotContains(t, item.RolesOfItem, "caller")
				require.NotContains(t, item.RolesOfItem, "speaker")
			})
		}
	}
}
