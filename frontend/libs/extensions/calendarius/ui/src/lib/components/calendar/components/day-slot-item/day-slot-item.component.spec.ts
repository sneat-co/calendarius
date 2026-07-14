import { ComponentFixture, TestBed, waitForAsync } from '@angular/core/testing';
import { PopoverController } from '@ionic/angular/standalone';
import { CalendarNavService } from '../../../../services';
import { CONTACTUS_SPACE_SERVICE } from '@sneat/extension-contactus-contract';
import { of } from 'rxjs';
import { ClassName } from '@sneat/ui';
import { ErrorLogger } from '@sneat/core';
import { SpaceNavService } from '@sneat/space-services';

import { DaySlotItemComponent } from './day-slot-item.component';

describe('ActivityItemComponent', () => {
  let component: DaySlotItemComponent;
  let fixture: ComponentFixture<DaySlotItemComponent>;

  beforeEach(waitForAsync(async () => {
    await TestBed.configureTestingModule({
      imports: [DaySlotItemComponent],
      providers: [
        {
          provide: ErrorLogger,
          useValue: { logError: vi.fn(), logErrorHandler: () => vi.fn() },
        },
        {
          provide: SpaceNavService,
          useValue: { navigateForwardToSpacePage: vi.fn() },
        },
        { provide: PopoverController, useValue: {} },
        { provide: CalendarNavService, useValue: {} },
      ],
    })
      .overrideComponent(DaySlotItemComponent, {
        set: {
          providers: [
            { provide: ClassName, useValue: 'DaySlotItemComponent' },
            {
              provide: CONTACTUS_SPACE_SERVICE,
              useValue: { watchContactBriefs: () => of([]) },
            },
          ],
        },
      })
      .compileComponents();
  }));

  beforeEach(() => {
    fixture = TestBed.createComponent(DaySlotItemComponent);
    component = fixture.componentInstance;
    fixture.componentRef.setInput('$slotContext', {
      slot: { id: 'test-slot' },
      timing: { start: { time: '10:00' } },
      happening: { id: 'test-happening', space: { id: 'test-space' } },
      title: 'Test Slot',
      repeats: 'weekly',
    });
    fixture.componentRef.setInput('$space', { id: 'test-space' });
    fixture.detectChanges();
  });

  it('should create', () => {
    expect(component).toBeTruthy();
  });
});
