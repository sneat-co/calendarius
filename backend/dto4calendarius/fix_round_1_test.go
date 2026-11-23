package dto4calendarius

import (
	"slices"
	"testing"

	"github.com/sneat-co/calendarius/backend/dbo4calendarius"
	"github.com/sneat-co/sneat-core-modules/linkage/dbo4linkage"
	"github.com/stretchr/testify/assert"
	"github.com/strongo/validation"
)

// relatedWithRoles builds the caller-supplied related map every write route
// accepts: related["contactus"]["contacts"][id].rolesOfItem.
func relatedWithRoles(contactID string, roles ...string) dbo4linkage.RelatedModules {
	relationshipRoles := make(dbo4linkage.RelationshipRoles, len(roles))
	for _, role := range roles {
		relationshipRoles[role] = &dbo4linkage.RelationshipRole{}
	}
	return dbo4linkage.RelatedModules{
		dbo4calendarius.ParticipantRolesModuleID: dbo4linkage.RelatedCollections{
			dbo4calendarius.ParticipantRolesCollectionID: dbo4linkage.RelatedItems{
				contactID: &dbo4linkage.RelatedItem{RolesOfItem: relationshipRoles},
			},
		},
	}
}

// ─── MB-1 at the request layer ───

// TestCreateHappeningRequestRefusesUnknownRoles is MB-1 where it is decided.
// The facade's ref guard answers WHO may be linked; nothing answered WITH WHAT
// ROLE, so create_happening copied `owner` and `principal` straight into
// storage while add_participants refused them — a vocabulary closed on one
// route and open on another.
func TestCreateHappeningRequestRefusesUnknownRoles(t *testing.T) {
	for _, role := range []string{"owner", "principal", "Teacher"} {
		t.Run(role, func(t *testing.T) {
			request := CreateHappeningRequest{
				SpaceRequest: validHappeningRequest().SpaceRequest,
				Happening:    validHappeningBrief(),
			}
			request.Happening.Related = relatedWithRoles("c1", role)
			err := request.Validate()
			assert.Error(t, err)
			assert.True(t, validation.IsBadRequestError(err),
				"an unknown role is the CALLER's error (400), not a 500: %v", err)
		})
	}
}

// TestCreateHappeningRequestRefusesUnknownRoleOnASlot: a slot carries its own
// related map, so a guard covering only the happening level leaves the same hole
// one level down.
func TestCreateHappeningRequestRefusesUnknownRoleOnASlot(t *testing.T) {
	request := CreateHappeningRequest{
		SpaceRequest: validHappeningRequest().SpaceRequest,
		Happening:    validHappeningBrief(),
	}
	request.Happening.Slots["s1"].Related = relatedWithRoles("c1", "owner")
	err := request.Validate()
	assert.Error(t, err)
	assert.True(t, validation.IsBadRequestError(err), "got %v", err)
}

// TestCreateHappeningRequestSkipsNilSlots: the slot map is caller-supplied, so
// `"slots": {"s1": null}` is a body somebody will send. It must reach Validate's
// existing answer, not a nil deref inside the role guard — the same
// validate-before-deref rule the create facade already documents.
func TestCreateHappeningRequestSkipsNilSlots(t *testing.T) {
	request := CreateHappeningRequest{
		SpaceRequest: validHappeningRequest().SpaceRequest,
		Happening:    validHappeningBrief(),
	}
	request.Happening.Slots["nil-slot"] = nil
	assert.NotPanics(t, func() { _ = request.Validate() })
}

func TestCreateHappeningRequestAcceptsKnownRoles(t *testing.T) {
	request := CreateHappeningRequest{
		SpaceRequest: validHappeningRequest().SpaceRequest,
		Happening:    validHappeningBrief(),
	}
	request.Happening.Related = relatedWithRoles("c1",
		dbo4calendarius.HappeningParticipantRoleTeacher,
		dbo4calendarius.HappeningParticipantRoleOrganizer)
	assert.NoError(t, request.Validate())
}

// TestHappeningSlotRequestRefusesUnknownRole covers add_slot / update_slot, the
// other two routes that take a caller-supplied rolesOfItem map.
func TestHappeningSlotRequestRefusesUnknownRole(t *testing.T) {
	request := HappeningSlotRequest{
		HappeningRequest: validHappeningRequest(),
		Slot:             validSlotWithID(),
	}
	request.Slot.Related = relatedWithRoles("c1", "owner")
	err := request.Validate()
	assert.Error(t, err)
	assert.True(t, validation.IsBadRequestError(err), "got %v", err)
}

// ─── N-2: one normalisation layer, shared by both write routes ───

