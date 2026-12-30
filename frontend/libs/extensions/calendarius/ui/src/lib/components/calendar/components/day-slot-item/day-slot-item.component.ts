import { DatePipe } from '@angular/common';
import {
  Component,
  input,
  computed,
  ChangeDetectionStrategy,
  DestroyRef,
  Injector,
  signal,
  inject
} from '@angular/core';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { firstValueFrom } from 'rxjs';
import {
  PopoverController,
  PopoverOptions,
  IonBadge,
  IonButton,
  IonButtons,
  IonIcon,
  IonItem,
  IonLabel,
  IonText,
} from '@ionic/angular';
import { IContactusSpaceDboAndID } from '@sneat/extension-contactus-contract';
import { ContactsSelectorModule } from '@sneat/extension-contactus-ui';
import { WithSpaceInput } from '@sneat/space-services';
import { ClassName } from '@sneat/ui';
import {
  CalendarNavService,
  CalendarNavServicesModule,
  HappeningService,
  HappeningServiceModule,
} from '../../../../services';
import {
  SOURCE_LINKED_DATE_TASK_NAVIGATOR,
} from '@sneat/extension-calendarius-contract';
import { CalendarDaySlot } from '../../../../services/calendar-types';
import { civilDate } from '../../../calendar-core';
import { HappeningSlotModalServiceModule } from '../../../happening-slot-form/happening-slot-modal.service';
import { HappeningSlotParticipantsComponent } from '../../../happening-slot-participants/happening-slot-participants.component';
import { TimingBadgeComponent } from '../timing-badge/timing-badge.component';
import { CalendarDayFeedbackComponent } from '../calendar-day/calendar-day-feedback.component';

@Component({
  imports: [
    DatePipe,
    HappeningServiceModule,
    ContactsSelectorModule,
    HappeningSlotModalServiceModule,
    HappeningSlotParticipantsComponent,
    TimingBadgeComponent,
    // MembersAsBadgesComponent,
    CalendarNavServicesModule,
    IonItem,
    IonIcon,
    IonLabel,
    IonText,
    IonBadge,
    IonButtons,
    IonButton,
  ],
  providers: [{ provide: ClassName, useValue: 'DaySlotItemComponent' }],
  changeDetection: ChangeDetectionStrategy.OnPush,
  selector: 'sneat-day-slot-item',
  templateUrl: './day-slot-item.component.html',
})
export class DaySlotItemComponent extends WithSpaceInput {
  private readonly popoverController = inject(PopoverController);
  private readonly calendarNavService = inject(CalendarNavService);
  private readonly destroyRef = inject(DestroyRef);
  private readonly injector = inject(Injector);
  protected readonly $loadingSingle = signal(false);
  private focusAfterRemoval?: () => void;
  private readonly sourceTaskNavigator = inject(
    SOURCE_LINKED_DATE_TASK_NAVIGATOR,
    { optional: true },
  );

  public readonly $slotContext = input.required<CalendarDaySlot>();

  readonly dateID = input<string | undefined>(undefined);
  readonly feedback = input<CalendarDayFeedbackComponent>();

  readonly mode = input<'full' | 'brief'>('full');
  readonly color = input<'light' | undefined>(undefined);

  readonly contactusSpace = input<IContactusSpaceDboAndID | undefined>(undefined);

  protected readonly $isCanceled = computed(() => {
    const { happening, adjustment, movedHere, singleSummary } = this.$slotContext();
    return (singleSummary?.status ?? happening.dbo?.status ?? happening.brief?.status) === 'canceled'
      || !!adjustment?.canceled || !!movedHere?.canceled;
  });
  protected readonly $movedFrom = computed(() => civilDate(this.$slotContext().movedHere?.originalDate));
  protected readonly $isDateOnlyTask = computed(() => {
    const context = this.$slotContext();
    return (
      (context.singleSummary?.kind === 'task' || (
        context.happening.dbo?.kind === 'task' && !!context.happening.dbo.sourceLinkedDateTask
      )) &&
      !!context.timing.start?.date &&
      !context.timing.start?.time
    );
  });

  public constructor() {
    super();
    this.destroyRef.onDestroy(() => this.focusAfterRemoval?.());
  }

  protected onActionsFocusOut(event: FocusEvent): void {
    if (event.relatedTarget) {
      this.focusAfterRemoval = undefined;
    }
  }

