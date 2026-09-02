import {
  ChangeDetectionStrategy,
  Component,
  input,
  output,
} from '@angular/core';
import { IonSelect, IonSelectOption } from '@ionic/angular';
import { ClassName } from '@sneat/ui';
// TODO: import from '@sneat/extension-calendarius-contract' once the pin moves
//  to >= 0.28.0 — see lib/contract-preview/happening-tags-roles.ts.
import {
  defaultHappeningParticipantRole,
  HappeningParticipantRole,
  happeningParticipantRoles,
  isKnownHappeningParticipantRole,
} from '../../contract-preview/happening-tags-roles';
import { happeningParticipantRoleTitle } from '../../happening-roles';

/**
 * Picks the role a contact will be added with.
 *
 * Options are rendered FROM `happeningParticipantRoles` rather than hand-listed
 * in the template, so a role added server-side (and mirrored into the contract)
 * appears here without a second edit — the failure mode a hand-maintained list
 * has already produced once in `const4contactus`.
 *
 * It defaults to `participant`, which is exactly what the server assumes when no
 * role is sent. A space that never touches this control therefore produces the
 * same requests, and the same stored data, as before the vocabulary existed.
 *
 * `@sneat/ui`'s `select-from-list` and `multi-selector` were the reuse
 * candidates and neither fits: both are modal pickers built for long,
 * space-scoped, searchable lists. This is four fixed words that must stay
 * visible next to the button they modify — an inline `ion-select` is the honest
 * control, not a smaller version of those.
 */
@Component({
  imports: [IonSelect, IonSelectOption],
  providers: [
    { provide: ClassName, useValue: 'ParticipantRoleSelectorComponent' },
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  selector: 'sneat-participant-role-selector',
  templateUrl: 'participant-role-selector.component.html',
})
export class ParticipantRoleSelectorComponent {
  public readonly $role = input<HappeningParticipantRole>(
    defaultHappeningParticipantRole,
  );

  public readonly $disabled = input(false);

  public readonly roleChange = output<HappeningParticipantRole>();

  protected readonly roles = happeningParticipantRoles;

  protected readonly roleTitle = happeningParticipantRoleTitle;

  protected onRoleChange(event: Event): void {
    const value = (event as CustomEvent<{ value?: string | null }>).detail
      ?.value;
    // ion-select fires ionChange with a null value while it is being reset, and
    // forwarding that would clear the role behind the user's back. The guard
    // (rather than a bare cast) is free here and keeps the claim honest: this
    // component emits only values the server will accept, whatever the DOM
    // hands it.
    if (value && isKnownHappeningParticipantRole(value)) {
      this.roleChange.emit(value);
    }
  }
}
