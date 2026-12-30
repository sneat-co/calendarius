import { DatePipe } from '@angular/common';
import {
  ChangeDetectionStrategy,
  Input,
  Component,
  computed,
  inject,
  signal,
  input,
  model,
} from '@angular/core';
import {
  IonItem,
  IonItemDivider,
  IonItemGroup,
  IonLabel,
  IonSpinner,
  PopoverController,
} from '@ionic/angular';
import {
  addSpace,
  IContactusSpaceDboAndID,
  IContactWithBrief,
} from '@sneat/extension-contactus-contract';
import { excludeUndefined } from '@sneat/core';
import { hasRelated } from '@sneat/dto';
import { WithSpaceInput } from '@sneat/space-services';
import { ClassName } from '@sneat/ui';
import { CalendarNavServicesModule } from '../../../../services';
import { HappeningUIState, IHappeningContext, HappeningStatus } from '@sneat/extension-calendarius-contract';
import { ISlotUIContext } from '@sneat/extension-calendarius-contract';
import {
  ContactsSelectorModule,
  ContactsSelectorService,
  IContactSelectorOptions,
} from '@sneat/extension-contactus-ui';
import { ISpaceContext, zipMapBriefsWithIDs } from '@sneat/space-models';
import { NEVER, Observable } from 'rxjs';
import {
  EditRecurringSlotParams,
  HappeningSlotModalService,
  HappeningSlotModalServiceModule,
} from '../../../happening-slot-form/happening-slot-modal.service';
import {
  HappeningService,
  HappeningServiceModule,
  ICancelHappeningRequest,
  IDeleteSlotRequest,
  IHappeningContactRequest,
  ISlotRefRequest,
  ISlotRequest,
} from '../../../../services/happening.service';

const notImplemented = 'Sorry, not implemented yet';

@Component({
  imports: [
    HappeningServiceModule,
    ContactsSelectorModule,
    HappeningSlotModalServiceModule,
    CalendarNavServicesModule,
    DatePipe,
    IonItemGroup,
    IonItemDivider,
    IonLabel,
    IonItem,
    IonSpinner,
  ],
  providers: [{ provide: ClassName, useValue: 'SlotContextMenuComponent' }],
  changeDetection: ChangeDetectionStrategy.OnPush,
  selector: 'sneat-slot-context-menu',
  templateUrl: 'slot-context-menu.component.html',
  styles: `
    .occurrence-header { padding: .875rem 1rem .75rem; }
    .occurrence-header h2 { margin: 0; font-size: 1.125rem; font-weight: 600; }
    .occurrence-header p { margin: .25rem 0 0; color: var(--ion-color-medium); }
  `,
})
export class SlotContextMenuComponent extends WithSpaceInput {
  readonly contactusSpace = input.required<IContactusSpaceDboAndID | undefined>();

  readonly dateID = input<string | undefined>(undefined);
  // TODO: Skipped for migration because:
  //  Your application code writes to the input. This prevents migration.
  public readonly slotContext = model<ISlotUIContext | undefined>(undefined);

  // protected readonly happening = signal<IHappeningContext | undefined>(
  // 	undefined,
  // );

  protected readonly $happeningState = signal<HappeningUIState | undefined>(
    undefined,
  );

  protected readonly isSeries = computed(() => {
    const happening = this.slotContext()?.happening;
    return (happening?.dbo?.type ?? happening?.brief?.type) === 'recurring';
  });

  protected readonly isHappeningCanceled = computed(() => {
    const happening = this.slotContext()?.happening;
    return (happening?.dbo?.status ?? happening?.brief?.status) === 'canceled';
  });

  protected readonly hasOccurrenceDate = computed(() => /^\d{4}-\d{2}-\d{2}$/.test(this.dateID() ?? ''));

  protected timeForDisplay(time?: string): string | undefined {
    return time && /^(?:[01]\d|2[0-3]):[0-5]\d$/.test(time) ? `2000-01-01T${time}:00Z` : undefined;
  }

  public get isCancelled(): boolean {
    return this.isHappeningCanceled() || !!this.slotContext()?.adjustment?.canceled;
  }

  protected readonly $disabled = computed(() => !!this.$happeningState());

  protected readonly $splitExpenseSource = computed(() => {
    const space = this.$space();
    const selected = this.slotContext();
    const occurrenceDate = this.dateID();
    const happeningID = selected?.happening.id;
    if (!space?.id || !space.type || !happeningID || selected?.happening.space?.id !== space.id ||
      !this.hasOccurrenceDate() || this.isCancelled) {
      return undefined;
    }
    const slotID = selected.slot.id;
    return { source: 'calendarius', happeningID, occurrenceDate, ...(slotID ? { slotID } : {}) };
  });

  protected async splitExpense(event: Event): Promise<void> {
    event.preventDefault();
    event.stopPropagation();
    const source = this.$splitExpenseSource();
    if (!source || this.$disabled()) {
      return;
    }
    try {
      await this.popoverController.dismiss();
      await this.spaceNavService.navigateForwardToSpacePage(this.$space(), 'new-bill', { queryParams: source });
    } catch (error) {
      this.errorLogger.logError(error, 'Could not open Splitus');
    }
  }

