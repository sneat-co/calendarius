import { CUSTOM_ELEMENTS_SCHEMA } from '@angular/core';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { ModalController } from '@ionic/angular';
import { ErrorLogger } from '@sneat/core';
import { StartEndDatetimeFormComponent } from './start-end-datetime-form.component';

describe('StartEndDatetimeFormComponent', () => {
  let component: StartEndDatetimeFormComponent;
  let fixture: ComponentFixture<StartEndDatetimeFormComponent>;

  beforeEach(async () => {
    await TestBed.configureTestingModule({
      imports: [StartEndDatetimeFormComponent],
      providers: [
        {
          provide: ErrorLogger,
          useValue: { logError: vi.fn(), logErrorHandler: () => vi.fn() },
        },
        { provide: ModalController, useValue: { dismiss: vi.fn() } },
      ],
      schemas: [CUSTOM_ELEMENTS_SCHEMA],
    })
      .overrideComponent(StartEndDatetimeFormComponent, {
        set: { imports: [], schemas: [CUSTOM_ELEMENTS_SCHEMA], template: '' },
      })
      .compileComponents();
    fixture = TestBed.createComponent(StartEndDatetimeFormComponent);
    component = fixture.componentInstance;
    // Zoneless: drain the async work the component scheduled during
    // construction/first CD, which zone.js used to flush for us.
    await fixture.whenStable();
  });

  it('should create', () => {
    expect(component).toBeTruthy();
  });

  it.each([
    ['18:30', 30, '19:00'],
    ['18:45', 55, '19:40'],
    ['10:00', 90, '11:30'],
    ['23:00', 60, '00:00'],
    ['23:30', 120, '01:30'],
    ['00:30', 24 * 60, '24:30'],
    // The duration of an end that was picked past midnight.
    ['22:00', -1290, '00:30'],
  ])('ends an event at %s for %i minutes at %s', (start, minutes, end) => {
    fixture.componentRef.setInput('timing', {});
    component['startTime'].setValue(start);
    component['duration'].setValue(minutes);
    component['onDurationChanged']();
    expect(component['endTime'].value).toBe(end);
    expect(component.timing().end).toEqual({ time: end });
  });
});
