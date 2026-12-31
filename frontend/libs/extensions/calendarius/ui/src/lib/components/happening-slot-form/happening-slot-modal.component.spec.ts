import { ComponentFixture, TestBed } from '@angular/core/testing';
import { ModalController } from '@ionic/angular';
import { ErrorLogger } from '@sneat/core';
import { HappeningService } from '../../services/happening.service';
import { HappeningSlotFormComponent } from './happening-slot-form.component';
import { ClassName } from '@sneat/ui';
import { of, Subject } from 'rxjs';

import { HappeningSlotModalComponent } from './happening-slot-modal.component';

describe('SingleSlotFormComponent', () => {
  let component: HappeningSlotModalComponent;
  let fixture: ComponentFixture<HappeningSlotModalComponent>;
  const getSlotTiming = vi.fn();

  beforeEach(async () => {
    getSlotTiming.mockReset();
    Object.defineProperty(window, 'history', {
      value: { state: { wd: 'mo' } },
      configurable: true,
    });
    await TestBed.configureTestingModule({
      imports: [HappeningSlotModalComponent],
      providers: [
        { provide: ModalController, useValue: {} },
        {
          provide: ErrorLogger,
          useValue: { logError: vi.fn(), logErrorHandler: () => vi.fn() },
        },
        { provide: ClassName, useValue: 'HappeningSlotModalComponent' },
      ],
    })
      .overrideComponent(HappeningSlotModalComponent, {
        set: { providers: [{ provide: HappeningService, useValue: { getSlotTiming } }] },
      })
      .overrideComponent(HappeningSlotFormComponent, {
        set: { providers: [{ provide: HappeningService, useValue: {} }] },
      })
      .compileComponents();
  });

  beforeEach(() => {
    fixture = TestBed.createComponent(HappeningSlotModalComponent);
    component = fixture.componentInstance;
    fixture.componentRef.setInput('space', { id: 'test-space' });
    fixture.componentRef.setInput('happening', {
      id: 'test-happening',
      space: { id: 'test-space' },
    });
    fixture.detectChanges();
  });

  it('should create', () => {
    expect(component).toBeTruthy();
  });
  it('creates a fresh slot form when a reload returns in the same rendering cycle', () => {
    const view = {
      revision: 'same-revision',
      schedule: { startDate: '2027-07-04', startTime: '08:00', endDate: '2027-07-05', endTime: '17:00' },
    };
    getSlotTiming.mockReturnValue(of(view));
    const space = { id: 'test-space', type: 'family' };
    fixture.componentRef.setInput('space', space);
    fixture.componentRef.setInput('happening', {
      id: 'test-happening', space, brief: { type: 'single' },
    });
    fixture.componentRef.setInput('slot', { id: 's1', repeats: 'once' });
    component['reloadSlot']();
    fixture.detectChanges();
    const previous = fixture.nativeElement.querySelector('sneat-happening-slot-form');
    expect(previous).not.toBeNull();
    const focus = vi.spyOn(HappeningSlotFormComponent.prototype, 'focusPrimaryControl').mockImplementation(() => undefined);
    component['reloadSlot']();
    fixture.detectChanges();
    const reloaded = fixture.nativeElement.querySelector('sneat-happening-slot-form');
    expect(getSlotTiming).toHaveBeenCalledTimes(2);
    expect(reloaded).not.toBeNull();
    expect(reloaded).not.toBe(previous);
    expect(focus).toHaveBeenCalledOnce();
    focus.mockRestore();
  });

  it('focuses the notice when reloading a slot that cannot be edited', () => {
    const reason = 'This editor does not support schedules with a time zone or UTC offset.';
    getSlotTiming.mockReturnValue(of({ reason }));
    const space = { id: 'test-space', type: 'family' };
    fixture.componentRef.setInput('space', space);
    fixture.componentRef.setInput('happening', {
      id: 'test-happening', space, brief: { type: 'single' },
    });
    fixture.componentRef.setInput('slot', { id: 's1', repeats: 'once' });
    component['reloadSlot']();
    fixture.detectChanges();

    const notice = fixture.nativeElement.querySelector('[role="status"]');
    expect(notice?.textContent).toBe(reason);
    expect(document.activeElement).toBe(notice);
  });

  it.each([true, false])('focuses the occurrence editor when timing arrives before entry: %s', (beforeEntry) => {
    const focus = vi.spyOn(HappeningSlotFormComponent.prototype, 'focusPrimaryControl').mockImplementation(() => undefined);
    const space = { id: 'test-space', type: 'family' };
    const response = {
      revision: 'reviewed', schedule: { startDate: '2027-02-03', startTime: '12:00', endDate: '2027-02-03', endTime: '13:00' },
    };
    const timing$ = new Subject<typeof response>();
    getSlotTiming.mockReturnValue(timing$);
    fixture.componentRef.setInput('space', space);
    fixture.componentRef.setInput('happening', { id: 'h1', space, brief: { type: 'recurring' } });
    fixture.componentRef.setInput('slot', { id: 's1', repeats: 'weekly' });
    fixture.componentRef.setInput('dateID', '2027-01-03');
    component['reloadSlot']();
    if (beforeEntry) {
      timing$.next(response);
      fixture.detectChanges();
      focus.mockClear();
    }

    fixture.nativeElement.dispatchEvent(new CustomEvent('ionViewDidEnter'));
    fixture.detectChanges();
    if (!beforeEntry) {
      expect(focus).not.toHaveBeenCalled();
      timing$.next(response);
      fixture.detectChanges();
    }
    expect(focus).toHaveBeenCalledOnce();
    expect(fixture.nativeElement.textContent).toContain('This occurrence');
    expect(fixture.nativeElement.textContent).toContain('originally');
    focus.mockRestore();
  });
});
