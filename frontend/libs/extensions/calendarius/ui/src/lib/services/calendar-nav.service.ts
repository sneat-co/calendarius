import { inject, Injectable, NgModule } from '@angular/core';
import { ErrorLogger, ISpaceRef } from '@sneat/core';
import { ISlotUIEvent } from '@sneat/extension-calendarius-contract';
import { IHappeningContext } from '@sneat/extension-calendarius-contract';
import { SpaceNavService } from '@sneat/space-services';
import { CalendarDaySlot } from './calendar-types';

// The Firestore Timing record uses durationInMinutes. A UI form's
// durationMinutes is not evidence that the server normalized a move.
export interface StoredTiming {
  readonly timeZone?: string;
  readonly utcOffset?: string;
  readonly endUTCOffset?: string;
  readonly durationInMinutes?: number;
}

// Compare the endpoint in the actual event zone. The original slot may
// start in a fold (choose the earlier instant) or end in either hour.
export function matchesEndpoint(
  { timeZone, durationInMinutes, utcOffset, endUTCOffset }: StoredTiming,
  start: string,
  end: string,
): boolean {
  if (
    !timeZone ||
    !durationInMinutes ||
    durationInMinutes < 0 ||
    !Number.isInteger(durationInMinutes) ||
    utcOffset ||
    endUTCOffset
  )
    return false;
  try {
    const clock = new Intl.DateTimeFormat('en-GB', {
      timeZone,
      year: 'numeric',
      month: '2-digit',
      day: '2-digit',
      hour: '2-digit',
      minute: '2-digit',
      second: '2-digit',
      hourCycle: 'h23',
    });
    const inZone = (ms: number) => {
      const fields = Object.fromEntries(
        clock.formatToParts(ms).map((p) => [p.type, p.value]),
      );
      return Date.parse(
        fields.year.padStart(4, '0') +
          '-' +
          fields.month +
          '-' +
          fields.day +
          'T' +
          fields.hour +
          ':' +
          fields.minute +
          ':' +
          fields.second +
          'Z',
      );
    };
    const localStart = Date.parse(start + ':00Z');
    const localEnd = Date.parse(end + ':00Z');
    // Sample the zone on both sides of the transition. A nonexistent
    // wall time will have no matching instant.
    const candidates = [-36, 0, 36].map((hour) => {
      const sample = localStart + hour * 3600000;
      return localStart - (inZone(sample) - sample);
    });
    const instant = Math.min(
      ...candidates.filter((t) => inZone(t) === localStart),
    );
    return (
      Number.isFinite(instant) &&
      inZone(instant + durationInMinutes * 60000) === localEnd
    );
  } catch {
    return false;
  }
}

// Only display an override date when the server stored a move. Older
// editors copied the weekly start and "Last on" into ordinary edits.
function occurrenceDate({ slot }: ISlotUIEvent, original: string): string {
  const { movedHere } = slot as CalendarDaySlot;
  if (movedHere) {
    return movedHere.start.date;
  }
  const adjustment = slot.adjustment?.adjustment;
  const change: (NonNullable<typeof adjustment> & StoredTiming) | undefined =
    adjustment;
  const start = change?.start;
  if (
    !start?.date ||
    start.date === original ||
    !start.time ||
    !change?.end?.time ||
    !change.timeZone
  )
    return original;
  if (change.end.date) {
    return matchesEndpoint(
      change,
      start.date + 'T' + start.time,
      change.end.date + 'T' + change.end.time,
    )
      ? start.date
      : original;
  }
  return change.repeats === 'weekly' &&
    start.date !== slot.slot.start?.date &&
    slot.adjustment?.requestIDs?.length
    ? start.date
    : original;
}

@Injectable()
export class CalendarNavService {
  private readonly errorLogger = inject(ErrorLogger);
  private readonly spaceNavService = inject(SpaceNavService);

  /**
   * @param shownSpace the space the calendar shows. Calendar slots carry
   * only their space ID, and a space URL needs its type too (without it the
   * link was `/space/undefined/<id>/happening/<id>`), so the type is taken
   * from the shown space when it is the slot's space.
   */
  public navigateToHappeningPage(
    args: ISlotUIEvent,
    shownSpace?: ISpaceRef,
    originalDate?: string,
  ): void {
    const happening: IHappeningContext = args.slot.happening;
    const page = `happening/${happening.id}`;
    const space =
      !happening.space.type &&
      shownSpace?.type &&
      shownSpace.id === happening.space.id
        ? { ...happening.space, type: shownSpace.type }
        : happening.space;
    this.spaceNavService
      .navigateForwardToSpacePage(space, page, {
        // The page reads the happening from history state before its space
        // loads, so the state carries the same space as the URL.
        state: {
          ...(originalDate && args.slot.slot?.id
            ? {
                calendarOccurrence: {
                  happeningID: happening.id,
                  spaceID: space.id,
                  slotID: args.slot.slot.id,
                  originalDate,
                  currentDate: occurrenceDate(args, originalDate),
                },
              }
            : {}),
          happening:
            space === happening.space ? happening : { ...happening, space },
        },
      })
      .catch(
        this.errorLogger.logErrorHandler(
          'failed to navigate to recurring happening page',
        ),
      );
  }
}

@NgModule({
  providers: [CalendarNavService],
})
export class CalendarNavServicesModule {}
