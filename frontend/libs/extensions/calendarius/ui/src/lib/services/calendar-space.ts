import { signal } from '@angular/core';
import { IErrorLogger } from '@sneat/core';
import { hasRelated } from '@sneat/dto';
import { CalendariusSpaceService } from '../services/calendarius-space.service';
import { ICalendariusSpaceDbo, IHappeningBrief, IHappeningDbo, ICalendariusSpaceContext, ISlotUIContext, RecurringSlots } from '@sneat/extension-calendarius-contract';
import {
  ISpaceItemNavContext,
  ISpaceItemWithOptionalDbo,
  zipMapBriefsWithIDs,
} from '@sneat/space-models';
import {
  BehaviorSubject,
  filter,
  map,
  Observable,
  shareReplay,
  Subject,
  Subscription,
  takeUntil,
} from 'rxjs';
import { tap } from 'rxjs/operators';
import { CalendarDay } from './calendar-day';
import {
  emptyRecurringsByWeekday,
  groupRecurringSlotsByWeekday,
  ISpaceRecurrings,
  RecurringsByWeekday,
  isCalendarAccessDenied,
  CalendarRetryState,
} from './calendar-types';

export class CalendarSpace {
  private readonly destroyed = new Subject<void>();
  private seriesSubscription?: Subscription;

  public destroy(): void {
    this.destroyed.next();
    this.destroyed.complete();
  }

  public readonly $recurrings = signal<ISpaceRecurrings | undefined>(undefined);
  private readonly _accessDenied = signal(false);
  public readonly $accessDenied = this._accessDenied.asReadonly();
  private readonly _seriesWatchFailed = signal(false);
  public readonly $seriesWatchFailed = this._seriesWatchFailed.asReadonly();
  private readonly _seriesRetryState = signal<CalendarRetryState | undefined>(undefined);
  public readonly $seriesRetryState = this._seriesRetryState.asReadonly();

  public readonly $recurringByWd = signal<Readonly<RecurringsByWeekday>>(
    emptyRecurringsByWeekday(),
  );

  private readonly $calendariusSpace = signal<
    ICalendariusSpaceContext | undefined
  >(undefined);

  public readonly $recurringSlots = signal<RecurringSlots | undefined>(
    undefined,
  );

  private readonly calendariusSpace$ = new BehaviorSubject<
    ICalendariusSpaceContext | undefined
  >(undefined);

  // TODO: consider switching to a computed $recurringSlots signal
  public readonly recurringSlots$: Observable<RecurringSlots> =
    this.calendariusSpace$.pipe(
      filter((calendariusSpace) => calendariusSpace !== undefined),
      // TODO: Instead of providing all slots we can provide observables of slots for a specific day
      // That would minimize number of handlers to be called on watching components
      map((calendariusSpace) => groupRecurringSlotsByWeekday(calendariusSpace)),
      tap((recurringSlots) => {
        this.$recurringSlots.set(recurringSlots);
      }),
      shareReplay(1),
      takeUntil(this.destroyed),
    );

  constructor(
    public readonly spaceID: string,
    private readonly calendariusSpaceService: CalendariusSpaceService,
    private readonly errorLogger: IErrorLogger,
    // private readonly recurringsSpaceItemService: ModuleSpaceItemService<
    // 	IHappeningBrief,
    // 	IHappeningDbo
    // >,
    private readonly contactID?: string,
  ) {
    this.watchSeries();
  }

  public retrySeries(): void {
    if (this._seriesWatchFailed() && !this._accessDenied() && this.seriesSubscription?.closed) {
      this._seriesRetryState.set("retrying");
      this.watchSeries();
    }
  }

  private watchSeries(): void {
    const spaceID = this.spaceID;
    this.seriesSubscription = this.calendariusSpaceService
      .watchSpaceModuleRecord(spaceID)
      .pipe(takeUntil(this.destroyed))
      .subscribe({
        next: (calendariusSpace) => {
          this._seriesWatchFailed.set(false);
          this._seriesRetryState.set(undefined);
          const newRH = calendariusSpace.dbo?.recurringHappenings || {};
          this.$recurrings.update((r) =>
            Object.keys(newRH).length === 0 &&
            Object.keys(r?.recurringHappenings || {}).length === 0
              ? r || { spaceID, recurringHappenings: {} }
              : {
                  spaceID,
                  recurringHappenings:
                    calendariusSpace.dbo?.recurringHappenings || {},
                },
          );
          this.setCalendariusSpace({
            ...calendariusSpace,
            space: { id: spaceID },
          });
        },
        error: (error) => {
          if (isCalendarAccessDenied(error)) {
            this._accessDenied.set(true);
            this.$recurrings.set(undefined);
            this.$recurringByWd.set(emptyRecurringsByWeekday());
            this.setCalendariusSpace({ id: "calendarius", space: { id: spaceID }, dbo: null });
          } else {
            this._seriesWatchFailed.set(true);
            if (this._seriesRetryState() === "retrying") {
              this._seriesRetryState.set("retry-failed");
            }
          }
          this.errorLogger.logErrorHandler(
            `Failed to watch calendarius space record with ID=${spaceID}`,
            { show: false, feedback: false },
          )(error);
        },
      });
  }

