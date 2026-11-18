// Copyright 2026 Sneat.co
package facade4calendarius

import (
	"context"
	"reflect"
	"slices"

	"github.com/dal-go/dalgo/dal"
	"github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-core-modules/spaceus/dbo4spaceus"
	"github.com/sneat-co/sneat-ext-contracts/contactus/contactusmodels/const4contactus"
	"github.com/sneat-co/sneat-ext-contracts/contactus/dal4contactus"
	core "github.com/sneat-co/sneat-go-core"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/models/dbmodels"
)

type showRoleContext struct {
	denied    error
	tx        dal.ReadSession
	ref       ShowEntryRef
	entry     *dbo4calendarius.HappeningDbo
	authority *showRoleAuthority
}

func (v *ShowEntries) readShowRoleContext(ctx context.Context, tx dal.ReadSession, ref ShowEntryRef, denied error, requireActiveSpace bool) (*showRoleContext, error) {
	if tx == nil {
		return nil, denied
	}
	if !dal4calendarius.IsRegisteredManagingExtension(v.ext.ID) {
		return nil, ErrShowExtensionNotRegistered
	}
	entry, err := v.readMarkedShowEntry(ctx, tx, ref)
	if err != nil {
		return nil, err
	}
	if entry == nil {
		return nil, ErrNotAShowEntry
	}
	space := dbo4spaceus.NewSpaceEntry(ref.SpaceID)
	if err = tx.Get(ctx, space.Record); err != nil {
		return nil, err
	}
	if requireActiveSpace && space.Data.Status != dbmodels.StatusActive {
		return nil, denied
	}
	return &showRoleContext{denied: denied, tx: tx, ref: ref, entry: entry, authority: &showRoleAuthority{ctx: ctx, tx: tx, spaceID: ref.SpaceID, spaceUserIDs: space.Data.UserIDs, entry: entry.Related}}, nil
}

// identity is stricter than generic membership policy: every participating
// identity must be unique among actual documents and reciprocal module briefs.
// It reads no user-role projection and cannot create a contact or membership.
func (p *showRoleContext) identity(uid string) (*showRoleIdentity, error) {
	if uid == "" {
		return nil, p.denied
	}
	a := p.authority
	if err := a.loadContacts(); err != nil {
		return nil, err
	}
	var id string
	for candidate, b := range a.contacts {
		if b != nil && b.UserID == uid {
			if id != "" {
				return nil, p.denied
			}
			id = candidate
		}
	}
	if id == "" || !core.IsAlphanumericOrUnderscore(id) {
		return nil, p.denied
	}
	key := dal4contactus.NewContactKey(p.ref.SpaceID, id)
	doc := new(contactDocProjection)
	if err := p.tx.Get(a.ctx, record.NewRecordWithData(key, doc)); err != nil {
		return nil, err
	}
	brief := a.contacts[id]
	if doc.UserID != uid || doc.Status != dbmodels.StatusActive {
		return nil, p.denied
	}
	member := slices.Contains(a.spaceUserIDs, uid)
	if member {
		if !isActiveMember(brief.Roles) || !isActiveMember(doc.Roles) {
			return nil, p.denied
		}
	} else if !nonmemberContactRoles(brief.Roles) || !nonmemberContactRoles(doc.Roles) {
		return nil, p.denied
	}
	contactsParent := coretypes.NewSpaceModuleKey(p.ref.SpaceID, const4contactus.ExtensionID)
	query := dal.From(dal.NewCollectionRef(const4contactus.ContactsCollection, "c", contactsParent)).NewQuery().WhereField("userID", dal.Equal, uid).Limit(2).SelectIntoRecord(func() record.Record {
		return record.NewRecordWithData(record.NewIncompleteKey(const4contactus.ContactsCollection, reflect.String, contactsParent), new(contactDocProjection))
	})
	rows, err := dal.ExecuteQueryAndReadAllToRecords(a.ctx, query, p.tx)
	if err != nil {
		return nil, err
	}
	if len(rows) != 1 || rows[0].Key().String() != key.String() {
		return nil, p.denied
	}
	return &showRoleIdentity{contactID: id, spaceAdmin: member && isOwnerOrAdmin(brief.Roles) && isOwnerOrAdmin(doc.Roles)}, nil
}
func nonmemberContactRoles(roles []string) bool {
	return !slices.Contains(roles, const4contactus.SpaceMemberRoleMember) &&
		!slices.Contains(roles, const4contactus.SpaceMemberRoleOwner) &&
		!slices.Contains(roles, const4contactus.SpaceMemberRoleAdmin) &&
		!slices.Contains(roles, const4contactus.SpaceMemberRoleContributor) &&
		!slices.Contains(roles, const4contactus.SpaceMemberRoleExcluded) &&
		!slices.Contains(roles, const4contactus.SpaceMemberRoleExMember)
}
