import { effect, Signal, signal, untracked } from "@angular/core";
import { dateToIso } from "@sneat/core";
import { IErrorLogger } from "@sneat/core";
import { ISpaceContext } from "@sneat/space-models";
import {
  BehaviorSubject,
  Observable,
  shareReplay,
  Subject,
  Subscription,
  takeUntil,
} from "rxjs";
import {
  getWd2,
  ISlotUIContext,
  RecurringSlots,
  sortSlotItems,
  WeekdayCode2,
  wdCodeToWeekdayLongName,
  IHappeningContext,
  ITiming,
} from "@sneat/extension-calendarius-contract";
import { HappeningService } from "./happening.service";
import { CalendarDayService } from "./calendar-day.service";
import {
  monthlySlotOccursOn,
  RecurringSlotsWithMonthly,
  calendarOccurrenceKey,
  CalendarDayDboWithMoves,
  CalendarDaySlot,
  isCalendarAccessDenied,
} from "./calendar-types";
import { runInInjectionContext, Injector, EffectRef } from "@angular/core";

export interface ICalendarDayInput {
  readonly spaceID: string; // Should we use observable on ISpaceContext as we might want to use space settings?
  readonly $accessDenied?: Signal<boolean>;
  readonly $recurringSlots: Signal<RecurringSlots | undefined>;

  // Probably can be made obsolete - to be replaced with `$recurringSlots`,
  // though it's not clear if it's possible.
  readonly recurringSlots$: Observable<RecurringSlots>;
}

export class CalendarDay {
  private readonly destroyed$ = new Subject<void>();

  // private recurringSlots?: RecurringSlots;

  private singles?: ISlotUIContext[];
  private activeInput?: ICalendarDayInput;

  private _spaces: readonly ISpaceContext[] = [];

  public get spaces(): readonly ISpaceContext[] {
    return this._spaces;
  }

  public readonly dateID: string;
  public readonly wd: WeekdayCode2;
  public readonly wdLongTitle: string;

  private readonly _isLoading = signal(true);

  public readonly $isLoading = this._isLoading.asReadonly();
  private readonly _scheduleState = signal<"stale" | "unavailable" | undefined>(undefined);
  public readonly $scheduleState = this._scheduleState.asReadonly();

  // private readonly $slots = signal<ISlotUIContext[] | undefined>(undefined);

  private readonly _slots = new BehaviorSubject<CalendarDaySlot[] | undefined>(
    undefined,
  );

  public readonly slots$ = this._slots.asObservable().pipe(
    shareReplay(1),
    takeUntil(this.destroyed$),
    // tap((slots) => console.log(`SpaceDay[${this.dateID}].slots$ =>`, slots)),
    // map((slots) => slots?.sort(sortSlotItems)),
  );

  private calendarDayDbo?: CalendarDayDboWithMoves | null;

  public get slots(): CalendarDaySlot[] | undefined {
    return this._slots.value;
  }

  private readonly subscriptions: Subscription[] = [];

  private effectRef?: EffectRef;

  constructor(
    public readonly date: Date,
    injector: Injector,
    private readonly $inputs: Signal<readonly ICalendarDayInput[]>,
    private readonly errorLogger: IErrorLogger,
    // TODO: document why we need both HappeningService & CalendarDayService
    private readonly happeningService: HappeningService,
    private readonly calendarDayService: CalendarDayService,
  ) {
    if (!date) {
      throw new Error("missing required parameter: date");
    }
    this.dateID = dateToIso(date);
    if (this.dateID === "1970-01-01") {
      throw new Error("an attempt to set an empty date 1970-01-01");
    }
    this.wd = getWd2(date);
    this.wdLongTitle = wdCodeToWeekdayLongName(this.wd);

    runInInjectionContext(injector, () => {
      this.effectRef = effect(() => {
        // The provider exposes only the current authenticated Space. Scope all
        // three readers to the same input so their records cannot be mixed.
        const input = $inputs()[0];
        const accessDenied = input?.$accessDenied?.();
        untracked(() => {
          this.unsubscribeFromInputs();
          this.activeInput = input;
          this.singles = undefined;
          this.calendarDayDbo = undefined;
          this._slots.next(undefined);
          this._isLoading.set(true);
          this._scheduleState.set(undefined);
          if (accessDenied) {
            this.clearUnavailableDay();
          } else if (input?.spaceID) {
            this.subscribeForSingles(input.spaceID);
            this.subscribeForCalendarDay(input.spaceID);
            this.subscribeForRecurrings(input.recurringSlots$);
          }
        });
      });
    });
  }

  public destroy(): void {
    this.effectRef?.destroy();
    this.unsubscribeFromInputs();
    this.singles = undefined;
    this.calendarDayDbo = undefined;
    this._slots.next(undefined);
    this.destroyed$.next();
    this.destroyed$.complete();
  }

  private unsubscribeFromInputs(): void {
    this.subscriptions.forEach((subscription) => subscription.unsubscribe());
    this.subscriptions.length = 0;
  }

  private clearUnavailableDay(): void {
    this.singles = undefined;
    this.calendarDayDbo = undefined;
    this._slots.next(undefined);
    this._isLoading.set(false);
    this._scheduleState.set("unavailable");
  }

