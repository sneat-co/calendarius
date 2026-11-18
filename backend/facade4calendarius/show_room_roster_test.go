// Copyright 2026 Sneat.co
package facade4calendarius

import (
	"context"
	"errors"
	"fmt"
	"github.com/dal-go/dalgo/dal"
	dalrecord "github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-ext-contracts/contactus/contactusmodels/briefs4contactus"
	"github.com/sneat-co/sneat-ext-contracts/contactus/contactusmodels/const4contactus"
	"github.com/sneat-co/sneat-ext-contracts/contactus/dal4contactus"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestShowRoomRosterBindings(t *testing.T) {
	for _, mode := range []string{"valid", "unregistered", "unregisteredmember", "stalemember", "missing", "archived", "missingbrief", "rebind", "duplicate", "briefduplicate", "notlisted", "badmember", "excluded", "unknownrole"} {
		t.Run(mode, func(t *testing.T) {
			ctx, db, p := outsiderShow(t)
			switch mode {
			case "unregistered", "unregisteredmember":
				rewriteContacts(t, ctx, db, func(b map[string]*briefs4contactus.ContactBrief) { b[outsiderContact].UserID = "" }, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
					return seedContactDoc(ctx, tx, outsiderContact, "", "active")
				})
			case "stalemember":
				rewriteContacts(t, ctx, db, nil, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
					return seedContactDoc(ctx, tx, outsiderContact, outsiderUser, "active", const4contactus.SpaceMemberRoleMember)
				})
			case "missing":
				require.NoError(t, inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
					return tx.Delete(ctx, dal4contactus.NewContactKey(testShowRef.SpaceID, outsiderContact))
				}))
			case "archived":
				rewriteContacts(t, ctx, db, func(b map[string]*briefs4contactus.ContactBrief) { delete(b, outsiderContact) }, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
					return seedContactDoc(ctx, tx, outsiderContact, outsiderUser, "archived")
				})
			case "missingbrief":
				rewriteContacts(t, ctx, db, func(b map[string]*briefs4contactus.ContactBrief) { delete(b, outsiderContact) }, nil)
			case "rebind":
				rewriteContacts(t, ctx, db, func(b map[string]*briefs4contactus.ContactBrief) { b[outsiderContact].UserID = "other" }, nil)
			case "duplicate":
				require.NoError(t, inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
					return seedContactDoc(ctx, tx, "orphan", outsiderUser, "archived")
				}))
			case "briefduplicate":
				rewriteContacts(t, ctx, db, func(b map[string]*briefs4contactus.ContactBrief) {
					copy := *b[outsiderContact]
					b["phantom"] = &copy
				}, nil)
			case "notlisted":
				rewriteShowEntry(t, ctx, db, func(e *dbo4calendarius.HappeningDbo) { e.UserIDs = []string{pricesTestUserID} })
			case "badmember":
				joinSpace(t, ctx, db, outsiderUser)
			case "excluded":
				rewriteContacts(t, ctx, db, func(b map[string]*briefs4contactus.ContactBrief) {
					b[outsiderContact].Roles = []string{const4contactus.SpaceMemberRoleExcluded}
				}, nil)
			case "unknownrole":
				rewriteShowEntry(t, ctx, db, func(e *dbo4calendarius.HappeningDbo) { e.Related = nil; e.RelatedIDs = []string{"-"} })
			}
			if mode == "unregisteredmember" {
				rewriteContacts(t, ctx, db, func(b map[string]*briefs4contactus.ContactBrief) {
					b[outsiderContact].Roles = []string{const4contactus.SpaceMemberRoleMember}
				}, nil)
			}
			ids, err := p.ReadShowRoomRoster(ctx, db, testShowRef)
			switch mode {
			case "valid", "unregistered":
				require.NoError(t, err)
				require.Equal(t, []string{outsiderContact}, ids)
				ids[0] = "mutated"
				again, e := p.ReadShowRoomRoster(ctx, db, testShowRef)
				require.NoError(t, e)
				require.Equal(t, []string{outsiderContact}, again)
			case "missing", "archived", "unknownrole", "notlisted":
				require.NoError(t, err)
				require.Empty(t, ids)
			default:
				require.ErrorIs(t, err, ErrInvalidShowRoomRoster)
				require.Nil(t, ids)
			}
		})
	}
}
func TestShowRoomRosterMemberAndFailures(t *testing.T) {
	ctx, db, p := newReaderShow(t)
	grantShowRoles(t, ctx, roleOf(readerHost, "host"), roleOf(readerSpeaker, "speaker"))
	require.NoError(t, inTx(ctx, db, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
		ids, e := p.ReadShowRoomRoster(ctx, tx, testShowRef)
		require.NoError(t, e)
		require.Equal(t, []string{readerHost, readerSpeaker}, ids)
		return nil
	}))
	fault := errors.New("read failure")
	ids, e := p.ReadShowRoomRoster(ctx, rosterQueryFault{db, fault}, testShowRef)
	require.ErrorIs(t, e, fault)
	require.Nil(t, ids)
	_, e = p.ReadShowRoomRoster(ctx, nil, testShowRef)
	require.Error(t, e)
}

