import { signal, Injector } from "@angular/core";
import { TestBed } from "@angular/core/testing";
import { IErrorLogger } from "@sneat/core";
import { CalendarDay, ICalendarDayInput } from "./calendar-day";
import { HappeningService } from "./happening.service";
import { CalendarDayService } from "./calendar-day.service";
import { NEVER, of, Subject } from "rxjs";
import { ISlotUIContext } from "@sneat/extension-calendarius-contract";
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
});
