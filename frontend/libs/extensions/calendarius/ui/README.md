# @sneat/extension-calendarius-ui

Reusable Calendarius presentation components for Sneat host applications and
extensions. This package may depend on public extension contracts and explicitly
reusable UI packages, such as `@sneat/extension-contactus-ui`, but never on a
private extension runtime.

The host application supplies concrete services through contract injection
tokens. Keep persistence, routing registration, and extension initialization in
`@sneat/extension-calendarius`.
