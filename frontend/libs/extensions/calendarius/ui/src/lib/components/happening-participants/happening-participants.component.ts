import {
  ChangeDetectionStrategy,
  Component,
  computed,
  EventEmitter,
  inject,
  input,
  Output,
  signal,
} from '@angular/core';
import {
  IonButton,
  IonButtons,
  IonCard,
  IonCardTitle,
  IonIcon,
  IonItem,
  IonItemDivider,
  IonItemGroup,
  IonLabel,
} from '@ionic/angular';
import { toSignal } from '@angular/core/rxjs-interop';
import { SneatUserService } from '@sneat/auth-core';
import { CONTACTUS_SPACE_SERVICE } from '@sneat/extension-contactus-contract';
import {
  ContactsChecklistComponent,
  ContactsSelectorService,
  ContactsSelectorModule,
  ICheckChangedArgs,
  IContactSelectorProps,
} from '@sneat/extension-contactus-ui';
import { zipMapBriefsWithIDs } from '@sneat/space-models';
import { map, of, switchMap } from 'rxjs';
import { AnalyticsService } from '@sneat/core';
import {
  addRelatedItem,
  getRelatedItemIDs,
  ISpaceModuleItemRef,
  removeRelatedItem,
} from '@sneat/dto';
import { IHappeningContext, IHappeningBase } from '@sneat/extension-calendarius-contract';
import { WithSpaceInput } from '@sneat/space-services';
import { ClassName } from '@sneat/ui';
import {
  HappeningService,
  IHappeningContactRequest,
  IHappeningContactsRequest,
} from '../../services/happening.service';
// TODO: import from '@sneat/extension-calendarius-contract' once the pin moves
//  to >= 0.28.0 — see lib/contract-preview/happening-tags-roles.ts.
import {
  defaultHappeningParticipantRole,
  HappeningParticipantRole,
  happeningParticipantRoles,
} from '../../contract-preview/happening-tags-roles';
import { happeningNamedRoles } from '../../happening-roles';
import { HappeningRoleBadgesComponent } from '../happening-role-badges/happening-role-badges.component';
import { ParticipantRoleSelectorComponent } from '../participant-role-selector/participant-role-selector.component';

function capitalizeFirstChar(str: string): string {
  if (!str) {
    return '';
  }
  return str.charAt(0).toUpperCase() + str.slice(1);
}

