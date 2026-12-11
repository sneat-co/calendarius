import { getRelatedItems, IRelatedItems } from '@sneat/dto';
import { IHappeningContext } from '@sneat/extension-calendarius-contract';
import {
  defaultHappeningParticipantRole,
  HappeningParticipantRole,
  isKnownHappeningParticipantRole,
} from '@sneat/extension-calendarius-contract';

/**
 * Reads roles and tags back OFF a happening.
 *
 * This is calendarius-UI logic and it OUTLIVES the contract release: unlike
 * the published contract, nothing here is a copy of the
 * contract, so the swap to the published package leaves this file untouched
 * apart from where its imports point.
 *
 * Everything is a pure function over the happening rather than a method on a
 * component, so the card, the form and the participants panel all agree on what
 * "the teacher of this lesson" means, and so it is unit-testable without a
 * TestBed.
 */

/**
 * The contact links on a happening, keyed as the linkage model keys them:
 * `contactID` for a contact in the happening's own space, `contactID@spaceID`
 * for one from another space.
 */
function relatedContacts(happening?: IHappeningContext): IRelatedItems {
  if (!happening) {
    return {};
  }
  return getRelatedItems(
    'contactus',
    'contacts',
    happening.dbo?.related || happening.brief?.related,
  );
}

/** True when `key` addresses `contactID`, in this space or another one. */
function keyIsContact(key: string, contactID: string): boolean {
  return key === contactID || key.startsWith(`${contactID}@`);
}

/**
 * The roles a contact holds on a happening, in the order the vocabulary
 * declares them.
 *
 * A contact linked with NO role at all reads back as `participant`: that is
 * what every happening written before the role vocabulary existed looks like,
 * and showing those contacts as role-less would make the whole deployed corpus
 * look broken. Roles outside the closed vocabulary are DROPPED rather than
 * rendered — the server refuses to store one, so anything else in there is
 * either hand-written data or a client from the future, and neither should
 * paint an unknown word into the UI.
 */
export function happeningContactRoles(
  happening: IHappeningContext | undefined,
  contactID: string,
): readonly HappeningParticipantRole[] {
  const items = relatedContacts(happening);
  const key = Object.keys(items).find((k) => keyIsContact(k, contactID));
  if (!key) {
    return [];
  }
  const roles = Object.keys(items[key]?.rolesOfItem || {}).filter(
    isKnownHappeningParticipantRole,
  );
  return roles.length ? roles : [defaultHappeningParticipantRole];
}

/** The IDs of every contact holding `role` on the happening. */
export function happeningContactIDsWithRole(
  happening: IHappeningContext | undefined,
  role: HappeningParticipantRole,
): readonly string[] {
  const items = relatedContacts(happening);
  return Object.keys(items)
    .filter((key) => {
      const roles = Object.keys(items[key]?.rolesOfItem || {});
      return role === defaultHappeningParticipantRole
        ? // A link with no roles at all IS a participant — see above.
          !roles.some(isKnownHappeningParticipantRole) || roles.includes(role)
        : roles.includes(role);
    })
    .map((key) => key.split('@')[0]);
}

/**
 * Every role actually held on this happening APART from the default one, in
 * vocabulary order. Empty when nobody has a named role — which is what keeps a
 * happening that does not use roles free of new UI.
 */
export function happeningNamedRoles(
  happening: IHappeningContext | undefined,
  vocabulary: readonly HappeningParticipantRole[],
): readonly HappeningParticipantRole[] {
  return vocabulary.filter(
    (role) =>
      role !== defaultHappeningParticipantRole &&
      happeningContactIDsWithRole(happening, role).length > 0,
  );
}

const happeningParticipantRoleTitles: Readonly<
  Record<HappeningParticipantRole, string>
> = {
  participant: 'Participant',
  teacher: 'Teacher',
  organizer: 'Organizer',
  assistant: 'Assistant',
  host: 'Host',
  moderator: 'Moderator',
  caller: 'Caller',
  speaker: 'Speaker',
  viewer: 'Viewer',
  'follow-upper': 'Follow-up owner',
};

/**
 * Human label for a role. Presentation only — the wire value stays lower-case.
 * The record keeps the labels exhaustive for the contract this build uses; a
 * role from a newer contract falls back to its capitalised wire value rather
 * than a blank option.
 */
export function happeningParticipantRoleTitle(
  role: HappeningParticipantRole,
): string {
  return (
    happeningParticipantRoleTitles[role] ??
    role.charAt(0).toUpperCase() + role.slice(1)
  );
}

/**
 * The happening's tags, preferring the dbo over the brief. Always an array, so
 * a template can ask for `.length` without a null dance; a happening with no
 * tags yields an empty one and must therefore render no tag row at all.
 */
export function happeningTags(
  happening: IHappeningContext | undefined,
): readonly string[] {
  // No cast: `tags` is declared on IHappeningBase as of
  // @sneat/extension-calendarius-contract 0.27.4.
  return (happening?.dbo || happening?.brief)?.tags || [];
}

/**
 * A copy of the happening with `tags` replaced on BOTH the dbo and the brief.
 *
 * Both, because `happeningTags` reads the dbo first while the calendar renders
 * from briefs: updating one would make the same happening show different tags
 * depending on which screen you were looking at, and that inconsistency is
 * exactly the participant-wipe defect's shape at the client end.
 */
export function withHappeningTags(
  happening: IHappeningContext,
  tags: readonly string[],
): IHappeningContext {
  return {
    ...happening,
    brief: happening.brief ? { ...happening.brief, tags } : happening.brief,
    dbo: happening.dbo ? { ...happening.dbo, tags } : happening.dbo,
  };
}
