// Copyright 2026 Sneat.co
package facade4calendarius

import (
	"context"
	"testing"

	"github.com/dal-go/dalgo/dal"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-core-modules/linkage/dbo4linkage"
	"github.com/sneat-co/sneat-ext-contracts/contactus/dal4contactus"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const guestRole = dbo4calendarius.HappeningParticipantRoleGuest

func admitGuest(ctx context.Context, db dal.DB, port *ShowEntries, inviter, guest string) error {
	return inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		p, err := port.PrepareShowGuestInTx(ctx, tx, testShowRef, inviter, guest)
		if err != nil {
			return err
		}
		return p.Apply(ctx)
	})
}

func TestShowGuestInviterAuthority(t *testing.T) {
	ctx, db, port := newReaderShow(t)
	addBoundContact(t, ctx, db, outsiderContact, outsiderUser)
	require.NoError(t, grantMemberStaff(ctx, db, port, pricesTestUserID, readerHost, "host"))
	require.NoError(t, grantMemberStaff(ctx, db, port, pricesTestUserID, readerModerator, "moderator"))
	before := readShowEntry(t, ctx, db)

	// Like a viewer: a moderator, a plain member, a non-member and a stranger
	// may not admit a guest.
	for _, inviter := range []string{readerUser(readerModerator), readerUser(readerMember), outsiderUser, "ustranger", ""} {
		require.ErrorIs(t, admitGuest(ctx, db, port, inviter, outsiderUser), ErrShowStaffGrantDenied, inviter)
	}
	// A guest with no user, or a user with no contact in the Space, is refused:
	// no contact is ever created here.
	require.ErrorIs(t, admitGuest(ctx, db, port, readerUser(readerHost), ""), ErrShowStaffGrantDenied)
	require.ErrorIs(t, admitGuest(ctx, db, port, readerUser(readerHost), "unobody"), ErrShowStaffGrantDenied)
	assert.Equal(t, before, readShowEntry(t, ctx, db))

	// The host admits a non-member: the role goes on their contact and the
	// user joins the entry's users.
	require.NoError(t, admitGuest(ctx, db, port, readerUser(readerHost), outsiderUser))
	entry := readShowEntry(t, ctx, db)
	require.NotNil(t, roleKey(entry.Related, outsiderContact, guestRole))
	assert.Equal(t, readerUser(readerHost), roleKey(entry.Related, outsiderContact, guestRole).Created.By)
	assert.Contains(t, entry.UserIDs, outsiderUser)

	// A repeat, even by another allowed inviter, changes nothing.
	require.NoError(t, admitGuest(ctx, db, port, pricesTestUserID, outsiderUser))
	assert.Equal(t, entry, readShowEntry(t, ctx, db))

	// The owner admits a member.
	require.NoError(t, admitGuest(ctx, db, port, pricesTestUserID, readerUser(readerMember)))
	assert.NotNil(t, roleKey(readShowEntry(t, ctx, db).Related, readerMember, guestRole))

	// Both readers report the guest role.
	access, err := port.ReadShowCallerAccess(ctx, db, testShowRef, outsiderUser)
	require.NoError(t, err)
	assert.Equal(t, ShowCallerAccess{ContactID: outsiderContact, Roles: []string{guestRole}}, access)
	outsider, err := port.ReadShowOutsiderRoomAccess(ctx, db, testShowRef, outsiderUser)
	require.NoError(t, err)
	assert.Equal(t, ShowOutsiderRoomAccess{Outsider: true, ContactID: outsiderContact, Roles: []string{guestRole}}, outsider)
	holders, err := port.ShowRoleHolders(ctx, db, testShowRef, guestRole)
	require.NoError(t, err)
	assert.Equal(t, []string{readerMember, outsiderContact}, holders)
}

func TestShowGuestInviterAuthorityIsCheckedAtAccept(t *testing.T) {
	ctx, db, port := newReaderShow(t)
	addBoundContact(t, ctx, db, outsiderContact, outsiderUser)
	require.NoError(t, grantMemberStaff(ctx, db, port, pricesTestUserID, readerHost, "host"))
	// The host is taken off the show after inviting: their invitation no
	// longer admits anyone.
	rewriteShowEntry(t, ctx, db, func(e *dbo4calendarius.HappeningDbo) { forgetRole(e.Related, readerHost, "host") })
	require.ErrorIs(t, admitGuest(ctx, db, port, readerUser(readerHost), outsiderUser), ErrShowStaffGrantDenied)
	assert.Nil(t, roleKey(readShowEntry(t, ctx, db).Related, outsiderContact, guestRole))
}

