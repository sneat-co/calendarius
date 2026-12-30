import { DatePipe } from '@angular/common';
import {
  ChangeDetectionStrategy,
  Component,
  EventEmitter,
  ElementRef,
  Injector,
  afterNextRender,
  viewChild,
  DestroyRef,
  Output,
  OnInit,
  inject,
  Input,
  signal,
} from '@angular/core';
import {
  IonButton,
  IonButtons,
  IonContent,
  IonHeader,
  IonTitle,
  IonToolbar,
  ModalController,
} from '@ionic/angular';
import { emptyHappeningSlot, ITiming, IHappeningContext, IHappeningSlotWithID } from '@sneat/extension-calendarius-contract';
import { ErrorLogger, IErrorLogger } from '@sneat/core';
import { ISpaceContext } from '@sneat/space-models';
import { takeUntilDestroyed } from '@angular/core/rxjs-interop';
import { HappeningService } from '../../services/happening.service';
import { civilDate } from '../calendar-core';
import {
  HappeningSlotFormComponent,
} from './happening-slot-form.component';

@Component({
  selector: 'sneat-slot-modal',
  templateUrl: './happening-slot-modal.component.html',
  host: { '(ionViewDidEnter)': 'focusLoadedSlot()' },
  changeDetection: ChangeDetectionStrategy.OnPush,
  styles: `
    .scope {
      margin: .75rem 1rem .25rem;
      color: var(--ion-color-medium);
    }
    ion-buttons ion-button { min-height: 44px; }
  `,
  providers: [HappeningService],
  imports: [
    DatePipe,
    HappeningSlotFormComponent,
    IonHeader,
    IonToolbar,
    IonTitle,
    IonButtons,
    IonButton,
    IonContent,
  ],
})
export class HappeningSlotModalComponent
  implements OnInit
{
  private readonly errorLogger = inject<IErrorLogger>(ErrorLogger);
  private readonly modalController = inject(ModalController);

  private readonly happeningService = inject(HappeningService);
  private readonly destroyRef = inject(DestroyRef);
  private readonly injector = inject(Injector);
  private readonly slotForm = viewChild(HappeningSlotFormComponent);
  private readonly loadNotice = viewChild<ElementRef<HTMLElement>>('loadNotice');
  protected readonly revision = signal('');
  protected readonly loadedSlot = signal<IHappeningSlotWithID | undefined>(undefined);
  protected readonly loadError = signal('');
  protected readonly loading = signal(false);

  @Input() space?: ISpaceContext;
  @Input({ required: true }) happening!: IHappeningContext;
  @Input() slot = emptyHappeningSlot;
  @Input() dateID?: string;

  protected readonly civilDate = civilDate;

  @Output() readonly happeningSlotChange =
    new EventEmitter<IHappeningSlotWithID>();

  onTimingChanged(timing: ITiming): void {
    if (timing == emptyHappeningSlot) {
      return;
    }
    if (!timing.end) {
      this.errorLogger.logError('timing has no end');
      return;
    }
    // if (!timing.durationMinutes) {
    // 	this.errorLogger.logError('timing has no durationMinutes');
    // 	return;
    // }
    this.slot = { ...this.slot, ...timing };
    this.emitHappeningSlotChange();
  }

  protected onHappeningChanged(happening: IHappeningContext): void {
    this.happening = happening;
    this.emitHappeningSlotChange();
  }

  private emitHappeningSlotChange(): void {
    this.happeningSlotChange.emit(this.loadedSlot() ?? this.slot);
  }

  async close(event: Event): Promise<void> {
    event.stopPropagation();
    await this.modalController.dismiss();
  }

  ngOnInit(): void {
    this.reloadSlot();
  }

  protected reloadSlot(): void {
    if (!this.slot.id || this.loading()) {
      return;
    }
    const spaceID = this.happening.space?.id;
    if (!spaceID || this.space?.id !== spaceID || this.space.type !== this.happening.space?.type) {
      this.loadError.set('The selected slot is unavailable in this Space.');
      this.focusLoadedSlot();
      return;
    }
    this.revision.set('');
    this.loadError.set('');
    this.loading.set(true);
    this.happeningService.getSlotTiming({
      spaceID, happeningID: this.happening.id, slotID: this.slot.id, ...(this.dateID ? { date: this.dateID } : {}),
    }).pipe(takeUntilDestroyed(this.destroyRef)).subscribe({
      next: (view) => {
        this.loading.set(false);
        if (view.reason) {
          this.loadError.set(view.reason);
          this.focusLoadedSlot();
          return;
        }
        const { startDate, startTime, endDate, endTime } = view.schedule;
        this.loadedSlot.set({
          id: this.slot.id,
          repeats: this.slot.repeats,
          start: { date: startDate, time: startTime },
          end: { date: endDate, time: endTime },
          weekdays: view.weekdays ?? this.slot.weekdays,
        });
        this.revision.set(view.revision);
        this.focusLoadedSlot();
      },
      error: () => {
        this.loading.set(false);
        this.loadError.set('Could not load this schedule. Close the editor and try again.');
        this.focusLoadedSlot();
      },
    });
  }
  protected focusLoadedSlot(): void {
    afterNextRender(() => {
      const notice = this.loadNotice();
      if (notice) {
        notice.nativeElement.focus();
      } else {
        this.slotForm()?.focusPrimaryControl();
      }
    }, { injector: this.injector });
  }

}
