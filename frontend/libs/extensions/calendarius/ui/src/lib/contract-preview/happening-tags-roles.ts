/**
 * TEMPORARY MIRROR of `@sneat/extension-calendarius-contract`.
 *
 * ─────────────────────────────────────────────────────────────────────────────
 * DELETE THIS WHOLE FILE when the contract is pinned at >= 0.28.0.
 *
 * Everything below is a byte-for-byte copy of what sneat-ext-contracts#24
 * ("feat(calendarius-contract): participant role and happening tags") adds to
 * `libs/calendarius/src/dto/happening.ts`. It exists only because that PR has
 * not been released yet: this workspace pins
 * `@sneat/extension-calendarius-contract` at 0.27.0 in BOTH
 * `frontend/package.json` and `frontend/pnpm-workspace.yaml`, and 0.27.0 does
 * not export any of these symbols — so importing them would not compile.
 *
 * The swap, in ONE commit, once contracts#24 merges and nx release publishes:
 *
 *   1. bump `@sneat/extension-calendarius-contract` to ^0.28.0 in
 *      `frontend/package.json` AND in the `overrides` block of
 *      `frontend/pnpm-workspace.yaml` (both, or pnpm keeps resolving 0.27.0);
 *   2. `pnpm install`;
 *   3. delete this file and this directory;
 *   4. repoint the four importers at the package — they are the only ones, and
 *      `happening-tags-roles.spec.ts` next to this file is what proves the copy
 *      never drifted while it lived here.
 *
 * Nothing here is calendarius-UI logic. Logic that OUTLIVES the swap — reading
 * roles back off a happening's `related` map — lives in `../happening-roles.ts`
 * instead, so deleting this file leaves it untouched.
 * ─────────────────────────────────────────────────────────────────────────────
 */

/**
 * The role a contact holds ON a happening — the key stored in the related
 * item's `rolesOfItem` map. Closed vocabulary, mirroring the backend's
 * `dbo4calendarius.HappeningParticipantWellKnownRoles`.
 */
export type HappeningParticipantRole =
  'participant' | 'teacher' | 'organizer' | 'assistant';

/** Every role, in the backend's declared order. Render pickers from this. */
export const happeningParticipantRoles: readonly HappeningParticipantRole[] = [
  'participant',
  'teacher',
  'organizer',
  'assistant',
];

/**
 * The role a caller gets when it does not ask for one. A UI defaulting to it
 * produces byte-identical requests to the ones every pre-existing client sends.
 */
export const defaultHappeningParticipantRole: HappeningParticipantRole =
  'participant';

export function isKnownHappeningParticipantRole(
  role: string,
): role is HappeningParticipantRole {
  return (happeningParticipantRoles as readonly string[]).includes(role);
}

/** One contact in an add/remove-participants request, with an optional role. */
export interface IHappeningContactRef {
  readonly id: string;
  /** Omit for a contact in the happening's own space. */
  readonly spaceID?: string;
  readonly role?: HappeningParticipantRole;
}

/**
 * The server-enforced tag rules, so a form can refuse a bad tag before a round
 * trip rather than after a 400. The server remains the authority.
 */
export const happeningTagLimits = {
  maxCount: 10,
  /** RUNES, not bytes — a Cyrillic or CJK tag gets the same 32 characters. */
  maxRunes: 32,
} as const;

/**
 * Canonicalises tags exactly as the server does before storing them: trimmed,
 * lower-cased, blanks dropped, duplicates collapsed, order of first appearance
 * preserved. Normalising in the UI shows the user the value that will actually
 * be stored, instead of a chip that silently changes on reload.
 */
export function normalizeHappeningTags(
  tags: readonly string[] | undefined,
): string[] {
  if (!tags?.length) return [];
  const seen = new Set<string>();
  const normalized: string[] = [];
  for (const raw of tags) {
    const tag = raw.trim().toLowerCase();
    if (!tag || seen.has(tag)) continue;
    seen.add(tag);
    normalized.push(tag);
  }
  return normalized;
}

/**
 * Returns why `tag` is not an acceptable happening tag, or undefined when it
 * is. Takes the ALREADY-NORMALIZED value, so it never complains about casing or
 * padding a caller cannot see.
 */
export function happeningTagError(tag: string): string | undefined {
  if (!tag) return 'a tag must not be empty';
  // Spread, not .length: a surrogate pair is one character to a user.
  if ([...tag].length > happeningTagLimits.maxRunes)
    return `a tag must be at most ${happeningTagLimits.maxRunes} characters`;
  // eslint-disable-next-line no-control-regex
  if (/[\u0000-\u001f\u007f]/u.test(tag))
    return 'a tag must not contain control characters';
  return undefined;
}
