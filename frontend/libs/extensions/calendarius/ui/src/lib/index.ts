export * from './components';
export * from './services';
export * from './pipes';
export * from './happening-roles';
// HappeningParticipantRole, normalizeHappeningTags, happeningTagLimits and the
// rest are NOT re-exported here, and never were.
//
// They come from @sneat/extension-calendarius-contract, which is where they
// belong; consumers import them from there. Keeping them out of this file --
// the public API of the published @sneat/extension-calendarius-ui -- is what
// made deleting their temporary local copy a non-event: had the quarantine been
// re-exported, removing it would have been a BREAKING change to calendarius-ui
// needing its own version plan and a consumer-churn wave, with a window where
// the same names shipped from two packages and nothing said which was
// authoritative.
//
// The rule that bought that: a temporary copy must never create a permanent
// compatibility obligation.
