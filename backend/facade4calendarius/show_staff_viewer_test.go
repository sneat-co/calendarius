// Copyright 2026 Sneat.co
package facade4calendarius

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/dal-go/dalgo/dal"
	"github.com/dal-go/record"
	"github.com/dal-go/record/update"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-core-modules/linkage/dbo4linkage"
	"github.com/sneat-co/sneat-ext-contracts/contactus/contactusmodels/briefs4contactus"
	"github.com/sneat-co/sneat-ext-contracts/contactus/dal4contactus"
	"github.com/sneat-co/sneat-go-core/facade"
	"github.com/sneat-co/sneat-go-core/sneatcoretesting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const viewerRole = dbo4calendarius.HappeningParticipantRoleViewer

func removeViewer(ctx context.Context, db dal.DB, port *ShowEntries, actor, contact, role string) error {
	return inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		p, err := port.PrepareRemoveShowStaffRoleInTx(ctx, tx, testShowRef, actor, contact, role)
		if err != nil {
			return err
		}
		return p.Apply(ctx)
	})
}

func TestViewerGrantAuthorityAndNonMembers(t *testing.T) {
	ctx, db, port := newReaderShow(t)
	addBoundContact(t, ctx, db, outsiderContact, outsiderUser)
	addBoundContact(t, ctx, db, "unregistered", "")
	require.NoError(t, grantMemberStaff(ctx, db, port, pricesTestUserID, readerHost, "host"))
	require.NoError(t, grantMemberStaff(ctx, db, port, pricesTestUserID, readerModerator, "moderator"))

	// "Host adds viewers": a moderator, a plain member and a stranger may not.
	require.ErrorIs(t, grantMemberStaff(ctx, db, port, readerUser(readerModerator), readerMember, viewerRole), ErrShowStaffGrantDenied)
	require.ErrorIs(t, grantMemberStaff(ctx, db, port, readerUser(readerMember), readerMember, viewerRole), ErrShowStaffGrantDenied)
	require.ErrorIs(t, grantMemberStaff(ctx, db, port, "ustranger", readerMember, viewerRole), ErrShowStaffGrantDenied)
	// A contact that does not exist is refused.
	require.ErrorIs(t, grantMemberStaff(ctx, db, port, readerUser(readerHost), "nobody", viewerRole), ErrShowStaffGrantDenied)

	// A member, a non-member's contact and a contact with no user may be viewers.
	for _, contact := range []string{readerMember, outsiderContact, "unregistered"} {
		require.NoError(t, grantMemberStaff(ctx, db, port, readerUser(readerHost), contact, viewerRole), contact)
	}
	require.NoError(t, grantMemberStaff(ctx, db, port, pricesTestUserID, readerCaller, viewerRole)) // owner
	entry := readShowEntry(t, ctx, db)
	assert.NotNil(t, roleKey(entry.Related, outsiderContact, viewerRole))
	assert.Contains(t, entry.UserIDs, outsiderUser, "a non-member with a user is added to the entry's users, like a caller")
	access, err := port.ReadShowCallerAccess(ctx, db, testShowRef, outsiderUser)
	require.NoError(t, err)
	assert.Equal(t, []string{viewerRole}, access.Roles)
	assert.Equal(t, outsiderContact, access.ContactID)

	holders, err := port.ShowRoleHolders(ctx, db, testShowRef, viewerRole)
	require.NoError(t, err)
	assert.Equal(t, []string{readerCaller, readerMember, outsiderContact, "unregistered"}, holders)
	none, err := port.ShowRoleHolders(ctx, db, testShowRef, "speaker")
	require.NoError(t, err)
	assert.Empty(t, none)
	_, err = port.ShowRoleHolders(ctx, nil, testShowRef, viewerRole)
	require.ErrorIs(t, err, ErrShowStaffGrantDenied)
}

