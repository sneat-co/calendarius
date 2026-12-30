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
  it.each(['single', 'series'] as const)(
    'passes the occurrence date only for the single edit scope (%s)',
    async (editMode) => {
      const service = TestBed.inject(HappeningSlotModalService);
      const create = vi.mocked(TestBed.inject(ModalController).create);
      const present = vi.fn().mockResolvedValue(undefined);
      create.mockResolvedValue({ present } as unknown as HTMLIonModalElement);
      const space = { id: 'family', type: 'family' as const };
      const happening = { id: 'event', space };
      const slot = { id: 'weekly' };
      const adjustment = { canceled: true };
      await service.editSingleHappeningSlot(
        new Event('click'),
        happening,
        { dateID: '2027-01-03', editMode, adjustment },
        slot,
      );
      expect(create.mock.calls[0][0].componentProps).toEqual({
        space,
        happening,
        slot,
        ...(editMode === 'single' ? { dateID: '2027-01-03', adjustment } : {}),
      });
      expect(present).toHaveBeenCalledOnce();
    },
  );
});
