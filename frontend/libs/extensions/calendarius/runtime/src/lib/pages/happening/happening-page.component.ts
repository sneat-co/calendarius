import {
  ChangeDetectionStrategy,
  Component,
  effect,
  inject,
  Injectable,
  signal,
  untracked,
  viewChild,
} from '@angular/core';
import {
  IonBackButton,
  IonButtons,
  IonContent,
  IonHeader,
  IonMenuButton,
  IonTitle,
  IonToolbar,
} from '@ionic/angular';
import { SpaceServiceModule } from '@sneat/space-services';
import { ClassName } from '@sneat/ui';
import { SneatApiService } from '@sneat/api';
import { Observable, take, timeout } from 'rxjs';
import { CalendarLinkComponent } from '../calendar/calendar-link.component';
import { CalendarFileComponent } from './calendar-file.component';
import { HappeningBasePage } from './happening-base-page';
import {
  HappeningComponentBaseParams,
  HappeningComponentBaseParamsModule,
  HappeningFormComponent,
  HappeningServiceModule,
} from '@sneat/extension-calendarius-ui';

// This flag is common to the host. Never cache an account, Space,
// personal connection state or an event on this service.
@Injectable({ providedIn: 'root' })
export class CalendarAvailability {
  private readonly api = inject(SneatApiService);
  private requested = false;
  readonly google = signal(false);

  check(spaceID: string) {
    if (this.requested) return;
    this.requested = true;
    const call: Observable<{ googleAvailable?: boolean }> = this.api.post(
      'calendar/connections',
      { spaceID, action: 'availability' },
    );
    call.pipe(take(1), timeout(8000)).subscribe({
      next: (value) => this.google.set(value?.googleAvailable === true),
      error: () => {
        this.requested = false;
      },
    });
  }
}

@Component({
  imports: [
    CalendarFileComponent,
    CalendarLinkComponent,
    HappeningServiceModule,
    HappeningFormComponent,
    HappeningComponentBaseParamsModule,
    SpaceServiceModule,
    IonHeader,
    IonButtons,
    IonToolbar,
    IonMenuButton,
    IonBackButton,
    IonTitle,
    IonContent,
  ],
  providers: [{ provide: ClassName, useValue: 'HappeningPageComponent' }],
  changeDetection: ChangeDetectionStrategy.OnPush,
  selector: 'sneat-happening-page',
  templateUrl: './happening-page.component.html',
})
export class HappeningPageComponent extends HappeningBasePage {
  protected readonly availability = inject(CalendarAvailability);
  private readonly calendarLink = viewChild(CalendarLinkComponent);

  public ionViewDidEnter(): void {
    this.checkAvailability();
  }

  private checkAvailability() {
    const spaceID = this.$space()?.id;
    if (spaceID && this.$happeningID())
      untracked(() => this.availability.check(spaceID));
  }

  public ionViewWillLeave(): void {
    this.calendarLink()?.clearPrivate();
  }

  public constructor() {
    super(inject(HappeningComponentBaseParams));
    effect(() => this.checkAvailability());
  }
}
