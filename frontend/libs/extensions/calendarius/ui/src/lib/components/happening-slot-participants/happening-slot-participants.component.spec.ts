import { CUSTOM_ELEMENTS_SCHEMA } from '@angular/core';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { CONTACTUS_SPACE_SERVICE } from '@sneat/extension-contactus-contract';
import { ErrorLogger } from '@sneat/core';
import { ClassName } from '@sneat/ui';
import { throwError } from 'rxjs';
import { HappeningSlotParticipantsComponent } from './happening-slot-participants.component';

describe('HappeningSlotParticipantsComponent', () => {
  let component: HappeningSlotParticipantsComponent;
  let fixture: ComponentFixture<HappeningSlotParticipantsComponent>;

  const createComponent = async (
    watchContactBriefs: () => unknown,
    logErrorHandler: () => (e: unknown) => void = () => vi.fn(),
  ) => {
    TestBed.resetTestingModule();
    await TestBed.configureTestingModule({
      imports: [HappeningSlotParticipantsComponent],
      providers: [
        { provide: ClassName, useValue: 'HappeningSlotParticipantsComponent' },
        {
          provide: ErrorLogger,
          useValue: { logError: vi.fn(), logErrorHandler },
        },
        {
          provide: CONTACTUS_SPACE_SERVICE,
          useValue: { watchContactBriefs },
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
  };

  beforeEach(async () => {
    await createComponent(() => ({
      pipe: () => ({ subscribe: vi.fn() }),
    }));
  });

  it('should create', () => {
    expect(component).toBeTruthy();
  });

  it('should log an error when watchContactBriefs fails', async () => {
    const logErrorHandler = vi.fn();
    await createComponent(
      () => throwError(() => new Error('boom')),
      () => logErrorHandler,
    );
    expect(logErrorHandler).toHaveBeenCalled();
  });
});
