import { ChangeDetectionStrategy, Component, computed } from '@angular/core';
import {
  IonButton,
  IonButtons,
  IonCard,
  IonIcon,
  IonItem,
  IonLabel,
  IonText,
} from '@ionic/angular';
import { LongMonthNamePipe } from '@sneat/components';
import { IContactWithBrief } from '@sneat/extension-contactus-contract';
import { SelectedContactsPipe } from '@sneat/extension-contactus-ui';
import { getRelatedItemIDs } from '@sneat/dto';
import { WdToWeekdayPipe } from '../../pipes/wd-to-weekday.pipe';
import { ClassName } from '@sneat/ui';
import { HappeningBaseComponent } from '../happening-base.component';
import { IHappeningContactRequest } from '../../services/happening.service';
import { HappeningSlotsComponent } from '../happening-slots/happening-slots.component';
import { ContactsAsBadgesComponent } from '@sneat/extension-contactus-ui';
import { zipMapBriefsWithIDs } from '@sneat/space-models';
import { HappeningRoleBadgesComponent } from '../happening-role-badges/happening-role-badges.component';
import { HappeningTagsComponent } from '../happening-tags/happening-tags.component';
import { happeningNamedRoles, happeningTags } from '../../happening-roles';
// TODO: import from '@sneat/extension-calendarius-contract' once the pin moves
//  to >= 0.28.0 — see lib/contract-preview/happening-tags-roles.ts.
import { happeningParticipantRoles } from '../../contract-preview/happening-tags-roles';

@Component({
  styleUrls: ['happening-card.component.scss'],
  providers: [
    { provide: ClassName, useValue: 'HappeningCardComponent' },
    ...HappeningBaseComponent.providers,
  ],
  ...HappeningBaseComponent.metadata,
  imports: [
    IonText,
    WdToWeekdayPipe,
    IonLabel,
    IonCard,
    IonItem,
    IonButtons,
    IonButton,
    IonIcon,
    HappeningSlotsComponent,
    HappeningRoleBadgesComponent,
    HappeningTagsComponent,
    ContactsAsBadgesComponent,
    LongMonthNamePipe,
    SelectedContactsPipe,
    SelectedContactsPipe,
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  selector: 'sneat-happening-card',
  templateUrl: 'happening-card.component.html',
})
export class HappeningCardComponent extends HappeningBaseComponent {
  protected readonly $relatedContactIDs = computed(() => {
    const happening = this.$happening();
    if (!happening) {
      return [];
    }
    return getRelatedItemIDs(
      happening.dbo?.related || happening.brief?.related,
      'contactus',
      'contacts',
    );
  });

  protected readonly $hasRelatedContacts = computed<boolean>(
    () => !!this.$relatedContactIDs()?.length,
  );

  protected readonly $tags = computed(() => happeningTags(this.$happening()));

  /**
   * The card shows a role badge ONLY when somebody holds a role other than
   * `participant`. A calendar of ordinary happenings therefore looks exactly as
   * it did before roles existed, and the badge is a signal rather than
   * furniture.
   */
  protected readonly $namedRoles = computed(() =>
    happeningNamedRoles(this.$happening(), happeningParticipantRoles),
  );

  protected readonly $hasNamedRoles = computed<boolean>(
    () => this.$namedRoles().length > 0,
  );

  protected readonly $contactsWithBriefs = computed(() =>
    zipMapBriefsWithIDs(this.$contactusSpace()?.dbo?.contacts),
  );

  public constructor() {
    super();
  }

  protected removeContact(contact: IContactWithBrief): void {
    // console.log('removeContact()', contact);
    const [space, happening] = this.spaceAndHappening();
    if (!space || !happening) {
      return;
    }
    const request: IHappeningContactRequest = {
      spaceID: space.id,
      happeningID: happening.id,
      contact: { id: contact.id },
    };
    this.happeningService.removeParticipant(request).subscribe({
      next: () => {
        this.changeDetectorRef.markForCheck();
      },
      error: this.errorLogger.logErrorHandler(
        'Failed to remove member from happening',
      ),
    });
  }
}
