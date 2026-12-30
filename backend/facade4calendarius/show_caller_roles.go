package facade4calendarius

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"sync"
	"time"

	"github.com/dal-go/dalgo/dal"
	"github.com/dal-go/record"
	"github.com/dal-go/record/update"
	"github.com/sneat-co/calendarius/backend/dal4calendarius"
	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-core-modules/linkage/dbo4linkage"
	"github.com/sneat-co/sneat-ext-contracts/contactus/contactusmodels/const4contactus"
	"github.com/sneat-co/sneat-ext-contracts/contactus/dal4contactus"
	"github.com/sneat-co/sneat-ext-contracts/contactus/facade4contactus"
	core "github.com/sneat-co/sneat-go-core"
	"github.com/sneat-co/sneat-go-core/coretypes"
	"github.com/sneat-co/sneat-go-core/models/dbmodels"
)

var ErrShowCallerDenied = errors.New("show caller operation denied")

// CallerInvitationVerifier is a trusted managing-product adapter, never client
// input. It verifies the exact current invitation/user/revision/expiry and
// product safety through tx, without writes. Implementations must not reuse a
// successful verification across transaction attempts.
type CallerInvitationVerifier interface {
	VerifyCallerInvitation(context.Context, dal.ReadwriteTransaction, ShowEntryRef, string) error
}

// CallerEndVerifier verifies the exact current turn and product end/removal
// policy in tx. It is an internal capability, not an unauthenticated end route.
type CallerEndVerifier interface {
	VerifyCallerEnd(context.Context, dal.ReadwriteTransaction, ShowEntryRef, string) error
}

// PreparedShowCaller is bound to one preparation's transaction. Apply does no
// reads and cannot be moved to another transaction. Repeated Apply returns the
// first result without writing again, including after failure. Prepare a fresh
// plan on transaction retry. No snapshot or mutable updates are exposed.
// Keep the returned pointer: the plan contains sync.Once and must not be copied.
type PreparedShowCaller struct {
	tx       dal.ReadwriteTransaction
	key      *record.Key
	updates  []update.Update
	calendar dal4calendarius.SingleCalendarWritePlan
	once     sync.Once
	err      error
}

func (p *PreparedShowCaller) Apply(ctx context.Context) error {
	if p == nil || p.tx == nil {
		return ErrShowCallerDenied
	}
	p.once.Do(func() {
		if len(p.updates) > 0 {
			p.err = p.tx.Update(ctx, p.key, p.updates)
		}
		if p.err == nil {
			p.err = p.calendar.Apply(ctx, p.tx)
		}

	})
	return p.err
}

func (p *showRoleContext) eligible(uid string) bool {
	return slices.Contains(p.authority.spaceUserIDs, uid) || slices.Contains(p.entry.UserIDs, uid)
}
func (p *showRoleContext) roles(id string) []string {
	return dbo4calendarius.ShowRolesInRelated(p.entry.Related)[id]
}

// PrepareShowCallerInTx grants only the managed show's temporary caller role.
// A host on this show or consistent Space owner/admin may invite an existing
// contact, including an outsider. The latter receives only happening access.
func (v *ShowEntries) PrepareShowCallerInTx(ctx context.Context, tx dal.ReadwriteTransaction, ref ShowEntryRef, actorUID, targetUID string) (*PreparedShowCaller, error) {
	p, err := v.readShowRoleContext(ctx, tx, ref, ErrShowCallerDenied, true)
	if err != nil {
		return nil, err
	}
	if p.entry.Status == dbo4calendarius.HappeningStatusCanceled {
		return nil, ErrShowCallerDenied
	}
	actor, err := p.identity(actorUID)
	if err != nil {
		return nil, err
	}
	if !actor.spaceAdmin && (!p.eligible(actorUID) || !slices.Contains(p.roles(actor.contactID), dbo4calendarius.HappeningParticipantRoleHost)) {
		return nil, ErrShowCallerDenied
	}
	target, err := p.identity(targetUID)
	if err != nil {
		return nil, err
	}
	return p.plan(ctx, tx, actorUID, targetUID, target.contactID, "caller", false)
}

