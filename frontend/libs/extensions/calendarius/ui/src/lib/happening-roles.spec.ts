import { describe, expect, it } from 'vitest';
import { IHappeningContext } from '@sneat/extension-calendarius-contract';
import {
  happeningContactIDsWithRole,
  happeningContactRoles,
  happeningNamedRoles,
  happeningParticipantRoleTitle,
  happeningTags,
  withHappeningTags,
} from './happening-roles';
import {
  HappeningParticipantRole,
  happeningParticipantRoles,
} from '@sneat/extension-calendarius-contract';

const created = { created: { by: 'u1', at: '2026-09-02T00:00:00Z' } };

/**
 * Builds a happening whose contact links carry the given roles. The `{contactID:
 * {role: …}}` shorthand is expanded into the linkage model's real shape,
 * `{contactID: {rolesOfItem: {role: …}}}`, so these tests exercise the same
 * structure the server writes rather than a flattened invention.
 */
function happeningWithContacts(
  contacts: Record<string, Record<string, typeof created>>,
): IHappeningContext {
  const related = Object.fromEntries(
    Object.entries(contacts).map(([id, rolesOfItem]) => [id, { rolesOfItem }]),
  );
  return {
    id: 'h1',
    space: { id: 'space1' },
    brief: {
      type: 'recurring',
      status: 'active',
      kind: 'appointment',
      title: 'Thursday guitar',
      related: { contactus: { contacts: related } },
    },
  } as unknown as IHappeningContext;
}

describe('happeningContactRoles', () => {
  it('reads the role a contact was linked with', () => {
    const happening = happeningWithContacts({
      alice: { teacher: created },
      bob: { participant: created },
    });
    expect(happeningContactRoles(happening, 'alice')).toEqual(['teacher']);
    expect(happeningContactRoles(happening, 'bob')).toEqual(['participant']);
  });

  it('treats a link with no roles at all as a participant', () => {
    // Every happening written before the vocabulary existed looks like this.
    // Reporting those contacts as role-less would make the whole deployed
    // corpus render as broken.
    const happening = happeningWithContacts({ alice: {} });
    expect(happeningContactRoles(happening, 'alice')).toEqual(['participant']);
  });

  it('finds a contact linked from another space', () => {
    // The linkage model keys a cross-space contact as `id@spaceID`.
    const happening = happeningWithContacts({
      'alice@space2': { teacher: created },
    });
    expect(happeningContactRoles(happening, 'alice')).toEqual(['teacher']);
  });

  it('drops roles outside the closed vocabulary rather than rendering them', () => {
    // The server refuses to store one, so anything else in there is hand-written
    // data or a client from the future — neither should paint an unknown word
    // into the UI. With nothing known left, the contact reads as a participant.
    const happening = happeningWithContacts({
      alice: { plumber: created, teacher: created },
      bob: { plumber: created },
    });
    expect(happeningContactRoles(happening, 'alice')).toEqual(['teacher']);
    expect(happeningContactRoles(happening, 'bob')).toEqual(['participant']);
  });

  it('returns nothing for a contact that is not on the happening', () => {
    expect(happeningContactRoles(happeningWithContacts({}), 'nobody')).toEqual(
      [],
    );
    expect(happeningContactRoles(undefined, 'alice')).toEqual([]);
  });

  it('keeps both roles when a contact holds two', () => {
    const happening = happeningWithContacts({
      alice: { teacher: created, organizer: created },
    });
    expect(happeningContactRoles(happening, 'alice')).toEqual([
      'teacher',
      'organizer',
    ]);
  });
});

