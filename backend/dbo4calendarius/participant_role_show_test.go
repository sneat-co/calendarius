package dbo4calendarius

import (
	"reflect"
	"testing"

	"github.com/sneat-co/sneat-core-modules/linkage/dbo4linkage"
)

func TestIsHappeningShowRole(t *testing.T) {
	for _, role := range HappeningParticipantWellKnownRoles {
		want := role == HappeningParticipantRoleHost || role == HappeningParticipantRoleModerator ||
			role == HappeningParticipantRoleCaller || role == HappeningParticipantRoleSpeaker || role == HappeningParticipantRoleViewer || role == HappeningParticipantRoleFollowUpper ||
			role == HappeningParticipantRoleGuest
		if got := IsHappeningShowRole(role); got != want {
			t.Errorf("IsHappeningShowRole(%q) = %v, want %v", role, got, want)
		}
	}
	if IsHappeningShowRole("") || IsHappeningShowRole("Host") {
		t.Error("only the exact keys are show roles")
	}
}

func TestShowRolesInRelated(t *testing.T) {
	if got := ShowRolesInRelated(nil); got != nil {
		t.Errorf("nil related = %v", got)
	}
	related := dbo4linkage.RelatedModules{
		ParticipantRolesModuleID: {ParticipantRolesCollectionID: {
			"a":    {RolesOfItem: dbo4linkage.RelationshipRoles{"speaker": {}, "teacher": {}, "host": {}}},
			"b":    {RolesOfItem: dbo4linkage.RelationshipRoles{"participant": {}}},
			"nil":  nil,
			"none": {},
		}},
		"calendarius": {"happenings": {"h1": {RolesOfItem: dbo4linkage.RelationshipRoles{"host": {}}}}},
	}
	want := map[string][]HappeningParticipantRole{"a": {"host", "speaker"}}
	if got := ShowRolesInRelated(related); !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}
