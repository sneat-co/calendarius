import { signal } from '@angular/core';
import { IErrorLogger } from '@sneat/core';
import { hasRelated } from '@sneat/dto';
import { CalendariusSpaceService } from '../services/calendarius-space.service';
import { ICalendariusSpaceDbo, IHappeningBrief, IHappeningContext, IHappeningDbo, ICalendariusSpaceContext, ISlotUIContext, RecurringSlots } from '@sneat/extension-calendarius-contract';
import {
  ISpaceItemNavContext,
  ISpaceItemWithOptionalDbo,
  zipMapBriefsWithIDs,
} from '@sneat/space-models';
import {
  BehaviorSubject,
  catchError,
  combineLatest,
  defer,
  distinctUntilChanged,
  filter,
  map,
  merge,
  Observable,
  of,
  shareReplay,
  Subject,
  Subscription,
  startWith,
  switchMap,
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
import { CalendarSingleRef, DatedSinglesSnapshot, singleRefIncludesDate } from './calendar-single-slots';
import { HappeningService } from './happening.service';

type DatedSingleRead = Omit<DatedSinglesSnapshot, 'happenings'> & { readonly happening?: IHappeningContext };

interface DatedSingleReader {
  readonly value$: Observable<DatedSingleRead>;
  retry(): void;
  stop(): void;
}

export class CalendarSpace {
  private readonly destroyed = new Subject<void>();
  private seriesSubscription?: Subscription;
  private readonly datedSingleReaders = new Map<string, DatedSingleReader>();

  public destroy(): void {
    this.datedSingleReaders.forEach((reader) => reader.stop());
    this.datedSingleReaders.clear();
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
            this.clearDeniedSpace();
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

  private clearDeniedSpace(): void {
    this._accessDenied.set(true);
    this.$recurrings.set(undefined);
    this.$recurringByWd.set(emptyRecurringsByWeekday());
    this.setCalendariusSpace({ id: "calendarius", space: { id: this.spaceID }, dbo: null });
  }

  public setCalendariusSpace(
    calendariusSpace: ISpaceItemWithOptionalDbo<ICalendariusSpaceDbo>,
  ): void {
    this.$calendariusSpace.set(calendariusSpace);
    const refs = this.singleRefs(calendariusSpace.dbo);
    this.datedSingleReaders.forEach((reader, id) => {
      if (!Object.hasOwn(refs, id)) {
        reader.stop();
        this.datedSingleReaders.delete(id);
      }
    });
    this.calendariusSpace$.next(calendariusSpace);
    this.processRecurringBriefs();
  }

  private singleRefs(dbo?: ICalendariusSpaceDbo | null): Readonly<Record<string, CalendarSingleRef>> {
    const snapshot = dbo as (ICalendariusSpaceDbo & {
      readonly singleRefs?: Readonly<Record<string, CalendarSingleRef>>;
    }) | undefined;
    return snapshot?.singleRefs ?? {};
  }

  private longSingleIDs(dbo: ICalendariusSpaceDbo | null | undefined, dateID: string): string[] {
    return Object.entries(this.singleRefs(dbo))
      .filter(([, ref]) => singleRefIncludesDate(ref, dateID))
      .map(([id]) => id)
      .sort();
  }

  public watchDatedSingles(dateID: string, happenings: HappeningService): Observable<DatedSinglesSnapshot> {
    return this.calendariusSpace$.pipe(
      filter((snapshot) => snapshot !== undefined),
      map((snapshot) => this.longSingleIDs(snapshot.dbo, dateID)),
      distinctUntilChanged((before, after) => before.length === after.length && before.every((id, i) => id === after[i])),
      switchMap((ids) => ids.length
        ? combineLatest(ids.map((id) => this.datedSingleReader(id, happenings).value$))
        : of([])),
      map((reads): DatedSinglesSnapshot => ({
        happenings: reads.flatMap(({ happening }) => happening ? [happening] : []),
        pending: reads.some((value) => value.pending) || undefined,
        failed: reads.some((value) => value.failed) || undefined,
        accessDenied: reads.some((value) => value.accessDenied) || undefined,
      })),
      takeUntil(this.destroyed),
    );
  }

  public retryDatedSingles(dateID: string): void {
    for (const id of this.longSingleIDs(this.calendariusSpace$.value?.dbo, dateID)) {
      this.datedSingleReaders.get(id)?.retry();
    }
  }

  private datedSingleReader(id: string, happenings: HappeningService): DatedSingleReader {
    const existing = this.datedSingleReaders.get(id);
    if (existing) {
      return existing;
    }

    const retry$ = new Subject<void>();
    const stop$ = new Subject<void>();
    let failed = false;
    let lastGood: IHappeningContext | undefined;
    const value$ = retry$.pipe(
      startWith(undefined),
      switchMap(() => {
        failed = false;
        return defer(() => happenings.watchHappeningByID({ id: this.spaceID }, id)).pipe(
          map((record): DatedSingleRead => {
            lastGood = record.dbo ? record : undefined;
            return { happening: lastGood };
          }),
          startWith<DatedSingleRead>({ happening: lastGood, pending: true }),
          catchError((error) => {
            if (isCalendarAccessDenied(error)) {
              this.clearDeniedSpace();
              return of<DatedSingleRead>({ accessDenied: true });
            }
            failed = true;
            this.errorLogger.logError(error, 'Failed to load a long one-off happening', {
              show: false, feedback: false,
            });
            return of<DatedSingleRead>({ happening: lastGood, failed: true });
          }),
        );
      }),
      takeUntil(merge(this.destroyed, stop$)),
      shareReplay(1),
    );
    const reader = {
      value$,
      retry: () => { if (failed) retry$.next(); },
      stop: () => {
        lastGood = undefined;
        stop$.next();
        stop$.complete();
      },
    };
    this.datedSingleReaders.set(id, reader);
    return reader;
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
