import { HttpErrorResponse } from '@angular/common/http';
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
  AlertController,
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
  IContactWithBriefAndSpace,
} from '@sneat/extension-contactus-contract';
import { excludeUndefined } from '@sneat/core';
import { hasRelated } from '@sneat/dto';
import { civilDate } from '../../../calendar-core';
import { WithSpaceInput } from '@sneat/space-services';
import { ClassName } from '@sneat/ui';
import { CalendarNavServicesModule } from '../../../../services';
import { HappeningUIState, IHappeningContext, HappeningStatus } from '@sneat/extension-calendarius-contract';
import { CalendarDaySlot } from '../../../../services/calendar-types';
import {
  ContactsSelectorModule,
  ContactsSelectorService,
  IContactSelectorOptions,
} from '@sneat/extension-contactus-ui';
import { ISpaceContext, zipMapBriefsWithIDs } from '@sneat/space-models';
import { NEVER, Observable, switchMap, throwError } from 'rxjs';
import {
  effectiveOccurrenceTiming,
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
  ISlotTimingAdjustment,
  ISlotTimingView,
  ISlotRefRequest,
  ISlotRequest,
} from '../../../../services/happening.service';

const timingChanged = 'The timing changed. Close and reopen these actions before restoring the original time.';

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
  readonly editorClosed = input<(role?: string) => void>();
  // TODO: Skipped for migration because:
  //  Your application code writes to the input. This prevents migration.
  public readonly slotContext = model<CalendarDaySlot | undefined>(undefined);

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

  private readonly occurrenceDateID = computed(() => this.slotContext()?.movedHere?.originalDate ?? this.dateID());
  protected readonly occurrenceDate = computed(() => civilDate(this.occurrenceDateID()));
  protected readonly hasOccurrenceDate = computed(() => !!this.occurrenceDate());
  protected readonly occurrenceTiming = computed(() => {
    const selected = this.slotContext();
    return selected && effectiveOccurrenceTiming(selected.timing, selected.adjustment);
  });

  private readonly shownAdjustment = computed(() => {
    const timing = this.slotContext()?.adjustment?.adjustment;
    if (!timing) {
      return undefined;
    }
    const storedDuration = 'durationInMinutes' in timing ? timing.durationInMinutes : timing.durationMinutes;
    return {
      startDate: timing.start?.date ?? '',
      startTime: timing.start?.time ?? '',
      endDate: timing.end?.date ?? '',
      endTime: timing.end?.time ?? '',
      durationInMinutes: typeof storedDuration === 'number' ? storedDuration : 0,
    };
  });

  protected readonly hasTimingAdjustment = computed(() =>
    !!this.slotContext()?.movedHere || Object.values(this.shownAdjustment() ?? {}).some(Boolean),
  );

  protected readonly adjustmentError = signal('');

  protected readonly shownOccurrenceDate = computed(() => {
    const selected = this.slotContext();
    return civilDate(selected?.movedHere?.start.date) ?? this.occurrenceDate();
  });

  protected readonly matchingSelection = computed(() => {
    const selected = this.slotContext();
    const space = this.$space();
    const target = selected?.happening.space;
    if (!space?.id || !space.type || !selected?.happening.id || target?.id !== space.id ||
      (target.type !== undefined && target.type !== space.type)) {
      return undefined;
    }
    // Calendar day projections may carry only the Space ID.
    return target.type === undefined
      ? { ...selected, happening: { ...selected.happening, space: { ...target, type: space.type } } }
      : selected;
  });

  protected readonly canEditSchedule = computed(() => {
    const selected = this.matchingSelection();
    const happening = selected?.happening;
    const kind = happening?.dbo?.kind ?? happening?.brief?.kind;
    return !!selected?.slot.id && !happening?.dbo?.sourceLinkedDateTask &&
      !!kind && ['activity', 'appointment', 'task'].includes(kind) &&
      (this.isSeries() ? selected.slot.repeats === 'weekly' : selected.slot.repeats === 'once');
  });

  protected timeForDisplay(time?: string): string | undefined {
    return time && /^(?:[01]\d|2[0-3]):[0-5]\d$/.test(time) ? `2000-01-01T${time}:00Z` : undefined;
  }

  public get isCancelled(): boolean {
    const selected = this.slotContext();
    return this.isHappeningCanceled() || !!selected?.adjustment?.canceled || !!selected?.movedHere?.canceled;
  }

  protected readonly $disabled = computed(() => !!this.$happeningState());

  protected readonly $splitExpenseSource = computed(() => {
    const space = this.$space();
    const selected = this.matchingSelection();
    const occurrenceDate = this.occurrenceDateID();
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
    const space = this.$space();
    if (!source || this.$disabled()) {
      return;
    }
    try {
      await this.popoverController.dismiss();
      await this.spaceNavService.navigateForwardToSpacePage(space, 'new-bill', { queryParams: source });
    } catch (error) {
      this.errorLogger.logError(error, 'Could not open Splitus');
    }
  }

  private readonly alertController = inject(AlertController);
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
    const slotContext = this.matchingSelection();
    if (!space || !slotContext || this.$disabled() || this.isHappeningCanceled()) {
      return;
    }
    const contactsSpace = this.contactusSpace();
    if (contactsSpace && contactsSpace.id !== space.id) {
      return;
    }
    const contacts =
      zipMapBriefsWithIDs(contactsSpace?.dbo?.contacts)?.map(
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

  private matchesShownTiming(view: ISlotTimingView, slot: CalendarDaySlot): boolean {
    const moved = slot.movedHere;
    if (moved) {
      const { startDate, startTime, endDate, endTime } = view.schedule;
      return view.date === moved.originalDate &&
        startDate === moved.start.date && startTime === moved.start.time &&
        endDate === moved.end.date && endTime === moved.end.time;
    }
    const shown = this.shownAdjustment();
    const current = view.adjustment;
    if (view.date !== this.occurrenceDateID() || view.schedule.startDate !== this.dateID() || !shown || !current) {
      return false;
    }
    const fields = new Set([...Object.keys(shown), ...Object.keys(current)] as (keyof ISlotTimingAdjustment)[]);
    return [...fields].every((field) => shown[field] === current[field]);
  }

  protected cancelAdjustment(event: Event): void {
    event.stopPropagation();
    event.preventDefault();
    const dateID = this.occurrenceDateID();
    if (!dateID) {
      return;
    }
    const slotContext = this.matchingSelection();
    if (!slotContext?.slot.id || !this.isSeries() || this.isCancelled || !this.hasOccurrenceDate() ||
      this.$disabled() || !this.hasTimingAdjustment()) {
      return;
    }
    this.adjustmentError.set('');
    this.$happeningState.set('cancelling-adjustment');
    const target = { spaceID: this.$spaceID(), happeningID: slotContext.happening.id, slotID: slotContext.slot.id, date: dateID };
    this.happeningService.getSlotTiming(target).pipe(
      switchMap(view => {
        if (view.reason) {
          return throwError(() => new Error(view.reason));
        }
        if (this.matchingSelection() !== slotContext || !view.canRestore ||
          !this.matchesShownTiming(view, slotContext)) {
          return throwError(() => new Error(timingChanged));
        }
        return this.happeningService.saveSlotTiming({ ...target, revision: view.revision, restore: true });
      }),
    ).subscribe({
      next: () => this.dismissPopover('timing-restored'),
      error: (err: unknown) => {
        this.adjustmentError.set(err instanceof HttpErrorResponse && err.status === 409
          ? timingChanged
          : err instanceof Error ? err.message : 'Could not restore the original time.');
        this.$happeningState.set(undefined);
      },
    });
  }

  protected async edit(event: Event, editMode: 'series' | 'single' | 'one-off'): Promise<void> {
    event.preventDefault();
    event.stopPropagation();
    const slotContext = this.matchingSelection();
    if (!slotContext || !this.canEditSchedule() || this.$disabled() ||
      (editMode === 'series' ? this.isHappeningCanceled() : this.isCancelled) ||
      (editMode === 'one-off') === this.isSeries() ||
      (editMode === 'single' && !this.hasOccurrenceDate())) {
      return;
    }
    const dateID = this.occurrenceDateID();
    const editorClosed = this.editorClosed();
    const recurring: EditRecurringSlotParams | undefined = dateID && editMode !== 'one-off'
      ? {
          dateID: dateID,
          adjustment: slotContext?.adjustment,
          editMode,
        }
      : undefined;
    try {
      if (await this.popoverController.dismiss(undefined, 'editing') === false) {
        return;
      }
      await this.happeningSlotModalService.editSingleHappeningSlot(
        event,
        slotContext.happening,
        recurring,
        slotContext?.slot,
        editorClosed,
      );
    } catch (error) {
      editorClosed?.();
      this.errorLogger.logError(error, 'Could not open the calendar slot editor');
    }
  }

  async delete(event: Event): Promise<void> {
    event.stopPropagation();
    event.preventDefault();
    const selected = this.matchingSelection();
    if (!selected?.slot.id || this.$disabled()) {
      return;
    }
    const slots = selected.happening.dbo?.slots ?? selected.happening.brief?.slots;
    const onlySlot = slots && Object.keys(slots).length === 1;
    const confirmed = await this.confirm(
      onlySlot ? 'Delete this happening?' : 'Delete this slot?',
      this.isSeries() ? 'This removes all dates for the selected slot. Deleting its last slot deletes the series.' :
        'Deleting the last slot also deletes the happening.',
      'Delete',
    );
    if (!confirmed || this.matchingSelection() !== selected || this.$disabled()) {
      return;
    }
    const request = this.createDeleteSlotRequest(event);
    this.$happeningState.set('deleting');
    this.happeningService.deleteSlot(request).subscribe({
      next: () => {
        this.$happeningState.set('deleted');
        this.dismissPopover('slot-deleted');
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

  private dismissPopover(role?: string): void {
    this.popoverController.dismiss(undefined, role).catch(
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
    slotContext: CalendarDaySlot;
    happening: IHappeningContext;
    space: ISpaceContext;
  } {
    if (!this.$space()) {
      throw new Error('!this.$space()');
    }
    const slotContext = this.matchingSelection();
    if (!slotContext) {
      throw new Error('Calendar selection does not match the current Space');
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
          ? this.occurrenceDateID()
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
    const selected = this.matchingSelection();
    const mode = this.isHappeningCanceled() ? 'whole' : 'slot';
    if (!selected || !this.isCancelled || this.$disabled() ||
      (mode === 'slot' && (!this.isSeries() || !this.hasOccurrenceDate() || !selected.slot.id))) {
      return;
    }
    this.$happeningState.set('revoking-cancellation');
    const request = this.createCancellationRequest(event, mode);
    this.happeningService.revokeHappeningCancellation(request).subscribe({
      next: () => {
        this.$happeningState.set(undefined);
        if (mode === 'whole') {
          this.setHappeningStatus('active');
        }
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

  async markCanceled(event: Event, mode: 'whole' | 'slot'): Promise<void> {
    event.stopPropagation();
    event.preventDefault();
    const selected = this.matchingSelection();
    if (!selected || this.isHappeningCanceled() || this.$disabled() ||
      (mode === 'slot' && (!this.isSeries() || this.isCancelled || !selected.slot.id || !this.hasOccurrenceDate()))) {
      return;
    }
    if (mode === 'whole') {
      const confirmed = await this.confirm(
        this.isSeries() ? 'Cancel the entire series?' : 'Cancel this happening?',
        this.isSeries() ? 'Every occurrence in the series will be canceled.' : 'All time slots for this happening will be canceled.',
        'Confirm cancellation',
      );
      if (!confirmed || this.matchingSelection() !== selected || this.$disabled()) {
        return;
      }
    }
    this.$happeningState.set(
      mode == 'slot' ? 'cancelling-single' : 'cancelling-series',
    );
    const request = this.createCancellationRequest(event, mode);
    this.happeningService.cancelHappening(request).subscribe({
      next: () => {
        this.$happeningState.set('canceled');
        if (mode === 'whole') {
          this.setHappeningStatus('canceled');
        }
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

  private async confirm(header: string, message: string, text: string): Promise<boolean> {
    try {
      const dialog = await this.alertController.create({
        header,
        message,
        buttons: [{ text: 'Go back', role: 'cancel' }, { text, role: 'confirm' }],
      });
      await dialog.present();
      return (await dialog.onDidDismiss()).role === 'confirm';
    } catch (error) {
      this.errorLogger.logError(error, 'Could not open calendar confirmation');
      return false;
    }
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
    contact: IContactWithBriefAndSpace,
  ): Observable<void> => {
    const slotContext = this.matchingSelection();
    if (!slotContext || contact.space.id !== this.$spaceID()) {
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
    member: IContactWithBriefAndSpace,
  ): Observable<void> => {
    const slotContext = this.matchingSelection();
    if (!slotContext || member.space.id !== this.$spaceID()) {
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
      [editorClosed]="editorClosed"
    />
  `,
})
export class SlotContextPopoverComponent {
  @Input({ required: true }) space!: ISpaceContext;
  @Input() contactusSpace?: IContactusSpaceDboAndID;
  @Input() slotContext?: CalendarDaySlot;
  @Input() dateID?: string;
  @Input() editorClosed?: (role?: string) => void;
}
