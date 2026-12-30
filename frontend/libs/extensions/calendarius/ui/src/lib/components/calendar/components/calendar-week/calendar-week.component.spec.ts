import { CUSTOM_ELEMENTS_SCHEMA } from '@angular/core';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { of } from 'rxjs';
import { ErrorLogger } from '@sneat/core';
import { CalendarFilterService } from '../../../calendar-filter.service';
import { SCHEDULE_NAV_SERVICE } from '@sneat/extension-calendarius-contract';
import { CalendarDataProvider } from '../../../../services/calendar-data-provider';

import { CalendarWeekComponent } from './calendar-week.component';

describe('ScheduleWeekComponent', () => {
  let component: CalendarWeekComponent;
  let fixture: ComponentFixture<CalendarWeekComponent>;

  beforeEach(async () => {
    await TestBed.configureTestingModule({
      imports: [CalendarWeekComponent],
      providers: [
        {
          provide: ErrorLogger,
          useValue: { logError: vi.fn(), logErrorHandler: () => vi.fn() },
        },
        { provide: CalendarFilterService, useValue: { filter: of({}) } },
        { provide: SCHEDULE_NAV_SERVICE, useValue: {} },
        { provide: CalendarDataProvider, useValue: {} },
      ],
      schemas: [CUSTOM_ELEMENTS_SCHEMA],
    }).compileComponents();
  });

  beforeEach(() => {
    fixture = TestBed.createComponent(CalendarWeekComponent);
    component = fixture.componentInstance;
    fixture.componentRef.setInput('$space', { id: 'test-space' });
    fixture.componentRef.setInput('$week', { startDate: new Date() });
    fixture.componentRef.setInput('$spaceDaysProvider', {
      getCalendarDay: vi.fn(),
    });
    fixture.detectChanges();
  });

  it('keeps the active year and month across New Year', () => {
    const getCalendarDay = vi.fn();
    fixture.componentRef.setInput('$spaceDaysProvider', { getCalendarDay });
    fixture.componentRef.setInput('$week', { startDate: new Date(2030, 11, 30) });
    fixture.detectChanges();
    expect(getCalendarDay).toHaveBeenCalledWith(new Date(2030, 11, 31));
    expect(getCalendarDay).toHaveBeenCalledWith(new Date(2031, 0, 1));
  });

  it('should create', () => {
    expect(component).toBeTruthy();
  });
});
