// Copyright 2026 Sneat.co
package facade4calendarius

import (
	"context"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/dal-go/dalgo/dal"
	"github.com/dal-go/record"
	"github.com/dal-go/record/update"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-core-modules/linkage/dbo4linkage"
	"github.com/sneat-co/sneat-ext-contracts/contactus/facade4contactus"
	core "github.com/sneat-co/sneat-go-core"
)

var ErrShowStaffGrantDenied = errors.New("show staff grant denied")

// PreparedShowStaffRole applies its changes once in the original transaction.
// The caller must prepare a fresh plan on every transaction retry.
type PreparedShowStaffRole struct{ apply func(context.Context) error }

func (p *PreparedShowStaffRole) Apply(ctx context.Context) error {
	if p == nil || p.apply == nil {
		return ErrShowStaffGrantDenied
	}
	return p.apply(ctx)
}

// PrepareShowStaffRoleInTx applies Calendar's whole-entry grant policy to
// existing member contacts. Reads and identity checks use the caller's transaction.
func (v *ShowEntries) PrepareShowStaffRoleInTx(ctx context.Context, tx dal.ReadwriteTransaction, ref ShowEntryRef, actorUID, targetContactID, role string) (*PreparedShowStaffRole, error) {
	if actorUID == "" || !core.IsAlphanumericOrUnderscore(targetContactID) || (role != dbo4calendarius.HappeningParticipantRoleHost && role != dbo4calendarius.HappeningParticipantRoleModerator && role != dbo4calendarius.HappeningParticipantRoleFollowUpper) {
		return nil, ErrShowStaffGrantDenied
	}
	p, err := v.readShowRoleContext(ctx, tx, ref, ErrShowStaffGrantDenied, true)
	if err != nil {
		return nil, err
	}
	if p.entry.Status == dbo4calendarius.HappeningStatusCanceled || !slices.Contains(p.authority.spaceUserIDs, actorUID) {
		return nil, ErrShowStaffGrantDenied
	}
	actor, err := p.identity(actorUID)
	if err != nil {
		return nil, err
	}
	if !p.authority.mayChange(actor, role) {
		return nil, ErrShowStaffGrantDenied
	}
	brief := p.authority.contacts[targetContactID]
	if brief == nil || brief.UserID == "" || !slices.Contains(p.authority.spaceUserIDs, brief.UserID) {
		return nil, ErrShowStaffGrantDenied
	}
	_, err = p.identity(brief.UserID)
	if err != nil {
		return nil, err
	}

	return p.prepareStaffUpdate(tx, actorUID, targetContactID, brief.UserID, role)
}

func (p *showRoleContext) prepareStaffUpdate(tx dal.ReadwriteTransaction, actorUID, targetContactID, targetUID, role string) (*PreparedShowStaffRole, error) {
	var updates []update.Update
	if roleKey(p.entry.Related, targetContactID, role) == nil {
		_, err := p.entry.ProcessDirectedRelatedCommand(time.Now().UTC(), actorUID, dbo4linkage.RelationshipItemRolesCommand{ItemRef: facade4contactus.NewContactRefSameSpace(targetContactID), Add: &dbo4linkage.RolesCommand{RolesOfItem: []string{role}}})
		if err != nil {
			return nil, err
		}
		updates = append(updates, update.ByFieldPath([]string{"related", dbo4calendarius.ParticipantRolesModuleID, dbo4calendarius.ParticipantRolesCollectionID, targetContactID, "rolesOfItem", role}, roleKey(p.entry.Related, targetContactID, role)))
	}
	if !slices.Contains(p.entry.UserIDs, targetUID) {
		updates = append(updates, update.ByFieldName("userIDs", append(slices.Clone(p.entry.UserIDs), targetUID)))
	}
	updates = append(updates, dbo4linkage.UpdateRelatedIDs(p.ref.SpaceID, &p.entry.WithRelated, &p.entry.WithRelatedIDs)...)
	return preparedStaffUpdate(tx, dbo4calendarius.NewHappeningKey(p.ref.SpaceID, p.ref.ShowID), updates), nil
}
func preparedStaffUpdate(tx dal.ReadwriteTransaction, key *record.Key, updates []update.Update) *PreparedShowStaffRole {
	var once sync.Once
	var err error
	return &PreparedShowStaffRole{apply: func(ctx context.Context) error {
		once.Do(func() {
			if len(updates) > 0 {
				err = tx.Update(ctx, key, updates)
			}
		})
		return err
	}}
}
