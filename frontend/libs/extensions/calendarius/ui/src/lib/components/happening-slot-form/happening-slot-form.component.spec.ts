import { CUSTOM_ELEMENTS_SCHEMA } from '@angular/core';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { ModalController, PopoverController } from '@ionic/angular';
import { ErrorLogger } from '@sneat/core';
import { ClassName } from '@sneat/ui';
import { EMPTY, of, throwError } from 'rxjs';
import { HttpErrorResponse } from '@angular/common/http';
import { By } from '@angular/platform-browser';
import { HappeningService } from '../../services/happening.service';

import { StartEndDatetimeFormComponent } from '../start-end-datetime-form/start-end-datetime-form.component';
import { HappeningSlotFormComponent } from './happening-slot-form.component';

describe('HappeningSlotFormComponent', () => {
  let component: HappeningSlotFormComponent;
  let fixture: ComponentFixture<HappeningSlotFormComponent>;

  beforeEach(async () => {
    Object.defineProperty(window, 'history', {
      value: { state: { wd: 'mo' } },
      configurable: true,
    });
    await TestBed.configureTestingModule({
      imports: [HappeningSlotFormComponent],
      providers: [
        { provide: ModalController, useValue: {} },
        { provide: PopoverController, useValue: {} },
        {
          provide: ErrorLogger,
          useValue: { logError: vi.fn(), logErrorHandler: () => vi.fn() },
        },
      ],
      schemas: [CUSTOM_ELEMENTS_SCHEMA],
    })
      .overrideComponent(HappeningSlotFormComponent, {
        set: {
          providers: [
            { provide: ClassName, useValue: 'HappeningSlotFormComponent' },
            { provide: HappeningService, useValue: {} },
          ],
        },
      })
      .compileComponents();
  });

  beforeEach(() => {
    fixture = TestBed.createComponent(HappeningSlotFormComponent);
    component = fixture.componentInstance;
    fixture.componentRef.setInput('$happening', { id: 'test-happening' });
    fixture.detectChanges();
  });

  it('should create', () => {
    expect(component).toBeTruthy();
  });

  it('loads the moved date and saves a second move under the original occurrence key', () => {
    const saveSlotTiming = vi.fn(() => of(undefined));
    const dismiss = vi.fn().mockResolvedValue(true);
    Object.assign(fixture.debugElement.injector.get(HappeningService), { saveSlotTiming });
    Object.assign(TestBed.inject(ModalController), { dismiss });
    fixture.componentRef.setInput('$happening', {
      id: 'h1', space: { id: 'space1' }, brief: { type: 'recurring' },
    });
    fixture.componentRef.setInput('date', '2027-01-03');
    fixture.componentRef.setInput('revision', 'reviewed');
    fixture.componentRef.setInput('slot', {
      id: 's1', repeats: 'weekly',
      start: { date: '2027-02-03', time: '12:00' }, end: { date: '2027-02-03', time: '13:00' },
    });
    fixture.detectChanges();

    const child = fixture.debugElement.query(By.directive(StartEndDatetimeFormComponent));
    const timing = child.componentInstance as StartEndDatetimeFormComponent;
    expect(timing['startDate'].value).toBe('2027-02-03');
    const dateInput = child.nativeElement.querySelector('ion-input[type=date]');
    expect(dateInput).not.toBeNull();
    timing['startDate'].setValue('2027-03-03');
    dateInput.dispatchEvent(new CustomEvent('ionChange'));
    child.nativeElement.querySelector('ion-button.range-submit').click();

    expect(saveSlotTiming).toHaveBeenCalledWith({
      spaceID: 'space1', happeningID: 'h1', slotID: 's1', revision: 'reviewed', date: '2027-01-03',
      schedule: { startDate: '2027-03-03', startTime: '12:00', endDate: '2027-03-03', endTime: '13:00' },
    });
    expect(dismiss).toHaveBeenCalledWith(undefined, 'occurrence-moved');
  });

  it.each(['single', 'recurring'] as const)(
    'saves nothing of a %s event while its duration is wrong',
    (type) => {
      const service = {
        addSlot: vi.fn(() => EMPTY),
        updateSlot: vi.fn(() => EMPTY),
        adjustSlot: vi.fn(() => EMPTY),
        saveSlotTiming: vi.fn(() => EMPTY),
      };
      Object.assign(
        fixture.debugElement.injector.get(HappeningService),
        service,
      );
      const added = vi.fn();
      component.slotAdded.subscribe(added);
      component.happeningChange.subscribe(added);
      const slot = {
        id: 's1',
        repeats: type === 'single' ? 'once' : 'weekly',
        weekdays: type === 'single' ? undefined : ['mo'],
        start: { date: '2027-01-04', time: '18:00' },
        end: { date: '2027-01-04', time: '19:00' },
      };
      const happening = {
        id: 'h1',
        space: { id: 'space1' },
        brief: { type, slots: {} },
      };
      fixture.componentRef.setInput('$happening', happening);
      fixture.componentRef.setInput('slot', slot);
      fixture.componentRef.setInput('revision', 'reviewed');
      fixture.detectChanges();
      component['timing'] = slot;
      const form = { isValid: false, isDurationValid: false };
      component.startEndDatetimeForm = form as StartEndDatetimeFormComponent;

      const saves = () =>
        service.addSlot.mock.calls.length +
        service.updateSlot.mock.calls.length +
        service.adjustSlot.mock.calls.length +
        service.saveSlotTiming.mock.calls.length +
        added.mock.calls.length;
      component['applyChanges']();
      component['addSlot']();
      expect(saves()).toBe(0);

      form.isValid = form.isDurationValid = true;
      component['applyChanges']();
      expect(saves()).toBe(1);
      expect(service.saveSlotTiming).toHaveBeenCalledWith(expect.objectContaining({
        slotID: 's1', revision: 'reviewed',
        schedule: { startDate: '2027-01-04', startTime: '18:00', endDate: '2027-01-04', endTime: '19:00' },
      }));
      expect(service.updateSlot).not.toHaveBeenCalled();
      expect(service.adjustSlot).not.toHaveBeenCalled();
    },
  );
  it.each(['monthly', 'yearly'] as const)('does not save an unsupported existing %s slot', (repeats) => {
    const service = { updateSlot: vi.fn(), adjustSlot: vi.fn() };
    Object.assign(fixture.debugElement.injector.get(HappeningService), service);
    fixture.componentRef.setInput('$happening', {
      id: 'h1', space: { id: 'space1' }, brief: { type: 'recurring' },
    });
    fixture.componentRef.setInput('slot', { id: 's1', repeats });
    fixture.componentRef.setInput('date', '2027-07-04');
    fixture.detectChanges();
    expect(fixture.nativeElement.textContent).toContain('Editing this repeat pattern is unavailable here.');
    component['saveChanges']();
    expect(service.updateSlot).not.toHaveBeenCalled();
    expect(service.adjustSlot).not.toHaveBeenCalled();
  });

  it('adds a weekly event from a calendar day', () => {
    const added = vi.fn();
    component.slotAdded.subscribe(added);
    component.happeningChange.subscribe(added);
    fixture.componentRef.setInput('$happening', { id: '', space: { id: 'space1' }, brief: { type: 'recurring', slots: {} } });
    fixture.componentRef.setInput('wd', 'mo');
    fixture.componentRef.setInput('date', '2027-01-04');
    fixture.detectChanges();
    expect(fixture.nativeElement.querySelector('sneat-select-from-list[label=Repeats]')).not.toBeNull();
    component['onRepeatsChanged']('weekly');
    fixture.detectChanges();
    const form = fixture.debugElement.query(By.directive(StartEndDatetimeFormComponent)).componentInstance as StartEndDatetimeFormComponent;
    expect(form.mode()).toBe('recurring');
    expect(form.occurrence()).toBe(false);
    form['startTime'].setValue('12:00');
    form['onStartTimeChanged']();
    component['applyChanges']();
    expect(component['error']()).toBe('');
    expect(added).toHaveBeenCalled();
    const slots = Object.values(added.mock.calls.at(-1)?.[0].brief?.slots ?? { s: added.mock.calls.at(-1)?.[0] });
    expect(slots[0]).toEqual(expect.objectContaining({
      repeats: 'weekly', weekdays: ['mo'], start: expect.objectContaining({ time: '12:00' }),
    }));
  });

  it('suggests the calendar day for a new one-off and lets the person change it', () => {
    fixture.componentRef.setInput('$happening', { id: '', space: { id: 'space1' }, brief: { type: 'single', slots: {} } });
    fixture.componentRef.setInput('date', '2027-01-07');
    fixture.detectChanges();
    const child = fixture.debugElement.query(By.directive(StartEndDatetimeFormComponent));
    expect((child.componentInstance as StartEndDatetimeFormComponent)['startDate'].value).toBe('2027-01-07');
    expect(child.nativeElement.querySelector('ion-input[aria-label="Start date"]')).not.toBeNull();
  });

  describe('in a Space without a time zone', () => {
    const slot = {
      id: 's1', repeats: 'weekly', start: { date: '2027-02-03', time: '12:00' }, end: { date: '2027-02-03', time: '13:00' },
    };
    const schedule = { startDate: '2027-02-03', startTime: '12:00', endDate: '2027-02-03', endTime: '13:00' };
    const service = { saveSlotTiming: vi.fn(), setSpaceTimezone: vi.fn(), getSlotTiming: vi.fn() };
    const dismiss = vi.fn().mockResolvedValue(true);
    const button = () => [...fixture.nativeElement.querySelectorAll('ion-button')]
      .find((b: HTMLElement) => b.textContent?.includes('and move')) as HTMLElement | undefined;

    beforeEach(() => {
      vi.resetAllMocks();
      dismiss.mockResolvedValue(true);
      vi.spyOn(Intl.DateTimeFormat.prototype, 'resolvedOptions')
        .mockReturnValue({ timeZone: 'Europe/Dublin' } as Intl.ResolvedDateTimeFormatOptions);
      fixture = TestBed.createComponent(HappeningSlotFormComponent);
      component = fixture.componentInstance;
      Object.assign(fixture.debugElement.injector.get(HappeningService), service);
      Object.assign(TestBed.inject(ModalController), { dismiss });
      service.saveSlotTiming.mockReturnValueOnce(throwError(() => new HttpErrorResponse({ status: 412 })));
      fixture.componentRef.setInput('$happening', { id: 'h1', space: { id: 'space1' }, brief: { type: 'recurring' } });
      fixture.componentRef.setInput('date', '2027-01-03');
      fixture.componentRef.setInput('revision', 'loaded');
      fixture.componentRef.setInput('slot', slot);
      fixture.detectChanges();
      component['timing'] = { ...slot, start: { date: '2027-03-03', time: '12:00' }, end: { date: '2027-03-03', time: '13:00' } };
      component['saveChanges']();
      fixture.detectChanges();
    });
    afterEach(() => vi.restoreAllMocks());

    it('asks first, then sets the device time zone and moves the event', () => {
      expect(component['error']()).toContain('needs a time zone');
      expect(service.setSpaceTimezone).not.toHaveBeenCalled();
      service.setSpaceTimezone.mockReturnValue(of(undefined));
      service.getSlotTiming.mockReturnValue(of({ revision: 'zoned', schedule }));
      service.saveSlotTiming.mockReturnValue(of(undefined));
      button()?.click();
      expect(service.setSpaceTimezone).toHaveBeenCalledExactlyOnceWith('space1', 'Europe/Dublin');
      expect(service.saveSlotTiming).toHaveBeenLastCalledWith(expect.objectContaining({
        revision: 'zoned', date: '2027-01-03',
        schedule: expect.objectContaining({ startDate: '2027-03-03' }),
      }));
      expect(dismiss).toHaveBeenCalledWith(undefined, 'occurrence-moved');
    });

    it('does not move an event that somebody changed meanwhile', () => {
      service.setSpaceTimezone.mockReturnValue(of(undefined));
      service.getSlotTiming.mockReturnValue(of({ revision: 'zoned', schedule: { ...schedule, startTime: '11:00' } }));
      button()?.click();
      fixture.detectChanges();
      expect(service.saveSlotTiming).toHaveBeenCalledTimes(1);
      expect(component['error']()).toContain('changed while you were editing');
      expect(button()).toBeUndefined();
    });

    it.each([
      ['somebody has set another zone', true, 'Somebody has just set another time zone'],
      ['the schedule cannot be reloaded', false, 'the event has not moved'],
    ])('asks to reload when %s', (_, isConflict, message) => {
      service.setSpaceTimezone.mockReturnValue(isConflict
        ? throwError(() => new HttpErrorResponse({ status: 409 })) : of(undefined));
      service.getSlotTiming.mockReturnValue(throwError(() => new Error('offline')));
      button()?.click();
      fixture.detectChanges();
      expect(service.saveSlotTiming).toHaveBeenCalledTimes(1);
      expect(component['error']()).toContain(message);
      expect(button()).toBeUndefined();
      expect(fixture.nativeElement.textContent).toContain('Reload latest');
    });

    it('changes nothing in the Space when the move is not valid', () => {
      component['timing'] = { ...slot, start: { date: '2027-03-03', time: '13:00' }, end: { date: '2027-03-03', time: '13:00' } };
      button()?.click();
      expect(service.setSpaceTimezone).not.toHaveBeenCalled();
      expect(component['error']()).toContain('end after the start');
    });

    it.each([
      ['22:00', '23:00', '2027-03-04', '2027-03-03'],
      ['22:00', '01:00', '2027-03-03', '2027-03-04'],
    ])('takes the end date from the times %s-%s, not from an older value', (start, end, stale, endDate) => {
      service.setSpaceTimezone.mockReturnValue(of(undefined));
      service.getSlotTiming.mockReturnValue(of({ revision: 'zoned', schedule }));
      service.saveSlotTiming.mockReturnValue(of(undefined));
      component['timing'] = { ...slot, start: { date: '2027-03-03', time: start }, end: { date: stale, time: end } };
      button()?.click();
      expect(service.saveSlotTiming).toHaveBeenLastCalledWith(expect.objectContaining({
        schedule: { startDate: '2027-03-03', startTime: start, endDate, endTime: end },
      }));
    });

    it('sends the person to Space settings when the server refuses the device zone', () => {
      service.setSpaceTimezone.mockReturnValue(throwError(() => new HttpErrorResponse({ status: 400 })));
      button()?.click();
      fixture.detectChanges();
      expect(component['error']()).toContain('Space settings');
      expect(button()).toBeUndefined();
    });

    it('can be tried again when the time zone was not saved', () => {
      service.setSpaceTimezone.mockReturnValue(throwError(() => new Error('offline')));
      button()?.click();
      fixture.detectChanges();
      expect(service.saveSlotTiming).toHaveBeenCalledTimes(1);
      expect(component['error']()).toContain('Could not set the time zone');
      expect(button()).toBeDefined();
    });
  });
});
