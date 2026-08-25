import { CUSTOM_ELEMENTS_SCHEMA } from '@angular/core';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { ModalController } from '@ionic/angular';
import { ErrorLogger } from '@sneat/core';
import { ClassName } from '@sneat/ui';
import { HappeningService } from '../../../services/happening.service';
import { HappeningPriceModalComponent } from './happening-price-modal.component';

describe('HappeningPriceModalComponent', () => {
  let component: HappeningPriceModalComponent;
  let fixture: ComponentFixture<HappeningPriceModalComponent>;

  beforeEach(async () => {
    await TestBed.configureTestingModule({
      imports: [HappeningPriceModalComponent],
      providers: [
        { provide: ClassName, useValue: 'HappeningPriceFormComponent' },
        {
          provide: ErrorLogger,
          useValue: { logError: vi.fn(), logErrorHandler: () => vi.fn() },
        },
        { provide: ModalController, useValue: { dismiss: vi.fn() } },
      ],
      schemas: [CUSTOM_ELEMENTS_SCHEMA],
    })
      .overrideComponent(HappeningPriceModalComponent, {
        set: {
          imports: [],
          schemas: [CUSTOM_ELEMENTS_SCHEMA],
          template: '',
          providers: [
            { provide: ClassName, useValue: 'HappeningPriceFormComponent' },
            { provide: HappeningService, useValue: {} },
          ],
        },
      })
      .compileComponents();
    fixture = TestBed.createComponent(HappeningPriceModalComponent);
    component = fixture.componentInstance;
    // Zoneless: drain the async work the component scheduled during
    // construction/first CD, which zone.js used to flush for us.
    await fixture.whenStable();
  });

  it('should create', () => {
    expect(component).toBeTruthy();
  });
});