func TestRemoveShowStaffRoleDropsOnlyTheViewerKey(t *testing.T) {
	ctx, db, port := newReaderShow(t)
	require.NoError(t, grantMemberStaff(ctx, db, port, pricesTestUserID, readerHost, "host"))
	require.NoError(t, grantMemberStaff(ctx, db, port, pricesTestUserID, readerModerator, "moderator"))
	require.NoError(t, grantMemberStaff(ctx, db, port, pricesTestUserID, readerMember, "follow-upper"))
	require.NoError(t, grantMemberStaff(ctx, db, port, pricesTestUserID, readerMember, viewerRole))
	require.NoError(t, grantMemberStaff(ctx, db, port, pricesTestUserID, readerCaller, viewerRole))

	require.ErrorIs(t, removeViewer(ctx, db, port, readerUser(readerModerator), readerMember, viewerRole), ErrShowStaffGrantDenied)
	require.ErrorIs(t, removeViewer(ctx, db, port, "ustranger", readerMember, viewerRole), ErrShowStaffGrantDenied)
	require.ErrorIs(t, removeViewer(ctx, db, port, readerUser(readerHost), readerMember, "host"), ErrShowStaffGrantDenied)
	require.ErrorIs(t, removeViewer(ctx, db, port, "", readerMember, viewerRole), ErrShowStaffGrantDenied)

	require.NoError(t, removeViewer(ctx, db, port, readerUser(readerHost), readerMember, viewerRole))
	entry := readShowEntry(t, ctx, db)
	assert.Nil(t, roleKey(entry.Related, readerMember, viewerRole))
	assert.NotNil(t, roleKey(entry.Related, readerMember, "follow-upper"), "the other role stays")
	assert.NotNil(t, roleKey(entry.Related, readerCaller, viewerRole), "another viewer stays")

	// The contact's last role: the link goes with it.
	require.NoError(t, removeViewer(ctx, db, port, pricesTestUserID, readerCaller, viewerRole))
	assert.Nil(t, roleKey(readShowEntry(t, ctx, db).Related, readerCaller, viewerRole))
	// Removing a role the contact does not hold changes nothing.
	before := readShowEntry(t, ctx, db)
	require.NoError(t, removeViewer(ctx, db, port, pricesTestUserID, readerCaller, viewerRole))
	assert.Equal(t, before, readShowEntry(t, ctx, db))
}

func TestRemovingANonMembersViewerRoleRevokesTheirAccess(t *testing.T) {
	ctx, db, port := newReaderShow(t)
	addBoundContact(t, ctx, db, outsiderContact, outsiderUser)
	require.NoError(t, grantMemberStaff(ctx, db, port, pricesTestUserID, outsiderContact, viewerRole))
	require.Contains(t, readShowEntry(t, ctx, db).UserIDs, outsiderUser)

	// Another role on the entry keeps the access: only the viewer key goes.
	require.NoError(t, AddParticipantsToHappening(facade.NewContextWithUserID(ctx, pricesTestUserID),
		addParticipantsRequest(contactRefWithRole(outsiderContact, "caller"))))
	require.NoError(t, removeViewer(ctx, db, port, pricesTestUserID, outsiderContact, viewerRole))
	entry := readShowEntry(t, ctx, db)
	assert.Contains(t, entry.UserIDs, outsiderUser)
	assert.NotNil(t, roleKey(entry.Related, outsiderContact, "caller"))

	// Without another role, the user leaves the entry too.
	require.NoError(t, grantMemberStaff(ctx, db, port, pricesTestUserID, outsiderContact, viewerRole))
	rewriteShowEntry(t, ctx, db, func(e *dbo4calendarius.HappeningDbo) {
		delete(e.Related[dbo4calendarius.ParticipantRolesModuleID][dbo4calendarius.ParticipantRolesCollectionID][outsiderContact].RolesOfItem, "caller")
	})
	require.NoError(t, removeViewer(ctx, db, port, pricesTestUserID, outsiderContact, viewerRole))
	assert.NotContains(t, readShowEntry(t, ctx, db).UserIDs, outsiderUser)
	_, err := port.ReadShowCallerAccess(ctx, db, testShowRef, outsiderUser)
	require.ErrorIs(t, err, ErrShowCallerDenied)

	// A Space member keeps their place on the entry.
	require.NoError(t, grantMemberStaff(ctx, db, port, pricesTestUserID, readerMember, viewerRole))
	require.NoError(t, removeViewer(ctx, db, port, pricesTestUserID, readerMember, viewerRole))
	assert.Contains(t, readShowEntry(t, ctx, db).UserIDs, readerUser(readerMember))
}