// TestCreateHappeningRequestNormalizeTags pins that the create route applies the
// SAME canonicalisation the update route does, from the same layer. A school
// typing "Guitar " and one typing "guitar" must be filterable as one lesson
// whichever route stored them.
func TestCreateHappeningRequestNormalizeTags(t *testing.T) {
	request := CreateHappeningRequest{
		SpaceRequest: validHappeningRequest().SpaceRequest,
		Happening:    validHappeningBrief(),
	}
	request.Happening.Tags = []string{"Guitar", " guitar ", "", "Beginner-Group"}
	request.NormalizeTags()
	assert.True(t, slices.Equal(request.Happening.Tags, []string{"guitar", "beginner-group"}),
		"got %v", request.Happening.Tags)
}

// TestCreateHappeningRequestNormalizeTagsIsNilSafe: a body with no "happening"
// key must fall through to Validate's 400, not panic in the normaliser that runs
// before it.
func TestCreateHappeningRequestNormalizeTagsIsNilSafe(t *testing.T) {
	request := CreateHappeningRequest{SpaceRequest: validHappeningRequest().SpaceRequest}
	assert.NotPanics(t, request.NormalizeTags)
	assert.Error(t, request.Validate())
}

// ─── The role on an add ref ───

func TestHappeningContactRefRoleOrDefault(t *testing.T) {
	// Absent means "participant" — the exact value every pre-existing caller
	// produced, which is why no stored happening needs migrating.
	assert.Equal(t, dbo4calendarius.HappeningParticipantRoleParticipant,
		validHappeningContactRef().RoleOrDefault())

	withRole := validHappeningContactRef()
	withRole.Role = dbo4calendarius.HappeningParticipantRoleTeacher
	assert.Equal(t, dbo4calendarius.HappeningParticipantRoleTeacher, withRole.RoleOrDefault())
}

func TestHappeningContactRefRefusesUnknownRole(t *testing.T) {
	ref := validHappeningContactRef()
	ref.Role = "student"
	err := ref.Validate()
	assert.Error(t, err)
	assert.True(t, validation.IsBadRequestError(err), "got %v", err)
}

// ─── SF-1: the remove request is its own type, with no role ───

