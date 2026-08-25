import { CUSTOM_ELEMENTS_SCHEMA } from '@angular/core';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { HappeningSlotModalService } from '../happening-slot-form/happening-slot-modal.service';
import { HappeningSlotComponent } from './happening-slot.component';

describe('HappeningSlotComponent', () => {
  let component: HappeningSlotComponent;
  let fixture: ComponentFixture<HappeningSlotComponent>;

  beforeEach(async () => {
    await TestBed.configureTestingModule({
      imports: [HappeningSlotComponent],
      providers: [{ provide: HappeningSlotModalService, useValue: {} }],
      schemas: [CUSTOM_ELEMENTS_SCHEMA],
    })
      .overrideComponent(HappeningSlotComponent, {
        set: { imports: [], schemas: [CUSTOM_ELEMENTS_SCHEMA], template: '' },
      })
      .compileComponents();
    fixture = TestBed.createComponent(HappeningSlotComponent);
    component = fixture.componentInstance;
    // Zoneless: drain the async work the component scheduled during
    // construction/first CD, which zone.js used to flush for us.
    await fixture.whenStable();
  });

  it('should create', () => {
    expect(component).toBeTruthy();
  });
});