func TestShowGuestSelfAdmission(t *testing.T) {
	ctx, db, port := newReaderShow(t)
	require.NoError(t, grantMemberStaff(ctx, db, port, pricesTestUserID, readerHost, "host"))
	// A plain member may not admit themself ...
	require.ErrorIs(t, admitGuest(ctx, db, port, readerUser(readerMember), readerUser(readerMember)), ErrShowStaffGrantDenied)
	// ... the host may, by the same rule that lets them admit anyone.
	require.NoError(t, admitGuest(ctx, db, port, readerUser(readerHost), readerUser(readerHost)))
	entry := readShowEntry(t, ctx, db)
	assert.NotNil(t, roleKey(entry.Related, readerHost, guestRole))
	assert.NotNil(t, roleKey(entry.Related, readerHost, "host"), "the host keeps hosting")
}

func TestShowGuestRefusals(t *testing.T) {
	t.Run("not a show entry", func(t *testing.T) {
		ctx, db, port := newReaderShow(t)
		err := inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
			missing := testShowRef
			missing.ShowID = "nosuchshow"
			_, err := port.PrepareShowGuestInTx(ctx, tx, missing, pricesTestUserID, readerUser(readerMember))
			return err
		})
		require.Error(t, err)
	})
	t.Run("canceled", func(t *testing.T) {
		ctx, db, port := newReaderShow(t)
		require.NoError(t, inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
			return port.CancelShowEntry(ctx, tx, pricesTestUserID, testShowRef, "show cancelled")
		}))
		require.ErrorIs(t, admitGuest(ctx, db, port, pricesTestUserID, readerUser(readerMember)), ErrShowStaffGrantDenied)
	})
	t.Run("the inviter's contact document is gone", func(t *testing.T) {
		ctx, db, port := newReaderShow(t)
		require.NoError(t, grantMemberStaff(ctx, db, port, pricesTestUserID, readerHost, "host"))
		require.NoError(t, inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
			return tx.Delete(ctx, dal4contactus.NewContactKey(testShowRef.SpaceID, readerHost))
		}))
		require.Error(t, admitGuest(ctx, db, port, readerUser(readerHost), readerUser(readerMember)))
	})
	t.Run("the guest's contact document is gone", func(t *testing.T) {
		ctx, db, port := newReaderShow(t)
		require.NoError(t, inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
			return tx.Delete(ctx, dal4contactus.NewContactKey(testShowRef.SpaceID, readerMember))
		}))
		require.Error(t, admitGuest(ctx, db, port, pricesTestUserID, readerUser(readerMember)))
	})
}

func TestRemoveShowGuestRole(t *testing.T) {
	ctx, db, port := newReaderShow(t)
	addBoundContact(t, ctx, db, outsiderContact, outsiderUser)
	require.NoError(t, grantMemberStaff(ctx, db, port, pricesTestUserID, readerHost, "host"))
	require.NoError(t, grantMemberStaff(ctx, db, port, pricesTestUserID, readerModerator, "moderator"))
	require.NoError(t, admitGuest(ctx, db, port, readerUser(readerHost), outsiderUser))

	require.ErrorIs(t, removeViewer(ctx, db, port, readerUser(readerModerator), outsiderContact, guestRole), ErrShowStaffGrantDenied)
	require.ErrorIs(t, removeViewer(ctx, db, port, readerUser(readerMember), outsiderContact, guestRole), ErrShowStaffGrantDenied)

	require.NoError(t, removeViewer(ctx, db, port, readerUser(readerHost), outsiderContact, guestRole))
	entry := readShowEntry(t, ctx, db)
	assert.Nil(t, roleKey(entry.Related, outsiderContact, guestRole))
	assert.NotContains(t, entry.UserIDs, outsiderUser, "a non-member's access goes with their last role")
	_, err := port.ReadShowCallerAccess(ctx, db, testShowRef, outsiderUser)
	require.ErrorIs(t, err, ErrShowCallerDenied)
}

// The calendar's own participant routes may not add or remove the guest role
// on a managed show: it changes only through PrepareShowGuestInTx and
// PrepareRemoveShowStaffRoleInTx.
func TestDirectParticipantRoutesRefuseGuestOnManagedShow(t *testing.T) {
	ctx, db, port := newReaderShow(t)
	owner := facade.NewContextWithUserID(ctx, pricesTestUserID)
	err := AddParticipantsToHappening(owner, addParticipantsRequest(contactRefWithRole(readerMember, guestRole)))
	require.True(t, isManagedEntryError(err), "%v", err)
	assert.Nil(t, roleKey(readShowEntry(t, ctx, db).Related, readerMember, guestRole))

	require.NoError(t, admitGuest(ctx, db, port, pricesTestUserID, readerUser(readerMember)))
	err = RemoveParticipantsFromHappening(owner, removeParticipantsRequest(dbo4linkage.ShortSpaceModuleItemRef{ID: readerMember}))
	require.True(t, isManagedEntryError(err), "%v", err)
	assert.NotNil(t, roleKey(readShowEntry(t, ctx, db).Related, readerMember, guestRole))
}
