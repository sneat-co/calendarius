import { CUSTOM_ELEMENTS_SCHEMA } from '@angular/core';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { CONTACTUS_SPACE_SERVICE } from '@sneat/extension-contactus-contract';
import { ErrorLogger } from '@sneat/core';
import { ClassName } from '@sneat/ui';
import { HappeningSlotParticipantsComponent } from './happening-slot-participants.component';

describe('HappeningSlotParticipantsComponent', () => {
  let component: HappeningSlotParticipantsComponent;
  let fixture: ComponentFixture<HappeningSlotParticipantsComponent>;

  beforeEach(async () => {
    await TestBed.configureTestingModule({
      imports: [HappeningSlotParticipantsComponent],
      providers: [
        { provide: ClassName, useValue: 'HappeningSlotParticipantsComponent' },
        {
          provide: ErrorLogger,
          useValue: { logError: vi.fn(), logErrorHandler: () => vi.fn() },
        },
        {
          provide: CONTACTUS_SPACE_SERVICE,
          useValue: {
            watchContactBriefs: vi.fn(() => ({
              pipe: () => ({ subscribe: vi.fn() }),
            })),
          },
        },
      ],
      schemas: [CUSTOM_ELEMENTS_SCHEMA],
    })
      .overrideComponent(HappeningSlotParticipantsComponent, {
        set: { imports: [], schemas: [CUSTOM_ELEMENTS_SCHEMA], template: '' },
      })
      .compileComponents();
    fixture = TestBed.createComponent(HappeningSlotParticipantsComponent);
    component = fixture.componentInstance;
    fixture.componentRef.setInput('$happeningSlot', {
      slot: { id: 'test-slot', repeats: 'once' },
      title: 'Test',
      repeats: 'once',
      happening: { id: 'test', space: { id: 'test-space' }, brief: {} },
    });
    // Zoneless: drain the async work the component scheduled during
    // construction/first CD, which zone.js used to flush for us.
    await fixture.whenStable();
  });

  it('should create', () => {
    expect(component).toBeTruthy();
  });
});