func TestDirectParticipantRoutesRefuseViewerOnManagedShow(t *testing.T) {
	ctx, db, port := newReaderShow(t)
	owner := facade.NewContextWithUserID(ctx, pricesTestUserID)
	err := AddParticipantsToHappening(owner, addParticipantsRequest(contactRefWithRole(readerMember, viewerRole)))
	require.True(t, isManagedEntryError(err), "%v", err)
	assert.Nil(t, roleKey(readShowEntry(t, ctx, db).Related, readerMember, viewerRole))

	// Other roles are unaffected by the viewer refusal.
	require.NoError(t, AddParticipantsToHappening(owner, addParticipantsRequest(contactRefWithRole(readerMember, "caller"))))

	require.NoError(t, grantMemberStaff(ctx, db, port, pricesTestUserID, readerMember, viewerRole))
	err = RemoveParticipantsFromHappening(owner, removeParticipantsRequest(dbo4linkage.ShortSpaceModuleItemRef{ID: readerMember}))
	require.True(t, isManagedEntryError(err), "%v", err)
	assert.NotNil(t, roleKey(readShowEntry(t, ctx, db).Related, readerMember, viewerRole))
}

func TestRemoveShowStaffRoleNeedsAShowEntryAndAKnownActor(t *testing.T) {
	ctx, db, port := newReaderShow(t)
	err := inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		missing := testShowRef
		missing.ShowID = "nosuchshow"
		_, err := port.PrepareRemoveShowStaffRoleInTx(ctx, tx, missing, pricesTestUserID, readerMember, viewerRole)
		return err
	})
	require.Error(t, err)
	// A host whose contact document is gone: the identity read fails.
	require.NoError(t, grantMemberStaff(ctx, db, port, pricesTestUserID, readerHost, "host"))
	require.NoError(t, inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		return tx.Delete(ctx, dal4contactus.NewContactKey(testShowRef.SpaceID, readerHost))
	}))
	require.Error(t, removeViewer(ctx, db, port, readerUser(readerHost), readerMember, viewerRole))
	// A Space member with no contact has no identity on the show.
	err = removeViewer(ctx, db, port, readerUser("nocontact"), readerMember, viewerRole)
	require.Error(t, err)
}

// failNthCommand makes the nth call of the linkage command seams fail.
func failNthCommand(t *testing.T, n int, failure error) {
	t.Helper()
	oldDirected, oldPlain := processDirectedRelatedCommand, processRelatedCommand
	t.Cleanup(func() { processDirectedRelatedCommand, processRelatedCommand = oldDirected, oldPlain })
	calls := 0
	processDirectedRelatedCommand = func(w *dbo4linkage.WithRelated, now time.Time, uid string, c dbo4linkage.RelationshipItemRolesCommand) ([]update.Update, error) {
		if calls++; calls == n {
			return nil, failure
		}
		return oldDirected(w, now, uid, c)
	}
	processRelatedCommand = func(w *dbo4linkage.WithRelated, now time.Time, uid string, c dbo4linkage.RelationshipItemRolesCommand) ([]update.Update, error) {
		if calls++; calls == n {
			return nil, failure
		}
		return oldPlain(w, now, uid, c)
	}
}

func TestStaffRolePortSurfacesLinkageCommandFailures(t *testing.T) {
	failure := errors.New("linkage command failed")
	t.Run("grant", func(t *testing.T) {
		ctx, db, port := newReaderShow(t)
		failNthCommand(t, 1, failure)
		require.ErrorIs(t, grantMemberStaff(ctx, db, port, pricesTestUserID, readerMember, viewerRole), failure)
	})
	t.Run("remove", func(t *testing.T) {
		ctx, db, port := newReaderShow(t)
		require.NoError(t, grantMemberStaff(ctx, db, port, pricesTestUserID, readerMember, viewerRole))
		failNthCommand(t, 1, failure)
		require.ErrorIs(t, removeViewer(ctx, db, port, pricesTestUserID, readerMember, viewerRole), failure)
	})
}