// PrepareAcceptCallerInTx promotes an existing caller entitlement only after
// the managing product verifies this caller's current invitation in the same tx.
func (v *ShowEntries) PrepareAcceptCallerInTx(ctx context.Context, tx dal.ReadwriteTransaction, ref ShowEntryRef, callerUID string, proof CallerInvitationVerifier) (*PreparedShowCaller, error) {
	if proof == nil {
		return nil, ErrShowCallerDenied
	}
	p, err := v.readShowRoleContext(ctx, tx, ref, ErrShowCallerDenied, true)
	if err != nil {
		return nil, err
	}
	if p.entry.Status == dbo4calendarius.HappeningStatusCanceled {
		return nil, ErrShowCallerDenied
	}
	caller, err := p.identity(callerUID)
	if err != nil {
		return nil, err
	}
	if !p.eligible(callerUID) || !slices.Contains(p.roles(caller.contactID), dbo4calendarius.HappeningParticipantRoleCaller) {
		return nil, ErrShowCallerDenied
	}
	if err = proof.VerifyCallerInvitation(ctx, tx, ref, callerUID); err != nil {
		return nil, err
	}
	return p.plan(ctx, tx, callerUID, callerUID, caller.contactID, "speaker", false)
}

// PrepareEndCallerInTx removes only temporary caller/speaker keys. Other roles,
// contact relationships and happening access remain intact. The trusted product
// verifier supplies exact-turn/expiry/host-removal authorization, even on End.
func (v *ShowEntries) PrepareEndCallerInTx(ctx context.Context, tx dal.ReadwriteTransaction, ref ShowEntryRef, callerUID string, proof CallerEndVerifier) (*PreparedShowCaller, error) {
	outcome, err := v.PrepareEndCallerOutcomeInTx(ctx, tx, ref, callerUID, proof)
	if err != nil {
		return nil, err
	}
	if outcome.IdentityUnavailable {
		return nil, ErrShowCallerDenied
	}
	return outcome.Plan, nil
}

// ShowCallerEndOutcome separates verified identity refusal from read/proof errors.
// Exactly one field is set on success. IdentityUnavailable permits no role write;
// the trusted product must decide its own exact-turn privacy cleanup policy.
// Keep Plan as a pointer; never value-copy its sync.Once state.
type ShowCallerEndOutcome struct {
	Plan                *PreparedShowCaller
	IdentityUnavailable bool
}

// PrepareEndCallerOutcomeInTx verifies the trusted end proof before exposing an
// identity refusal. Storage and proof errors always return a zero outcome, even
// when an error happens to equal ErrShowCallerDenied. No writes occur here.
func (v *ShowEntries) PrepareEndCallerOutcomeInTx(ctx context.Context, tx dal.ReadwriteTransaction, ref ShowEntryRef, callerUID string, proof CallerEndVerifier) (ShowCallerEndOutcome, error) {
	if proof == nil || callerUID == "" {
		return ShowCallerEndOutcome{}, ErrShowCallerDenied
	}
	p, err := v.readShowRoleContext(ctx, tx, ref, ErrShowCallerDenied, false)
	if err != nil {
		return ShowCallerEndOutcome{}, err
	}
	if err = proof.VerifyCallerEnd(ctx, tx, ref, callerUID); err != nil {
		return ShowCallerEndOutcome{}, err
	}
	contactID, unavailable, err := p.endIdentity(callerUID)
	if err != nil {
		return ShowCallerEndOutcome{}, err
	}
	if unavailable {
		return ShowCallerEndOutcome{IdentityUnavailable: true}, nil
	}
	plan, err := p.plan(ctx, tx, callerUID, callerUID, contactID, "", true)
	return ShowCallerEndOutcome{Plan: plan}, err
}

