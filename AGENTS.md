# AI agent guidance

This is a **Sneat extension**. Build it against the shared platform standards.

## Building UI (forms, pages, screens, modals, wizards)

Before and while writing UI components, work through the **screen-flow checklist**:
https://github.com/sneat-co/sneat-specs/blob/main/standards/frontend-ux/flows.md
(building-block docs — cards/buttons/lists/forms/modals/states/page-layout — live
alongside it). If the `ui-flow` skill is available, invoke it.

Key rules:
- A screen isn't done until its **entry** (what links here) and **exit** (where it
  sends the user) are wired to real screens. Map the flow before building.
- After a successful **create**, redirect to the new entity's **details** page
  (using the returned id, with `replaceUrl`) — unless explicitly told otherwise.
- Don't leave orphan pages, silent failures, or disconnected wizard steps.

## Extension standards

Backend wiring, frontend apps, and UX:
https://github.com/sneat-co/sneat-libs/blob/main/docs/extension-standards/README.md

## Storing data

Read the data storage principles before adding or changing any stored record, collection
or document path: https://github.com/sneat-co/sneat-specs/blob/main/standards/data-storage-design.md
CI (`firestore-collections`) fails on a Firestore path that is not in the generated
`.firestore-collections.yaml`; new paths are defined in sneat-co/sneat-datatug first. When it
fails, its message is the instruction to follow: add the definition there, get the owner's
approval of the layout, regenerate the snapshot. Never edit the snapshot by hand or work around
the check (it fails closed on keys it cannot follow, such as a constructor called through a func
value or a helper that builds from a field).
