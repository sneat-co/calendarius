import { ComponentFixture, TestBed } from '@angular/core/testing';
import { ModalController } from '@ionic/angular';
import { ErrorLogger } from '@sneat/core';
import { HappeningService } from '../../services/happening.service';
import { HappeningSlotFormComponent } from './happening-slot-form.component';
import { ClassName } from '@sneat/ui';

import { HappeningSlotModalComponent } from './happening-slot-modal.component';

describe('SingleSlotFormComponent', () => {
  let component: HappeningSlotModalComponent;
  let fixture: ComponentFixture<HappeningSlotModalComponent>;

  beforeEach(async () => {
    Object.defineProperty(window, 'history', {
      value: { state: { wd: 'mo' } },
      configurable: true,
    });
    await TestBed.configureTestingModule({
      imports: [HappeningSlotModalComponent],
      providers: [
        { provide: ModalController, useValue: {} },
        {
          provide: ErrorLogger,
          useValue: { logError: vi.fn(), logErrorHandler: () => vi.fn() },
        },
        { provide: ClassName, useValue: 'HappeningSlotModalComponent' },
      ],
    })
      .overrideComponent(HappeningSlotModalComponent, {
        set: { providers: [{ provide: HappeningService, useValue: {} }] },
      })
      .overrideComponent(HappeningSlotFormComponent, {
        set: { providers: [{ provide: HappeningService, useValue: {} }] },
      })
      .compileComponents();
  });

  beforeEach(() => {
    fixture = TestBed.createComponent(HappeningSlotModalComponent);
    component = fixture.componentInstance;
    fixture.componentRef.setInput('space', { id: 'test-space' });
    fixture.componentRef.setInput('happening', {
      id: 'test-happening',
      space: { id: 'test-space' },
    });
    fixture.detectChanges();
  });

  it('should create', () => {
    expect(component).toBeTruthy();
  });
});
