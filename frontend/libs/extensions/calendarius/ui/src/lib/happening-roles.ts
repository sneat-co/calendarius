import { getRelatedItems, IRelatedItems } from '@sneat/dto';
import { IHappeningContext } from '@sneat/extension-calendarius-contract';
import {
  defaultHappeningParticipantRole,
  HappeningParticipantRole,
  isKnownHappeningParticipantRole,
} from './contract-preview/happening-tags-roles';

/**
 * Reads roles and tags back OFF a happening.
 *
 * This is calendarius-UI logic and it OUTLIVES the contract release: unlike
 * `./contract-preview/happening-tags-roles.ts`, nothing here is a copy of the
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

/** Human label for a role. Presentation only — the wire value stays lower-case. */
export function happeningParticipantRoleTitle(
  role: HappeningParticipantRole,
): string {
  switch (role) {
    case 'participant':
      return 'Participant';
    case 'teacher':
      return 'Teacher';
    case 'organizer':
      return 'Organizer';
    case 'assistant':
      return 'Assistant';
  }
}

/**
 * `tags` is declared on `IHappeningBase` by sneat-ext-contracts#24, which is
 * not released yet — see `./contract-preview/happening-tags-roles.ts`. Until
 * the pin moves to >= 0.28.0 the field has to be read through this shape.
 * DELETE the cast, not the function, when it does.
 */
interface IWithTags {
  readonly tags?: readonly string[];
}

/**
 * The happening's tags, preferring the dbo over the brief. Always an array, so
 * a template can ask for `.length` without a null dance; a happening with no
 * tags yields an empty one and must therefore render no tag row at all.
 */
export function happeningTags(
  happening: IHappeningContext | undefined,
): readonly string[] {
  const source = (happening?.dbo || happening?.brief) as IWithTags | undefined;
  return source?.tags || [];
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
  // The two casts are the same temporary one as in `happeningTags` above:
  // `tags` is not on IHappeningBase until contracts#24 publishes.
  return {
    ...happening,
    brief: happening.brief
      ? ({ ...happening.brief, tags } as typeof happening.brief)
      : happening.brief,
    dbo: happening.dbo
      ? ({ ...happening.dbo, tags } as typeof happening.dbo)
      : happening.dbo,
  };
}
