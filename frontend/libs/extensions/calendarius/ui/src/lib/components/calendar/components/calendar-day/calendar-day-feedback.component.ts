import {
  afterNextRender, ChangeDetectionStrategy, Component, computed, ElementRef,
  inject, Injector, input, output, signal, viewChild,
} from '@angular/core';
import { IonButton } from '@ionic/angular';

@Component({
  selector: 'sneat-calendar-day-feedback',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [IonButton],
  template: `
    @switch (scheduleState()) {
      @case ('stale') {
        <div class="notice">
          <span role="status">Calendar changes may be missing.</span>
          <ion-button fill="clear" size="small" (click)="retry.emit()">Try again</ion-button>
        </div>
      }
      @case ('unavailable') {
        <p class="notice" role="status">This calendar is unavailable.</p>
      }
    }
    <p #announcement class="notice announcement" tabindex="-1" role="status" (blur)="clear()">
      {{ message() }}
    </p>
  `,
  styles: `
    .notice { margin: .375rem 1rem; color: var(--ion-color-medium); }
    .announcement:not(:focus) {
      position: absolute;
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
  readonly scheduleState = input<'stale' | 'unavailable' | undefined>();
  readonly retry = output<void>();
  private readonly injector = inject(Injector);
  private readonly announcement = viewChild.required<ElementRef<HTMLElement>>('announcement');
  private readonly result = signal<{ spaceID: string; dateID: string; message: string } | undefined>(undefined);
  protected readonly message = computed(() => {
    const result = this.result();
    return result?.spaceID === this.spaceID() && result?.dateID === this.dateID() ? result?.message : undefined;
  });

  announceRemoval(spaceID: string, dateID: string, message: string): void {
    if (spaceID !== this.spaceID() || dateID !== this.dateID() || this.scheduleState() === 'unavailable') {
      return;
    }
    this.result.set({ spaceID, dateID, message });
    afterNextRender(() => {
      const element = this.announcement().nativeElement;
      if (element.isConnected && this.message() === message) {
        element.focus({ preventScroll: true });
      }
    }, { injector: this.injector });
  }

  protected clear(): void {
    this.result.set(undefined);
  }
}
