import { inject, Injectable, NgModule } from '@angular/core';
import { ErrorLogger, ISpaceRef } from '@sneat/core';
import { ISlotUIEvent } from '@sneat/extension-calendarius-contract';
import { IHappeningContext } from '@sneat/extension-calendarius-contract';
import { SpaceNavService } from '@sneat/space-services';
import { CalendarDaySlot } from './calendar-types';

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
    args: ISlotUIEvent & { slot: CalendarDaySlot },
    shownSpace?: ISpaceRef,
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
      .navigateForwardToSpacePage(space, page, args.slot.singleSummary ? {} : {
        // The page reads the happening from history state before its space
        // loads, so the state carries the same space as the URL.
        state: {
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
