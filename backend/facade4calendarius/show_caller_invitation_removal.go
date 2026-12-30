// Copyright 2026 Sneat.co
package facade4calendarius

import (
	"context"

	"github.com/dal-go/dalgo/dal"
)

// CallerInvitationRemovalVerifier is a trusted managing-product capability,
// never client input. In the supplied transaction it verifies the exact current
// queued invitation, user, revision and removal policy (including unchanged
// withdrawal evidence). It must reject a current turn for that same user and
// must not reuse verification across transaction attempts. It performs no writes.
// This is deliberately distinct from the current-turn CallerEndVerifier.
type CallerInvitationRemovalVerifier interface {
	VerifyCallerInvitationRemoval(context.Context, dal.ReadwriteTransaction, ShowEntryRef, string) error
}

// ShowCallerInvitationRemovalOutcome distinguishes an owning identity refusal
// from storage/proof errors. Exactly one field is set on success. An identity
// refusal permits no Calendar write and proves no historical role cleanup.
// Keep Plan as a pointer; its captured transaction and sync.Once must not be copied.
type ShowCallerInvitationRemovalOutcome struct {
	Plan                *PreparedShowCaller
	IdentityUnavailable bool
}

// PrepareRemoveCallerInvitationOutcomeInTx prepares removal of the managed
// show's temporary caller/speaker keys after the product verifies its current
// queued invitation. It preserves staff/unrelated roles, relationships and
// event access. Existing records do not identify which invitation granted a key:
// this is current-policy removal, not prompt-specific grant provenance.
// All reads precede the returned write-only Apply. Prepare only one Calendar
// role plan per event per transaction; create a fresh plan on each DAL retry.
func (v *ShowEntries) PrepareRemoveCallerInvitationOutcomeInTx(ctx context.Context, tx dal.ReadwriteTransaction, ref ShowEntryRef, uid string, proof CallerInvitationRemovalVerifier) (ShowCallerInvitationRemovalOutcome, error) {
	if proof == nil || uid == "" {
		return ShowCallerInvitationRemovalOutcome{}, ErrShowCallerDenied
	}
	p, err := v.readShowRoleContext(ctx, tx, ref, ErrShowCallerDenied, false)
	if err != nil {
		return ShowCallerInvitationRemovalOutcome{}, err
	}
	if err = proof.VerifyCallerInvitationRemoval(ctx, tx, ref, uid); err != nil {
		return ShowCallerInvitationRemovalOutcome{}, err
	}
	id, unavailable, err := p.endIdentity(uid)
	if err != nil {
		return ShowCallerInvitationRemovalOutcome{}, err
	}
	if unavailable {
		return ShowCallerInvitationRemovalOutcome{IdentityUnavailable: true}, nil
	}
	plan, err := p.plan(ctx, tx, uid, uid, id, "", true)
	return ShowCallerInvitationRemovalOutcome{Plan: plan}, err
}