  protected async onSlotClicked(event: Event): Promise<void> {
    event.stopPropagation();
    let slot = this.$slotContext();
    if (slot.singleSummary && (!slot.singleSummary.kind || slot.singleSummary.kind === 'task')) {
      try {
        const full = await this.loadSingleForAction(slot);
        if (!full) {
          return;
        }
        slot = full;
      } catch (error) {
        this.errorLogger.logError(error, 'Could not open this calendar item');
        return;
      }
    }
    const task = slot.happening.dbo?.sourceLinkedDateTask;
    const related = slot.happening.dbo?.related;
    if (task) {
      if (related && this.sourceTaskNavigator) {
        await this.sourceTaskNavigator.navigateToSourceLinkedDateTask(
          this.$space(),
          task,
          related,
        );
      }
      // Source-managed tasks never fall through to the ordinary editable
      // happening page. The registered owner navigator is responsible for an
      // unavailable or required-input presentation when it cannot navigate.
      return;
    }
    this.calendarNavService.navigateToHappeningPage(
      { slot, event },
      this.$space(),
    );
  }

  private async loadSingleForAction(slot: CalendarDaySlot): Promise<CalendarDaySlot | undefined> {
    if (!slot.singleSummary) {
      return slot;
    }
    if (this.$loadingSingle()) {
      return undefined;
    }
    const space = this.$space();
    if (space?.id !== slot.happening.space.id) {
      return undefined;
    }
    this.$loadingSingle.set(true);
    try {
      const happening = await firstValueFrom(
        this.injector.get(HappeningService).watchHappeningByID(space, slot.happening.id)
          .pipe(takeUntilDestroyed(this.destroyRef)),
        { defaultValue: undefined },
      );
      if (this.destroyRef.destroyed || this.$space()?.id !== space.id) {
        return undefined;
      }
      const selectedSlot = happening?.dbo?.slots?.[slot.slot.id];
      if (!happening || !selectedSlot) {
        throw new Error('This calendar item is no longer available.');
      }
      const { start, end, durationMinutes } = selectedSlot;
      return {
        ...slot,
        happening,
        slot: { ...selectedSlot, id: slot.slot.id },
        timing: { start, end, durationMinutes },
        title: happening.dbo?.title || slot.title,
        singleSummary: undefined,
      };
    } finally {
      this.$loadingSingle.set(false);
    }
  }

  protected async showContextMenu(
    event:
      | MouseEvent
      | TouchEvent
      | PointerEvent
      | CustomEvent<unknown>
      | undefined,
  ): Promise<void> {
    event?.preventDefault();
    event?.stopPropagation();

    const trigger = event?.currentTarget;
    const feedback = this.feedback();
    const dateID = this.dateID();
    const slot = this.$slotContext();
    const announceRemoval = (message: string) => {
      if (dateID) {
        feedback?.announceRemoval(slot.happening.space.id, dateID, message);
      }
    };
    const refocusTrigger = (afterEdit = false) => {
      if (!this.destroyRef.destroyed && trigger instanceof HTMLElement && trigger.isConnected) {
        const button = trigger.shadowRoot?.querySelector('button') ?? trigger;
        button.focus();
        if (afterEdit) {
          this.focusAfterRemoval = () => {
            const active = trigger.ownerDocument.activeElement;
            if (active === trigger || active === button || active === trigger.ownerDocument.body) {
              announceRemoval('This item is no longer shown on this day.');
            }
          };
        }
      } else if (afterEdit) {
        announceRemoval('This item is no longer shown on this day.');
      }
    };
    try {
      const selected = slot.singleSummary ? await this.loadSingleForAction(slot) : slot;
      if (!selected || (slot.singleSummary && selected.happening.dbo?.sourceLinkedDateTask)) {
        return;
      }
      // Load the occurrence actions only when opened.
      const { SlotContextPopoverComponent } = await import('./slot-context-menu.component');
      const popoverOptions: PopoverOptions = {
        component: SlotContextPopoverComponent,
        componentProps: {
          space: this.$space(),
          contactusSpace: this.contactusSpace(),
          slotContext: selected,
          dateID,
          editorClosed: (role?: string) => {
            if (role === 'occurrence-moved') {
              announceRemoval('Occurrence moved to another day.');
            } else {
              refocusTrigger(true);
            }
          },
        },
        event,
      };
      const popover = await this.popoverController.create(popoverOptions);
      popover.style.setProperty('--width', 'min(20rem, calc(100vw - 2rem))');
      await popover.present(event);
      const { role } = await popover.onDidDismiss();
      if (role === 'timing-restored' && slot.movedHere) {
        announceRemoval('Original date and time restored.');
      } else if (role === 'slot-deleted') {
        announceRemoval('Time slot deleted.');
      } else if (role !== 'editing') {
        refocusTrigger();
      }
    } catch (error) {
      this.errorLogger.logError(error, 'Could not open calendar actions');
    }
  }
}
