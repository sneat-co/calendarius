export * from './components';
export * from './services';
export * from './pipes';
export * from './happening-roles';
// The contract-preview module is deliberately NOT re-exported.
//
// This file is the public API of @sneat/extension-calendarius-ui, a published
// package. Re-exporting the quarantine would put HappeningParticipantRole,
// normalizeHappeningTags and friends INTO that package's API on the next
// publish — and deleting them when the real contract lands would then be a
// BREAKING change to calendarius-ui, needing its own version plan and consumer
// churn, with a window where the same names ship from two packages and nothing
// says which is authoritative. A temporary copy must not create a permanent
// compatibility obligation. Consumers get these types from
// @sneat/extension-calendarius-contract, which is where they belong.