describe('happeningContactIDsWithRole', () => {
  it('lists the teachers', () => {
    const happening = happeningWithContacts({
      alice: { teacher: created },
      bob: { participant: created },
      carol: { teacher: created },
    });
    expect(happeningContactIDsWithRole(happening, 'teacher')).toEqual([
      'alice',
      'carol',
    ]);
  });

  it('counts a role-less link among the participants', () => {
    const happening = happeningWithContacts({
      alice: { teacher: created },
      bob: {},
    });
    expect(happeningContactIDsWithRole(happening, 'participant')).toEqual([
      'bob',
    ]);
  });

  it('strips the space suffix off a cross-space key', () => {
    const happening = happeningWithContacts({
      'alice@space2': { teacher: created },
    });
    expect(happeningContactIDsWithRole(happening, 'teacher')).toEqual([
      'alice',
    ]);
  });
});

describe('happeningNamedRoles', () => {
  it('is empty for a happening nobody has given a named role', () => {
    // This is what keeps the badge row off every happening in the fleet.
    const happening = happeningWithContacts({
      alice: { participant: created },
      bob: {},
    });
    expect(happeningNamedRoles(happening, happeningParticipantRoles)).toEqual(
      [],
    );
  });

  it('never reports the default role, even when it is held', () => {
    const happening = happeningWithContacts({
      alice: { teacher: created },
      bob: { participant: created },
    });
    expect(happeningNamedRoles(happening, happeningParticipantRoles)).toEqual([
      'teacher',
    ]);
  });

  it('returns roles in vocabulary order, not in link order', () => {
    const happening = happeningWithContacts({
      alice: { assistant: created },
      bob: { teacher: created },
    });
    expect(happeningNamedRoles(happening, happeningParticipantRoles)).toEqual([
      'teacher',
      'assistant',
    ]);
  });
});

describe('happeningParticipantRoleTitle', () => {
  it.each([
    ['participant', 'Participant'],
    ['organizer', 'Organizer'],
    ['host', 'Host'],
    ['follow-upper', 'Follow-up owner'],
  ] as const)('labels %s as %s', (role, title) => {
    expect(happeningParticipantRoleTitle(role)).toBe(title);
  });

  it('capitalises a role from a newer contract rather than leave it blank', () => {
    expect(
      happeningParticipantRoleTitle('guest' as HappeningParticipantRole),
    ).toBe('Guest');
  });

  it('gives every role a human label', () => {
    for (const role of happeningParticipantRoles) {
      const title = happeningParticipantRoleTitle(role);
      expect(title).toBeTruthy();
      // Presentation is capitalised; the WIRE value stays lower-case.
      expect(title).not.toEqual(title.toLowerCase());
    }
  });
});

describe('happeningTags', () => {
  it('is an empty array when a happening has no tags', () => {
    expect(happeningTags(happeningWithContacts({}))).toEqual([]);
    expect(happeningTags(undefined)).toEqual([]);
  });

  it('prefers the dbo over the brief', () => {
    const happening = {
      ...happeningWithContacts({}),
      dbo: { tags: ['guitar'] },
      brief: { tags: ['stale'] },
    } as unknown as IHappeningContext;
    expect(happeningTags(happening)).toEqual(['guitar']);
  });
});

describe('withHappeningTags', () => {
  it('writes the tags onto BOTH the dbo and the brief', () => {
    // The calendar renders from briefs while the detail page reads the dbo.
    // Updating one would show the same happening with different tags depending
    // on the screen — the participant-wipe defect's shape at the client end.
    const happening = {
      ...happeningWithContacts({}),
      dbo: { title: 'Thursday guitar' },
    } as unknown as IHappeningContext;
    const updated = withHappeningTags(happening, ['guitar']);
    expect(happeningTags(updated)).toEqual(['guitar']);
    expect((updated.brief as { tags?: readonly string[] }).tags).toEqual([
      'guitar',
    ]);
    expect((updated.dbo as { tags?: readonly string[] }).tags).toEqual([
      'guitar',
    ]);
  });

  it('leaves a missing brief or dbo missing rather than inventing one', () => {
    const happening = {
      id: 'h1',
      space: { id: 'space1' },
    } as unknown as IHappeningContext;
    const updated = withHappeningTags(happening, ['guitar']);
    expect(updated.brief).toBeUndefined();
    expect(updated.dbo).toBeUndefined();
  });
});
