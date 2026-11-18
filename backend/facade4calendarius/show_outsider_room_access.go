// Copyright (c) 2026 Sneat.co
package facade4calendarius

import (
	"context"
	"github.com/dal-go/dalgo/dal"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"slices"
)

// ShowOutsiderRoomAccess is a transient validated event identity. Outsider is
// derived from actual Space.userIDs, never from an empty role projection.
// A member yields a zero result; this port cannot change member authority.
type ShowOutsiderRoomAccess struct {
	Outsider  bool
	ContactID string
	Roles     []string
}

// ReadShowOutsiderRoomAccess reads only through the supplied session. It uses
// the owning unique actual-contact and reciprocal brief rules and requires
// happening.userIDs. Failures never become a positive outsider classification.
func (v *ShowEntries) ReadShowOutsiderRoomAccess(ctx context.Context, tx dal.ReadSession, ref ShowEntryRef, uid string) (ShowOutsiderRoomAccess, error) {
	p, err := v.readShowRoleContext(ctx, tx, ref, ErrShowStaffGrantDenied, true)
	if err != nil {
		return ShowOutsiderRoomAccess{}, err
	}
	if uid == "" {
		return ShowOutsiderRoomAccess{}, ErrShowStaffGrantDenied
	}
	if slices.Contains(p.authority.spaceUserIDs, uid) {
		return ShowOutsiderRoomAccess{}, nil
	}
	if !slices.Contains(p.entry.UserIDs, uid) {
		return ShowOutsiderRoomAccess{}, nil
	}
	who, err := p.identity(uid)
	if err != nil {
		return ShowOutsiderRoomAccess{}, err
	}
	return ShowOutsiderRoomAccess{Outsider: true, ContactID: who.contactID, Roles: dbo4calendarius.ShowRolesInRelated(p.entry.Related)[who.contactID]}, nil
}