func TestRemoveHappeningContactsRequestValidate(t *testing.T) {
	tests := []struct {
		name    string
		req     RemoveHappeningContactsRequest
		wantErr bool
	}{
		{"valid", RemoveHappeningContactsRequest{
			HappeningRequest: validHappeningRequest(),
			Contacts:         []dbo4linkage.ShortSpaceModuleItemRef{validContactRef()},
		}, false},
		{"invalid_happening_request", RemoveHappeningContactsRequest{
			HappeningRequest: HappeningRequest{},
			Contacts:         []dbo4linkage.ShortSpaceModuleItemRef{validContactRef()},
		}, true},
		{"no_contacts", RemoveHappeningContactsRequest{
			HappeningRequest: validHappeningRequest(),
		}, true},
		{"invalid_contact", RemoveHappeningContactsRequest{
			HappeningRequest: validHappeningRequest(),
			Contacts:         []dbo4linkage.ShortSpaceModuleItemRef{{}},
		}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.req.Validate()
			if tt.wantErr {
				assert.Error(t, err)
				// Every refusal on this route is the CALLER's error. The
				// happening-request branch is the exception the shared type
				// already owns, so only the contact branches are asserted 400.
				if tt.name != "invalid_happening_request" {
					assert.True(t, validation.IsBadRequestError(err), "got %T: %v", err, err)
				}
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

// TestRemoveHappeningContactsRequestAdaptsToTheSharedShape: the adapter is what
// lets the remove path run the SAME cross-space guard as the add path
// (B'-GAP-1/GAP-2) instead of keeping a second copy that can drift. The refs
// must arrive with no role, which is what "removal is role-agnostic" means.
func TestRemoveHappeningContactsRequestAdaptsToTheSharedShape(t *testing.T) {
	request := RemoveHappeningContactsRequest{
		HappeningRequest: validHappeningRequest(),
		Contacts: []dbo4linkage.ShortSpaceModuleItemRef{
			{ID: "c1"}, {ID: "c2", SpaceID: "space1"},
		},
	}
	adapted := request.AsHappeningContactsRequest()
	assert.Equal(t, request.HappeningRequest, adapted.HappeningRequest)
	assert.Len(t, adapted.Contacts, 2)
	for i, contact := range adapted.Contacts {
		assert.Equal(t, request.Contacts[i], contact.ShortSpaceModuleItemRef)
		assert.Empty(t, contact.Role, "the remove path must carry no role")
	}
	assert.NoError(t, adapted.Validate())
}

// ─── MB-2: every field of the update request is optional ───

func TestUpdateHappeningRequestNormalizedTags(t *testing.T) {
	// Absent -> nil: "this request does not mention tags".
	assert.Nil(t, UpdateHappeningRequest{}.NormalizedTags())
	// Explicit list -> canonical form, which is what gets stored and what the
	// validator below checks.
	request := UpdateHappeningRequest{Tags: &[]string{"Guitar", " guitar "}}
	assert.True(t, slices.Equal(request.NormalizedTags(), []string{"guitar"}),
		"got %v", request.NormalizedTags())
	// An explicit [] also normalises to nil -- which is why callers must test
	// v.Tags != nil to tell "clear them" from "leave them alone".
	assert.Empty(t, UpdateHappeningRequest{Tags: &[]string{}}.NormalizedTags())
}

// TestUpdateHappeningRequestRefusesBadTags: a tag that survives normalisation
// and is still invalid must reach the caller as THEIR error. This is the branch
// that makes the normalise-then-validate split safe.
func TestUpdateHappeningRequestRefusesBadTags(t *testing.T) {
	request := UpdateHappeningRequest{
		HappeningRequest: validHappeningRequest(),
		Title:            ptrTo("New title"),
		Tags:             &[]string{"guitar\npiano"},
	}
	err := request.Validate()
	assert.Error(t, err)
	assert.True(t, validation.IsBadRequestError(err), "got %T: %v", err, err)
}

// ─── MB-1-R: adjust_slot was the FOURTH caller-supplied related path ───

// TestHappeningSlotDateRequestRefusesUnknownRole closes the hole round 2 found.
//
// adjust_slot takes HappeningSlotDateRequest, whose Slot is a HappeningSlotWithID
// embedding dbo4calendarius.HappeningSlot, which embeds dbo4linkage.WithRelated
// — and happening_slot_adjust.go stores that slot VERBATIM as a calendar-day
// adjustment. The reviewer's probe planted [Teacher owner principal] there,
// `owner` included, while a comment in this very PR claimed add_slot and
// update_slot were "the other two routes".
func TestHappeningSlotDateRequestRefusesUnknownRole(t *testing.T) {
	for _, role := range []string{"owner", "principal", "Teacher"} {
		t.Run(role, func(t *testing.T) {
			request := HappeningSlotDateRequest{
				HappeningRequest: validHappeningRequest(),
				Date:             "2020-01-01",
				Slot:             validSlotWithID(),
			}
			request.Slot.Related = relatedWithRoles("c1", role)
			err := request.Validate()
			assert.Error(t, err)
			assert.True(t, validation.IsBadRequestError(err),
				"an unknown role is the CALLER's error (400), not a 500: %v", err)
		})
	}
}

// showRoles are the live-show roles (AMAStage) added after the original four.
var showRoles = []string{
	dbo4calendarius.HappeningParticipantRoleHost,
	dbo4calendarius.HappeningParticipantRoleModerator,
	dbo4calendarius.HappeningParticipantRoleCaller,
	dbo4calendarius.HappeningParticipantRoleSpeaker,
}

// TestEveryCallerSuppliedRelatedRouteAcceptsShowRoles: create_happening
// (happening-level and per-slot), add_slot / update_slot, adjust_slot and the
// add_participants ref each accept every live-show role.
func TestEveryCallerSuppliedRelatedRouteAcceptsShowRoles(t *testing.T) {
	for _, role := range showRoles {
		t.Run(role, func(t *testing.T) {
			create := CreateHappeningRequest{
				SpaceRequest: validHappeningRequest().SpaceRequest,
				Happening:    validHappeningBrief(),
			}
			create.Happening.Related = relatedWithRoles("c1", role)
			assert.NoError(t, create.Validate(), "create_happening")

			createSlot := CreateHappeningRequest{
				SpaceRequest: validHappeningRequest().SpaceRequest,
				Happening:    validHappeningBrief(),
			}
			for _, slot := range createSlot.Happening.Slots {
				slot.Related = relatedWithRoles("c1", role)
			}
			assert.NoError(t, createSlot.Validate(), "create_happening slot")

			slot := HappeningSlotRequest{HappeningRequest: validHappeningRequest(), Slot: validSlotWithID()}
			slot.Slot.Related = relatedWithRoles("c1", role)
			assert.NoError(t, slot.Validate(), "add_slot / update_slot")

			adjust := HappeningSlotDateRequest{
				HappeningRequest: validHappeningRequest(),
				Date:             "2020-01-01",
				Slot:             validSlotWithID(),
			}
			adjust.Slot.Related = relatedWithRoles("c1", role)
			assert.NoError(t, adjust.Validate(), "adjust_slot")

			ref := validHappeningContactRef()
			ref.Role = role
			assert.NoError(t, ref.Validate(), "add_participants ref")
			assert.Equal(t, role, ref.RoleOrDefault())
		})
	}
}

// TestShowRoleLookalikesAreRefused: the vocabulary stays closed around the new
// roles too: case, padding and near-misses are a 400 on an add_participants ref
// and on create_happening's happening-level related map. The other routes share
// ValidateHappeningParticipantRolesInRelated, whose look-alike cases are in
// dbo4calendarius.TestIsKnownHappeningParticipantRole.
func TestShowRoleLookalikesAreRefused(t *testing.T) {
	for _, role := range []string{"Host", " host", "event-host", "MODERATOR", "callers", "spectator",
		"Speaker", " speaker", "speakers", "event-speaker"} {
		t.Run(role, func(t *testing.T) {
			ref := validHappeningContactRef()
			ref.Role = role
			err := ref.Validate()
			assert.Error(t, err)
			assert.True(t, validation.IsBadRequestError(err), "got %v", err)

			create := CreateHappeningRequest{
				SpaceRequest: validHappeningRequest().SpaceRequest,
				Happening:    validHappeningBrief(),
			}
			create.Happening.Related = relatedWithRoles("c1", role)
			err = create.Validate()
			assert.Error(t, err)
			assert.True(t, validation.IsBadRequestError(err), "got %v", err)
		})
	}
}

func TestHappeningSlotDateRequestAcceptsKnownRole(t *testing.T) {
	request := HappeningSlotDateRequest{
		HappeningRequest: validHappeningRequest(),
		Date:             "2020-01-01",
		Slot:             validSlotWithID(),
	}
	request.Slot.Related = relatedWithRoles("c1", dbo4calendarius.HappeningParticipantRoleTeacher)
	assert.NoError(t, request.Validate())
}

// TestHappeningSlotDateRequestAnswersAMalformedSlotWith400: the slot's own
// record-level error was returned unwrapped, so a caller's malformed slot
// produced a 500 — the same defect HappeningSlotRequest documents next door.
func TestHappeningSlotDateRequestAnswersAMalformedSlotWith400(t *testing.T) {
	request := HappeningSlotDateRequest{
		HappeningRequest: validHappeningRequest(),
		Date:             "2020-01-01",
		Slot:             HappeningSlotWithID{},
	}
	err := request.Validate()
	assert.Error(t, err)
	assert.True(t, validation.IsBadRequestError(err), "got %T: %v", err, err)
}

// TestEveryCallerSuppliedRelatedPathIsGuarded is the census the miscounted
// comment made necessary. Every DTO that carries a caller-supplied related map
// must refuse an unknown role; a new one added without a guard fails here rather
// than being discovered by a probe two reviews later.
func TestEveryCallerSuppliedRelatedPathIsGuarded(t *testing.T) {
	badRoles := relatedWithRoles("c1", "owner")

	createHappeningLevel := CreateHappeningRequest{
		SpaceRequest: validHappeningRequest().SpaceRequest,
		Happening:    validHappeningBrief(),
	}
	createHappeningLevel.Happening.Related = badRoles

	createSlotLevel := CreateHappeningRequest{
		SpaceRequest: validHappeningRequest().SpaceRequest,
		Happening:    validHappeningBrief(),
	}
	createSlotLevel.Happening.Slots["s1"].Related = badRoles

	addSlot := HappeningSlotRequest{
		HappeningRequest: validHappeningRequest(),
		Slot:             validSlotWithID(),
	}
	addSlot.Slot.Related = badRoles

	adjustSlot := HappeningSlotDateRequest{
		HappeningRequest: validHappeningRequest(),
		Date:             "2020-01-01",
		Slot:             validSlotWithID(),
	}
	adjustSlot.Slot.Related = badRoles

	addParticipants := HappeningContactsRequest{
		HappeningRequest: validHappeningRequest(),
		Contacts: []HappeningContactRef{{
			ShortSpaceModuleItemRef: validContactRef(),
			Role:                    "owner",
		}},
	}

	for name, request := range map[string]interface{ Validate() error }{
		"create_happening (happening-level related)": createHappeningLevel,
		"create_happening (per-slot related)":        createSlotLevel,
		"add_slot / update_slot":                     addSlot,
		"adjust_slot":                                adjustSlot,
		"add_participants":                           addParticipants,
	} {
		t.Run(name, func(t *testing.T) {
			err := request.Validate()
			if err == nil {
				t.Fatalf("%s accepted the role \"owner\" — a caller-supplied related "+
					"path with no role guard. Add the guard, and update the route list "+
					"on IsKnownHappeningParticipantRole.", name)
			}
			if !validation.IsBadRequestError(err) {
				t.Errorf("%s refused with a non-400: %v", name, err)
			}
		})
	}
}
