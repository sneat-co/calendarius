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
  ])('ends an event at %s for %i minutes at %s', (start, minutes, end) => {
    fixture.componentRef.setInput('timing', {});
    component['startTime'].setValue(start);
    component['duration'].setValue(minutes);
    component['onDurationChanged']();
    expect(component['endTime'].value).toBe(end);
    expect(component.timing().end).toEqual({ time: end });
  });

  // The parent hands a changed timing back, and the form then computes the
  // duration from it.
  it.each([
    ['23:00', '01:00', 120],
    ['23:00', '00:00', 60],
    ['18:30', '18:60', 30],
    ['00:30', '24:30', 24 * 60],
  ])('shows an event from %s to %s as %i minutes', (start, end, minutes) => {
    fixture.componentRef.setInput('mode', 'recurring');
    fixture.componentRef.setInput('date', undefined);
    fixture.componentRef.setInput('timing', {
      start: { time: start },
      end: { time: end },
    });
    fixture.detectChanges();
    expect(component['duration'].value).toBe(minutes);
    expect(component.timing().durationMinutes).toBe(minutes);
  });
});
