// Copyright 2026 Sneat.co
package facade4calendarius

import (
	"context"
	"errors"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-ext-contracts/contactus/contactusmodels/briefs4contactus"
	"slices"
	"testing"

	"github.com/dal-go/dalgo/dal"
	"github.com/dal-go/record"
	"github.com/dal-go/record/update"

	"github.com/stretchr/testify/require"
)

func grantMemberStaff(ctx context.Context, db dal.DB, port *ShowEntries, actor, contact, role string) error {
	return inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		p, err := port.PrepareShowStaffRoleInTx(ctx, tx, testShowRef, actor, contact, role)
		if err != nil {
			return err
		}
		return p.Apply(ctx)
	})
}

func TestPreparedMemberStaffUsesCalendarGrantRules(t *testing.T) {
	ctx, db, port := newReaderShow(t)
	addBoundContact(t, ctx, db, outsiderContact, outsiderUser)
	addBoundContact(t, ctx, db, "unregistered", "")
	for _, role := range []string{"host", "moderator", "follow-upper"} {
		require.ErrorIs(t, grantMemberStaff(ctx, db, port, pricesTestUserID, outsiderContact, role), ErrShowStaffGrantDenied)
		require.ErrorIs(t, grantMemberStaff(ctx, db, port, pricesTestUserID, "unregistered", role), ErrShowStaffGrantDenied)
		require.ErrorIs(t, grantMemberStaff(ctx, db, port, outsiderUser, readerMember, role), ErrShowStaffGrantDenied)
	}
	require.NoError(t, grantMemberStaff(ctx, db, port, pricesTestUserID, readerHost, "host"))
	require.NoError(t, grantMemberStaff(ctx, db, port, readerUser(readerHost), readerModerator, "moderator"))
	require.ErrorIs(t, grantMemberStaff(ctx, db, port, readerUser(readerModerator), readerMember, "follow-upper"), ErrShowStaffGrantDenied)
	require.ErrorIs(t, grantMemberStaff(ctx, db, port, readerUser(readerHost), readerMember, "host"), ErrShowStaffGrantDenied)
	rewriteShowEntry(t, ctx, db, func(entry *dbo4calendarius.HappeningDbo) {
		entry.UserIDs = slices.DeleteFunc(entry.UserIDs, func(uid string) bool { return uid == readerUser(readerMember) })
	})
	require.NoError(t, grantMemberStaff(ctx, db, port, readerUser(readerHost), readerMember, "follow-upper"))
	first := readShowEntry(t, ctx, db)
	require.Contains(t, first.UserIDs, readerUser(readerMember))
	require.Equal(t, readerUser(readerHost), roleKey(first.Related, readerMember, "follow-upper").Created.By)
	require.NoError(t, grantMemberStaff(ctx, db, port, pricesTestUserID, readerMember, "follow-upper"))
	require.Equal(t, first, readShowEntry(t, ctx, db))
	require.NotContains(t, first.UserIDs, outsiderUser)
	roles, err := port.ShowEntryRoles(ctx, db, testShowRef, readerUser(readerMember))
	require.NoError(t, err)
	require.Equal(t, []string{"follow-upper"}, roles)
}

type observedStaffTx struct {
	dal.ReadwriteTransaction
	writes int
	fail   error
}

