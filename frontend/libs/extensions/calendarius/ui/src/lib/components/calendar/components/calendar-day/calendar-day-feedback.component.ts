import {
  afterNextRender, ChangeDetectionStrategy, Component, computed, effect, ElementRef,
  inject, Injector, input, output, signal, viewChild,
} from '@angular/core';
import { IonButton } from '@ionic/angular';
import { CalendarScheduleState } from '../../../../services/calendar-types';

@Component({
  selector: 'sneat-calendar-day-feedback',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [IonButton],
  template: `
    @if (scheduleState() === 'unavailable') {
      <p class="notice" role="status">This calendar is unavailable.</p>
    } @else if (scheduleState()) {
      <div class="notice">
        <span role="status">{{ retryMessage() }}</span>
        <ion-button fill="clear" size="small" [attr.aria-disabled]="scheduleState() === 'retrying' ? 'true' : null"
          (click)="retryClicked($event)">Try again</ion-button>
      </div>
    }
    <p #announcement class="notice announcement" [class.empty]="!message()" tabindex="-1" role="status" (blur)="clear()" (click)="announcement.blur()">
      {{ message() }}
    </p>
  `,
  styles: `
    :host { display: block; position: relative; }
    .notice { margin: .375rem 1rem; color: var(--ion-color-medium); }
    /* Out of the flow also when shown: the next press hides it, and a list that
       moved up under the pointer would turn that press into another click. */
    .announcement {
      position: absolute;
      z-index: 1;
      inset-inline: 0;
      margin: 0;
      padding: .375rem 1rem;
      background: var(--ion-item-background, var(--ion-background-color, #fff));
    }
    .announcement:not(:focus), .announcement.empty {
      width: 1px;
      height: 1px;
      padding: 0;
      margin: -1px;
      overflow: hidden;
      clip-path: inset(50%);
      white-space: nowrap;
    }
  `,
})
export class CalendarDayFeedbackComponent {
  readonly spaceID = input<string | undefined>();
  readonly dateID = input<string | undefined>();
  readonly scheduleState = input<CalendarScheduleState | undefined>();
  readonly retry = output<void>();
  private readonly injector = inject(Injector);
  private readonly host = inject<ElementRef<HTMLElement>>(ElementRef);
  private readonly announcement = viewChild<ElementRef<HTMLElement>>('announcement');
  private readonly result = signal<{ spaceID: string; dateID: string; message: string } | undefined>(undefined);
  private readonly retryAttempt = signal<{ spaceID: string; dateID: string; trigger: HTMLElement } | undefined>(undefined);
  protected readonly retryMessage = computed(() => {
    switch (this.scheduleState()) {
      case 'retrying': return 'Refreshing calendar…';
      case 'retry-failed': return 'Calendar still could not refresh. Changes may be missing.';
      default: return 'Calendar changes may be missing.';
    }
  });
  protected readonly message = computed(() => {
    const result = this.result();
    return result?.spaceID === this.spaceID() && result?.dateID === this.dateID() ? result?.message : undefined;
  });

  constructor() {
    effect(() => {
      const state = this.scheduleState();
      const attempt = this.retryAttempt();
      if (!attempt) {
        return;
      }
      if (attempt.spaceID !== this.spaceID() || attempt.dateID !== this.dateID() || state === 'unavailable') {
        this.retryAttempt.set(undefined);
      } else if (!state) {
        const document = attempt.trigger.ownerDocument;
        const active = document.activeElement;
        const focused = active === attempt.trigger || attempt.trigger.contains(active) ||
          (!attempt.trigger.isConnected && active === document.body);
        this.setAnnouncement(attempt.spaceID, attempt.dateID, 'Calendar is up to date.', focused);
        this.retryAttempt.set(undefined);
      }
    });
  }

  protected retryClicked(event: Event): void {
    const state = this.scheduleState();
    const spaceID = this.spaceID();
    const dateID = this.dateID();
    if ((state !== 'stale' && state !== 'retry-failed') || !spaceID || !dateID ||
      !(event.currentTarget instanceof HTMLElement)) {
      return;
    }
    this.retryAttempt.set({ spaceID, dateID, trigger: event.currentTarget });
    this.retry.emit();
  }

  announceRemoval(spaceID: string, dateID: string, message: string): void {
    if (spaceID !== this.spaceID() || dateID !== this.dateID() || this.scheduleState() === 'unavailable') {
      return;
    }
    this.setAnnouncement(spaceID, dateID, message, true);
  }

  private setAnnouncement(spaceID: string, dateID: string, message: string, focus: boolean): void {
    if (!this.host.nativeElement.isConnected) {
      return;
    }
    this.result.set({ spaceID, dateID, message });
    if (!focus) {
      return;
    }
    afterNextRender(() => {
      const element = this.announcement()?.nativeElement;
      if (element?.isConnected && this.message() === message) {
        element.focus({ preventScroll: true });
      }
    }, { injector: this.injector });
  }

  protected clear(): void {
    this.result.set(undefined);
  }
}
