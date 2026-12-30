import { TestBed } from '@angular/core/testing';
import { CalendarDayFeedbackComponent } from './calendar-day-feedback.component';

describe('CalendarDayFeedbackComponent', () => {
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
  });
});
