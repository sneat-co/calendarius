import { describe, it, expect } from "vitest";
import {
  emptyRecurringsByWeekday,
  groupRecurringSlotsByWeekday,
  monthlySlotOccursOn,
} from "./calendar-types";
import {
  ICalendariusSpaceContext,
  ISlotUIContext,
} from "@sneat/extension-calendarius-contract";

describe("calendar-types utilities", () => {
  describe("emptyRecurringsByWeekday", () => {
    it("should create object with all weekday codes", () => {
      const result = emptyRecurringsByWeekday();
      expect(Object.keys(result)).toHaveLength(7);
      expect(result).toHaveProperty("mo");
      expect(result).toHaveProperty("tu");
      expect(result).toHaveProperty("we");
      expect(result).toHaveProperty("th");
      expect(result).toHaveProperty("fr");
      expect(result).toHaveProperty("sa");
      expect(result).toHaveProperty("su");
    });

    it("should initialize each weekday with empty array", () => {
      const result = emptyRecurringsByWeekday();
      Object.values(result).forEach((arr) => {
        expect(Array.isArray(arr)).toBe(true);
        expect(arr).toHaveLength(0);
      });
    });

    it("should create independent arrays for each weekday", () => {
      const result = emptyRecurringsByWeekday();
      result.mo.push({} as ISlotUIContext);
      expect(result.mo).toHaveLength(1);
      expect(result.tu).toHaveLength(0);
    });
  });

  describe("groupRecurringSlotsByWeekday", () => {
    it("should return empty slots when calendariusSpace is undefined", () => {
      const result = groupRecurringSlotsByWeekday(undefined);
      expect(result).toEqual({ byWeekday: {}, monthly: [], byHappening: new Map() });
    });

    it("should return empty slots when no recurring happenings", () => {
      const space = {
        id: "space1",
        space: { id: "space1" },
        dbo: {},
      } as ICalendariusSpaceContext;
      const result = groupRecurringSlotsByWeekday(space);
      expect(result).toEqual({ byWeekday: {}, monthly: [], byHappening: new Map() });
    });

    it("should group slots by weekday", () => {
      const space = {
        id: "space1",
        space: { id: "space1" },
        dbo: {
          recurringHappenings: {
            happening1: {
              title: "Weekly Meeting",
              slots: {
                slot1: {
                  repeats: "weekly",
                  weekdays: ["mo", "we"],
                  start: { time: "10:00" },
                  end: { time: "11:00" },
                },
              },
            },
          },
        },
      } as ICalendariusSpaceContext;

      const result = groupRecurringSlotsByWeekday(space);
      expect(result.byWeekday.mo).toBeDefined();
      expect(result.byWeekday.we).toBeDefined();
      expect(result.byWeekday.mo?.length).toBe(1);
      expect(result.byWeekday.we?.length).toBe(1);
    });

    it("should handle multiple happenings", () => {
      const space = {
        id: "space1",
        space: { id: "space1" },
        dbo: {
          recurringHappenings: {
            happening1: {
              title: "Meeting 1",
              slots: {
                slot1: {
                  repeats: "weekly",
                  weekdays: ["mo"],
                  start: { time: "10:00" },
                  end: { time: "11:00" },
                },
              },
            },
            happening2: {
              title: "Meeting 2",
              slots: {
                slot1: {
                  repeats: "weekly",
                  weekdays: ["mo"],
                  start: { time: "14:00" },
                  end: { time: "15:00" },
                },
              },
            },
          },
        },
      } as ICalendariusSpaceContext;

      const result = groupRecurringSlotsByWeekday(space);
      expect(result.byWeekday.mo?.length).toBe(2);
    });

    it("should handle slots without weekdays", () => {
      const space = {
        id: "space1",
        space: { id: "space1" },
        dbo: {
          recurringHappenings: {
            happening1: {
              title: "One-time Event",
              slots: {
                slot1: {
                  repeats: "once",
                  start: { time: "10:00" },
                  end: { time: "11:00" },
                },
              },
            },
          },
        },
      } as ICalendariusSpaceContext;

      const result = groupRecurringSlotsByWeekday(space);
      // Slots without weekdays should still be included but not assigned to any weekday
      expect(Object.keys(result.byWeekday).length).toBe(0);
    });

    it("keeps monthly slots out of weekday buckets and in the monthly list", () => {
      const space = {
        id: "space1",
        space: { id: "space1" },
        dbo: {
          recurringHappenings: {
            bill: {
              title: "Shared home electricity",
              slots: {
                monthly: {
                  repeats: "monthly",
                  start: { date: "2026-09-18", time: "09:00" },
                  end: { time: "09:15" },
                },
              },
            },
          },
        },
      } as ICalendariusSpaceContext;

      const result = groupRecurringSlotsByWeekday(space);
      expect(Object.keys(result.byWeekday)).toHaveLength(0);
      expect(result.monthly).toHaveLength(1);
      expect(result.monthly[0].title).toBe("Shared home electricity");
      expect(result.monthly[0].slot.id).toBe("monthly");
      expect(result.monthly[0].wd).toBeUndefined();
    });

    it("should handle multiple slots per happening", () => {
      const space = {
        id: "space1",
        space: { id: "space1" },
        dbo: {
          recurringHappenings: {
            happening1: {
              title: "Multi-slot Event",
              slots: {
                slot1: {
                  repeats: "weekly",
                  weekdays: ["mo"],
                  start: { time: "10:00" },
                  end: { time: "11:00" },
                },
                slot2: {
                  repeats: "weekly",
                  weekdays: ["tu"],
                  start: { time: "14:00" },
                  end: { time: "15:00" },
                },
              },
            },
          },
        },
      } as ICalendariusSpaceContext;

      const result = groupRecurringSlotsByWeekday(space);
      expect(result.byWeekday.mo?.length).toBe(1);
      expect(result.byWeekday.tu?.length).toBe(1);
    });

    it("should include slot and happening data in result", () => {
      const space = {
        id: "space1",
        space: { id: "space1" },
        dbo: {
          recurringHappenings: {
            happening1: {
              title: "Test Event",
              slots: {
                slot1: {
                  repeats: "weekly",
                  weekdays: ["mo"],
                  start: { time: "10:00" },
                  end: { time: "11:00" },
                },
              },
            },
          },
        },
      } as ICalendariusSpaceContext;

      const result = groupRecurringSlotsByWeekday(space);
      const mondaySlot = result.byWeekday.mo?.[0];

      expect(mondaySlot).toBeDefined();
      expect(mondaySlot?.title).toBe("Test Event");
      expect(mondaySlot?.slot.id).toBe("slot1");
      expect(mondaySlot?.happening.id).toBe("happening1");
      expect(mondaySlot?.wd).toBe("mo");
    });
  });
});