type rosterReadFault struct {
	dal.ReadSession
	fault       error
	contactOnly bool
}

func (s rosterReadFault) GetMulti(ctx context.Context, rs []dalrecord.Record) error {
	if s.contactOnly && rs[0].Key().String() != dal4contactus.NewContactKey(testShowRef.SpaceID, outsiderContact).String() {
		return s.ReadSession.GetMulti(ctx, rs)
	}
	return s.fault
}
func TestShowRoomRosterMissingErrorProvenance(t *testing.T) {
	ctx, db, p := outsiderShow(t)
	for _, fault := range []error{errors.New("database failure"), dalrecord.ErrRecordNotFound, fmt.Errorf("wrapped: %w", dalrecord.ErrRecordNotFound)} {
		for _, contactOnly := range []bool{false, true} {
			ids, e := p.ReadShowRoomRoster(ctx, rosterReadFault{db, fault, contactOnly}, testShowRef)
			require.ErrorIs(t, e, fault)
			require.Nil(t, ids)
		}
	}
}
func TestShowRoomRosterRevocationRetainsOthers(t *testing.T) {
	for _, mode := range []string{"eventaccess", "excluded", "exmember"} {
		t.Run(mode, func(t *testing.T) {
			ctx, db, p := outsiderShow(t)
			grantShowRoles(t, ctx, roleOf(readerHost, "host"))
			before, e := p.ReadShowRoomRoster(ctx, db, testShowRef)
			require.NoError(t, e)
			require.Equal(t, []string{readerHost, outsiderContact}, before)
			if mode == "eventaccess" {
				rewriteShowEntry(t, ctx, db, func(e *dbo4calendarius.HappeningDbo) { e.UserIDs = []string{pricesTestUserID} })
			} else {
				role := const4contactus.SpaceMemberRoleExcluded
				if mode == "exmember" {
					role = const4contactus.SpaceMemberRoleExMember
				}
				rewriteContacts(t, ctx, db, func(b map[string]*briefs4contactus.ContactBrief) { b[outsiderContact].Roles = []string{role} }, func(ctx context.Context, tx dal.ReadwriteTransaction) error {
					return seedContactDoc(ctx, tx, outsiderContact, outsiderUser, "active", role)
				})
			}
			after, e := p.ReadShowRoomRoster(ctx, db, testShowRef)
			require.NoError(t, e)
			require.Equal(t, []string{readerHost}, after)
		})
	}
}

type rosterCorruptSession struct{ dal.ReadSession }

func (s rosterCorruptSession) Get(ctx context.Context, r dalrecord.Record) error {
	if e := s.ReadSession.Get(ctx, r); e != nil {
		return e
	}
	if entry, ok := r.Data().(*dbo4calendarius.HappeningDbo); ok {
		m := entry.Related[dbo4calendarius.ParticipantRolesModuleID][dbo4calendarius.ParticipantRolesCollectionID]
		m["bad/id"] = m[outsiderContact]
		delete(m, outsiderContact)
	}
	return nil
}
func TestShowRoomRosterCorruptContactKey(t *testing.T) {
	ctx, db, p := outsiderShow(t)
	ids, e := p.ReadShowRoomRoster(ctx, rosterCorruptSession{db}, testShowRef)
	require.ErrorIs(t, e, ErrInvalidShowRoomRoster)
	require.Nil(t, ids)
}

type rosterQueryFault struct {
	dal.ReadSession
	fault error
}

func (s rosterQueryFault) ExecuteQueryToRecordsReader(context.Context, dal.Query) (dal.RecordsReader, error) {
	return nil, s.fault
}
