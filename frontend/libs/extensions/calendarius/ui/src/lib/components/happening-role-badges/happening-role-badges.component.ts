import {
  ChangeDetectionStrategy,
  Component,
  computed,
  input,
} from '@angular/core';
import { IonBadge } from '@ionic/angular';
import { IContactWithBrief } from '@sneat/extension-contactus-contract';
import { IHappeningContext } from '@sneat/extension-calendarius-contract';
import { ClassName } from '@sneat/ui';
// TODO: import from '@sneat/extension-calendarius-contract' once the pin moves
//  to >= 0.28.0 — see lib/contract-preview/happening-tags-roles.ts.
import {
  HappeningParticipantRole,
  happeningParticipantRoles,
} from '../../contract-preview/happening-tags-roles';
import {
  happeningContactIDsWithRole,
  happeningNamedRoles,
  happeningParticipantRoleTitle,
} from '../../happening-roles';

interface IRoleWithNames {
  readonly role: HappeningParticipantRole;
  readonly title: string;
  readonly names: string;
}

/**
 * The teacher badge — and, by the same rule, the organizer and assistant ones.
 *
 * Renders ONE badge per role that somebody actually holds on this happening,
 * skipping `participant`: naming the default would put a badge on every
 * happening ever created, which is precisely the "no new UI noise" the
 * acceptance criterion forbids. A happening nobody has given a named role to
 * renders nothing at all, so the host template needs no `@if` of its own.
 *
 * Names are resolved from the contacts the host already has loaded rather than
 * fetched here: the card and the participants panel both hold a
 * `IContactusSpaceDboAndID`, and a badge component that went and read data
 * would make a list of five participants five reads.
 */
@Component({
  imports: [IonBadge],
  providers: [{ provide: ClassName, useValue: 'HappeningRoleBadgesComponent' }],
  changeDetection: ChangeDetectionStrategy.OnPush,
  selector: 'sneat-happening-role-badges',
  templateUrl: 'happening-role-badges.component.html',
})
export class HappeningRoleBadgesComponent {
  public readonly $happening = input.required<IHappeningContext | undefined>();

  /**
   * The space's contacts, for turning an ID into a name. When a contact is not
   * among them the badge falls back to the ID — a visible teacher with an ugly
   * label beats a teacher who silently disappears from the card.
   */
  public readonly $contacts = input<readonly IContactWithBrief[] | undefined>(
    undefined,
  );

  protected readonly $rolesWithNames = computed<readonly IRoleWithNames[]>(
    () => {
      const happening = this.$happening();
      const contacts = this.$contacts();
      return happeningNamedRoles(happening, happeningParticipantRoles).map(
        (role) => {
          const ids = happeningContactIDsWithRole(happening, role);
          const names = ids
            .map(
              (id) =>
                contacts?.find((c) => c.id === id)?.brief?.title?.trim() || id,
            )
            .join(', ');
          return { role, title: happeningParticipantRoleTitle(role), names };
        },
      );
    },
  );
}
