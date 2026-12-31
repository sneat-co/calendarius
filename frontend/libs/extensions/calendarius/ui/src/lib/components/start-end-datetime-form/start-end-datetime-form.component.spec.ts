import { DatePipe } from '@angular/common';
import { Component, CUSTOM_ELEMENTS_SCHEMA, viewChild } from '@angular/core';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { ModalController } from '@ionic/angular';
import { ErrorLogger } from '@sneat/core';
import { ITiming } from '@sneat/extension-calendarius-contract';
import { StartEndDatetimeFormComponent } from './start-end-datetime-form.component';

// Binds the timing like HappeningSlotFormComponent: what the form changes comes
// back to it.
@Component({
  template: `<sneat-start-end-datetime-form
    mode="recurring"
    [date]="undefined"
    [timing]="timing"
    (timingChange)="timing = $event"
  />`,
  imports: [StartEndDatetimeFormComponent],
})
class HostComponent {
  timing: ITiming = { start: { time: '23:00' }, end: { time: '23:30' } };
  readonly form = viewChild.required(StartEndDatetimeFormComponent);
}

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
        { provide: ModalController, useValue: { dismiss: vi.fn().mockResolvedValue(true) } },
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
    ['10:00', 1439, '09:59'],
  ])('ends an event at %s for %i minutes at %s', (start, minutes, end) => {
    fixture.componentRef.setInput('mode', 'single');
    fixture.componentRef.setInput('date', undefined);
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
    ['10:00', '09:59', 1439],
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

  describe('duration in hours', () => {
    // As typed by a person, which marks the field as changed.
    const type = (value: number) => {
      component['duration'].setValue(value);
      component['duration'].markAsDirty();
      component['onDurationChanged']();
      handBack();
    };
    const choose = (units: 'minutes' | 'hours') => {
      component['onDurationUnitsChanged'](units);
      handBack();
    };
    // The parent hands the changed timing back.
    const handBack = () => component['onTimingChange']();

    beforeEach(() => {
      fixture.componentRef.setInput('mode', 'recurring');
      fixture.componentRef.setInput('date', undefined);
      fixture.componentRef.setInput('timing', {
        start: { time: '18:00' },
        end: { time: '19:00' },
      });
      fixture.detectChanges();
    });

    const expectTiming = (end: string, durationMinutes: number) => {
      expect(component.timing().end?.time).toBe(end);
      expect(component.timing().durationMinutes).toBe(durationMinutes);
    };

    it('is 2 hours if the unit is chosen first', () => {
      choose('hours');
      expect(component['duration'].value).toBe(1); // the default hour
      type(2);
      expectTiming('20:00', 120);
      expect(component['duration'].value).toBe(2);
    });

    it('is 2 hours if the number is typed first', () => {
      type(2);
      expectTiming('18:02', 2);
      choose('hours');
      expectTiming('20:00', 120);
      expect(component['duration'].value).toBe(2);
      choose('minutes');
      expectTiming('18:02', 2);
    });

    it('can be a part of an hour', () => {
      choose('hours');
      type(1.5);
      expectTiming('19:30', 90);
      expect(component['duration'].value).toBe(1.5);
    });

    it.each([
      ['minutes', 0],
      ['minutes', -30],
      ['minutes', 1.5],
      ['minutes', 1440],
      ['minutes', ''],
      ['hours', 0.01],
      ['hours', 1.505],
      ['hours', 24],
      ['hours', 90],
    ] as const)('refuses a duration in %s of %s', (units, value) => {
      const added = vi.fn();
      component.addClick.subscribe(added);
      choose(units);
      const before = component.timing();
      type(value as number);
      component['addSlot']();
      expect(component.isDurationValid).toBe(false);
      expect(component.isValid).toBe(false);
      expect(added).not.toHaveBeenCalled();
      expect(component.timing()).toEqual(before);
      expect(component['duration'].value).toBe(value);

      // A new start keeps the number, and a right number sets the end.
      component['setStartTime']('10:00');
      handBack();
      expect(component['duration'].value).toBe(value);
      type(1);
      expect(component.isDurationValid).toBe(true);
      expect(component.timing().end?.time).toBe(
        units === 'hours' ? '11:00' : '10:01',
      );
      component['addSlot']();
      expect(added).toHaveBeenCalledTimes(1);
    });

    it.each(['18:00', '42:00'])(
      'keeps a stored event of a day that ends at %s until its time changes',
      (end) => {
        fixture.componentRef.setInput('timing', {
          start: { time: '18:00' },
          end: { time: end },
        });
        fixture.detectChanges();
        expect(component['duration'].value).toBe(1440);
        expect(component.isDurationValid).toBe(true);
        expect(component.timing().end).toEqual({ time: end });

        component['setStartTime']('19:00');
        handBack();
        expect(component['duration'].value).toBe(1440);
        expect(component.isDurationValid).toBe(false);
        type(60);
        expectTiming('20:00', 60);
      },
    );

    it('is checked again when the unit changes', () => {
      type(90);
      expectTiming('19:30', 90);
      choose('hours');
      expect(component.isDurationValid).toBe(false);
      expectTiming('19:30', 90);
      choose('minutes');
      expect(component.isDurationValid).toBe(true);
    });

    it('keeps every minute of an end that was picked', () => {
      choose('hours');
      for (let minutes = 1; minutes < 60; minutes++) {
        const time = `18:${minutes < 10 ? '0' : ''}${minutes}`;
        component['endTime'].setValue(time);
        component['onEndTimeChanged']();
        handBack();
        component['onDurationChanged']();
        handBack();
        expectTiming(time, minutes);
      }
    });

    it('waits for a start time', () => {
      fixture.componentRef.setInput('timing', {});
      fixture.detectChanges();
      component['startTime'].setValue('');
      choose('hours');
      type(3);
      component['setStartTime']('10:00');
      handBack();
      expectTiming('13:00', 180);
    });
  });

  describe('the last date of a series', () => {
    const setUp = (mode: 'recurring' | 'single') => {
      fixture.componentRef.setInput('mode', mode);
      fixture.componentRef.setInput('date', undefined);
      fixture.componentRef.setInput('timing', {
        start: { time: '18:00' },
        end: { time: '19:00', date: '2027-06-01' },
      });
      fixture.detectChanges();
    };

    it.each([
      ['duration', () => component['onDurationChanged'](), '19:00'],
      ['start time', () => component['onStartTimeChanged'](), '19:00'],
      ['picked start time', () => component['setStartTime']('20:00'), '21:00'],
      ['shifted start time', () => component['addToStart']({ hours: 1 }), '20:00'],
      ['end time', () => component['onEndTimeChanged'](), '19:00'],
    ])('stays after a change of the %s', (_, change, time) => {
      setUp('recurring');
      change();
      expect(component.timing().end).toEqual({ time, date: '2027-06-01' });
    });

    // A single event has the date on which it ends, which the duration sets.
    it('recomputes the end day of a single event', () => {
      setUp('single');
      component['startDate'].setValue('2027-05-01');
      component['onDurationChanged']();
      expect(component.timing().end).toEqual({ time: '19:00', date: '2027-05-01' });
    });
  });

  it.each([
    ['minutes', 60, '00:00', 60],
    ['minutes', 180, '02:00', 180],
    ['hours', 2, '01:00', 120],
  ] as const)(
    'keeps a duration in %s of %i past midnight when the timing is bound again',
    (units, value, end, durationMinutes) => {
      const host = TestBed.createComponent(HostComponent);
      host.detectChanges();
      const form = host.componentInstance.form();
      form['onDurationUnitsChanged'](units);
      form['duration'].setValue(value);
      form['onDurationChanged']();
      host.changeDetectorRef.markForCheck();
      host.detectChanges();
      expect(form['duration'].value).toBe(value);
      expect(host.componentInstance.timing).toEqual({
        start: { time: '23:00' },
        end: { time: end },
        durationMinutes,
      });
    },
  );

  it('shows the next day for an implicit overnight end and allows end time edits', () => {
    fixture.componentRef.setInput('mode', 'single');
    fixture.componentRef.setInput('date', undefined);
    fixture.componentRef.setInput('timing', {
      start: { date: '2027-01-04', time: '23:00' },
      end: { time: '01:00' },
    });
    fixture.detectChanges();
    expect(component['displayEndDate']()).toBe('2027-01-05');
    expect(component['endTime'].enabled).toBe(true);
    component['endTime'].setValue('23:30');
    component['onEndTimeChanged']();
    expect(component['displayEndDate']()).toBe('2027-01-04');
  });

  it('retains the independent end date when either clock changes on a 33-hour one-off', () => {
    fixture.componentRef.setInput('mode', 'single');
    fixture.componentRef.setInput('date', undefined);
    fixture.componentRef.setInput('editableEndDate', true);
    fixture.componentRef.setInput('timing', {
      start: { date: '2027-06-05', time: '08:00' },
      end: { date: '2027-06-06', time: '17:00' },
    });
    fixture.detectChanges();
    expect(component['showsDurationOptions']()).toBe(false);
    component['endTime'].setValue('17:15');
    component['onEndTimeChanged']();
    component['startTime'].setValue('08:15');
    component['onStartTimeChanged']();
    expect(component.timing()).toMatchObject({
      start: { date: '2027-06-05', time: '08:15' },
      end: { date: '2027-06-06', time: '17:15' },
    });
    component['startDate'].setValue('');
    component['onStartDateChanged']();
    expect(component.isValid).toBe(false);
    component['startDate'].setValue('2027-06-04');
    component['onStartDateChanged']();
    expect(component.timing().end?.date).toBe('2027-06-06');
  });

  it('explains and focuses an empty end time without saving', async () => {
    fixture.componentRef.setInput('mode', 'single');
    fixture.componentRef.setInput('date', undefined);
    fixture.componentRef.setInput('editableEndDate', true);
    fixture.componentRef.setInput('timing', {
      start: { date: '2027-07-04', time: '08:00' }, end: { date: '2027-07-04' },
    });
    fixture.detectChanges();
    const focus = vi.fn();
    const endTimeInput = { getInputElement: async () => ({ isConnected: true, focus }) };
    component['endTimeInput'] = endTimeInput as unknown as typeof component['endTimeInput'];
    const emit = vi.spyOn(component.addClick, 'emit');
    component['addSlot']();
    expect(component['endTimeError']()).toBe('Enter an end time.');
    await Promise.resolve();
    expect(focus).toHaveBeenCalledOnce();
    expect(emit).not.toHaveBeenCalled();
    component['endTime'].setValue('09:00');
    component['onEndTimeChanged']();
    component['addSlot']();
    expect(emit).toHaveBeenCalledOnce();
    expect(component['endTimeError']()).toBe('');
  });

  it('clears the empty end time message when duration fills the end', () => {
    fixture.componentRef.setInput('mode', 'single');
    fixture.componentRef.setInput('date', undefined);
    fixture.componentRef.setInput('timing', {
      start: { date: '2027-07-04', time: '08:00' }, end: { date: '2027-07-04' },
    });
    fixture.detectChanges();
    const emit = vi.spyOn(component.addClick, 'emit');
    component['addSlot']();
    expect(component['endTimeError']()).toBe('Enter an end time.');
    expect(emit).not.toHaveBeenCalled();

    component['duration'].setValue(90);
    component['onDurationChanged']();
    expect(component['endTime'].value).toBe('09:30');
    expect(component['endTimeError']()).toBe('');
    component['addSlot']();
    expect(emit).toHaveBeenCalledOnce();
  });

  it('indexes the displayed end date when creating an implicit overnight slot', () => {
    fixture.componentRef.setInput('mode', 'single');
    fixture.componentRef.setInput('date', undefined);
    fixture.componentRef.setInput('timing', {
      start: { date: '2027-06-05', time: '23:00' },
      end: { time: '01:00' },
    });
    fixture.detectChanges();
    const emit = vi.spyOn(component.addClick, 'emit');
    component['addSlot']();
    expect(emit).toHaveBeenCalledWith(expect.objectContaining({ end: { date: '2027-06-06', time: '01:00' } }));
  });

  it('renders the selected civil day and the next day for an overnight range', () => {
    TestBed.resetTestingModule();
    TestBed.configureTestingModule({
      providers: [
        { provide: ErrorLogger, useValue: {} },
        { provide: ModalController, useValue: {} },
      ],
    }).overrideComponent(StartEndDatetimeFormComponent, {
      set: { imports: [DatePipe], schemas: [CUSTOM_ELEMENTS_SCHEMA] },
    });
    const shown = TestBed.createComponent(StartEndDatetimeFormComponent);
    shown.componentRef.setInput('mode', 'single');
    shown.componentRef.setInput('date', '2027-07-04');
    shown.componentRef.setInput('occurrence', true);
    shown.componentRef.setInput('timing', {
      start: { date: '2027-07-04', time: '23:00' }, end: { time: '01:00' },
    });
    shown.detectChanges();
    const rows = shown.nativeElement.querySelectorAll('.range-row');
    expect(rows[0].textContent).toContain('Sun, 4 Jul');
    expect(rows[1].textContent).toContain('Mon, 5 Jul');
  });

  it.each([
    ['12:00', '13:00', '2027-02-03'],
    ['23:00', '01:00', '2027-02-04'],
  ])('moves %s–%s with its duration intact and infers the correct end date', (startTime, endTime, endDate) => {
    TestBed.resetTestingModule();
    TestBed.configureTestingModule({
      providers: [
        { provide: ErrorLogger, useValue: {} },
        { provide: ModalController, useValue: {} },
      ],
    }).overrideComponent(StartEndDatetimeFormComponent, {
      set: { imports: [DatePipe], schemas: [CUSTOM_ELEMENTS_SCHEMA] },
    });
    const shown = TestBed.createComponent(StartEndDatetimeFormComponent);
    shown.componentRef.setInput('mode', 'single');
    shown.componentRef.setInput('date', '2027-01-03');
    shown.componentRef.setInput('occurrence', true);
    shown.componentRef.setInput('editableStartDate', true);
    shown.componentRef.setInput('timing', {
      start: { date: '2027-01-03', time: startTime }, end: { time: endTime },
    });
    shown.detectChanges();
    const dateInput = shown.nativeElement.querySelector('ion-input[aria-label="Start date"]');
    expect(dateInput).toBeTruthy();
    expect(shown.nativeElement.querySelector('ion-input[aria-label="End date"]')).toBeNull();
    const form = shown.componentInstance;
    const added = vi.fn();
    form.addClick.subscribe(added);
    form['startDate'].setValue('2027-02-03');
    dateInput.dispatchEvent(new CustomEvent('ionChange'));
    form['addSlot']();
    expect(added).toHaveBeenCalledWith(expect.objectContaining({
      start: { date: '2027-02-03', time: startTime },
      end: { date: endDate, time: endTime },
    }));
    expect(form.date()).toBe('2027-01-03');
  });

  it.each(['recurring', 'single'] as const)(
    'shows a message about a wrong duration of a %s event',
    (mode) => {
      TestBed.resetTestingModule();
      // The form with its own template.
      TestBed.configureTestingModule({
        providers: [
          { provide: ErrorLogger, useValue: {} },
          { provide: ModalController, useValue: {} },
        ],
      }).overrideComponent(StartEndDatetimeFormComponent, {
        set: { imports: [DatePipe], schemas: [CUSTOM_ELEMENTS_SCHEMA] },
      });
      const shown = TestBed.createComponent(StartEndDatetimeFormComponent);
      shown.componentRef.setInput('mode', mode);
      shown.componentRef.setInput('date', '2027-01-04');
      shown.componentRef.setInput('timing', {
        start: { date: '2027-01-04', time: '18:00' },
        end: { time: '19:00' },
      });
      shown.detectChanges();
      const message = 'The duration must be whole minutes';
      expect(shown.nativeElement.innerHTML).not.toContain(message);
      shown.componentInstance['duration'].setValue(1440);
      shown.nativeElement
        .querySelector('ion-input[type=number]')
        .dispatchEvent(new CustomEvent('ionChange'));
      shown.detectChanges();
      expect(shown.nativeElement.innerHTML).toContain(message);
    },
  );
});
