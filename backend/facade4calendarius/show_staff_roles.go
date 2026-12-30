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
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-core-modules/linkage/dbo4linkage"
	"github.com/sneat-co/sneat-ext-contracts/contactus/dal4contactus"
	"github.com/sneat-co/sneat-ext-contracts/contactus/facade4contactus"
	core "github.com/sneat-co/sneat-go-core"
)

// isStaffGrantRole: the roles QnAStage's staff grant port may grant.
func isStaffGrantRole(role string) bool {
	switch role {
	case dbo4calendarius.HappeningParticipantRoleHost, dbo4calendarius.HappeningParticipantRoleModerator,
		dbo4calendarius.HappeningParticipantRoleFollowUpper, dbo4calendarius.HappeningParticipantRoleViewer:
		return true
	}
	return false
}

// processDirectedRelatedCommand and processRelatedCommand are seams over the
// linkage model's command processing, so tests can make it fail.
var (
	processDirectedRelatedCommand = func(w *dbo4linkage.WithRelated, now time.Time, userID string, command dbo4linkage.RelationshipItemRolesCommand) ([]update.Update, error) {
		return w.ProcessDirectedRelatedCommand(now, userID, command)
	}
	processRelatedCommand = func(w *dbo4linkage.WithRelated, now time.Time, userID string, command dbo4linkage.RelationshipItemRolesCommand) ([]update.Update, error) {
		return w.ProcessRelatedCommand(now, userID, command)
	}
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
	if actorUID == "" || !core.IsAlphanumericOrUnderscore(targetContactID) || !isStaffGrantRole(role) {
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
	if brief == nil {
		return nil, ErrShowStaffGrantDenied
	}
	targetUID := brief.UserID
	member := targetUID != "" && slices.Contains(p.authority.spaceUserIDs, targetUID)
	// Host, moderator and follow-upper are held by Space members only; a
	// viewer may be a contact who is not a member, like a caller or speaker.
	if !member && role != dbo4calendarius.HappeningParticipantRoleViewer {
		return nil, ErrShowStaffGrantDenied
	}
	// Like a caller (PrepareShowCallerInTx), a contact with a user, member or
	// not, must resolve to exactly that user and is added to the entry's users,
	// which is what lets ReadShowCallerAccess admit them. A contact with no
	// user cannot sign in and gets only the role.
	if targetUID != "" {
		if _, err = p.identity(targetUID); err != nil {
			return nil, err
		}
	}

	return p.prepareStaffUpdate(ctx, tx, actorUID, targetContactID, targetUID, role)
}

// PrepareShowGuestInTx gives the guest role on the show entry to the user
// guestUID, invited by inviterUID, typically when the guest accepts an
// invitation. Everything is checked again in the caller's transaction, so an
// inviter who has lost the authority since inviting can no longer admit
// anyone:
//
//   - the entry is a show entry that is not canceled, in an active Space;
//   - the inviter is one of the Space's users, resolves by the identity rule
//     and may change the guest role (the viewer rule: the Space's owner or
//     admins, or the entry's host);
//   - the guest resolves by the identity rule to exactly one existing active
//     contact, a member or not. No contact is ever created here.
//
// The guest's contact gets the guest role and guestUID joins the entry's
// users. Both are skipped when already present, so a repeat is a no-op.
// Inviter and guest may be the same user when that user may change the role.
// Every refusal is ErrShowStaffGrantDenied.
func (v *ShowEntries) PrepareShowGuestInTx(ctx context.Context, tx dal.ReadwriteTransaction, ref ShowEntryRef, inviterUID, guestUID string) (*PreparedShowStaffRole, error) {
	if inviterUID == "" || guestUID == "" {
		return nil, ErrShowStaffGrantDenied
	}
	p, err := v.readShowRoleContext(ctx, tx, ref, ErrShowStaffGrantDenied, true)
	if err != nil {
		return nil, err
	}
	if p.entry.Status == dbo4calendarius.HappeningStatusCanceled || !slices.Contains(p.authority.spaceUserIDs, inviterUID) {
		return nil, ErrShowStaffGrantDenied
	}
	inviter, err := p.identity(inviterUID)
	if err != nil {
		return nil, err
	}
	if !p.authority.mayChange(inviter, dbo4calendarius.HappeningParticipantRoleGuest) {
		return nil, ErrShowStaffGrantDenied
	}
	guest, err := p.identity(guestUID)
	if err != nil {
		return nil, err
	}
	return p.prepareStaffUpdate(ctx, tx, inviterUID, guest.contactID, guestUID, dbo4calendarius.HappeningParticipantRoleGuest)
}

func (p *showRoleContext) prepareStaffUpdate(ctx context.Context, tx dal.ReadwriteTransaction, actorUID, targetContactID, targetUID, role string) (*PreparedShowStaffRole, error) {
	beforeCalendar := dbo4calendarius.ProjectSingleCalendar(p.ref.SpaceID, p.entry)
	var updates []update.Update
	if roleKey(p.entry.Related, targetContactID, role) == nil {
		_, err := processDirectedRelatedCommand(&p.entry.WithRelated, time.Now().UTC(), actorUID, dbo4linkage.RelationshipItemRolesCommand{ItemRef: facade4contactus.NewContactRefSameSpace(targetContactID), Add: &dbo4linkage.RolesCommand{RolesOfItem: []string{role}}})
		if err != nil {
			return nil, err
		}
		updates = append(updates, update.ByFieldPath([]string{"related", dbo4calendarius.ParticipantRolesModuleID, dbo4calendarius.ParticipantRolesCollectionID, targetContactID, "rolesOfItem", role}, roleKey(p.entry.Related, targetContactID, role)))
	}
	if targetUID != "" && !slices.Contains(p.entry.UserIDs, targetUID) {
		updates = append(updates, update.ByFieldName("userIDs", append(slices.Clone(p.entry.UserIDs), targetUID)))
	}
	updates = append(updates, dbo4linkage.UpdateRelatedIDs(p.ref.SpaceID, &p.entry.WithRelated, &p.entry.WithRelatedIDs)...)
	return p.prepareStaffWrite(ctx, tx, updates, beforeCalendar)
}
func (p *showRoleContext) prepareStaffWrite(ctx context.Context, tx dal.ReadwriteTransaction, updates []update.Update,
	before dbo4calendarius.SingleCalendarProjection,
) (*PreparedShowStaffRole, error) {
	calendar, err := p.planShowCalendar(ctx, tx, before)
	if err != nil {
		return nil, err
	}
	key := dbo4calendarius.NewHappeningKey(p.ref.SpaceID, p.ref.ShowID)
	var once sync.Once
	return &PreparedShowStaffRole{apply: func(ctx context.Context) error {
		once.Do(func() {
			if len(updates) > 0 {
				err = tx.Update(ctx, key, updates)
			}
			if err == nil {
				err = calendar.Apply(ctx, tx)
			}
		})
		return err
	}}, nil
}

func (p *showRoleContext) planShowCalendar(ctx context.Context, tx dal.ReadwriteTransaction, before dbo4calendarius.SingleCalendarProjection) (dal4calendarius.SingleCalendarWritePlan, error) {
	return dal4calendarius.PlanSingleCalendarChange(ctx, tx, p.ref.SpaceID, p.ref.ShowID,
		before, dbo4calendarius.ProjectSingleCalendar(p.ref.SpaceID, p.entry), nil)
}

// ShowRoleHolders lists, sorted, the contacts holding role on the show entry,
// read in the caller's transaction (for example to count viewers against a cap).
func (v *ShowEntries) ShowRoleHolders(ctx context.Context, tx dal.ReadSession, ref ShowEntryRef, role string) ([]string, error) {
	p, err := v.readShowRoleContext(ctx, tx, ref, ErrShowStaffGrantDenied, false)
	if err != nil {
		return nil, err
	}
	var holders []string
	for contactID, roles := range dbo4calendarius.ShowRolesInRelated(p.entry.Related) {
		if slices.Contains(roles, role) {
			holders = append(holders, contactID)
		}
	}
	slices.Sort(holders)
	return holders, nil
}

// PrepareRemoveShowStaffRoleInTx removes ONE role (only viewer or guest) from
// one contact of the show entry, under the same authority rule as granting it
// (both: the Space's owner or admins, or the entry's host). The contact's
// other roles are never touched, and the contact need not exist any more, so
// a stale viewer or guest key can be cleaned up.
func (v *ShowEntries) PrepareRemoveShowStaffRoleInTx(ctx context.Context, tx dal.ReadwriteTransaction, ref ShowEntryRef, actorUID, targetContactID, role string) (*PreparedShowStaffRole, error) {
	if actorUID == "" || !core.IsAlphanumericOrUnderscore(targetContactID) ||
		(role != dbo4calendarius.HappeningParticipantRoleViewer && role != dbo4calendarius.HappeningParticipantRoleGuest) {
		return nil, ErrShowStaffGrantDenied
	}
	p, err := v.readShowRoleContext(ctx, tx, ref, ErrShowStaffGrantDenied, false)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(p.authority.spaceUserIDs, actorUID) {
		return nil, ErrShowStaffGrantDenied
	}
	actor, err := p.identity(actorUID)
	if err != nil {
		return nil, err
	}
	if !p.authority.mayChange(actor, role) {
		return nil, ErrShowStaffGrantDenied
	}
	beforeCalendar := dbo4calendarius.ProjectSingleCalendar(p.ref.SpaceID, p.entry)
	var updates []update.Update
	if roleKey(p.entry.Related, targetContactID, role) != nil {
		updates, err = processDirectedRelatedCommand(&p.entry.WithRelated, time.Now().UTC(), actorUID, dbo4linkage.RelationshipItemRolesCommand{
			ItemRef: facade4contactus.NewContactRefSameSpace(targetContactID),
			Remove:  &dbo4linkage.RolesCommand{RolesOfItem: []string{role}},
		})
		if err != nil {
			return nil, err
		}
		updates = append(updates, dbo4linkage.UpdateRelatedIDs(p.ref.SpaceID, &p.entry.WithRelated, &p.entry.WithRelatedIDs)...)
		// A non-member's access came with the role: when the contact holds no
		// role on the entry any more (whether or not the link itself survives,
		// for example as an association), their user leaves the entry's users
		// too. A Space member keeps it (members reach the entry as members).
		uid, err := p.contactUserID(targetContactID)
		if err != nil {
			return nil, err
		}
		item := p.entry.Related[dbo4calendarius.ParticipantRolesModuleID][dbo4calendarius.ParticipantRolesCollectionID][targetContactID]
		if uid != "" && (item == nil || len(item.RolesOfItem) == 0) &&
			!slices.Contains(p.authority.spaceUserIDs, uid) && slices.Contains(p.entry.UserIDs, uid) {
			p.entry.UserIDs = slices.DeleteFunc(slices.Clone(p.entry.UserIDs), func(id string) bool { return id == uid })
			updates = append(updates, update.ByFieldName("userIDs", p.entry.UserIDs))
		}
	}
	return p.prepareStaffWrite(ctx, tx, updates, beforeCalendar)
}

// contactUserID is the user a contact is bound to: from its brief, or, when
// the brief is gone (archived), from the contact document. A contact with
// neither has no user to revoke.
func (p *showRoleContext) contactUserID(contactID string) (string, error) {
	if brief := p.authority.contacts[contactID]; brief != nil {
		return brief.UserID, nil
	}
	doc := new(contactDocProjection)
	if err := p.tx.Get(p.authority.ctx, record.NewRecordWithData(dal4contactus.NewContactKey(p.ref.SpaceID, contactID), doc)); err != nil {
		if record.IsNotFound(err) {
			return "", nil
		}
		return "", err
	}
	return doc.UserID, nil
}