func (x *observedStaffTx) Update(ctx context.Context, key *record.Key, updates []update.Update, cond ...dal.Precondition) error {
	x.writes++
	if x.fail != nil {
		return x.fail
	}
	return x.ReadwriteTransaction.Update(ctx, key, updates, cond...)
}
func TestPreparedMemberStaffRollbackAndRetry(t *testing.T) {
	ctx, db, port := newReaderShow(t)
	before := readShowEntry(t, ctx, db)
	failure := errors.New("storage unavailable")
	for _, duringApply := range []bool{false, true} {
		err := inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
			observed := &observedStaffTx{ReadwriteTransaction: tx}
			plan, err := port.PrepareShowStaffRoleInTx(ctx, observed, testShowRef, pricesTestUserID, readerMember, "follow-upper")
			require.NoError(t, err)
			require.Zero(t, observed.writes)
			if duringApply {
				observed.fail = failure
			}
			first := plan.Apply(ctx)
			copied := *plan
			require.Equal(t, first, copied.Apply(ctx))
			if duringApply {
				require.Equal(t, 1, observed.writes)
				require.ErrorIs(t, first, failure)
			} else {
				require.Equal(t, 2, observed.writes)
				require.NoError(t, first)
			}
			return failure
		})
		require.ErrorIs(t, err, failure)
		require.Equal(t, before, readShowEntry(t, ctx, db))
	}
	require.NoError(t, grantMemberStaff(ctx, db, port, pricesTestUserID, readerMember, "follow-upper"))
}

func TestPreparedMemberStaffRejectsStaleOrAmbiguousIdentity(t *testing.T) {
	ctx, db, port := newReaderShow(t)
	before := readShowEntry(t, ctx, db)
	// Orphan actual contact also claims the target, without a matching directory brief.
	require.NoError(t, inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return seedContactDoc(ctx, tx, "orphan", readerUser(readerMember), "active", "member")
	}))
	require.ErrorIs(t, grantMemberStaff(ctx, db, port, pricesTestUserID, readerMember, "follow-upper"), ErrShowStaffGrantDenied)
	require.Equal(t, before, readShowEntry(t, ctx, db))
	require.ErrorIs(t, grantMemberStaff(ctx, db, port, pricesTestUserID, "bad/id", "follow-upper"), ErrShowStaffGrantDenied)
	require.ErrorIs(t, grantMemberStaff(ctx, db, port, pricesTestUserID, readerMember, "caller"), ErrShowStaffGrantDenied)
	require.NoError(t, inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return port.CancelShowEntry(ctx, tx, pricesTestUserID, testShowRef, "show cancelled")
	}))
	require.ErrorIs(t, grantMemberStaff(ctx, db, port, pricesTestUserID, readerHost, "host"), ErrShowStaffGrantDenied)
	var nilPlan *PreparedShowStaffRole
	require.ErrorIs(t, nilPlan.Apply(ctx), ErrShowStaffGrantDenied)
}

type staffFaultRead struct {
	dal.ReadSession
	n, failAt int
	err       error
}

