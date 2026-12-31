import { CUSTOM_ELEMENTS_SCHEMA } from '@angular/core';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { ModalController, PopoverController } from '@ionic/angular';
import { ErrorLogger } from '@sneat/core';
import { ClassName } from '@sneat/ui';
import { EMPTY, of } from 'rxjs';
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
});
