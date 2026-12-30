import { signal, Injector } from "@angular/core";
import { TestBed } from "@angular/core/testing";
import { IErrorLogger } from "@sneat/core";
import { CalendarDay, ICalendarDayInput } from "./calendar-day";
import { HappeningService } from "./happening.service";
import { CalendarSingleRef, CalendarSingleSummary, DatedSinglesSnapshot } from "./calendar-single-slots";
import { CalendarDayService } from "./calendar-day.service";
import { CalendarSpace } from "./calendar-space";
import { CalendariusSpaceService } from "./calendarius-space.service";
import { BehaviorSubject, NEVER, of, Subject } from "rxjs";
import {
  HappeningStatus,
  IHappeningBrief,
  IHappeningContext,
  IHappeningSlot,
  ISlotAdjustment,
  ISlotUIContext,
} from "@sneat/extension-calendarius-contract";
import {
  CalendarDayDboWithMoves,
  calendarOccurrenceKey,
  groupRecurringSlotsByWeekday,
  IMovedHere,
  RecurringSlotsWithMonthly,
} from "./calendar-types";

describe("CalendarDay", () => {
  it("should create", () => {
    const date = new Date(2024, 5, 15);
    const injector = TestBed.inject(Injector);
    const $inputs = signal<readonly ICalendarDayInput[]>([]);
    const mockErrorLogger = {
      logError: vi.fn(),
      logErrorHandler: () => vi.fn(),
    } as unknown as IErrorLogger;
    const mockCalendarDayService = {
      watchSpaceDay: vi.fn(() => of({ id: "test", dbo: null })),
    } as unknown as CalendarDayService;

    const day = new CalendarDay(
      date,
      injector,
      $inputs,
      mockErrorLogger,
      mockCalendarDayService,
    );
    expect(day).toBeTruthy();
    expect(day.dateID).toBeTruthy();
    day.destroy();
  });

  it("unsubscribes Firestore listeners when the space inputs are cleared", () => {
    const date = new Date(2024, 5, 15);
    const injector = TestBed.inject(Injector);
    const singles$ = new Subject<DatedSinglesSnapshot>();
    const spaceDay$ = new Subject<{ id: string; dbo: null }>();
    const $inputs = signal<readonly ICalendarDayInput[]>([
      {
        spaceID: "space-1",
        $recurringSlots: signal(undefined),
        recurringSlots$: NEVER,
        watchDatedSingles: () => singles$,
      },
    ]);
    const mockErrorLogger = {
      logError: vi.fn(),
      logErrorHandler: () => vi.fn(),
    } as unknown as IErrorLogger;
    const mockCalendarDayService = {
      watchSpaceDay: vi.fn(() => spaceDay$),
    } as unknown as CalendarDayService;

    const day = new CalendarDay(
      date,
      injector,
      $inputs,
      mockErrorLogger,
      mockCalendarDayService,
    );
    TestBed.flushEffects();

    expect(singles$.observed).toBe(true);
    expect(spaceDay$.observed).toBe(true);

    $inputs.set([]);
    TestBed.flushEffects();

    expect(singles$.observed).toBe(false);
    expect(spaceDay$.observed).toBe(false);
    day.destroy();
  });

  describe("monthly recurring slots", () => {
    const monthlyBill: ISlotUIContext = {
      repeats: "monthly",
      slot: {
        id: "monthly",
        repeats: "monthly",
        start: { date: "2026-09-18", time: "09:00" },
        end: { time: "09:15" },
      },
      title: "Shared home electricity",
      timing: {
        start: { date: "2026-09-18", time: "09:00" },
        end: { time: "09:15" },
      },
      happening: {
        id: "bill",
        space: { id: "space-1" },
        brief: { type: "recurring", title: "Shared home electricity" },
      } as ISlotUIContext["happening"],
    };
    const recurring: RecurringSlotsWithMonthly = {
      byWeekday: {},
      monthly: [monthlyBill],
      byHappening: new Map(),
    };

    const dayFor = (date: Date): CalendarDay => {
      const injector = TestBed.inject(Injector);
      const $inputs = signal<readonly ICalendarDayInput[]>([
        {
          spaceID: "space-1",
          $recurringSlots: signal(recurring),
          recurringSlots$: of(recurring),
        },
      ]);
      const mockErrorLogger = {
        logError: vi.fn(),
        logErrorHandler: () => vi.fn(),
      } as unknown as IErrorLogger;
      const mockCalendarDayService = {
        watchSpaceDay: vi.fn(() => of({ id: "day", dbo: null })),
      } as unknown as CalendarDayService;
      const day = new CalendarDay(
        date,
        injector,
        $inputs,
        mockErrorLogger,
        mockCalendarDayService,
      );
      TestBed.flushEffects();
      return day;
    };

    it("shows a monthly happening on its anchored day of month", () => {
      const day = dayFor(new Date(2026, 8, 18));
      expect(day.dateID).toBe("2026-09-18");
      expect(day.slots?.map((slot) => slot.title)).toEqual([
        "Shared home electricity",
      ]);
      expect(day.$isLoading()).toBe(false);
      day.destroy();
    });

    it("omits a monthly happening on other days", () => {
      const day = dayFor(new Date(2026, 8, 19));
      expect(day.dateID).toBe("2026-09-19");
      expect(day.slots).toEqual([]);
      expect(day.$isLoading()).toBe(false);
      day.destroy();
    });
  });

  describe("recurring slot adjustments", () => {
    const weekly: ISlotUIContext = {
      repeats: "weekly",
      wd: "th",
      slot: {
        id: "0",
        repeats: "weekly",
        weekdays: ["th"],
        start: { time: "18:00" },
        end: { time: "19:00" },
      },
      title: "Mentor hours",
      timing: { start: { time: "18:00" }, end: { time: "19:00" } },
      happening: {
        id: "hours",
        space: { id: "space-1" },
        brief: { type: "recurring", title: "Mentor hours" },
      } as ISlotUIContext["happening"],
    } as ISlotUIContext;

    const slotOn = (
      slotAdjustment: ISlotAdjustment,
    ): ISlotUIContext | undefined => {
      const recurring: RecurringSlotsWithMonthly = {
        byWeekday: { th: [{ ...weekly }] },
        monthly: [],
        byHappening: new Map(),
      };
      const injector = TestBed.inject(Injector);
      const $inputs = signal<readonly ICalendarDayInput[]>([
        {
          spaceID: "space-1",
          $recurringSlots: signal(recurring),
          recurringSlots$: of(recurring),
        },
      ]);
      const dbo = {
        happeningIDs: ["hours"],
        happeningAdjustments: { hours: { slots: { "0": slotAdjustment } } },
      };
      const day = new CalendarDay(
        new Date(2026, 9, 22),
        injector,
        $inputs,
        {
          logError: vi.fn(),
          logErrorHandler: () => vi.fn(),
        } as unknown as IErrorLogger,
        {
          watchSpaceDay: vi.fn(() => of({ id: "2026-10-22", dbo })),
        } as unknown as CalendarDayService,
      );
      TestBed.flushEffects();
      const slot = day.slots?.[0];
      day.destroy();
      return slot;
    };

    it("does not mark a slot holding only reservations as adjusted", () => {
      // The full stored shape of a reservation (ISlotReservation, leaseID
      // required; expiresAt absent once confirmed).
      const slot = slotOn({
        reservations: [
          {
            startsAt: { seconds: 1792688400, nanoseconds: 0 },
            minutes: 30,
            resource: {
              module: "contactus",
              collection: "contacts",
              itemID: "c_ana",
            },
            holder: {
              module: "commitius",
              collection: "orders",
              itemID: "a",
            },
            requestID: "r1",
            leaseID: "lease-r1",
          },
        ],
        requestIDs: ["r0"],
      });
      expect(slot?.title).toBe("Mentor hours");
      expect(slot?.adjustment).toBeUndefined();
    });

    it("follows snapshots of the day without changing the shared slot", () => {
      const shared: ISlotUIContext = { ...weekly };
      const recurring: RecurringSlotsWithMonthly = {
        byWeekday: { th: [shared] },
        monthly: [],
        byHappening: new Map(),
      };
      const days$ = new Subject<{ id: string; dbo: unknown }>();
      const day = new CalendarDay(
        new Date(2026, 9, 22),
        TestBed.inject(Injector),
        signal<readonly ICalendarDayInput[]>([
          {
            spaceID: "space-1",
            $recurringSlots: signal(recurring),
            recurringSlots$: of(recurring),
          },
        ]),
        {
          logError: vi.fn(),
          logErrorHandler: () => vi.fn(),
        } as unknown as IErrorLogger,
        {
          watchSpaceDay: vi.fn(() => days$),
        } as unknown as CalendarDayService,
      );
      TestBed.flushEffects();
      const snapshot = (slotAdjustment: ISlotAdjustment) => {
        days$.next({
          id: "2026-10-22",
          dbo: {
            happeningIDs: ["hours"],
            happeningAdjustments: { hours: { slots: { "0": slotAdjustment } } },
          },
        });
        return day.slots?.[0];
      };

      const moved: ISlotAdjustment = {
        adjustment: { repeats: "weekly", start: { time: "18:30" } },
      };
      expect(snapshot(moved)?.adjustment).toEqual(moved);
      // The change is reset; a reservation and the applied IDs remain.
      expect(snapshot({ requestIDs: ["r1"] })?.adjustment).toBeUndefined();
      expect(shared.adjustment).toBeUndefined();
      // A shared slot that already carries an adjustment is not shown with it.
      Object.assign(shared, { adjustment: moved });
      expect(snapshot({ requestIDs: ["r2"] })?.adjustment).toBeUndefined();
      day.destroy();
    });

    it("attaches a time change or a cancellation", () => {
      const moved: ISlotAdjustment = {
        adjustment: { repeats: "weekly", start: { time: "18:30" } },
      };
      expect(slotOn(moved)?.adjustment).toEqual(moved);
      const canceled: ISlotAdjustment = {
        canceled: { at: "2026-10-01", by: { uid: "u1" } },
      };
      expect(slotOn(canceled)?.adjustment).toEqual(canceled);
    });
  });

  describe("moved occurrences", () => {
    const space = { id: "space-1" };
    const sourceDate = "2027-01-03";
    const destinationDate = "2027-02-03";
    const weekly: IHappeningSlot = {
      repeats: "weekly",
      weekdays: ["su"],
      start: { time: "12:00" },
      end: { time: "13:00" },
    };
    const moved: IMovedHere = {
      happeningID: "lesson",
      slotID: "weekly",
      originalDate: sourceDate,
      start: { date: destinationDate, time: "12:00" },
      end: { date: destinationDate, time: "13:00" },
      timeZone: "Europe/Dublin",
    };

    function seriesSnapshot(
      slot?: IHappeningSlot,
      status: HappeningStatus = "active",
      singleRefs?: Readonly<Record<string, CalendarSingleRef>>,
    ) {
      const lesson: IHappeningBrief = {
        type: "recurring", kind: "activity", title: "Piano lesson", status,
        slots: slot ? { weekly: slot } : {},
      };
      return {
        id: "calendarius", space, dbo: { recurringHappenings: { lesson }, singleRefs },
      };
    }

    function group(slot?: IHappeningSlot, status?: HappeningStatus): RecurringSlotsWithMonthly {
      return groupRecurringSlotsByWeekday(seriesSnapshot(slot, status));
    }

    function normalizedTiming(move: IMovedHere) {
      return { repeats: "once" as const, start: move.start, end: move.end, timeZone: move.timeZone };
    }

    function createCalendar(
      snapshots: Record<string, CalendarDayDboWithMoves>,
      initialSlots: RecurringSlotsWithMonthly,
      watchSeries?: () => Subject<ReturnType<typeof seriesSnapshot>>,
      watchHappeningByID = vi.fn<HappeningService["watchHappeningByID"]>(() => NEVER),
    ) {
      const errorLogger = { logError: vi.fn(), logErrorHandler: () => vi.fn() } as unknown as IErrorLogger;
      const series = watchSeries && new CalendarSpace(
        space.id,
        { watchSpaceModuleRecord: watchSeries } as unknown as CalendariusSpaceService,
        errorLogger,
      );
      const $recurringSlots = signal(initialSlots);
      const recurringSlots$ = new BehaviorSubject(initialSlots);
      const happeningService = { watchHappeningByID } as unknown as HappeningService;
      const inputs = signal<readonly ICalendarDayInput[]>([
        series ? {
          spaceID: space.id,
          $recurringSlots: series.$recurringSlots,
          recurringSlots$: series.recurringSlots$,
          $seriesWatchFailed: series.$seriesWatchFailed,
          $accessDenied: series.$accessDenied,
          retrySeries: () => series.retrySeries(),
          watchDatedSingles: (dateID) => series.watchDatedSingles(dateID, happeningService),
          retryDatedSingles: (dateID) => series.retryDatedSingles(dateID),
        } : { spaceID: space.id, $recurringSlots, recurringSlots$ },
      ]);
      const bySpaceAndDay = new Map<string, BehaviorSubject<{ id: string; dbo: CalendarDayDboWithMoves | null }>>();
      const daySnapshot = (spaceID: string, id: string) => {
        const key = spaceID + ":" + id;
        const existing = bySpaceAndDay.get(key);
        if (existing && !existing.hasError) {
          return existing;
        }
        const created = new BehaviorSubject({ id, dbo: spaceID === space.id ? snapshots[id] ?? null : null });
        bySpaceAndDay.set(key, created);
        return created;
      };
      const watchSpaceDay = vi.fn(({ id: spaceID }: { id: string }, id: string) => daySnapshot(spaceID, id));
      const days: CalendarDay[] = [];
      const open = (id: string) => {
        const day = new CalendarDay(
          new Date(id + "T12:00:00"),
          TestBed.inject(Injector),
          inputs,
          errorLogger,
          { watchSpaceDay } as unknown as CalendarDayService,
        );
        days.push(day);
        TestBed.tick();
        return day;
      };
      return {
        open,
        watchSpaceDay,
        watchHappeningByID,
        daySnapshot,
        leaveSpace: (spaceID?: string) => {
          inputs.set(spaceID ? [{
            spaceID, $recurringSlots: signal(undefined), recurringSlots$: NEVER,
          }] : []);
          TestBed.tick();
        },
        setRecurring: (slots: RecurringSlotsWithMonthly) => {
          $recurringSlots.set(slots);
          recurringSlots$.next(slots);
          TestBed.tick();
        },
        destroy: () => {
          days.forEach((day) => day.destroy());
          series?.destroy();
        },
      };
    }

    it("renders a hundred compact singles and an incoming move using one keyed day listener", () => {
      const singles = Object.fromEntries(Array.from({ length: 100 }, (_, index) => {
        const brief: CalendarSingleSummary = {
          type: "single", kind: "event", title: `Event ${index}`, status: index === 0 ? "canceled" : "active",
          contactIDs: [], slots: { only: { repeats: "once", start: { date: destinationDate, time: "09:00" } } },
        };
        return [`event-${index}`, brief];
      }));
      const calendar = createCalendar({
        [destinationDate]: { happeningAdjustments: {}, movedHere: [moved], singles },
      }, group(), () => new BehaviorSubject(seriesSnapshot(weekly)));
      const day = calendar.open(destinationDate);
      expect(day.slots).toHaveLength(101);
      expect(day.slots?.find(({ happening }) => happening.id === "event-0")?.singleSummary?.status).toBe("canceled");
      expect(day.slots?.at(-1)?.movedHere).toEqual(moved);
      expect(day.$isLoading()).toBe(false);
      expect(calendar.watchSpaceDay.mock.calls).toEqual([[space, destinationDate]]);
      expect(calendar.watchHappeningByID).not.toHaveBeenCalled();
      calendar.destroy();
    });

    it("shares one live long-event lookup across relevant days and retains it through a failed retry until denial", () => {
      const firstRead = new Subject<IHappeningContext>();
      const retryRead = new Subject<IHappeningContext>();
      const watch = vi.fn<HappeningService["watchHappeningByID"]>(() => NEVER)
        .mockReturnValueOnce(firstRead).mockReturnValueOnce(retryRead);
      const calendar = createCalendar({}, group(), () => new BehaviorSubject(seriesSnapshot(undefined, "active", {
        tour: { dateMin: "2027-01-03", dateMax: "2027-01-22" },
        undated: {},
        partial: { dateMin: "2027-01-01" },
      })), watch);
      const first = calendar.open("2027-01-03");
      const second = calendar.open("2027-01-10");
      const outside = calendar.open("2027-02-01");
      expect(first.$isLoading()).toBe(true);
      expect(outside.slots).toEqual([]);
      expect(watch.mock.calls).toEqual([[space, "tour"]]);
      firstRead.next({
        id: "tour", space, dbo: {
          type: "single", kind: "event", status: "active", title: "Gallery tour",
          slots: {
            long: { repeats: "once", start: { date: "2027-01-03" }, end: { date: "2027-01-20" } },
            separate: { repeats: "once", start: { date: "2027-01-22", time: "13:00" } },
          },
        },
      });
      expect(first.$isLoading()).toBe(false);
      expect(first.slots?.map(({ slot }) => slot.id)).toEqual(["long"]);
      expect(second.slots?.map(({ slot }) => slot.id)).toEqual(["long"]);
      firstRead.error({ code: "unavailable" });
      expect(first.$scheduleState()).toBe("stale");
      expect(second.slots).toHaveLength(1);
      first.retrySchedule();
      expect(first.$scheduleState()).toBe("retrying");
      expect(second.slots).toHaveLength(1);
      expect(watch.mock.calls).toEqual([[space, "tour"], [space, "tour"]]);
      expect(calendar.watchSpaceDay).toHaveBeenCalledTimes(3);

      retryRead.error({ code: "permission-denied" });
      TestBed.tick();
      expect(first.slots).toBeUndefined();
      expect(second.slots).toBeUndefined();
      expect(first.$scheduleState()).toBe("unavailable");
      expect(second.$scheduleState()).toBe("unavailable");
      calendar.destroy();
    });

    it.each(["outside the watched dates", "undated"])("releases a long read when its ref becomes %s", (change) => {
      const refs = { tour: { dateMin: "2027-01-03", dateMax: "2027-01-22" } };
      const summary = new BehaviorSubject(seriesSnapshot(undefined, "active", refs));
      const oldRead = new Subject<IHappeningContext>();
      const reopenedRead = new Subject<IHappeningContext>();
      const watch = vi.fn<HappeningService["watchHappeningByID"]>(() => NEVER)
        .mockReturnValueOnce(oldRead).mockReturnValueOnce(reopenedRead);
      const calendar = createCalendar({}, group(), () => summary, watch);
      const first = calendar.open("2027-01-03");
      const second = calendar.open("2027-01-10");
      const tour: IHappeningContext = {
        id: "tour", space, dbo: {
          type: "single", kind: "event", status: "canceled", title: "Gallery tour",
          slots: { long: { repeats: "once", start: { date: "2027-01-03" }, end: { date: "2027-01-22" } } },
        },
      };
      oldRead.next(tour);
      expect(first.slots?.map(({ happening }) => happening.dbo?.status)).toEqual(["canceled"]);
      expect(watch).toHaveBeenCalledTimes(1);
      summary.next(seriesSnapshot(undefined, "active", { tour: { ...refs.tour, dateMin: "2027-01-09" } }));
      expect(first.slots).toEqual([]);
      expect(second.slots).toHaveLength(1);
      expect(oldRead.observed).toBe(true);
      expect(watch).toHaveBeenCalledTimes(1);

      const newRef = change === "undated" ? {} : { dateMin: "2027-02-03", dateMax: "2027-02-22" };
      summary.next(seriesSnapshot(undefined, "active", { tour: newRef }));
      expect(oldRead.observed).toBe(false);
      oldRead.error({ code: "permission-denied" });
      TestBed.tick();
      expect(second.slots).toEqual([]);
      expect(second.$scheduleState()).toBeUndefined();

      summary.next(seriesSnapshot(undefined, "active", refs));
      expect(watch.mock.calls).toEqual([[space, "tour"], [space, "tour"]]);
      expect(second.$isLoading()).toBe(true);
      expect(second.slots).toEqual([]);
      reopenedRead.next(tour);
      expect(second.slots).toHaveLength(1);
      calendar.leaveSpace("another-space");
      expect(reopenedRead.observed).toBe(false);
      expect(second.slots).toBeUndefined();
      calendar.destroy();
    });

    it.each(["2027-02-03", "2027-03-03"])(
      "projects the January 3 lesson once on %s and stays at noon after changing the series",
      (date) => {
        const entry = { ...moved, start: { ...moved.start, date }, end: { ...moved.end, date } };
        const calendar = createCalendar({
          [sourceDate]: {
            happeningAdjustments: { lesson: { slots: {
              weekly: { adjustment: normalizedTiming(entry) },
            } } },
          },
          [date]: { happeningAdjustments: {}, movedHere: [entry, entry] },
        }, group(weekly));
        const destination = calendar.open(date);
        const source = calendar.open(sourceDate);
        expect(source.slots).toEqual([]);
        expect(destination.slots).toHaveLength(1);
        expect(destination.slots?.[0].movedHere).toEqual(entry);
        calendar.setRecurring(group({ ...weekly, start: { time: "11:59" } }));
        expect(source.slots).toEqual([]);
        expect(destination.slots?.map(({ timing }) => timing.start?.time)).toEqual(["12:00"]);
        expect(calendar.watchSpaceDay.mock.calls).toEqual([[space, date], [space, sourceDate]]);
        calendar.destroy();
      },
    );

    it("keeps a legacy source-only adjustment with a copied date on the original Sunday", () => {
      const calendar = createCalendar({
        [sourceDate]: { happeningAdjustments: { lesson: { slots: {
          weekly: { adjustment: { repeats: "once", start: moved.start, end: { time: moved.end.time } } },
        } } } },
      }, group(weekly));
      const source = calendar.open(sourceDate);
      expect(source.slots?.map(({ title }) => title)).toEqual(["Piano lesson"]);
      expect(calendar.open(destinationDate).slots).toEqual([]);
      calendar.destroy();
    });

    it.each(["early", "delayed", "failed"])("resolves incoming moves against the actual CalendarSpace feed (%s)", (order) => {
      const first = new Subject<ReturnType<typeof seriesSnapshot>>();
      const retry = new Subject<ReturnType<typeof seriesSnapshot>>();
      const watchSeries = vi.fn(() => first).mockReturnValueOnce(first).mockReturnValueOnce(retry);
      const calendar = createCalendar({
        [destinationDate]: { happeningAdjustments: {}, movedHere: [moved] },
      }, group(), watchSeries);
      const snapshot = seriesSnapshot(weekly);
      if (order === "early") {
        first.next(snapshot);
      }

      const destination = calendar.open(destinationDate);
      if (order !== "early") {
        expect(destination.slots).toBeUndefined();
        expect(destination.$isLoading()).toBe(true);
      }
      if (order === "failed") {
        first.error({ code: "unavailable" });
        expect(destination.$scheduleState()).toBe("stale");
        expect(destination.slots).toBeUndefined();
        destination.retrySchedule();
        destination.retrySchedule();
        expect(watchSeries).toHaveBeenCalledTimes(2);
        retry.next(snapshot);
      } else if (order === "delayed") {
        first.next(snapshot);
      }
      expect(destination.slots?.map(({ movedHere }) => movedHere)).toEqual([moved]);
      expect(destination.$isLoading()).toBe(false);
      expect(destination.$scheduleState()).toBeUndefined();
      expect(calendar.watchSpaceDay.mock.calls).toEqual([[space, destinationDate]]);
      calendar.destroy();
    });

    it("keeps an ordinary occurrence and two incoming lessons distinct and drops deleted series or slots", () => {
      const canceled = { ...moved, originalDate: "2027-01-10", canceled: true } as const;
      const weeklyOnWednesday: IHappeningSlot = {
        ...weekly, weekdays: ["su", "we"], start: { time: "11:59" },
      };
      const calendar = createCalendar({
        [destinationDate]: { happeningAdjustments: {}, movedHere: [moved, canceled] },
      }, group(weeklyOnWednesday));
      const day = calendar.open(destinationDate);
      expect(day.slots?.map(({ movedHere }) => movedHere?.originalDate)).toEqual([
        undefined, sourceDate, "2027-01-10",
      ]);
      expect(day.slots?.[2].movedHere?.canceled).toBe(true);
      const keys = day.slots?.map((slot) => calendarOccurrenceKey(slot, day.dateID));
      expect(new Set(keys).size).toBe(3);
      calendar.setRecurring(group(weeklyOnWednesday, "canceled"));
      expect(day.slots?.map(({ happening }) => happening.brief?.status)).toEqual([
        "canceled", "canceled", "canceled",
      ]);
      expect(day.slots?.map((slot) => calendarOccurrenceKey(slot, day.dateID))).toEqual(keys);
      calendar.setRecurring(group());
      expect(day.slots).toEqual([]);
      calendar.setRecurring(groupRecurringSlotsByWeekday(undefined));
      expect(day.slots).toEqual([]);
      calendar.destroy();
    });

    it("keeps a move with equal wall-clock endpoints during a daylight-saving fold", () => {
      const date = "2027-10-31";
      const start = { date, time: "01:30" };
      const end = { date, time: "01:30" };
      const calendar = createCalendar({
        [date]: { happeningAdjustments: {}, movedHere: [{ ...moved, start, end }] },
      }, group({ ...weekly, weekdays: ["mo"] }));
      const day = calendar.open(date);
      expect(day.slots).toHaveLength(1);
      expect(day.slots?.[0].timing).toEqual({ start, end });
      expect(calendar.watchSpaceDay.mock.calls).toEqual([[space, date]]);
      calendar.destroy();
    });

    it("keeps the last destination move and original-day suppression after transient errors", () => {
      const calendar = createCalendar({
        [destinationDate]: { happeningAdjustments: {}, movedHere: [moved] },
        [sourceDate]: { happeningAdjustments: { lesson: { slots: {
          weekly: { adjustment: normalizedTiming(moved) },
        } } } },
      }, group(weekly));
      const destination = calendar.open(destinationDate);
      const source = calendar.open(sourceDate);
      const goodSlots = destination.slots;

      for (const date of [sourceDate, destinationDate]) {
        calendar.daySnapshot(space.id, date).error({ code: "unavailable" });
      }

      expect(destination.slots).toBe(goodSlots);
      expect(destination.slots?.[0].movedHere).toEqual(moved);
      expect(source.slots).toEqual([]);
      expect(destination.$scheduleState()).toBe("stale");
      expect(source.$scheduleState()).toBe("stale");
      destination.retrySchedule();
      expect(destination.$scheduleState()).toBeUndefined();
      expect(destination.slots?.[0].movedHere).toEqual(moved);
      expect(calendar.watchSpaceDay.mock.calls).toEqual([[space, destinationDate], [space, sourceDate], [space, destinationDate]]);
      calendar.destroy();
    });

    it.each(["permission-denied", "firestore/unauthenticated"])(
      "discards cached moves on %s and does not restore rows on a series refresh",
      (code) => {
        const calendar = createCalendar({
          [destinationDate]: { happeningAdjustments: {}, movedHere: [moved] },
        }, group(weekly));
        const day = calendar.open(destinationDate);
        expect(day.slots).toHaveLength(1);
        calendar.daySnapshot(space.id, destinationDate).error({ code });
        calendar.setRecurring(group(weekly));
        expect(day.slots).toBeUndefined();
        expect(day.$scheduleState()).toBe("unavailable");
        calendar.destroy();
      },
    );

    it("clears the old day's rows and disconnects its listener when changing Space or signing out", () => {
      const calendar = createCalendar({
        [destinationDate]: { happeningAdjustments: {}, movedHere: [moved] },
      }, group(weekly));
      const day = calendar.open(destinationDate);
      expect(day.slots).toHaveLength(1);

      calendar.leaveSpace("another-space");
      expect(day.slots).toBeUndefined();
      expect(calendar.daySnapshot(space.id, destinationDate).observed).toBe(false);
      expect(calendar.watchSpaceDay.mock.lastCall).toEqual([{ id: "another-space" }, destinationDate]);

      calendar.leaveSpace();
      expect(day.slots).toBeUndefined();
      expect(day.$scheduleState()).toBeUndefined();
      expect(calendar.daySnapshot("another-space", destinationDate).observed).toBe(false);
      calendar.destroy();
    });
  });
});