func (p *showRoleContext) plan(ctx context.Context, tx dal.ReadwriteTransaction, actorUID, targetUID, id, role string, end bool) (*PreparedShowCaller, error) {
	beforeCalendar := dbo4calendarius.ProjectSingleCalendar(p.ref.SpaceID, p.entry)
	var updates []update.Update
	path := []string{"related", dbo4calendarius.ParticipantRolesModuleID, dbo4calendarius.ParticipantRolesCollectionID, id, "rolesOfItem"}
	if end {
		item := p.entry.Related[dbo4calendarius.ParticipantRolesModuleID][dbo4calendarius.ParticipantRolesCollectionID][id]
		if item != nil {
			for _, r := range []string{"caller", "speaker"} {
				if _, ok := item.RolesOfItem[r]; ok {
					delete(item.RolesOfItem, r)
					updates = append(updates, update.DeleteByFieldPath(append(slices.Clone(path), r)...))
				}
			}
		}
	} else {
		ref := facade4contactus.NewContactRefSameSpace(id)
		changes, err := p.entry.ProcessDirectedRelatedCommand(time.Now().UTC(), actorUID, dbo4linkage.RelationshipItemRolesCommand{ItemRef: ref, Add: &dbo4linkage.RolesCommand{RolesOfItem: []string{role}}})
		if err != nil {
			return nil, fmt.Errorf("prepare show caller role: %w", err)
		}
		if len(changes) > 0 {
			item := p.entry.Related[dbo4calendarius.ParticipantRolesModuleID][dbo4calendarius.ParticipantRolesCollectionID][id]
			updates = append(updates, update.ByFieldPath(append(path, role), item.RolesOfItem[role]))
		}
		if !slices.Contains(p.entry.UserIDs, targetUID) {
			p.entry.UserIDs = append(slices.Clone(p.entry.UserIDs), targetUID)
			updates = append(updates, update.ByFieldName("userIDs", p.entry.UserIDs))
		}
	}
	updates = append(updates, dbo4linkage.UpdateRelatedIDs(p.ref.SpaceID, &p.entry.WithRelated, &p.entry.WithRelatedIDs)...)
	calendar, err := p.planShowCalendar(ctx, tx, beforeCalendar)
	if err != nil {
		return nil, err
	}
	return &PreparedShowCaller{tx: tx, key: dbo4calendarius.NewHappeningKey(p.ref.SpaceID, p.ref.ShowID), updates: updates, calendar: calendar}, nil
}

// ShowCallerAccess contains validated show-scoped identity, never raw Contactus
// authority for the host to reinterpret. Roles are the recognized existing show
// roles; CanHost is current host or consistent member owner/admin authority.
type ShowCallerAccess struct {
	ContactID string
	Roles     []string
	CanHost   bool
}

// ReadShowCallerAccess uses the supplied snapshot and writes nothing. A denied
// member is never retried as an outsider. Consumers still check their operation's
// required role and current product lifecycle/consent/turn in this transaction.
func (v *ShowEntries) ReadShowCallerAccess(ctx context.Context, getter dal.ReadSession, ref ShowEntryRef, uid string) (ShowCallerAccess, error) {
	p, err := v.readShowRoleContext(ctx, getter, ref, ErrShowCallerDenied, true)
	if err != nil {
		return ShowCallerAccess{}, err
	}
	who, err := p.identity(uid)
	if err != nil {
		return ShowCallerAccess{}, err
	}
	if !p.eligible(uid) {
		return ShowCallerAccess{}, ErrShowCallerDenied
	}
	roles := p.roles(who.contactID)
	return ShowCallerAccess{ContactID: who.contactID, Roles: roles, CanHost: who.spaceAdmin || slices.Contains(roles, dbo4calendarius.HappeningParticipantRoleHost)}, nil
}

// endIdentity is revocation-only: archive removes the module brief while
// retaining the actual user-bound document. No access/grant path uses it.
func (p *showRoleContext) endIdentity(uid string) (string, bool, error) {
	a := p.authority
	if err := a.loadContacts(); err != nil {
		return "", false, err
	}
	parent := coretypes.NewSpaceModuleKey(p.ref.SpaceID, const4contactus.ExtensionID)
	query := dal.From(dal.NewCollectionRef(const4contactus.ContactsCollection, "c", parent)).NewQuery().WhereField("userID", dal.Equal, uid).Limit(2).SelectIntoRecord(func() record.Record {
		return record.NewRecordWithData(record.NewIncompleteKey(const4contactus.ContactsCollection, reflect.String, parent), new(contactDocProjection))
	})
	rows, err := dal.ExecuteQueryAndReadAllToRecords(a.ctx, query, p.tx)
	if err != nil {
		return "", false, err
	}
	if len(rows) != 1 {
		return "", true, nil
	}
	id, ok := rows[0].Key().ID.(string)
	if !ok || !core.IsAlphanumericOrUnderscore(id) {
		return "", true, nil
	}
	doc := rows[0].Data().(*contactDocProjection)
	if doc.UserID != uid || rows[0].Key().String() != dal4contactus.NewContactKey(p.ref.SpaceID, id).String() {
		return "", true, nil
	}
	for other, b := range a.contacts {
		if b != nil && b.UserID == uid && other != id {
			return "", true, nil
		}
	}
	brief := a.contacts[id]
	if brief == nil {
		if doc.Status != dbmodels.StatusArchived && doc.Status != dbmodels.StatusDeleted {
			return "", true, nil
		}
	} else if brief.UserID != uid {
		return "", true, nil
	}
	if p.entry.Related[dbo4calendarius.ParticipantRolesModuleID][dbo4calendarius.ParticipantRolesCollectionID][id] == nil {
		return "", true, nil
	}
	return id, false, nil
}
