import { TestBed } from '@angular/core/testing';
import { CalendarDayFeedbackComponent } from './calendar-day-feedback.component';

describe('CalendarDayFeedbackComponent', () => {
  it.each([true, false])('announces retry outcomes and restores only owned focus (%s)', (keepFocus) => {
    const fixture = TestBed.createComponent(CalendarDayFeedbackComponent);
    const setState = (state?: 'stale' | 'retrying' | 'retry-failed') => {
      fixture.componentRef.setInput('scheduleState', state);
      fixture.detectChanges();
    };
    fixture.componentRef.setInput('spaceID', 'family');
    fixture.componentRef.setInput('dateID', '2027-02-03');
    setState('stale');
    const button: HTMLElement = fixture.nativeElement.querySelector('ion-button');
    button.tabIndex = 0;
    button.focus();
    const attempt = vi.fn(() => setState('retrying'));
    fixture.componentInstance.retry.subscribe(attempt);

    button.click();
    expect(fixture.nativeElement.textContent).toContain('Refreshing calendar');
    expect(document.activeElement).toBe(button);
    button.click();
    expect(attempt).toHaveBeenCalledOnce();

    setState('retry-failed');
    expect(fixture.nativeElement.textContent).toContain('Calendar still could not refresh');
    expect(document.activeElement).toBe(button);
    button.click();
    expect(attempt).toHaveBeenCalledTimes(2);
    const elsewhere = document.createElement('button');
    fixture.nativeElement.append(elsewhere);
    if (!keepFocus) {
      elsewhere.focus();
    }

    setState();
    const announcement = fixture.nativeElement.querySelector('.announcement');
    expect(announcement.textContent.trim()).toBe('Calendar is up to date.');
    expect(document.activeElement).toBe(keepFocus ? announcement : elsewhere);
    if (!keepFocus) {
      setState('stale');
      expect(announcement.textContent.trim()).toBe('');
      expect(document.activeElement).toBe(elsewhere);
      fixture.nativeElement.querySelector('ion-button').click();
      setState();
      expect(announcement.textContent.trim()).toBe('Calendar is up to date.');
      expect(document.activeElement).toBe(elsewhere);
    }
  });

  it('moves focus to the day status and announces removal only for that Space and date', () => {
    const fixture = TestBed.createComponent(CalendarDayFeedbackComponent);
    fixture.componentRef.setInput('spaceID', 'family');
    fixture.componentRef.setInput('dateID', '2027-02-03');
    fixture.detectChanges();

    fixture.componentInstance.announceRemoval('school', '2027-02-03', 'Do not announce this.');
    fixture.componentInstance.announceRemoval('family', '2027-01-03', 'Do not announce this.');
    fixture.detectChanges();
    expect(fixture.nativeElement.textContent.trim()).toBe('');

    fixture.componentInstance.announceRemoval('family', '2027-02-03', 'Original date and time restored.');
    fixture.detectChanges();
    const notice = fixture.nativeElement.querySelector('[role=status]');
    expect(notice.textContent.trim()).toBe('Original date and time restored.');
    expect(document.activeElement).toBe(notice);
    fixture.componentRef.setInput('scheduleState', 'stale');
    fixture.detectChanges();
    expect(notice.textContent.trim()).toBe('Original date and time restored.');
  });
});
