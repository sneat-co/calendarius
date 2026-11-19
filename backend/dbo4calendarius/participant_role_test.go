package dbo4calendarius

import (
	"reflect"
	"slices"
	"testing"

	"github.com/sneat-co/sneat-core-modules/linkage/dbo4linkage"
	"github.com/stretchr/testify/assert"
)

// TestEveryHappeningParticipantRoleConstIsWellKnown enforces the pairing between
// the constants and the hand-maintained well-known list. const4contactus learned
// this the hard way: SpaceMemberRoleOwner was the one constant missing from
// SpaceMemberWellKnownRoles, and every owner-granting invite raised a permanent
// false alarm in the detector meant to catch unreviewed roles. Do not delete
// this test to add a role faster.
func TestEveryHappeningParticipantRoleConstIsWellKnown(t *testing.T) {
	declared := []HappeningParticipantRole{
		HappeningParticipantRoleParticipant,
		HappeningParticipantRoleTeacher,
		HappeningParticipantRoleOrganizer,
		HappeningParticipantRoleAssistant,
		HappeningParticipantRoleHost,
		HappeningParticipantRoleModerator,
		HappeningParticipantRoleCaller,
		HappeningParticipantRoleSpeaker,
		HappeningParticipantRoleViewer,
		HappeningParticipantRoleFollowUpper,
		HappeningParticipantRoleGuest,
	}
	for _, role := range declared {
		if !slices.Contains(HappeningParticipantWellKnownRoles, role) {
			t.Errorf("role const %q is not in HappeningParticipantWellKnownRoles", role)
		}
	}
	if len(HappeningParticipantWellKnownRoles) != len(declared) {
		t.Errorf("HappeningParticipantWellKnownRoles has %d entries, %d constants are declared:"+
			" a role was added to the list without a constant (or this test was not updated)",
			len(HappeningParticipantWellKnownRoles), len(declared))
	}
}

// TestHappeningParticipantRoleValues pins the exact wire values. These are
// persisted as `rolesOfItem` map KEYS in every space's happening documents, so
// renaming one is a data migration, not a refactor.
func TestHappeningParticipantRoleValues(t *testing.T) {
	want := []string{"participant", "teacher", "organizer", "assistant", "host", "moderator", "caller", "speaker", "viewer", "follow-upper", "guest"}
	got := []string{
		HappeningParticipantRoleParticipant,
		HappeningParticipantRoleTeacher,
		HappeningParticipantRoleOrganizer,
		HappeningParticipantRoleAssistant,
		HappeningParticipantRoleHost,
		HappeningParticipantRoleModerator,
		HappeningParticipantRoleCaller,
		HappeningParticipantRoleSpeaker,
		HappeningParticipantRoleViewer,
		HappeningParticipantRoleFollowUpper,
		HappeningParticipantRoleGuest,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("participant role values changed: got %v, want %v (this is stored data)", got, want)
	}
}

func TestIsKnownHappeningParticipantRole(t *testing.T) {
	for _, role := range HappeningParticipantWellKnownRoles {
		if !IsKnownHappeningParticipantRole(role) {
			t.Errorf("IsKnownHappeningParticipantRole(%q) = false, want true", role)
		}
	}
	// The empty string must NOT be known: "no role supplied" is resolved to the
	// default by the request layer, never treated as a valid stored role key.
	for _, role := range []string{"", "Teacher", "TEACHER", " teacher", "student", "owner", "event-attendee",
		"Host", "HOST", " host", "event-host", "Moderator", "Caller", "callers", "spectator", "onAir",
		"Speaker", "SPEAKER", " speaker", "speaker ", "speakers", "speak", "Viewer", "VIEWER", " viewer", "viewers", "event-speaker", "Guest", "GUEST", " guest", "guests"} {
		if IsKnownHappeningParticipantRole(role) {
			t.Errorf("IsKnownHappeningParticipantRole(%q) = true, want false", role)
		}
	}
}

func TestValidateHappeningParticipantRolesInRelated(t *testing.T) {
	t.Run("nil_or_empty_related", func(t *testing.T) {
		assert.NoError(t, ValidateHappeningParticipantRolesInRelated(nil))
		assert.NoError(t, ValidateHappeningParticipantRolesInRelated(dbo4linkage.RelatedModules{}))
	})

	t.Run("nil_item_ignored", func(t *testing.T) {
		rel := dbo4linkage.RelatedModules{
			ParticipantRolesModuleID: {
				ParticipantRolesCollectionID: {
					"c1": nil,
				},
			},
		}
		assert.NoError(t, ValidateHappeningParticipantRolesInRelated(rel))
	})

	t.Run("valid_role_of_item", func(t *testing.T) {
		rel := dbo4linkage.RelatedModules{
			ParticipantRolesModuleID: {
				ParticipantRolesCollectionID: {
					"c1": &dbo4linkage.RelatedItem{
						RolesOfItem: dbo4linkage.RelationshipRoles{HappeningParticipantRoleParticipant: nil},
					},
				},
			},
		}
		assert.NoError(t, ValidateHappeningParticipantRolesInRelated(rel))
	})

	t.Run("unknown_role_of_item", func(t *testing.T) {
		rel := dbo4linkage.RelatedModules{
			ParticipantRolesModuleID: {
				ParticipantRolesCollectionID: {
					"c1": &dbo4linkage.RelatedItem{
						RolesOfItem: dbo4linkage.RelationshipRoles{"unknown": nil},
					},
				},
			},
		}
		assert.Error(t, ValidateHappeningParticipantRolesInRelated(rel))
	})

	t.Run("unsupported_roles_to_item", func(t *testing.T) {
		rel := dbo4linkage.RelatedModules{
			ParticipantRolesModuleID: {
				ParticipantRolesCollectionID: {
					"c1": &dbo4linkage.RelatedItem{
						RolesOfItem: dbo4linkage.RelationshipRoles{HappeningParticipantRoleTeacher: nil},
						RolesToItem: dbo4linkage.RelationshipRoles{"something": nil},
					},
				},
			},
		}
		assert.Error(t, ValidateHappeningParticipantRolesInRelated(rel))
	})
}

// TestShowRolesAreAdditive pins that the live-show roles were ADDED after the
// four roles every stored happening may already hold: same values, same order,
// same default. A reorder or a rename here would change what existing readers
// and the UI picker see.
func TestShowRolesAreAdditive(t *testing.T) {
	assert.Equal(t,
		[]HappeningParticipantRole{"participant", "teacher", "organizer", "assistant"},
		HappeningParticipantWellKnownRoles[:4])
	assert.Equal(t,
		[]HappeningParticipantRole{"host", "moderator", "caller", "speaker", "viewer", "follow-upper", "guest"},
		HappeningParticipantWellKnownRoles[4:])
	for _, role := range []HappeningParticipantRole{
		HappeningParticipantRoleHost, HappeningParticipantRoleModerator, HappeningParticipantRoleCaller,
		HappeningParticipantRoleSpeaker, HappeningParticipantRoleViewer,
		HappeningParticipantRoleFollowUpper, HappeningParticipantRoleGuest,
	} {
		rel := dbo4linkage.RelatedModules{
			ParticipantRolesModuleID: {
				ParticipantRolesCollectionID: {
					"c1": &dbo4linkage.RelatedItem{RolesOfItem: dbo4linkage.RelationshipRoles{role: nil}},
				},
			},
		}
		assert.NoError(t, ValidateHappeningParticipantRolesInRelated(rel), role)
	}
}
