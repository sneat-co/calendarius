import { ChangeDetectionStrategy, Component, input } from '@angular/core';

@Component({
  changeDetection: ChangeDetectionStrategy.OnPush,
  selector: 'sneat-calendar-card-header',
  templateUrl: 'calendar-card-header.component.html',
})
export class CalendarCardHeaderComponent {
  readonly date = input(new Date());
  readonly tab = input<('day' | 'week') | undefined>(undefined);

  // isCurrentWeek(): boolean {
  // 	const monday = this.activeWeek && this.activeWeek.startDate;
  // 	const today = new Date();
  // 	return !monday || monday.getTime() === getWeekdayDate(today, 0)
  // 		.getTime();
  // }
}
