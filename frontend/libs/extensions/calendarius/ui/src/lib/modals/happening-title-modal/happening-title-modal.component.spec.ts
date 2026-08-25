import { CUSTOM_ELEMENTS_SCHEMA } from '@angular/core';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { ModalController } from '@ionic/angular';
import { ErrorLogger } from '@sneat/core';
import { ClassName } from '@sneat/ui';
import { HappeningService } from '../../services/happening.service';
import { HappeningTitleModalComponent } from './happening-title-modal.component';

describe('HappeningTitleModalComponent', () => {
  let component: HappeningTitleModalComponent;
  let fixture: ComponentFixture<HappeningTitleModalComponent>;

  beforeEach(async () => {
    await TestBed.configureTestingModule({
      imports: [HappeningTitleModalComponent],
      providers: [
        { provide: ClassName, useValue: 'HappeningTitleModalComponent' },
        {
          provide: ErrorLogger,
          useValue: { logError: vi.fn(), logErrorHandler: () => vi.fn() },
        },
        { provide: ModalController, useValue: { dismiss: vi.fn() } },
      ],
      schemas: [CUSTOM_ELEMENTS_SCHEMA],
    })
      .overrideComponent(HappeningTitleModalComponent, {
        set: {
          imports: [],
          schemas: [CUSTOM_ELEMENTS_SCHEMA],
          template: '',
          providers: [
            { provide: ClassName, useValue: 'HappeningTitleModalComponent' },
            { provide: HappeningService, useValue: {} },
          ],
        },
      })
      .compileComponents();
    fixture = TestBed.createComponent(HappeningTitleModalComponent);
    component = fixture.componentInstance;
    fixture.componentRef.setInput('happening', {
      id: 'test-happening',
      space: { id: 'test-space' },
    });
    // Zoneless: drain the async work the component scheduled during
    // construction/first CD, which zone.js used to flush for us.
    await fixture.whenStable();
  });

  it('should create', () => {
    expect(component).toBeTruthy();
  });
});