  private readonly popoverController = inject(PopoverController);
  private readonly happeningService = inject(HappeningService);
  private readonly contactsSelectorService = inject(ContactsSelectorService);
  private readonly happeningSlotModalService = inject(
    HappeningSlotModalService,
  );

  public constructor() {
    super();
  }

  protected assign(event: Event, _target?: 'member'): void {
    void _target;
    event.stopPropagation();
    event.preventDefault();
    const space = this.$space();
    const slotContext = this.slotContext();
    if (!space || !slotContext) {
      return;
    }
    const contacts =
      zipMapBriefsWithIDs(this.contactusSpace()?.dbo?.contacts)?.map(
        addSpace(space),
      ) || [];
    const happening = slotContext.happening;
    const selectedContacts = contacts
      .filter((m) =>
        hasRelated(happening?.dbo?.related || happening?.brief?.related, {
          module: 'contactus',
          collection: 'contacts',
          spaceID: space.id || '',
          itemID: m.id,
        }),
      )
      .map(addSpace(space));
    const options: IContactSelectorOptions = {
      // items: from(contacts),
      selectedItems: selectedContacts,
      onAdded: this.onContactAdded,
      onRemoved: this.onContactRemoved,
    };
    this.popoverController.dismiss().catch(console.error);
    this.contactsSelectorService.selectMultipleContacts(options);
  }

  protected move(): void {
    this.notImplemented();
  }

  protected cancelAdjustment(event: Event): void {
    event.stopPropagation();
    event.preventDefault();
    const dateID = this.dateID();
    if (!dateID) {
      return;
    }
    const slotContext = this.slotContext();
    const slot = slotContext?.slot;
    if (!slot) {
      return;
    }
    const happeningID = slotContext?.happening?.id;
    if (!happeningID) {
      return;
    }

    this.$happeningState.set('cancelling-adjustment');
    this.happeningService
      .cancelAdjustment(this.$spaceID(), happeningID, slot.id, dateID)
      .subscribe({
        next: () => this.dismissPopover(),
        error: (err) => {
          this.errorLogger.logError(
            err,
            'Failed to cancel happening slot adjustment',
          );
          this.$happeningState.set(undefined);
        },
      });
  }

  protected async edit(event: Event, editMode: 'series' | 'single'): Promise<void> {
    event.preventDefault();
    event.stopPropagation();
    const slotContext = this.slotContext();
    const happening = slotContext?.happening;
    if (!happening || (editMode === 'single' && !this.hasOccurrenceDate())) {
      return;
    }
    if (!this.$space()) {
      return;
    }
    const dateID = this.dateID();
    const recurring: EditRecurringSlotParams | undefined = dateID
      ? {
          dateID: dateID,
          adjustment: slotContext?.adjustment,
          editMode,
        }
      : undefined;
    try {
      await this.popoverController.dismiss();
      await this.happeningSlotModalService.editSingleHappeningSlot(
        event,
        { ...happening, space: this.$space() },
        recurring,
        slotContext?.slot,
      );
    } catch (error) {
      this.errorLogger.logError(error, 'Could not open the calendar slot editor');
    }
  }

  delete(event: Event): void {
    const slot = this.slotContext();
    if (!slot) {
      return;
    }
    if (this.slotContext()?.repeats === 'weekly' && !slot.wd) {
      throw new Error('this.slot?.repeats === "weekly" && !slot.wd');
    }
    const request = this.createDeleteSlotRequest(event);
    this.$happeningState.set('deleting');
    this.happeningService.deleteSlot(request).subscribe({
      next: () => {
        this.$happeningState.set('deleted');
        this.dismissPopover();
      },
      error: (err) => {
        setTimeout(() => {
          this.$happeningState.set(undefined);
          this.errorLogger.logError(
            err,
            'Failed to delete happening from context menu',
          );
        }, 2000);
      },
    });
  }

  private dismissPopover(): void {
    this.popoverController.dismiss().catch(
      this.errorLogger.logErrorHandler('Failed to dismiss popover', {
        show: false,
        feedback: false,
      }),
    );
  }

  archive(): void {
    this.notImplemented();
  }

  private stopEvent(event: Event): {
    slotContext: ISlotUIContext;
    happening: IHappeningContext;
    space: ISpaceContext;
  } {
    if (!this.$space()) {
      throw new Error('!this.$space()');
    }
    const slotContext = this.slotContext();
    if (!slotContext) {
      throw new Error('!this.slot');
    }
    event.stopPropagation();
    event.preventDefault();
    return {
      space: this.$space(),
      slotContext: slotContext,
      happening: slotContext.happening,
    };
  }

  private createSlotRefRequest(event: Event): ISlotRefRequest {
    const { slotContext, space, happening } = this.stopEvent(event);
    return {
      spaceID: space.id,
      happeningID: happening.id,
      slotID: slotContext.slot.id,
    };
  }

