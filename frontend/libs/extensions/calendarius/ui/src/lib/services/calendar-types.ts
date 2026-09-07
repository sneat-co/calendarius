import {
  IHappeningContext,
  IHappeningSlot,
  ICalendariusSpaceContext,
  ISlotUIContext,
  RecurringSlots,
  WeekdayCode2,
  IHappeningBrief,
} from "@sneat/extension-calendarius-contract";
import { zipMapBriefsWithIDs } from "@sneat/space-models";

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
  const slots: RecurringSlotsWithMonthly = {
    byWeekday: {},
    monthly: [],
  };
  if (!calendariusSpace?.dbo?.recurringHappenings) {
    // console.log(logPrefix + ', no slots for team:', calendariusSpace);
    return slots;
  }
  zipMapBriefsWithIDs(calendariusSpace.dbo.recurringHappenings).forEach(
    (rh) => {
      Object.entries(rh.brief.slots || {})?.forEach(([slotID, rs]) => {
        const happening: IHappeningContext = {
          id: rh.id,
          brief: rh.brief,
          space: calendariusSpace.space,
        };
        const slotItems = slotUIContextsFromRecurringSlot(
          happening,
          slotID,
          rs,
        );
        slotItems.forEach((si) => {
          if (si.wd) {
            let weekday = slots.byWeekday[si.wd];
            if (!weekday) {
              weekday = [];
              slots.byWeekday[si.wd] = weekday;
            }
            weekday.push(si);
          } else if (si.repeats === "monthly" && si.slot.start?.date) {
            slots.monthly.push(si);
          }
        });
      });
    },
  );
  // console.log(logPrefix + ', slots:', slots);
  return slots;
};

const slotUIContextsFromRecurringSlot = (
  r: IHappeningContext,
  slotID: string,
  rs: IHappeningSlot,
): ISlotUIContext[] => {
  const si = {
    // date: rs.start.date,
    slot: { ...rs, id: slotID },
    happening: r,
    title: r.brief?.title || r.id,
    levels: r.brief?.levels,
    repeats: rs.repeats,
    timing: { start: rs.start, end: rs.end },
  };
  if (rs.weekdays?.length) {
    return rs.weekdays.map((wd) => ({ ...si, wd }));
  }
  return [si];
};
