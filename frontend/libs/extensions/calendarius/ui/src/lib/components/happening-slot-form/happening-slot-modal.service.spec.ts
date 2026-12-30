import { TestBed } from '@angular/core/testing';
import { ModalController } from '@ionic/angular';
import { HappeningSlotModalService } from './happening-slot-modal.service';

describe('HappeningSlotModalService', () => {
  beforeEach(() => {
    TestBed.configureTestingModule({
      providers: [
        HappeningSlotModalService,
        { provide: ModalController, useValue: { create: vi.fn() } },
      ],
    });
  });

  it('should be created', () => {
    expect(TestBed.inject(HappeningSlotModalService)).toBeTruthy();
  });

  it.each(['cancel', 'occurrence-moved', undefined])('reports dismissal only after the editor closes (%s)', async (role) => {
    const service = TestBed.inject(HappeningSlotModalService);
    const create = vi.mocked(TestBed.inject(ModalController).create);
    const { promise, resolve } = Promise.withResolvers<{ role?: string }>();
    const present = vi.fn().mockResolvedValue(undefined);
    create.mockResolvedValue({ present, onDidDismiss: () => promise } as unknown as HTMLIonModalElement);
    const closed = vi.fn();

    await service.editSingleHappeningSlot(new Event('click'), { id: 'event', space: { id: 'family' } }, undefined, undefined, closed);
    expect(present).toHaveBeenCalledOnce();
    expect(closed).not.toHaveBeenCalled();
    resolve({ role });
    await promise;
    expect(closed).toHaveBeenCalledWith(role);
  });
  it.each(['single', 'series'] as const)(
    'passes the occurrence date only for the single edit scope (%s)',
    async (editMode) => {
      const service = TestBed.inject(HappeningSlotModalService);
      const create = vi.mocked(TestBed.inject(ModalController).create);
      const present = vi.fn().mockResolvedValue(undefined);
      create.mockResolvedValue({ present } as unknown as HTMLIonModalElement);
      const space = { id: 'family', type: 'family' as const };
      const happening = { id: 'event', space };
      const slot = {
        id: 'weekly', repeats: 'weekly' as const,
        start: { date: '2026-12-01', time: '12:00' },
        end: { date: '2027-08-01', time: '13:00' },
      };
      const adjustment = {
        adjustment: {
          repeats: 'weekly' as const,
          start: { time: '17:00' },
          end: { time: '18:30' },
        },
      };
      await service.editSingleHappeningSlot(
        new Event('click'),
        happening,
        { dateID: '2027-01-03', editMode, adjustment },
        slot,
      );
      expect(create.mock.calls[0][0].componentProps).toEqual({
        space,
        happening,
        ...(editMode === 'single' ? {
          dateID: '2027-01-03',
          slot: {
            ...slot,
            start: { date: '2027-01-03', time: '17:00' },
            end: { time: '18:30' },
          },
        } : { slot }),
      });
      expect(present).toHaveBeenCalledOnce();
    },
  );
});
