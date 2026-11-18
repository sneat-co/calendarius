// Copyright (c) 2026 Sneat.co
package facade4calendarius

import (
	"context"
	"errors"
	"github.com/dal-go/dalgo/dal"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-ext-contracts/contactus/dal4contactus"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestShowOutsiderRoomAccess(t *testing.T) {
	for _, mode := range []string{"staff", "member", "not listed", "empty user", "invalid show", "duplicate", "read error"} {
		t.Run(mode, func(t *testing.T) {
			ctx, db, port := outsiderShow(t)
			ref := testShowRef
			uid := outsiderUser
			rewriteShowEntry(t, ctx, db, func(e *dbo4calendarius.HappeningDbo) {
				roles := e.Related[dbo4calendarius.ParticipantRolesModuleID][dbo4calendarius.ParticipantRolesCollectionID][outsiderContact].RolesOfItem
				roles["host"] = roles["caller"]
				roles["moderator"] = roles["caller"]
			})
			switch mode {
			case "member":
				joinSpace(t, ctx, db, uid)
			case "not listed":
				rewriteShowEntry(t, ctx, db, func(e *dbo4calendarius.HappeningDbo) { e.UserIDs = []string{pricesTestUserID} })
			case "empty user":
				uid = ""
			case "invalid show":
				ref.ShowID = "missing"
			case "duplicate":
				addBoundContact(t, ctx, db, "othercontact", uid)
			}
			require.NoError(t, db.RunReadonlyTransaction(ctx, func(ctx context.Context, tx dal.ReadTransaction) error {
				var reader dal.ReadSession = tx
				want := errors.New("actual contact unavailable")
				if mode == "read error" {
					reader = &failingGetter{ReadSession: tx, failOn: dal4contactus.NewContactKey(testShowRef.SpaceID, outsiderContact).String(), err: want}
				}
				got, err := port.ReadShowOutsiderRoomAccess(ctx, reader, ref, uid)
				switch mode {
				case "staff":
					require.NoError(t, err)
					require.True(t, got.Outsider)
					require.Equal(t, outsiderContact, got.ContactID)
					require.Equal(t, []string{"caller", "host", "moderator", "speaker"}, got.Roles)
					got.Roles[0] = "corrupt"
					again, err := port.ReadShowOutsiderRoomAccess(ctx, reader, ref, uid)
					require.NoError(t, err)
					require.Equal(t, "caller", again.Roles[0])
				case "member", "not listed":
					require.NoError(t, err)
					require.Equal(t, ShowOutsiderRoomAccess{}, got)
				default:
					require.Error(t, err)
					require.Equal(t, ShowOutsiderRoomAccess{}, got)
					if mode == "read error" {
						require.ErrorIs(t, err, want)
					}
				}
				return nil
			}))
		})
	}
}

const outsiderUser = "outsideuser"
const outsiderContact = "outsidecontact"

func outsiderShow(t *testing.T) (context.Context, dal.DB, *ShowEntries) {
	t.Helper()
	ctx, db, port := newReaderShow(t)
	addBoundContact(t, ctx, db, outsiderContact, outsiderUser)
	grantShowRoles(t, ctx, roleOf(outsiderContact, dbo4calendarius.HappeningParticipantRoleCaller), roleOf(outsiderContact, dbo4calendarius.HappeningParticipantRoleSpeaker))
	rewriteShowEntry(t, ctx, db, func(entry *dbo4calendarius.HappeningDbo) { entry.UserIDs = append(entry.UserIDs, outsiderUser) })
	return ctx, db, port
}
