import { CUSTOM_ELEMENTS_SCHEMA } from '@angular/core';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { ModalController } from '@ionic/angular';
import { ErrorLogger } from '@sneat/core';
import {
  IHappeningContext,
  IHappeningPrice,
} from '@sneat/extension-calendarius-contract';
import { throwError } from 'rxjs';
import { HappeningService } from '../../../services/happening.service';
import { HappeningPricesComponent } from './happening-prices.component';

describe('HappeningPricesComponent', () => {
  let component: HappeningPricesComponent;
  let fixture: ComponentFixture<HappeningPricesComponent>;
  let setHappeningPrices: ReturnType<typeof vi.fn>;
  let logError: ReturnType<typeof vi.fn>;
  let logErrorHandler: ReturnType<typeof vi.fn>;

  beforeEach(async () => {
    setHappeningPrices = vi.fn();
    logError = vi.fn();
    logErrorHandler = vi.fn(() => vi.fn());
    await TestBed.configureTestingModule({
      imports: [HappeningPricesComponent],
      providers: [
        {
          provide: ErrorLogger,
          useValue: { logError, logErrorHandler },
        },
        { provide: ModalController, useValue: { create: vi.fn() } },
        { provide: HappeningService, useValue: { setHappeningPrices } },
      ],
      schemas: [CUSTOM_ELEMENTS_SCHEMA],
    })
      .overrideComponent(HappeningPricesComponent, {
        set: { imports: [], schemas: [CUSTOM_ELEMENTS_SCHEMA], template: '' },
      })
      .compileComponents();
    fixture = TestBed.createComponent(HappeningPricesComponent);
    component = fixture.componentInstance;
    // Zoneless: drain the async work the component scheduled during
    // construction/first CD, which zone.js used to flush for us.
    await fixture.whenStable();
  });

  it('should create', () => {
    expect(component).toBeTruthy();
  });

  it('logs a failed price update instead of failing silently', () => {
    const boom = new Error('boom');
    setHappeningPrices.mockReturnValue(throwError(() => boom));
    fixture.componentRef.setInput('happening', {
      id: 'h1',
      space: { id: 's1' },
      brief: { prices: [] },
    } as unknown as IHappeningContext);

    const price = { id: 'p1', expenseQuantity: 0 } as IHappeningPrice;
    const event = new CustomEvent('ionChange', {
      detail: { checked: true },
    });
    (
      component as unknown as {
        priceChecked(p: IHappeningPrice, e: Event): void;
      }
    ).priceChecked(price, event);

    expect(setHappeningPrices).toHaveBeenCalledOnce();
    expect(logErrorHandler).toHaveBeenCalledWith(
      `Failed to update happening price with ID=${price.id}`,
    );
  });
});