  public setCalendariusSpace(
    calendariusSpace: ISpaceItemWithOptionalDbo<ICalendariusSpaceDbo>,
  ): void {
    this.$calendariusSpace.set(calendariusSpace);
    this.calendariusSpace$.next(calendariusSpace);
    this.processRecurringBriefs();
  }

  // private watchRecurringsBySpaceID(
  // 	spaceID: string,
  // ): Observable<INavContext<IHappeningBrief, IHappeningDbo>[]> {
  // 	console.log('SpaceDaysProvider.loadRegulars()');
  // 	const $recurrings = this.recurringsSpaceItemService
  // 		.watchModuleSpaceItemsWithSpaceRef({ id: spaceID })
  // 		// const $regulars = this.regularService.watchByCommuneId(this.communeId)
  // 		.pipe(
  // 			takeUntil(this.destroyed),
  // 			tap((recurrings) => {
  // 				recurrings.forEach((recurring) => this.processRecurring(recurring));
  // 			}),
  // 		);
  // 	return $recurrings;
  // }

  private processRecurringBriefs(): void {
    if (!this.calendariusSpace$.value?.dbo?.recurringHappenings) {
      this.$recurringByWd.set(emptyRecurringsByWeekday());
      return;
    }
    const spaceID = this.spaceID;
    zipMapBriefsWithIDs(
      this.calendariusSpace$.value?.dbo?.recurringHappenings,
    ).forEach((rh) => {
      this.processRecurring({
        id: rh.id,
        brief: rh.brief,
        space: { id: spaceID },
      });
    });
  }

  private processRecurring(
    recurring: ISpaceItemNavContext<IHappeningBrief, IHappeningDbo>,
  ): void {
    if (
      this.contactID &&
      hasRelated(recurring.dbo?.related || recurring?.brief?.related, {
        module: 'contactus',
        collection: 'contacts',
        spaceID: this.spaceID,
        itemID: this.contactID,
      })
    ) {
      return;
    }
    const recurringByWd = emptyRecurringsByWeekday();
    const { brief } = recurring;
    if (!brief) {
      throw new Error('recurring context has no brief');
    }
    if (!brief.title) {
      throw new Error(`!brief.title`);
    }
    if (brief.slots) {
      Object.entries(brief.slots).forEach(([slotID, slot]) => {
        slot.weekdays?.forEach((wd) => {
          if (slot.repeats === 'weekly' && !wd) {
            throw new Error(`slot.repeats === 'weekly' && !wd=${wd}`);
          }
          const slotItem: ISlotUIContext = {
            slot: { ...slot, id: slotID },
            wd: wd,
            happening: recurring,
            title: brief.title,
            repeats: slot.repeats,
            timing: { start: slot.start, end: slot.end },
            location: slot.location,
            levels: brief.levels,
            // participants: dto.participants,
          };
          const wdRecurrings = recurringByWd[wd];
          if (wdRecurrings) {
            wdRecurrings.push(slotItem);
          }
        });
      });
    }
    this.$recurringByWd.set(recurringByWd);
  }

  private addRecurringsToSlotsGroup(weekday: CalendarDay): void {
    const recurrings = this.$recurringByWd()[weekday.wd];
    if (!recurrings) {
      return;
    }
    const wdRecurrings =
      weekday.slots &&
      weekday.slots.filter((r) => r.happening.brief?.type === 'recurring');
    if (wdRecurrings && wdRecurrings.length === recurrings.length) {
      return;
    }
    if (recurrings.length) {
      // weekday.slots = weekday.slots ? [
      // 	...recurrings,
      // 	...weekday.slots.filter(r => r.type !== 'recurring'),
      // ] : [...recurrings];
    } else {
      // weekday.slots = weekday.slots ? weekday.slots.filter(r => !r.recurring) : [];
    }
  }
}
