import { signal, Injector } from "@angular/core";
import { TestBed } from "@angular/core/testing";
import { IErrorLogger } from "@sneat/core";
import { CalendarDay, ICalendarDayInput } from "./calendar-day";
import { HappeningService } from "./happening.service";
import { CalendarDayService } from "./calendar-day.service";
import { NEVER, of, Subject } from "rxjs";
import {
  ISlotAdjustment,
  ISlotUIContext,
} from "@sneat/extension-calendarius-contract";
import { RecurringSlotsWithMonthly } from "./calendar-types";

describe("CalendarDay", () => {
  it("should create", () => {
    const date = new Date(2024, 5, 15);
    const injector = TestBed.inject(Injector);
    const $inputs = signal<readonly ICalendarDayInput[]>([]);
    const mockErrorLogger = {
      logError: vi.fn(),
      logErrorHandler: () => vi.fn(),
    } as unknown as IErrorLogger;
    const mockHappeningService = {
      watchSinglesOnSpecificDay: vi.fn(() => of([])),
    } as unknown as HappeningService;
    const mockCalendarDayService = {
      watchSpaceDay: vi.fn(() => of({ id: "test", dbo: null })),
    } as unknown as CalendarDayService;

    const day = new CalendarDay(
      date,
      injector,
      $inputs,
      mockErrorLogger,
      mockHappeningService,
      mockCalendarDayService,
    );
    expect(day).toBeTruthy();
    expect(day.dateID).toBeTruthy();
    day.destroy();
  });

  it("unsubscribes Firestore listeners when the space inputs are cleared", () => {
    const date = new Date(2024, 5, 15);
    const injector = TestBed.inject(Injector);
    const singles$ = new Subject<never[]>();
    const spaceDay$ = new Subject<{ id: string; dbo: null }>();
    const $inputs = signal<readonly ICalendarDayInput[]>([
      {
        spaceID: "space-1",
        $recurringSlots: signal(undefined),
        recurringSlots$: NEVER,
      },
    ]);
    const mockErrorLogger = {
      logError: vi.fn(),
      logErrorHandler: () => vi.fn(),
    } as unknown as IErrorLogger;
    const mockHappeningService = {
      watchSinglesOnSpecificDay: vi.fn(() => singles$),
    } as unknown as HappeningService;
    const mockCalendarDayService = {
      watchSpaceDay: vi.fn(() => spaceDay$),
    } as unknown as CalendarDayService;

    const day = new CalendarDay(
      date,
      injector,
      $inputs,
      mockErrorLogger,
      mockHappeningService,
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
      const mockHappeningService = {
        watchSinglesOnSpecificDay: vi.fn(() => of([])),
      } as unknown as HappeningService;
      const mockCalendarDayService = {
        watchSpaceDay: vi.fn(() => of({ id: "day", dbo: null })),
      } as unknown as CalendarDayService;
      const day = new CalendarDay(
        date,
        injector,
        $inputs,
        mockErrorLogger,
        mockHappeningService,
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
          watchSinglesOnSpecificDay: vi.fn(() => of([])),
        } as unknown as HappeningService,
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
          watchSinglesOnSpecificDay: vi.fn(() => of([])),
        } as unknown as HappeningService,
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
});
