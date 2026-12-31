import { Component, CUSTOM_ELEMENTS_SCHEMA, input, signal } from '@angular/core';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { of } from 'rxjs';
import { ErrorLogger } from '@sneat/core';
import { SpaceNavService } from '@sneat/space-services';
import {
  CalendarFilterService,
  emptyCalendarFilter,
} from '../../../calendar-filter.service';
import { SCHEDULE_NAV_SERVICE } from '@sneat/extension-calendarius-contract';

import { CalendarDayComponent } from './calendar-day.component';
import { DaySlotItemComponent } from '../day-slot-item/day-slot-item.component';

@Component({
  selector: 'sneat-day-slot-item',
  template: '{{ $slotContext().title }}',
})
class TestDaySlotItemComponent {
  readonly $space = input<unknown>();
  readonly dateID = input<string>();
  readonly $slotContext = input.required<{ title: string }>();
}

describe('ScheduleDayComponent', () => {
  let component: CalendarDayComponent;
  let fixture: ComponentFixture<CalendarDayComponent>;

  beforeEach(async () => {
    await TestBed.configureTestingModule({
      imports: [CalendarDayComponent],
      providers: [
        {
          provide: ErrorLogger,
          useValue: { logError: vi.fn(), logErrorHandler: () => vi.fn() },
        },
        {
          provide: SpaceNavService,
          useValue: { navigateForwardToSpacePage: vi.fn() },
        },
        {
          provide: CalendarFilterService,
          useValue: { filter: of(emptyCalendarFilter) },
        },
        { provide: SCHEDULE_NAV_SERVICE, useValue: {} },
      ],
      schemas: [CUSTOM_ELEMENTS_SCHEMA],
    })
      .overrideComponent(CalendarDayComponent, {
        remove: { imports: [DaySlotItemComponent] },
        add: { imports: [TestDaySlotItemComponent] },
      })
      .compileComponents();
  });

  beforeEach(() => {
    fixture = TestBed.createComponent(CalendarDayComponent);
    component = fixture.componentInstance;
    fixture.componentRef.setInput('$space', { id: 'test-space' });
    fixture.componentRef.setInput('$weekday', { id: 'test-wd' });
    fixture.detectChanges();
  });

  it('should create', () => {
    expect(component).toBeTruthy();
  });

  it('renders a slot emitted after the day component was created', () => {
    const title = 'Shared bill payment';
    fixture.componentRef.setInput('$weekday', {
      day: {
        date: new Date(2026, 8, 18),
        dateID: '2026-09-18',
        slots$: of([
          {
            slot: { id: 'due', repeats: 'once', start: { date: '2026-09-18' } },
            title,
            repeats: 'once',
            timing: { start: { date: '2026-09-18' } },
            happening: {
              id: 'due-1',
              space: { id: 'space-1' },
              brief: { title, type: 'single', status: 'active' },
            },
          },
        ]),
        $isLoading: signal(false),
        $scheduleState: signal(undefined),
      },
    });

    fixture.detectChanges();

    expect(fixture.nativeElement.textContent).toContain(title);
    expect(fixture.nativeElement.textContent).not.toContain('Nothing scheduled');
  });
});
