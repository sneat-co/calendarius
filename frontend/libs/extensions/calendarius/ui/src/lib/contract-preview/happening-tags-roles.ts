/**
 * TEMPORARY MIRROR of `@sneat/extension-calendarius-contract`.
 *
 * ─────────────────────────────────────────────────────────────────────────────
 * DELETE THIS WHOLE DIRECTORY once the contract is published at >= 0.27.4.
 *
 * Everything below is a byte-for-byte copy of what sneat-ext-contracts#24
 * ("feat(calendarius-contract): participant role and happening tags") adds to
 * `libs/calendarius/src/dto/happening.ts`. It exists only because that PR is not
 * released yet: this workspace resolves
 * `@sneat/extension-calendarius-contract` at 0.27.0, which exports none of these
 * symbols, so importing them from the package would not compile.
 *
 * THIS MODULE IS NOT RE-EXPORTED from `../index.ts`, and must not be. That file
 * is the public API of a published package (`@sneat/extension-calendarius-ui`);
 * putting a temporary copy into it would make deleting the copy a BREAKING
 * change to that package. See the note there.
 *
 * ── The swap, in ONE commit, after contracts#24 merges and nx release publishes
 *
 *   1. NOTHING to do in `frontend/pnpm-workspace.yaml`: the override line is
 *      already GONE (removed in this PR's fix round, not bumped). It was the
 *      ONLY reason 0.27.0 was resolved, so "bump it too or pnpm keeps resolving
 *      0.27.0" was circular. Proven after removal:
 *
 *        $ pnpm why @sneat/extension-calendarius-contract
 *        Found 1 version of @sneat/extension-calendarius-contract
 *
 *      reached from the workspace root and from contactus-ui's caret PEER — and
 *      a peer does not force a second copy.
 *   2. set `"@sneat/extension-calendarius-contract": "^0.27.4"` in
 *      `frontend/package.json` — now the single source of truth.
 *   3. `pnpm install`, then `pnpm why @sneat/extension-calendarius-contract` to
 *      prove exactly one copy is still installed.
 *   4. delete this directory and repoint its importers at the package. There
 *      are ELEVEN of them, not four — seven components/services and four specs:
 *        services/happening.service.ts
 *        happening-roles.ts                     happening-roles.spec.ts
 *        components/happening-card/happening-card.component.ts
 *        components/happening-form/happening-form.component.ts
 *        components/happening-participants/happening-participants.component.ts
 *        components/happening-role-badges/happening-role-badges.component.ts
 *        components/happening-tags/happening-tags.component.ts       (+ .spec)
 *        components/participant-role-selector/…component.ts          (+ .spec)
 *      Also drop the two `as` casts for `tags` in `../happening-roles.ts` and
 *      the one in `happening-form.component.ts`, which exist only because
 *      `IHappeningBase.tags` is not published yet.
 *
 * ── What does NOT need doing, because the release is a PATCH
 *
 * The published peer ranges stay as they are. `libs/extensions/calendarius/ui`
 * and `…/runtime` both declare `^0.27.0`, and `@sneat/extension-contactus-ui@
 * 0.14.0` declares the same — under 0.x caret semantics `^0.27.0` is
 * `>=0.27.0 <0.28.0`, so 0.27.4 satisfies all three unchanged. A MINOR (0.28.0)
 * would fall outside every one of them and force an upstream contactus-ui
 * republish plus a consumer-bump wave, for a release that is purely additive
 * and breaks nobody. That is why the version plan says `patch`.
 *
 * Nothing here is calendarius-UI logic. Logic that OUTLIVES the swap — reading
 * roles back off a happening's `related` map — lives in `../happening-roles.ts`
 * instead, so deleting this directory leaves it untouched.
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
  // C0, DEL and C1 (U+0080-U+009F). The C1 range is not decoration: the server
  // rejects with Go's unicode.IsControl, which covers it, so a narrower guard
  // here lets a tag pass the client and 400 at the server.
  // eslint-disable-next-line no-control-regex
  if (/[\u0000-\u001f\u007f-\u009f]/u.test(tag))
    return 'a tag must not contain control characters';
  return undefined;
}
