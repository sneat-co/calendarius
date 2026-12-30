import {
  IHappeningContext,
  IHappeningSlot,
  ICalendariusSpaceContext,
  ISlotUIContext,
  RecurringSlots,
  WeekdayCode2,
  IHappeningBrief,
  ICalendarDayDbo,
} from "@sneat/extension-calendarius-contract";
import { zipMapBriefsWithIDs } from "@sneat/space-models";
import type { CalendarSingleSummary } from "./calendar-single-slots";

export type ISpaceRecurrings = {
  readonly spaceID: string;
  readonly recurringHappenings: Readonly<Record<string, IHappeningBrief>>;
};

export type RecurringsByWeekday = {
  [wd in WeekdayCode2]: ISlotUIContext[];
};

export const emptyRecurringsByWeekday = (): RecurringsByWeekday =>
  (["mo", "tu", "we", "th", "fr", "sa", "su"] as WeekdayCode2[]).reduce(
    (o, wd) => {
      o[wd] = [];
      return o;
    },
    {} as RecurringsByWeekday,
  );

/**
 * Recurring slots grouped for day rendering. Weekly slots are keyed by
 * weekday; monthly slots (no weekdays, anchored on `slot.start.date`) are kept
 * separately and matched per day by `monthlySlotOccursOn()`.
 *
 * This is presentation only: the day-of-month rule mirrors the platform's
 * documented monthly anchoring (day clamped to the real month end) so a monthly
 * happening appears on its date. Financial recurrence, occurrences and charges
 * stay backend-authoritative and are never derived from this grouping.
 */
export interface RecurringSlotsWithMonthly extends RecurringSlots {
  readonly monthly: ISlotUIContext[];
  readonly byHappening: ReadonlyMap<string, ReadonlyMap<string, ISlotUIContext>>;
}

// Use the shared IMovedHere type once the new contract is released.
export interface IMovedHere {
  readonly happeningID: string;
  readonly slotID: string;
  readonly originalDate: string;
  readonly start: Readonly<{ date: string; time: string }>;
  readonly end: Readonly<{ date: string; time: string }>;
  readonly timeZone: string;
  readonly canceled?: true;
}

export type CalendarDayDboWithMoves = ICalendarDayDbo & {
  readonly movedHere?: readonly IMovedHere[];
  readonly singles?: Readonly<Record<string, CalendarSingleSummary>>;
};

export interface CalendarDaySlot extends ISlotUIContext {
  readonly movedHere?: IMovedHere;
  readonly singleSummary?: Pick<CalendarSingleSummary, "kind" | "status" | "contactIDs">;
}

export type CalendarRetryState = "retrying" | "retry-failed";
export type CalendarScheduleState = "stale" | "unavailable" | CalendarRetryState;

export function isCalendarAccessDenied(error: unknown): boolean {
  const code = (error as { code?: string } | null)?.code;
  return typeof code === "string" && /^(?:firestore\/)?(?:permission-denied|unauthenticated)$/.test(code);
}

export function calendarOccurrenceKey(slot: CalendarDaySlot, dateID?: string): string {
  return JSON.stringify([
    slot.happening.space.id,
    slot.happening.id,
    slot.slot.id,
    slot.movedHere?.originalDate ?? dateID,
  ]);
}

const isoDateParts = (
  dateID: string,
): { year: number; month: number; day: number } | undefined => {
  const match = /^(\d{4})-(\d{2})-(\d{2})$/.exec(dateID);
  if (!match) return undefined;
  return { year: +match[1], month: +match[2], day: +match[3] };
};

const daysInMonth = (year: number, month: number): number =>
  new Date(Date.UTC(year, month, 0)).getUTCDate();

/** True when a monthly recurring slot falls on the given YYYY-MM-DD day. */
export const monthlySlotOccursOn = (
  slot: ISlotUIContext,
  dateID: string,
): boolean => {
  if (slot.repeats !== "monthly") return false;
  const anchorID = slot.slot.start?.date;
  if (!anchorID || dateID < anchorID) return false;
  const anchor = isoDateParts(anchorID);
  const date = isoDateParts(dateID);
  if (!anchor || !date) return false;
  return date.day === Math.min(anchor.day, daysInMonth(date.year, date.month));
};

export const groupRecurringSlotsByWeekday = (
  calendariusSpace?: ICalendariusSpaceContext,
): RecurringSlotsWithMonthly => {
  const byHappening = new Map<string, ReadonlyMap<string, ISlotUIContext>>();
  const slots: RecurringSlotsWithMonthly = {
    byWeekday: {},
    monthly: [],
    byHappening,
  };
  if (!calendariusSpace?.dbo?.recurringHappenings) {
    // console.log(logPrefix + ', no slots for team:', calendariusSpace);
    return slots;
  }
  zipMapBriefsWithIDs(calendariusSpace.dbo.recurringHappenings).forEach(
    (rh) => {
      const happening: IHappeningContext = {
        id: rh.id,
        brief: rh.brief,
        space: calendariusSpace.space,
      };
      const happeningSlots = new Map<string, ISlotUIContext>();
      byHappening.set(rh.id, happeningSlots);
      Object.entries(rh.brief.slots || {}).forEach(([slotID, rs]) => {
        const context = recurringSlotContext(happening, slotID, rs);
        happeningSlots.set(slotID, context);
        if (rs.weekdays?.length) {
          rs.weekdays.forEach((wd) => {
            (slots.byWeekday[wd] ??= []).push({ ...context, wd });
          });
        } else if (rs.repeats === "monthly" && rs.start?.date) {
          slots.monthly.push(context);
        }
      });
    },
  );
  // console.log(logPrefix + ', slots:', slots);
  return slots;
};

const recurringSlotContext = (
  r: IHappeningContext,
  slotID: string,
  rs: IHappeningSlot,
): ISlotUIContext => {
  return {
    slot: { ...rs, id: slotID },
    happening: r,
    title: r.brief?.title || r.id,
    levels: r.brief?.levels,
    repeats: rs.repeats,
    timing: { start: rs.start, end: rs.end },
  };
};
