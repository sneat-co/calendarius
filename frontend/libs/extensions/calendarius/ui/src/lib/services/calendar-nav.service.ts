import { inject, Injectable, NgModule } from '@angular/core';
import { ErrorLogger, ISpaceRef } from '@sneat/core';
import { ISlotUIEvent } from '@sneat/extension-calendarius-contract';
import { IHappeningContext } from '@sneat/extension-calendarius-contract';
import { SpaceNavService } from '@sneat/space-services';

// Only display an override date when the server stored a move. Older
// editors copied the weekly start and "Last on" into ordinary edits.
function occurrenceDate({ slot }: ISlotUIEvent, original: string): string {
  const change = slot.adjustment?.adjustment;
  const start = change?.start;
  if (
    !start?.date ||
    start.date === original ||
    !start.time ||
    !change?.end?.time ||
    !('timeZone' in change) ||
    !change.timeZone
  )
    return original;
  if (change.end.date) {
    // The normalized snapshot includes elapsed minutes. A legacy series
    // boundary alone never supplies a destination.
    return 'durationInMinutes' in change &&
      typeof change.durationInMinutes === 'number' &&
      change.durationInMinutes > 0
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
