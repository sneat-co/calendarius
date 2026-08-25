import {
  ChangeDetectionStrategy,
  Component,
  EventEmitter,
  OnChanges,
  OnDestroy,
  Output,
  SimpleChanges,
  OnInit,
  inject,
  input,
  model,
} from '@angular/core';
import {
  IonButton,
  IonButtons,
  IonContent,
  IonHeader,
  IonIcon,
  IonTitle,
  IonToolbar,
  ModalController,
} from '@ionic/angular';
import { emptyHappeningSlot, IHappeningAdjustment, ITiming, IHappeningContext, IHappeningSlotWithID } from '@sneat/extension-calendarius-contract';
import { ErrorLogger, IErrorLogger } from '@sneat/core';
import { ISpaceContext } from '@sneat/space-models';
// import { HappeningService } from '../../services/happening.service';
import { Subject } from 'rxjs';
import {
  HappeningSlotFormComponent,
} from './happening-slot-form.component';

@Component({
  selector: 'sneat-slot-modal',
  templateUrl: './happening-slot-modal.component.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
  // providers: [HappeningService],
  imports: [
    HappeningSlotFormComponent,
    IonHeader,
    IonToolbar,
    IonTitle,
    IonButtons,
    IonButton,
    IonIcon,
    IonContent,
  ],
})
export class HappeningSlotModalComponent
  implements OnChanges, OnDestroy, OnInit
{
  private readonly errorLogger = inject<IErrorLogger>(ErrorLogger);
  private readonly modalController = inject(ModalController);

  private readonly destroyed = new Subject<void>();

  // TODO: Skipped for migration because:
  //  Your application code writes to the input. This prevents migration.
  readonly space = input.required<ISpaceContext | undefined>();
  // TODO: Skipped for migration because:
  //  Your application code writes to the input. This prevents migration.
  readonly happening = model.required<IHappeningContext>();
  // TODO: Skipped for migration because:
  //  Your application code writes to the input. This prevents migration.
  readonly slot = model<IHappeningSlotWithID>(emptyHappeningSlot);
  readonly adjustment = input<IHappeningAdjustment | undefined>(undefined);

  // TODO: Skipped for migration because:
  //  This input is used in a control flow expression (e.g. `@if` or `*ngIf`)
  //  and migrating would break narrowing currently.
  readonly dateID = input<string | undefined>(undefined); // For re-scheduling recurring event for a specific day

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
    this.slot.set({ ...this.slot(), ...timing });
    this.emitHappeningSlotChange();
  }

  protected onHappeningChanged(happening: IHappeningContext): void {
    this.happening.set(happening);
    this.emitHappeningSlotChange();
  }

  private emitHappeningSlotChange(): void {
    this.happeningSlotChange.emit(this.slot());
  }

  async close(event: Event): Promise<void> {
    event.stopPropagation();
    await this.modalController.dismiss();
  }

  // async save(event: Event): Promise<void> {
  // 	console.log('save()', event);
  // 	event.stopPropagation();
  // 	if (!this.space) {
  // 		this.errorLogger.logError('space context is not set');
  // 		return;
  // 	}
  // 	if (!this.happening) {
  // 		this.errorLogger.logError('happening context is not set');
  // 		return;
  // 	}
  // 	switch (this.happening.brief?.type) {
  // 		case 'single':
  // 	}
  // 	alert('breakpoint');
  // 	if (this.happening?.brief?.type === 'single' || !this.dateID) {
  // 		this.happeningService
  // 			.updateSlot(this.space.id, this.happening.id, this.slot)
  // 			.pipe(takeUntil(this.destroyed))
  // 			.subscribe({
  // 				next: () =>
  // 					this.modalController
  // 						.dismiss()
  // 						.catch(this.errorLogger.logErrorHandler('failed to close modal')),
  // 				error: this.errorLogger.logErrorHandler(
  // 					'Failed to update happening slot',
  // 				),
  // 			});
  // 	} else if (this.happening?.brief?.type === 'recurring' && this.dateID) {
  // 		this.happeningService
  // 			.adjustSlot(this.space.id, this.happening.id, this.slot, this.dateID)
  // 			.pipe(takeUntil(this.destroyed))
  // 			.subscribe({
  // 				next: () =>
  // 					this.modalController
  // 						.dismiss()
  // 						.catch(this.errorLogger.logErrorHandler('failed to close modal')),
  // 				error: this.errorLogger.logErrorHandler(
  // 					'Failed to adjust happening slot',
  // 				),
  // 			});
  // 	}
  // }

  ngOnInit(): void {
    // console.log('HappeningSlotModalComponent.ngOnInit()', this.slot);
    this.processHappening();
  }

  ngOnChanges(changes: SimpleChanges): void {
    if (changes['happening']) {
      this.processHappening();
    }
  }

  private processHappening(): void {
    // if (this.happening?.brief?.type === 'single') {
    // 	if (this.happening?.brief?.slots?.length === 1) {
    // 		this.singleSlot = this.happening.brief.slots[0];
    // 	}
    // }
  }

  ngOnDestroy(): void {
    this.destroyed.next();
    this.destroyed.complete();
  }
}
