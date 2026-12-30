import { Injectable, NgModule, inject } from '@angular/core';
import { ModalController } from '@ionic/angular';
import { IHappeningContext, ISlotAdjustment, IHappeningSlotWithID, ITiming } from '@sneat/extension-calendarius-contract';
import { HappeningSlotModalComponent } from './happening-slot-modal.component';

export interface EditRecurringSlotParams {
  dateID: string;
  editMode: 'series' | 'single';
  adjustment?: ISlotAdjustment;
  occurrenceMoved?: () => void;
}

function clockMinutes(time?: string): number | undefined {
  return time && /^(?:[01]\d|2[0-3]):[0-5]\d$/.test(time)
    ? Number(time.slice(0, 2)) * 60 + Number(time.slice(3))
    : undefined;
}

export function effectiveOccurrenceTiming(timing: ITiming, adjustment?: ISlotAdjustment): ITiming {
  const change = adjustment?.adjustment;
  if (!change) {
    return timing;
  }
  const start = { ...timing.start, ...change.start };
  const end = { ...timing.end, ...change.end };
  if (!change.end?.time && (change.durationMinutes || change.start?.time)) {
    const originalStart = clockMinutes(timing.start?.time);
    const originalEnd = clockMinutes(timing.end?.time);
    const originalLength = originalStart !== undefined && originalEnd !== undefined
      ? (originalEnd - originalStart + 1440) % 1440 : undefined;
    const duration = change.durationMinutes || timing.durationMinutes || originalLength;
    const minutes = clockMinutes(start.time);
    if (duration && minutes !== undefined) {
      // A start-only override moves the original duration with the start.
      const clock = (minutes + duration) % 1440;
      const hour = String(Math.floor(clock / 60)).padStart(2, '0');
      end.time = `${hour}:${String(clock % 60).padStart(2, '0')}`;
    }
  }
  return { ...timing, ...change, start, end };
}

@Injectable()
export class HappeningSlotModalService {
  private readonly modalController = inject(ModalController);

  async editSingleHappeningSlot(
    event: Event,
    happening: IHappeningContext,
    recurring?: EditRecurringSlotParams,
    slot?: IHappeningSlotWithID,
  ): Promise<void> {
    // console.log('editSingleHappeningSlot()', happening, recurring, slot);
    event.stopPropagation();
    event.preventDefault();
    const space = happening.space;
    if (!space) {
      return Promise.reject('no space context');
    }
    const dateID = recurring?.editMode === 'single' ? recurring.dateID : undefined;
    const adjusted = recurring?.adjustment?.adjustment;
    const effective = dateID && slot ? effectiveOccurrenceTiming(slot, recurring?.adjustment) : undefined;
    const selectedSlot = slot && effective ? {
      ...slot,
      ...effective,
      id: slot.id,
      repeats: slot.repeats,
      weekdays: slot.weekdays,
      start: { ...effective.start, date: adjusted?.start?.date || dateID },
      end: { ...effective.end, date: adjusted?.end?.date },
    } : slot;
    const modal = await this.modalController.create({
      component: HappeningSlotModalComponent,
      componentProps: {
        space,
        happening,
        ...(selectedSlot ? { slot: selectedSlot } : {}),
        ...(dateID ? { dateID } : {}),
      },
    });
    await modal.present();
    if (dateID && recurring?.occurrenceMoved) {
      const occurrenceMoved = recurring.occurrenceMoved;
      void modal.onDidDismiss().then(({ role }) => {
        if (role === 'occurrence-moved') {
          occurrenceMoved();
        }
      });
    }
  }
}

@NgModule({
  providers: [HappeningSlotModalService],
})
export class HappeningSlotModalServiceModule {}
