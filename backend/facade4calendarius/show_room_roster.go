// Copyright 2026 Sneat.co
package facade4calendarius

import (
	"context"
	"errors"
	"reflect"
	"slices"

	"github.com/dal-go/dalgo/dal"
	"github.com/dal-go/record"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-ext-contracts/contactus/contactusmodels/const4contactus"
	"github.com/sneat-co/sneat-ext-contracts/contactus/dal4contactus"
	core "github.com/sneat-co/sneat-go-core"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/models/dbmodels"
)

var ErrInvalidShowRoomRoster = errors.New("invalid show room roster")

// ReadShowRoomRoster returns detached, sorted descriptive contact IDs from the
// managed single event's recognized show roles. It is NOT admission authority.
// Unregistered contacts remain representable. Unavailable contacts are omitted;
// inconsistent active bindings fail closed. All reads use the supplied session.
func (v *ShowEntries) ReadShowRoomRoster(ctx context.Context, tx dal.ReadSession, ref ShowEntryRef) ([]string, error) {
	p, err := v.readShowRoleContext(ctx, tx, ref, ErrShowCallerDenied, true)
	if err != nil {
		return nil, err
	}
	held := dbo4calendarius.ShowRolesInRelated(p.entry.Related)
	if len(held) == 0 {
		return []string{}, nil
	}
	directory := new(contactusSpaceProjection)
	module := record.NewRecordWithData(coretypes.NewSpaceModuleKey(ref.SpaceID, const4contactus.ExtensionID), directory)
	if err = tx.GetMulti(ctx, []record.Record{module}); err != nil {
		return nil, err
	}
	p.authority.contacts = directory.Contacts
	ids := make([]string, 0, len(held))
	for id := range held {
		if !core.IsAlphanumericOrUnderscore(id) {
			return nil, ErrInvalidShowRoomRoster
		}
		key := dal4contactus.NewContactKey(ref.SpaceID, id)
		doc := new(contactDocProjection)
		r := record.NewRecordWithData(key, doc)
		if err = tx.GetMulti(ctx, []record.Record{r}); err != nil {
			return nil, err
		}
		if !r.Exists() {
			continue
		}
		if doc.Status != dbmodels.StatusActive {
			continue
		}
		brief := p.authority.contacts[id]
		if brief == nil || brief.UserID != doc.UserID {
			return nil, ErrInvalidShowRoomRoster
		}
		// Owning contact exclusion is an availability fact, not corruption.
		briefRevoked := slices.Contains(brief.Roles, const4contactus.SpaceMemberRoleExcluded) || slices.Contains(brief.Roles, const4contactus.SpaceMemberRoleExMember)
		docRevoked := slices.Contains(doc.Roles, const4contactus.SpaceMemberRoleExcluded) || slices.Contains(doc.Roles, const4contactus.SpaceMemberRoleExMember)
		if briefRevoked != docRevoked {
			return nil, ErrInvalidShowRoomRoster
		}
		if docRevoked {
			continue
		}
		if doc.UserID == "" {
			if !nonmemberContactRoles(brief.Roles) || !nonmemberContactRoles(doc.Roles) {
				return nil, ErrInvalidShowRoomRoster
			}
		} else {
			// The existing actual-document equality query also sees archived/orphan
			// duplicates. Never query the empty UID of an unregistered contact.
			q := dal.From(dal.NewCollectionRef(const4contactus.ContactsCollection, "c", coretypes.NewSpaceModuleKey(ref.SpaceID, const4contactus.ExtensionID))).NewQuery().WhereField("userID", dal.Equal, doc.UserID).Limit(2).SelectIntoRecord(func() record.Record {
				return record.NewRecordWithData(record.NewIncompleteKey(const4contactus.ContactsCollection, reflect.String, coretypes.NewSpaceModuleKey(ref.SpaceID, const4contactus.ExtensionID)), new(contactDocProjection))
			})
			rows, e := dal.ExecuteQueryAndReadAllToRecords(ctx, q, tx)
			if e != nil {
				return nil, e
			}
			if len(rows) != 1 || rows[0].Key().String() != key.String() {
				return nil, ErrInvalidShowRoomRoster
			}
			for other, b := range p.authority.contacts {
				if other != id && b != nil && b.UserID == doc.UserID {
					return nil, ErrInvalidShowRoomRoster
				}
			}
			if slices.Contains(p.authority.spaceUserIDs, doc.UserID) {
				if !isActiveMember(brief.Roles) || !isActiveMember(doc.Roles) {
					return nil, ErrInvalidShowRoomRoster
				}
			} else {
				if !nonmemberContactRoles(brief.Roles) || !nonmemberContactRoles(doc.Roles) {
					return nil, ErrInvalidShowRoomRoster
				}
				if !slices.Contains(p.entry.UserIDs, doc.UserID) {
					continue
				}
			}
		}
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids, nil
}