@Component({
  imports: [
    ContactsChecklistComponent,
    ContactsSelectorModule,
    HappeningRoleBadgesComponent,
    ParticipantRoleSelectorComponent,
    IonCard,
    IonItem,
    IonCardTitle,
    IonButtons,
    IonButton,
    IonIcon,
    IonLabel,
    IonItemGroup,
    IonItemDivider,
  ],
  providers: [
    { provide: ClassName, useValue: 'HappeningParticipantsComponent' },
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  selector: 'sneat-happening-participants',
  templateUrl: 'happening-participants.component.html',
})
export class HappeningParticipantsComponent extends WithSpaceInput {
  private readonly happeningService = inject(HappeningService);

  public readonly $happening = input.required<IHappeningContext>();

  // protected readonly $space = computed(() => this.$happening().space);
  // protected readonly $spaceID = computed(() => this.$space().id);

  private readonly userService = inject(SneatUserService);

  protected readonly $membersTabLabel = computed(() => {
    const spaceType = this.$space().type;
    return spaceType === 'family'
      ? 'Family members'
      : spaceType
        ? capitalizeFirstChar(spaceType) + ' members'
        : 'Members';
  });

  protected readonly $showMembersList = computed(
    () => this.$space().type === 'family',
  );

  @Output() readonly happeningChange = new EventEmitter<IHappeningContext>();

  protected readonly $relatedContactIDs = computed(() => {
    const happening = this.$happening();
    return getRelatedItemIDs(
      happening.dbo?.related || happening.brief?.related,
      'contactus',
      'contacts',
      this.$spaceID(),
    );
  });

  private readonly contactSelectorService = inject(ContactsSelectorService);

  private readonly analytics = inject(AnalyticsService);

  public constructor() {
    super();
  }

  /**
   * MB-4: the checkbox path honours the role selector, exactly as the "Add"
   * modal path does.
   *
   * It did not, and that made the selector a FALSE AFFORDANCE sitting above two
   * lists it did not affect. The founder's own use case -- "add the teacher
   * contact with the teacher role" -- is the one an admin is most likely to do
   * by ticking the box next to the teacher's name: they set "Add as: Teacher",
   * ticked, and got a participant, with nothing on screen to tell them (the
   * badge row that would have shown it renders only when somebody HOLDS a named
   * role, so it stayed empty precisely because the role was lost).
   *
   * REMOVAL is deliberately role-agnostic and sends no role: unchecking unlinks
   * the contact, it does not un-name one of their roles. Sending the selector's
   * current value on a remove would read as "remove their teacher role" and do
   * something else entirely.
   */
  protected onCheckChanged(args: ICheckChangedArgs): void {
    const role = args.checked
      ? this.$roleForNewContacts()
      : defaultHappeningParticipantRole;
    this.analytics.logEvent(
      `happening/participants/${args.checked ? 'checked' : 'unchecked'}`,
      args.checked ? { role } : undefined,
    );
    const happening = this.$happening();

    if (!happening.id) {
      this.addRemoveRelated([args], role);
      this.resetRoleAfterAdd(args.checked);
      args.resolve();
      return;
    }

    const request: IHappeningContactRequest = {
      spaceID: this.$spaceID(),
      happeningID: happening?.id,
      // The default is an ABSENT key, never the literal "participant", so a
      // space that never touches the selector sends the byte-identical body it
      // sent before roles existed.
      contact: {
        id: args.id,
        ...(args.checked && role !== defaultHappeningParticipantRole
          ? { role }
          : {}),
      },
    };
    const apiCall = args.checked
      ? this.happeningService.addParticipant
      : this.happeningService.removeParticipant;
    apiCall(request).subscribe({
      next: () => {
        this.addRemoveRelated([args], role);
        this.resetRoleAfterAdd(args.checked);
        args.resolve();
      },
      error: args.reject,
    });
  }

  /**
   * Both add paths reset the selector to `participant` once a contact lands, so
   * a school that adds one teacher and then three students does not silently
   * make all four teachers. Only on ADD: an uncheck never touched the role, so
   * it must not clear a selection the user made for their next add.
   */
  private resetRoleAfterAdd(checked: boolean): void {
    if (checked) {
      this.$roleForNewContacts.set(defaultHappeningParticipantRole);
    }
  }

  private readonly emitHappeningChange = (happening: IHappeningContext) =>
    this.happeningChange.emit(happening);

  private addRemoveRelated(
    args: readonly ICheckChangedArgs[],
    role: HappeningParticipantRole = defaultHappeningParticipantRole,
  ): void {
    let happening = this.$happening();
    const { brief, dbo } = happening;
    if (!brief || !dbo) {
      return;
    }
    let happeningBase: IHappeningBase = {
      ...(dbo || brief),
    };
    args.forEach((arg) => {
      const itemKey: ISpaceModuleItemRef = {
        module: 'contactus',
        collection: 'contacts',
        spaceID: happening.space.id,
        itemID: arg.id,
      };
      happeningBase = {
        ...happeningBase,
        related: arg.checked
          ? addRelatedItem(happeningBase.related, itemKey, {
              // Keyed by the ROLE the caller just asked for, so the badge the
              // user sees before the next read matches what the server stored.
              // The default resolves to "participant", the only key this panel
              // ever wrote before the vocabulary existed.
              [role]: {
                created: {
                  at: '' + new Date().toISOString(),
                  by: this.userService.currentUserID || '',
                },
              },
            })
          : removeRelatedItem(happeningBase.related, itemKey),
      };
    });

    happening = {
      ...happening,
      brief: {
        ...brief,
        ...happeningBase,
      },
      dbo: {
        ...dbo, // TODO: It does not make much sense to update DTO as brief should be enough?
        ...happeningBase,
      },
    };
    this.emitHappeningChange(happening);
  }

  protected $isAddingContact = signal(false);

  /**
   * The role the NEXT contacts added through this panel will hold.
   *
   * It is panel state rather than per-contact state on purpose: the contact
   * picker is a shared modal owned by contactus-ui, and threading a per-row role
   * selector into it would mean changing a component four other extensions
   * render. "Pick the role, then pick who holds it" adds one control here and
   * none there — and a school adding a teacher and then three students does two
   * passes, which is the same two passes it would do anyway.
   *
   * It resets to `participant` after every add so the panel cannot quietly keep
   * adding teachers.
   */
  protected readonly $roleForNewContacts = signal<HappeningParticipantRole>(
    defaultHappeningParticipantRole,
  );

  /**
   * The space's contacts, so a role badge can say "Teacher: Alice" rather than
   * "Teacher: c7f2a1".
   *
   * Watched here rather than passed in: this panel's two ancestors (the
   * happening form and the happening page) do not hold a contactus space, and
   * threading a new required input through both would change every caller of the
   * form. `calendar-base.component.ts` reads it exactly this way, so this is the
   * lib's established pattern rather than a new one — and the panel renders once
   * per page, so it is one listener, on the same document the contacts checklist
   * below is already reading.
   */
  private readonly contactusSpaceService = inject(CONTACTUS_SPACE_SERVICE);

  protected readonly $contacts = toSignal(
    this.spaceID$.pipe(
      switchMap((spaceID) =>
        spaceID
          ? this.contactusSpaceService.watchSpaceModuleRecord(spaceID)
          : of(undefined),
      ),
      map((contactusSpace) => zipMapBriefsWithIDs(contactusSpace?.dbo?.contacts)),
    ),
  );

  /**
   * Empty unless somebody actually holds a role other than `participant`, which
   * is what keeps the badge row off every happening that never used one.
   */
  protected readonly $namedRoles = computed(() =>
    happeningNamedRoles(this.$happening(), happeningParticipantRoles),
  );

  protected onRoleForNewContactsChange(role: HappeningParticipantRole): void {
    this.$roleForNewContacts.set(role);
  }

  protected addContact(event: Event, source: string): void {
    const role = this.$roleForNewContacts();
    this.analytics.logEvent('happening/participants/add_contact', {
      source,
      role,
    });
    const spaceID = this.$spaceID();
    this.$isAddingContact.set(true);
    const happeningID = this.$happening().id;
    const componentProps: IContactSelectorProps = {
      space: this.$space(),
      okButtonLabel: 'Add',
    };
    this.contactSelectorService
      .selectMultipleContacts({
        title: 'Add participants',
        selectedItems: [],
        componentProps: componentProps,
        onSelected: (selectedContacts): Promise<void> => {
          return new Promise((resolve, reject) => {
            const existingContactIDs = this.$relatedContactIDs();
            const contactsToAdd = selectedContacts?.filter(
              (c) => !existingContactIDs?.includes(c.id),
            );
            if (contactsToAdd?.length) {
              const request: IHappeningContactsRequest = {
                spaceID,
                happeningID,
                // The default role is sent as an ABSENT key, not as the literal
                // "participant": that keeps the body byte-identical to the one
                // this panel produced before roles existed, so the no-migration
                // claim holds for the client too and not only for the server.
                contacts: contactsToAdd.map((c) => ({
                  id: c.id,
                  ...(role === defaultHappeningParticipantRole ? {} : { role }),
                })),
              };
              this.happeningService.addParticipants(request).subscribe({
                error: (err) => reject(err),
                next: () => {
                  const args: readonly ICheckChangedArgs[] =
                    request.contacts.map((c) => ({
                      event,
                      id: c.id,
                      checked: true,
                      resolve,
                      reject,
                    }));
                  this.addRemoveRelated(args, role);
                  this.resetRoleAfterAdd(true);
                  resolve();
                },
              });
            } else {
              // No contacts to add - resolve immediately
              resolve();
            }
          });
        },
      })
      .then(() => {
        this.$isAddingContact.set(false);
        // alert(
        // 	`${selectedContacts?.length || 0} contacts added added as participants`,
        // );
      })
      .catch((err) => {
        this.$isAddingContact.set(false);
        this.errorLogger.logError(err, 'Failed to add participants');
      });
  }
}