func (s *staffFaultRead) Get(ctx context.Context, r record.Record) error {
	s.n++
	if s.n == s.failAt {
		return s.err
	}
	return s.ReadSession.Get(ctx, r)
}
func (s *staffFaultRead) ExecuteQueryToRecordsReader(ctx context.Context, q dal.Query) (dal.RecordsReader, error) {
	s.n++
	if s.n == s.failAt {
		return nil, s.err
	}
	return s.ReadSession.ExecuteQueryToRecordsReader(ctx, q)
}
func TestShowOutsiderRoomAccessPropagatesEveryReadFailure(t *testing.T) {
	ctx, db, port := outsiderShow(t)
	failure := errors.New("read failed")
	baseline := &staffFaultRead{ReadSession: db}
	ok, err := port.ReadShowOutsiderRoomAccess(ctx, baseline, testShowRef, outsiderUser)
	require.NoError(t, err)
	require.True(t, ok.Outsider)
	for i := 1; i <= baseline.n; i++ {
		reader := &staffFaultRead{ReadSession: db, failAt: i, err: failure}
		result, err := port.ReadShowOutsiderRoomAccess(ctx, reader, testShowRef, outsiderUser)
		require.ErrorIs(t, err, failure, "read %d", i)
		require.Zero(t, result)
	}
}
func TestPreparedMemberStaffRejectsIncompleteProofs(t *testing.T) {
	ctx, db, port := newReaderShow(t)
	_, err := port.PrepareShowStaffRoleInTx(ctx, nil, testShowRef, pricesTestUserID, readerMember, "host")
	require.ErrorIs(t, err, ErrShowStaffGrantDenied)
	unregistered := *port
	unregistered.ext.ID = "unregistered-product"
	_, err = unregistered.ReadShowOutsiderRoomAccess(ctx, db, testShowRef, readerUser(readerMember))
	require.ErrorIs(t, err, ErrShowExtensionNotRegistered)
	// A Space user without a matching directory identity has no authority.
	joinSpace(t, ctx, db, "missing_contact")
	require.ErrorIs(t, grantMemberStaff(ctx, db, port, "missing_contact", readerMember, "host"), ErrShowStaffGrantDenied)
	for _, invalid := range []struct {
		user, contact, status string
		roles                 []string
	}{
		{readerUser(readerMember), readerMember, "active", nil},
		{readerUser(readerMember), readerMember, "archived", []string{"member"}},
	} {
		require.NoError(t, inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
			return seedContactDoc(ctx, tx, invalid.contact, invalid.user, invalid.status, invalid.roles...)
		}))
		require.ErrorIs(t, grantMemberStaff(ctx, db, port, pricesTestUserID, readerMember, "host"), ErrShowStaffGrantDenied)
	}
	require.NoError(t, inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		state, err := port.readShowRoleContext(ctx, tx, testShowRef, ErrShowStaffGrantDenied, true)
		require.NoError(t, err)
		_, err = state.prepareStaffUpdate(ctx, tx, pricesTestUserID, readerHost, "some-user", " invalid role")
		require.Error(t, err)
		return nil
	}))
}
func TestShowOutsiderRoomAccessRejectsContactClaimingMembership(t *testing.T) {
	ctx, db, port := outsiderShow(t)
	require.NoError(t, inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return seedContactDoc(ctx, tx, outsiderContact, outsiderUser, "active", "member")
	}))
	result, err := port.ReadShowOutsiderRoomAccess(ctx, db, testShowRef, outsiderUser)
	require.ErrorIs(t, err, ErrShowStaffGrantDenied)
	require.Zero(t, result)
}

func TestPreparedMemberStaffAndOutsiderRequireActiveSpace(t *testing.T) {
	for _, status := range []string{"archived", "deleted"} {
		t.Run(status, func(t *testing.T) {
			ctx, db, port := outsiderShow(t)
			require.NoError(t, inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
				return tx.Update(ctx, dbo4spaceus.NewSpaceEntry(testShowRef.SpaceID).Key, []update.Update{update.ByFieldName("status", status)})
			}))
			before := readShowEntry(t, ctx, db)
			require.ErrorIs(t, grantMemberStaff(ctx, db, port, pricesTestUserID, readerMember, "follow-upper"), ErrShowStaffGrantDenied)
			require.Equal(t, before, readShowEntry(t, ctx, db))
			outsider, err := port.ReadShowOutsiderRoomAccess(ctx, db, testShowRef, outsiderUser)
			require.ErrorIs(t, err, ErrShowStaffGrantDenied)
			require.Zero(t, outsider)
		})
	}
}

func TestShowOutsiderRoomAccessRejectsConflictingSpacePrivileges(t *testing.T) {
	for _, role := range []string{"owner", "admin", "contributor", "member", "excluded", "ex-member"} {
		for _, surface := range []string{"contact record", "contact directory"} {
			t.Run(role+"/"+surface, func(t *testing.T) {
				ctx, db, port := outsiderShow(t)
				if surface == "contact record" {
					require.NoError(t, inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
						return seedContactDoc(ctx, tx, outsiderContact, outsiderUser, "active", role)
					}))
				} else {
					rewriteContacts(t, ctx, db, func(briefs map[string]*briefs4contactus.ContactBrief) { briefs[outsiderContact].Roles = []string{role} }, nil)
				}
				result, err := port.ReadShowOutsiderRoomAccess(ctx, db, testShowRef, outsiderUser)
				require.ErrorIs(t, err, ErrShowStaffGrantDenied)
				require.Zero(t, result)
			})
		}
	}
}
