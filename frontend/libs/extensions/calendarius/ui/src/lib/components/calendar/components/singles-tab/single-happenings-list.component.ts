import {
  ChangeDetectionStrategy,
  Component,
  input,
  OnChanges,
  signal,
  inject,
  model,
} from '@angular/core';
import {
  IonButton,
  IonCard,
  IonCardContent,
  IonLabel,
  IonSpinner,
  IonText,
} from '@ionic/angular';
import { IContactusSpaceDboAndID } from '@sneat/extension-contactus-contract';
import { IHappeningContext } from '@sneat/extension-calendarius-contract';
import { WithSpaceInput } from '@sneat/space-services';
import { ClassName } from '@sneat/ui';
import { takeUntil } from 'rxjs';
import { CalendarFilterService } from '../../../calendar-filter.service';
import { HappeningCardComponent } from '../../../happening-card/happening-card.component';
import {
  ICalendarFilter,
  isMatchingScheduleFilter,
} from '../calendar-filter/calendar-filter';

@Component({
  imports: [
    HappeningCardComponent,
    IonCard,
    IonCardContent,
    IonSpinner,
    IonText,
    IonButton,
    IonLabel,
  ],
  providers: [
    { provide: ClassName, useValue: 'SingleHappeningsListComponent' },
  ],
  changeDetection: ChangeDetectionStrategy.OnPush,
  selector: 'sneat-single-happenings-list',
  templateUrl: 'single-happenings-list.component.html',
})
export class SingleHappeningsListComponent
  extends WithSpaceInput
  implements OnChanges
{
  readonly filterService = inject(CalendarFilterService);

  // TODO: Skipped for migration because:
  //  Your application code writes to the input. This prevents migration.
  public readonly happenings = model<IHappeningContext[] | undefined>(undefined);

  public readonly $contactusSpace = input.required<
    IContactusSpaceDboAndID | undefined
  >();

  private readonly filter = signal<ICalendarFilter | undefined>(undefined);

  protected readonly happeningsMatchingFilter = signal<
    IHappeningContext[] | undefined
  >(undefined);

  constructor() {
    super();
    const filterService = this.filterService;

    filterService.filter
      .pipe(takeUntil(this.destroyed$))
      .subscribe((filter) => {
        this.filter.set(filter);
        this.applyFilter();
      });
  }

  protected readonly happeningID = (_: number, h: IHappeningContext) => h.id;

  protected get numberOfHidden(): number {
    return (
      (this.happenings()?.length || 0) -
      (this.happeningsMatchingFilter()?.length || 0)
    );
  }

  protected onHappeningRemoved(id: string): void {
    this.happenings.set(this.happenings()?.filter((h) => h.id !== id));
    this.applyFilter();
  }

  private applyFilter(): void {
    // console.log('applyFilter()', this.filter, this.happenings);
    const f = this.filter();
    this.happeningsMatchingFilter.set(
      this.happenings()?.filter((h) => isMatchingScheduleFilter(h, f)),
    );
  }

  protected clearFilter(event: Event): void {
    this.filterService.resetScheduleFilter(event);
  }

  public ngOnChanges(/*changes: SimpleChanges*/): void {
    this.applyFilter();
  }
}
