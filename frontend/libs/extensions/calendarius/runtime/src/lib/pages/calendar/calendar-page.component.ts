import {
  ChangeDetectionStrategy,
  Component,
  signal,
  viewChild,
  inject,
} from '@angular/core';
import { CalendarConnectionsComponent } from './calendar-connections.component';
import { SpaceNavService } from '@sneat/space-services';
import { ParamMap } from '@angular/router';
import {
  IonBackButton,
  IonButton,
  IonButtons,
  IonContent,
  IonHeader,
  IonIcon,
  IonLabel,
  IonMenuButton,
  IonTitle,
  IonToolbar,
} from '@ionic/angular';
import { virtualSliderAnimations } from '@sneat/components';
import { ScheduleNavService, ScheduleNavServiceModule } from '../../services';
import { HappeningType, NewHappeningParams } from '@sneat/extension-calendarius-contract';
import {
  SpaceBaseComponent,
  SpaceComponentBaseParams,
  SpacePageTitleComponent,
} from '@sneat/space-components';
import { IMemberContext } from '@sneat/extension-contactus-contract';
import {
  CalendarComponent,
  CalendarTab,
} from '@sneat/extension-calendarius-ui';
import { SpaceServiceModule } from '@sneat/space-services';
import { ClassName } from '@sneat/ui';

@Component({
  imports: [
    SpacePageTitleComponent,
    ScheduleNavServiceModule,
    IonHeader,
    IonToolbar,
    IonButtons,
    IonBackButton,
    IonTitle,
    IonIcon,
    IonLabel,
    IonButton,
    IonContent,
    IonMenuButton,
    SpaceServiceModule,
    CalendarComponent,
    CalendarConnectionsComponent,
  ],
  providers: [
    { provide: ClassName, useValue: 'CalendarPageComponent' },
    SpaceComponentBaseParams,
  ],
  animations: virtualSliderAnimations,
  changeDetection: ChangeDetectionStrategy.OnPush,
  selector: 'sneat-schedule-page',
  templateUrl: './calendar-page.component.html',
  styleUrls: ['./calendar-page.component.scss'],
})
export class CalendarPageComponent extends SpaceBaseComponent {
  private readonly scheduleNavService = inject(ScheduleNavService);

  protected readonly $tab = signal<CalendarTab>('day');
  protected readonly $date = signal('');
  protected readonly $member = signal<IMemberContext | undefined>(undefined);

  private readonly calendarNav = inject(SpaceNavService);
  protected openImported(id: string): void {
    if (this.space) {
      void this.calendarNav.navigateForwardToSpacePage(this.space, 'happening/' + id, { replaceUrl: true }).catch(() => this.connections()?.showSaved());
    }
  }

  private readonly connections = viewChild(CalendarConnectionsComponent);

  public ionViewWillLeave(): void {
    this.connections()?.clear();
  }

  public constructor() {
    super();

    // filterService.filter.subscribe({
    // 	next: (filter) => {
    // 		this.filter = filter;
    // 	},
    // });

    this.route?.queryParamMap.subscribe({
      next: this.onQueryParamsChanged,
    });
  }

  // private filter: ICalendarFilter = emptyCalendarFilter;

  private readonly onQueryParamsChanged = (queryParams: ParamMap) => {
    const tab = queryParams.get('tab') as CalendarTab;
    if (tab) {
      switch (tab) {
        case 'day':
        case 'week':
        case 'recurrings':
        case 'singles':
          this.$tab.set(tab);
          break;
        default:
          // history.replaceState(history.state, document.title, `${location.href}?tab=${this.tab}`);
          break;
      }
    }
    const date = queryParams.get('date');
    if (date && date.match(/^\d{4}-\d{2}-\d{2}$/)) {
      this.$date.set(date);
      // this.activeDay.date = isoStringsToDate(date);
    }
    const memberID = queryParams.get('member');
    if (memberID) {
      // this.filterService.next({ ...this.filter, contactIDs: [memberID] });
    }
  };

  protected onTabChanged(tab: CalendarTab): void {
    this.$tab.set(tab);
    const url = new URL(location.href);
    url.searchParams.set('tab', tab);
    history.replaceState(history.state, document.title, url.href);
  }

  protected onDateChanged(date: string): void {
    this.$date.set(date);
  }

  protected goNew(type: HappeningType): void {
    if (!this.space) {
      return;
    }
    const params: NewHappeningParams = { type: type };
    this.scheduleNavService.goNewHappening(this.space, params);
  }
}