  private createSlotRequest(
    event: Event,
    mode: 'whole' | 'slot',
  ): ISlotRequest {
    const { slotContext, space, happening } = this.stopEvent(event);
    // const slotsCount = happening.brief?.slots?.length || happening.dto?.slots?.length || 0;
    const request: ISlotRequest = excludeUndefined({
      spaceID: space.id,
      happeningID: happening.id,
      slotID: mode === 'slot' ? slotContext.slot.id : undefined,
      weekday: mode === 'slot' ? slotContext.wd : undefined,
      date:
        mode === 'slot' && this.isSeries()
          ? this.dateID()
          : undefined,
    });
    return request;
  }

  private createDeleteSlotRequest(event: Event): IDeleteSlotRequest {
    return this.createSlotRefRequest(event);
  }

  createCancellationRequest(
    event: Event,
    mode: 'whole' | 'slot',
  ): ICancelHappeningRequest {
    return this.createSlotRequest(event, mode);
  }

  private setHappeningStatus(status: HappeningStatus): void {
    const slotContext = this.slotContext();
    if (!slotContext) {
      return;
    }
    let happening = slotContext.happening;
    if (happening.brief) {
      happening = {
        ...happening,
        brief: { ...happening.brief, status },
      };
    }
    if (happening.dbo) {
      happening = {
        ...happening,
        dbo: { ...happening.dbo, status },
      };
    }
    this.slotContext.set({
      ...slotContext,
      happening,
    });
  }

  revokeCancellation(event: Event): void {
    const mode = this.isHappeningCanceled() ? 'whole' : 'slot';
    if (!this.slotContext() || (mode === 'slot' && this.isSeries() && !this.hasOccurrenceDate())) {
      return;
    }
    this.$happeningState.set('revoking-cancellation');
    const request = this.createCancellationRequest(event, mode);
    this.happeningService.revokeHappeningCancellation(request).subscribe({
      next: () => {
        this.$happeningState.set(undefined);
        this.setHappeningStatus('active');
        this.dismissPopover();
      },
      error: (err) => {
        setTimeout(() => {
          this.$happeningState.set(undefined);
          this.errorLogger.logError(
            err,
            'Failed to delete happening from context menu',
          );
        }, 2000);
      },
    });
  }

  markCanceled(event: Event, mode: 'whole' | 'slot'): void {
    if (mode === 'slot' && this.isSeries() && !this.hasOccurrenceDate()) {
      return;
    }
    this.$happeningState.set(
      mode == 'slot' ? 'cancelling-single' : 'cancelling-series',
    );
    const request = this.createCancellationRequest(event, mode);
    this.happeningService.cancelHappening(request).subscribe({
      next: () => {
        this.$happeningState.set('canceled');
        this.setHappeningStatus('canceled');
        this.dismissPopover();
      },
      error: (err) => {
        setTimeout(() => {
          this.$happeningState.set(undefined);
          this.errorLogger.logError(
            err,
            'Failed to delete happening from context menu',
          );
        }, 2000);
      },
    });
  }

  notImplemented(): void {
    this.dismissPopover();
    setTimeout(() => alert(notImplemented), 100);
  }

  numberOfSlots(happening?: IHappeningContext): number {
    let n = 0;
    if (!happening) {
      return n;
    }
    const brief = happening?.brief;
    if (!brief) {
      return n;
    }
    const slots = brief.slots;
    if (!slots) {
      return n;
    }
    Object.values(slots).forEach((slot) => {
      slot.weekdays?.forEach(() => n++);
    });
    return n;
  }

  private readonly onContactAdded = (
    contact: IContactWithBrief,
  ): Observable<void> => {
    const slotContext = this.slotContext();
    if (!slotContext) {
      return NEVER;
    }
    if (!this.$space()) {
      return NEVER;
    }
    const happeningID = slotContext.happening.id;
    if (!happeningID) {
      return NEVER;
    }
    const request: IHappeningContactRequest = {
      spaceID: this.$spaceID(),
      happeningID,
      contact: { id: contact.id },
    };
    return this.happeningService.addParticipant(request);
  };

  private readonly onContactRemoved = (
    member: IContactWithBrief,
  ): Observable<void> => {
    const slotContext = this.slotContext();
    if (!slotContext || !this.$space()) {
      return NEVER;
    }
    const request: IHappeningContactRequest = {
      spaceID: this.$space().id,
      happeningID: slotContext.happening.id,
      contact: { id: member.id },
    };
    return this.happeningService.removeParticipant(request);
  };
}

// Ionic controllers assign componentProps directly by default. Keep those
// properties on the overlay host and bind the menu's signal inputs normally.
@Component({
  imports: [SlotContextMenuComponent],
  selector: 'sneat-slot-context-popover',
  changeDetection: ChangeDetectionStrategy.OnPush,
  template: `
    <sneat-slot-context-menu
      [$space]="space"
      [contactusSpace]="contactusSpace"
      [slotContext]="slotContext"
      [dateID]="dateID"
    />
  `,
})
export class SlotContextPopoverComponent {
  @Input({ required: true }) space!: ISpaceContext;
  @Input() contactusSpace?: IContactusSpaceDboAndID;
  @Input() slotContext?: ISlotUIContext;
  @Input() dateID?: string;
}