  private readonly subscribeForCalendarDay = (spaceID: string): void => {
    this.subscriptions.push(
      this.calendarDayService
        .watchSpaceDay({ id: spaceID }, this.dateID)
        .pipe(takeUntil(this.destroyed$))
        .subscribe({
          next: (calendarDay) => {
            if (this._scheduleState() === "unavailable") {
              return;
            }
            const dbo = calendarDay?.dbo ?? null;
            if (this.calendarDayDbo !== dbo) {
              this.calendarDayDbo = dbo;
              this.joinRecurringsWithSinglesAndEmit();
            }
          },
          error: (error) => {
            this.errorLogger.logErrorHandler("Failed to load calendarDay record", {
              show: false,
              feedback: false,
            })(error);
            if (isCalendarAccessDenied(error)) {
              this.clearUnavailableDay();
            } else if (this._scheduleState() !== "unavailable") {
              this._scheduleState.set("stale");
              if (this.calendarDayDbo === undefined) {
                this.calendarDayDbo = null;
                this.joinRecurringsWithSinglesAndEmit();
              }
            }
          },
        }),
    );
  };

  private readonly subscribeForSingles = (spaceID: string): void => {
    if (!this.dateID) {
      console.error("Tried to subscribe for single happenings without dateID");
      return;
    }
    try {
      this.subscriptions.push(
        this.happeningService
          .watchSinglesOnSpecificDay({ id: spaceID }, this.dateID)
          .pipe(takeUntil(this.destroyed$))
          .subscribe({
            next: this.processSingles,
            error: (error) => {
              if (isCalendarAccessDenied(error)) {
                this.clearUnavailableDay();
              }
              this.errorLogger.logError(error, "Failed to get one-off happenings for the day", {
                show: false, feedback: false,
              });
            },
          }),
      );
    } catch (e) {
      this.errorLogger.logError(
        e,
        "Failed to subscribe for team day single happenings",
      );
    }
  };

  private readonly processSingles = (
    singleHappenings: IHappeningContext[],
  ): void => {
    if (this._scheduleState() === "unavailable") {
      return;
    }
    try {
      this.singles = [];

      singleHappenings.forEach((happening) => {
        const slotIDs: readonly string[] = Object.keys(
          happening.dbo?.slots || {},
        );
        const slot = slotIDs?.length && happening.dbo?.slots?.[slotIDs[0]];
        if (!slot) {
          return;
        }
        const timing: ITiming = {
          start: slot.start,
          end: slot.end,
          durationMinutes: slot.durationMinutes,
        };
        const slotItem: ISlotUIContext = {
          slot: { ...slot, id: slotIDs[0] },
          title: happening.brief?.title || happening?.dbo?.title || "NO TITLE",
          timing,
          repeats: "once",
          happening,
        };
        this.singles?.push(slotItem);
      });
      // console.log('SpaceDay[${this.isoID}].processSingles()`, changes, this.singles);
      this.joinRecurringsWithSinglesAndEmit();
    } catch (e) {
      this.errorLogger.logError(e, "failed to process single happenings");
    }
  };

  private subscribeForRecurrings(
    recurrings$: Observable<RecurringSlots>,
  ): void {
    this.subscriptions.push(
      recurrings$.pipe(takeUntil(this.destroyed$)).subscribe({
        next: this.processRecurrings,
      }),
    );
  }

  private readonly processRecurrings = (): void => {
    // this.recurringSlots = slots;
    this.joinRecurringsWithSinglesAndEmit();
  };

  private joinRecurringsWithSinglesAndEmit(): void {
    // Wait for the day snapshot before rendering recurring slots. A base
    // occurrence might already have been canceled or moved off this date.
    if (this._scheduleState() === "unavailable" || this.calendarDayDbo === undefined) {
      return;
    }
    const input = this.activeInput;
    if (input !== this.$inputs()[0] || input?.$accessDenied?.()) {
      return;
    }
    const recurring = input?.$recurringSlots() as RecurringSlotsWithMonthly | undefined;
    const slots: CalendarDaySlot[] = [...(this.singles ?? [])];
    const baseSlots = [
      ...(recurring?.byWeekday[this.wd] ?? []),
      ...(recurring?.monthly?.filter((slot) => monthlySlotOccursOn(slot, this.dateID)) ?? []),
    ];
    for (const slot of baseSlots) {
      const adjustment = this.calendarDayDbo?.happeningAdjustments?.[slot.happening.id]
        ?.slots?.[slot.slot.id];
      const adjustedDate = adjustment?.adjustment?.start?.date;
      if (adjustedDate && adjustedDate !== this.dateID) {
        continue;
      }
      // Reservations and applied request IDs do not change the displayed slot.
      if (adjustment?.adjustment || adjustment?.canceled) {
        slots.push({ ...slot, adjustment });
      } else {
        slots.push(slot.adjustment ? { ...slot, adjustment: undefined } : slot);
      }
    }

    const incomingKeys = new Set<string>();
    for (const movedHere of this.calendarDayDbo?.movedHere ?? []) {
      if (movedHere.start.date !== this.dateID || movedHere.originalDate === this.dateID) {
        continue;
      }
      const base = recurring?.byHappening?.get(movedHere.happeningID)?.get(movedHere.slotID);
      if (!base) {
        continue;
      }
      const slot: CalendarDaySlot = {
        ...base,
        movedHere,
        timing: { start: movedHere.start, end: movedHere.end },
      };
      const key = calendarOccurrenceKey(slot, this.dateID);
      if (!incomingKeys.has(key)) {
        incomingKeys.add(key);
        slots.push(slot);
      }
    }

    this._slots.next(slots.sort(sortSlotItems));
    this._isLoading.set(false);
  }
}