func TestAddParticipantsSurfacesLinkageCommandFailures(t *testing.T) {
	failure := errors.New("linkage command failed")
	// Call 1 is the recurring brief, call 2 the happening record.
	for _, n := range []int{1, 2} {
		ctx, db := sneatcoretesting.ContextWithMemoryDB(context.Background())
		seedSpaceForPrices(t, ctx, db)
		seedContacts(t, ctx, db, pricesTestContactID)
		seedRecurringHappeningNoParticipants(t, ctx, db)
		failNthCommand(t, n, failure)
		err := AddParticipantsToHappening(facade.NewContextWithUserID(ctx, pricesTestUserID), addParticipantsRequest(contactRefWithRole(pricesTestContactID, "participant")))
		require.ErrorIs(t, err, failure, "call %d", n)
	}
}

func TestRemovingAViewerRevokesAccessWhenNoRoleIsLeft(t *testing.T) {
	grantOutsider := func(t *testing.T) (context.Context, dal.DB, *ShowEntries) {
		ctx, db, port := newReaderShow(t)
		addBoundContact(t, ctx, db, outsiderContact, outsiderUser)
		require.NoError(t, grantMemberStaff(ctx, db, port, pricesTestUserID, outsiderContact, viewerRole))
		return ctx, db, port
	}
	t.Run("the link survives as an association with no role", func(t *testing.T) {
		ctx, db, port := grantOutsider(t)
		rewriteShowEntry(t, ctx, db, func(e *dbo4calendarius.HappeningDbo) {
			e.Related[dbo4calendarius.ParticipantRolesModuleID][dbo4calendarius.ParticipantRolesCollectionID][outsiderContact].Associated = true
		})
		require.NoError(t, removeViewer(ctx, db, port, pricesTestUserID, outsiderContact, viewerRole))
		assert.NotContains(t, readShowEntry(t, ctx, db).UserIDs, outsiderUser)
	})
	t.Run("the contact's brief is gone: the contact document names the user", func(t *testing.T) {
		ctx, db, port := grantOutsider(t)
		rewriteContacts(t, ctx, db, func(b map[string]*briefs4contactus.ContactBrief) { delete(b, outsiderContact) }, nil)
		require.NoError(t, removeViewer(ctx, db, port, pricesTestUserID, outsiderContact, viewerRole))
		assert.NotContains(t, readShowEntry(t, ctx, db).UserIDs, outsiderUser)
	})
	t.Run("neither brief nor document: nothing to revoke", func(t *testing.T) {
		ctx, db, port := grantOutsider(t)
		rewriteContacts(t, ctx, db, func(b map[string]*briefs4contactus.ContactBrief) { delete(b, outsiderContact) },
			func(ctx context.Context, tx dal.ReadwriteTransaction) error {
				return tx.Delete(ctx, dal4contactus.NewContactKey(testShowRef.SpaceID, outsiderContact))
			})
		require.NoError(t, removeViewer(ctx, db, port, pricesTestUserID, outsiderContact, viewerRole))
		entry := readShowEntry(t, ctx, db)
		assert.Nil(t, roleKey(entry.Related, outsiderContact, viewerRole))
		assert.Contains(t, entry.UserIDs, outsiderUser, "the user cannot be identified, so it is left")
	})
}

// contactReadFails fails the read of one contact document.
type contactReadFails struct {
	dal.ReadwriteTransaction
	contactID string
	err       error
}

func (x *contactReadFails) Get(ctx context.Context, r record.Record) error {
	if r.Key().ID == x.contactID {
		return x.err
	}
	return x.ReadwriteTransaction.Get(ctx, r)
}

func TestRemovingAViewerSurfacesAContactReadFailure(t *testing.T) {
	ctx, db, port := newReaderShow(t)
	addBoundContact(t, ctx, db, outsiderContact, outsiderUser)
	require.NoError(t, grantMemberStaff(ctx, db, port, pricesTestUserID, outsiderContact, viewerRole))
	rewriteContacts(t, ctx, db, func(b map[string]*briefs4contactus.ContactBrief) { delete(b, outsiderContact) }, nil)
	failure := errors.New("contact read failed")
	err := inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		_, err := port.PrepareRemoveShowStaffRoleInTx(ctx, &contactReadFails{ReadwriteTransaction: tx, contactID: outsiderContact, err: failure},
			testShowRef, pricesTestUserID, outsiderContact, viewerRole)
		return err
	})
	require.ErrorIs(t, err, failure)
}