describe("monthlySlotOccursOn", () => {
  const monthly = (date: string): ISlotUIContext =>
    ({
      repeats: "monthly",
      slot: {
        id: "monthly",
        repeats: "monthly",
        start: { date, time: "09:00" },
      },
      title: "Rent",
      timing: { start: { date, time: "09:00" } },
      happening: { id: "rent", space: { id: "space1" } },
    }) as unknown as ISlotUIContext;

  it("occurs on the anchor date and the same day of later months", () => {
    expect(monthlySlotOccursOn(monthly("2026-09-18"), "2026-09-18")).toBe(true);
    expect(monthlySlotOccursOn(monthly("2026-09-18"), "2026-10-18")).toBe(true);
    expect(monthlySlotOccursOn(monthly("2026-09-18"), "2027-02-18")).toBe(true);
  });

  it("never occurs before the anchor date or on other days", () => {
    expect(monthlySlotOccursOn(monthly("2026-09-18"), "2026-08-18")).toBe(
      false,
    );
    expect(monthlySlotOccursOn(monthly("2026-09-18"), "2026-09-17")).toBe(
      false,
    );
    expect(monthlySlotOccursOn(monthly("2026-09-18"), "2026-10-19")).toBe(
      false,
    );
  });

  it("clamps the anchored day to the real month end", () => {
    expect(monthlySlotOccursOn(monthly("2026-01-31"), "2026-02-28")).toBe(true);
    expect(monthlySlotOccursOn(monthly("2026-01-31"), "2028-02-29")).toBe(true);
    expect(monthlySlotOccursOn(monthly("2026-01-31"), "2026-04-30")).toBe(true);
    expect(monthlySlotOccursOn(monthly("2026-01-31"), "2026-03-30")).toBe(
      false,
    );
  });

  it("ignores non-monthly slots and slots without an anchor date", () => {
    const weekly = {
      ...monthly("2026-09-18"),
      repeats: "weekly",
    } as ISlotUIContext;
    expect(monthlySlotOccursOn(weekly, "2026-09-18")).toBe(false);
    const undated = {
      ...monthly("2026-09-18"),
      slot: { id: "monthly", repeats: "monthly", start: { time: "09:00" } },
    } as unknown as ISlotUIContext;
    expect(monthlySlotOccursOn(undated, "2026-09-18")).toBe(false);
  });
});
