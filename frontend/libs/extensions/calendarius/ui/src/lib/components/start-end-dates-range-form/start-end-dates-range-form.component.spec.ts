import { CUSTOM_ELEMENTS_SCHEMA } from '@angular/core';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { StartEndDatesRangeFormComponent } from './start-end-dates-range-form.component';

describe('StartEndDatesRangeFormComponent', () => {
  let component: StartEndDatesRangeFormComponent;
  let fixture: ComponentFixture<StartEndDatesRangeFormComponent>;

  beforeEach(async () => {
    await TestBed.configureTestingModule({
      imports: [StartEndDatesRangeFormComponent],
      schemas: [CUSTOM_ELEMENTS_SCHEMA],
    })
      .overrideComponent(StartEndDatesRangeFormComponent, {
        set: { imports: [], schemas: [CUSTOM_ELEMENTS_SCHEMA], template: '' },
      })
      .compileComponents();
    fixture = TestBed.createComponent(StartEndDatesRangeFormComponent);
    component = fixture.componentInstance;
    // Zoneless: drain the async work the component scheduled during
    // construction/first CD, which zone.js used to flush for us.
    await fixture.whenStable();
  });

  it('should create', () => {
    expect(component).toBeTruthy();
  });

  describe('the last date of a stored series', () => {
    const stored = {
      start: { time: '18:00' },
      end: { time: '19:00', date: '2027-06-01' },
    };
    let shown: ComponentFixture<StartEndDatesRangeFormComponent>;

    const lastOn = () => ({
      checkbox: shown.nativeElement.querySelectorAll('ion-checkbox')[1],
      input: shown.nativeElement.querySelectorAll('ion-input')[1],
    });

    beforeEach(() => {
      TestBed.resetTestingModule();
      TestBed.overrideComponent(StartEndDatesRangeFormComponent, {
        set: { imports: [], schemas: [CUSTOM_ELEMENTS_SCHEMA] },
      });
      shown = TestBed.createComponent(StartEndDatesRangeFormComponent);
    });

    it.each([
      ['without a first date', stored],
      ['with one', { ...stored, start: { time: '18:00', date: '2027-01-04' } }],
    ])('is shown %s', (_, timing) => {
      shown.componentRef.setInput('timing', timing);
      shown.detectChanges();
      const { checkbox, input } = lastOn();
      expect(checkbox.checked).toBe(true);
      expect(input.value).toBe('2027-06-01');
      expect(input.disabled).toBe(false);
    });

    it('is not shown when there is none', () => {
      shown.componentRef.setInput('timing', { end: { time: '19:00' } });
      shown.detectChanges();
      const { checkbox, input } = lastOn();
      expect(checkbox.checked).toBe(false);
      expect(input.value).toBeUndefined();
      expect(input.disabled).toBe(true);
    });

    it('is removed when it is unticked', () => {
      shown.componentRef.setInput('timing', stored);
      shown.detectChanges();
      lastOn().checkbox.dispatchEvent(
        new CustomEvent('ionChange', { detail: { checked: false } }),
      );
      shown.detectChanges();
      expect(shown.componentInstance.timing()?.end).toEqual({ time: '19:00' });
      expect(lastOn().input.disabled).toBe(true);
    });
  });
});
