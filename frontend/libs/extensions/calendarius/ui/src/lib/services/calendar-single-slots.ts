import { HappeningKind, HappeningStatus, IHappeningContext, IHappeningSlot } from "@sneat/extension-calendarius-contract";
import { ISpaceContext } from "@sneat/space-models";
import { CalendarDaySlot } from "./calendar-types";

export interface CalendarSingleSlot extends IHappeningSlot {
  readonly durationInMinutes?: number;
  readonly timeZone?: string;
  readonly utcOffset?: string;
  readonly endUTCOffset?: string;
}

export interface CalendarSingleSummary {
  readonly type: "single";
  readonly status: HappeningStatus;
  readonly title: string;
  readonly kind?: HappeningKind;
  readonly contactIDs?: readonly string[];
  readonly slots: Readonly<Record<string, CalendarSingleSlot | null>>;
}

export interface CalendarSingleRef {
  readonly dateMin?: string;
  readonly dateMax?: string;
}

export interface DatedSinglesSnapshot {
  readonly happenings: readonly IHappeningContext[];
  readonly pending?: true;
  readonly failed?: true;
  readonly accessDenied?: true;
}

export function compactSingleSlots(
  space: ISpaceContext,
  summaries: Readonly<Record<string, CalendarSingleSummary>> | undefined,
): CalendarDaySlot[] {
  return Object.entries(summaries ?? {}).flatMap(([id, summary]) => {
    if (summary.status !== "active" && summary.status !== "canceled") {
      return [];
    }
    return Object.entries(summary.slots ?? {}).flatMap(([slotID, slot]) => slot ? [{
      happening: { id, space },
      title: summary.title,
      slot: { ...slot, id: slotID },
      timing: { start: slot.start, end: slot.end, durationMinutes: slot.durationInMinutes ?? slot.durationMinutes },
      repeats: "once",
      singleSummary: { status: summary.status, kind: summary.kind, contactIDs: summary.contactIDs },
    }] : []);
  });
}

export function longSingleSlots(happenings: readonly IHappeningContext[], dateID: string): CalendarDaySlot[] {
  return happenings.flatMap((happening) => {
    const dbo = happening.dbo;
    if (dbo?.type !== "single" || (dbo.status !== "active" && dbo.status !== "canceled")) {
      return [];
    }
    const storedSlots: Readonly<Record<string, CalendarSingleSlot | null>> = dbo.slots ?? {};
    return Object.entries(storedSlots).flatMap(([id, slot]) => slot && singleSlotOccursOn(slot, dateID)
      ? [{
          happening,
          title: dbo.title,
          slot: { ...slot, id },
          timing: { start: slot.start, end: slot.end, durationMinutes: slot.durationInMinutes ?? slot.durationMinutes },
          repeats: "once",
        } satisfies CalendarDaySlot]
      : []);
  });
}

const minute = 60_000;
const day = 1440 * minute;

function civilMidnight(date?: string): number {
  if (!date || !/^\d{4}-\d{2}-\d{2}$/.test(date) || date.startsWith("0000")) {
    return NaN;
  }
  const instant = new Date(date + "T00:00:00Z");
  return Number.isFinite(instant.getTime()) && instant.toISOString().slice(0, 10) === date
    ? instant.getTime() : NaN;
}

function clockMinutes(time: string): number {
  const match = /^(\d{2}):(\d{2})$/.exec(time);
  return match && +match[1] <= 24 && +match[2] <= 60 ? +match[1] * 60 + +match[2] : NaN;
}

export function singleRefIncludesDate(ref: CalendarSingleRef, dateID: string): boolean {
  const start = civilMidnight(ref.dateMin);
  const end = civilMidnight(ref.dateMax);
  const date = civilMidnight(dateID);
  return start <= date && date <= end;
}

function fixedOffset(value: string): number {
  if (value === "Z") {
    return 0;
  }
  const match = /^([+-])(\d{2}):(\d{2})$/.exec(value);
  return match && +match[2] <= 24 && +match[3] <= 60
    ? (match[1] === "-" ? -1 : 1) * (+match[2] * 60 + +match[3]) * minute : NaN;
}

function zoneOffset(timeZone?: string): (instant: number) => number {
  if (!timeZone) {
    return () => 0;
  }
  const format = new Intl.DateTimeFormat("en-CA", { timeZone, timeZoneName: "longOffset" });
  return (instant) => {
    const value = format.formatToParts(instant).find((part) => part.type === "timeZoneName")?.value;
    return !value || value === "GMT" ? 0 : fixedOffset(value.slice(3).slice(0, 6));
  };
}

function resolveCivilClock(wall: number, offsetAt: (instant: number) => number, offset?: string): number {
  if (!Number.isFinite(wall) || offset) {
    return wall - (offset ? fixedOffset(offset) : 0);
  }
  const candidates = [...new Set([offsetAt(wall - day), offsetAt(wall + day)])]
    .map((offset) => wall - offset)
    .sort((a, b) => a - b);
  // At a fold use the earlier exact instant. For a clock in a gap use the
  // later candidate, which resolves to the corresponding post-gap clock.
  return candidates.find((candidate) => candidate + offsetAt(candidate) === wall) ?? candidates[candidates.length - 1];
}

function timedCivilRange(slot: CalendarSingleSlot, startDay: number, startClock: string): [number, number] {
  const fallback: [number, number] = [startDay, startDay];
  const duration = slot.durationInMinutes ?? slot.durationMinutes ?? 0;
  if (duration < 0 || duration > 100 * 366 * 1440 ||
    (!slot.end?.time && !duration && slot.end?.date && slot.end.date !== slot.start?.date)) {
    return fallback;
  }
  let offsetAt: (instant: number) => number;
  try {
    offsetAt = zoneOffset(slot.timeZone);
  } catch {
    return fallback;
  }
  const startMinutes = clockMinutes(startClock);
  const wallStart = startDay + startMinutes * minute;
  const start = resolveCivilClock(wallStart, offsetAt, slot.utcOffset);
  let end = start + (duration || 60) * minute;
  if (slot.end?.time) {
    const endMinutes = clockMinutes(slot.end.time);
    const endDate = slot.end.date ? civilMidnight(slot.end.date)
      : endMinutes < startMinutes && !slot.endUTCOffset ? startDay + day : startDay;
    const wallEnd = endDate + endMinutes * minute;
    end = resolveCivilClock(wallEnd, offsetAt, slot.endUTCOffset);
    if (end < start && wallEnd >= wallStart) {
      end = start + wallEnd - wallStart;
    }
  }
  if (!Number.isFinite(start) || !Number.isFinite(end) || end < start) {
    return fallback;
  }

  const fixedStart = slot.utcOffset && !slot.timeZone ? fixedOffset(slot.utcOffset) : undefined;
  const last = end > start ? end - 1 : end;
  const firstCivil = start + (fixedStart ?? offsetAt(start));
  const lastCivil = last + (fixedStart ?? offsetAt(last));
  return [firstCivil, Math.max(firstCivil, lastCivil)];
}

export function singleSlotOccursOn(slot: CalendarSingleSlot, dateID: string): boolean {
  const date = civilMidnight(dateID);
  const startDay = civilMidnight(slot.start?.date);
  if (!Number.isFinite(date) || !Number.isFinite(startDay)) {
    return false;
  }
  if (!slot.start?.time) {
    const endDay = civilMidnight(slot.end?.date);
    return startDay <= date && date <= Math.max(startDay, Number.isFinite(endDay) ? endDay : startDay);
  }
  const [first, last] = timedCivilRange(slot, startDay, slot.start.time);
  return first < date + day && last >= date;
}
