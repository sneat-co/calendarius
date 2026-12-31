import { ComponentFixture, TestBed } from '@angular/core/testing';
import { PopoverController } from '@ionic/angular';
import { CalendarNavService } from '../../../../services';
import { CONTACTUS_SPACE_SERVICE } from '@sneat/extension-contactus-contract';
import { SOURCE_LINKED_DATE_TASK_NAVIGATOR } from '@sneat/extension-calendarius-contract';
import { of } from 'rxjs';
import { ClassName } from '@sneat/ui';
import { ErrorLogger } from '@sneat/core';
import { SpaceNavService } from '@sneat/space-services';

import { DaySlotItemComponent } from './day-slot-item.component';

describe('ActivityItemComponent', () => {
  let component: DaySlotItemComponent;
  let fixture: ComponentFixture<DaySlotItemComponent>;
  const navigateToSourceLinkedDateTask = vi.fn().mockResolvedValue(true);
  const navigateToHappeningPage = vi.fn();
  const navigateForwardToSpacePage = vi.fn().mockResolvedValue(true);

  beforeEach(async () => {
    await TestBed.configureTestingModule({
      imports: [DaySlotItemComponent],
      providers: [
        {
          provide: ErrorLogger,
          useValue: { logError: vi.fn(), logErrorHandler: () => vi.fn() },
        },
        {
          provide: SpaceNavService,
          useValue: { navigateForwardToSpacePage },
        },
        { provide: PopoverController, useValue: {} },
        { provide: CalendarNavService, useValue: { navigateToHappeningPage } },
        {
          provide: SOURCE_LINKED_DATE_TASK_NAVIGATOR,
          useValue: { navigateToSourceLinkedDateTask },
        },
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
  });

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

  it.each([
    ['dismissed', true],
    ['schedule-saved', false],
  ] as const)('announces a removed row if the editor returned %s (already disconnected: %s)', async (role, removeFirst) => {
    const announceRemoval = vi.fn();
    fixture.componentRef.setInput('dateID', '2027-02-03');
    fixture.componentRef.setInput('feedback', { announceRemoval });
    const trigger: HTMLElement = fixture.nativeElement.querySelector('.slot-actions');
    trigger.tabIndex = 0;
    const create = vi.fn().mockResolvedValue({
      style: { setProperty: vi.fn() },
      present: async () => undefined,
      onDidDismiss: async () => ({ role: 'editing' }),
    });
    Object.assign(TestBed.inject(PopoverController), { create });
    const event = new MouseEvent('click');
    Object.defineProperty(event, 'currentTarget', { value: trigger });
    await component['showContextMenu'](event);
    const { editorClosed } = create.mock.calls[0][0].componentProps;
    if (removeFirst) {
      fixture.destroy();
    }
    editorClosed(role);
    if (!removeFirst) {
      expect(document.activeElement).toBe(trigger);
      fixture.destroy();
    }
    expect(announceRemoval).toHaveBeenCalledWith(
      'test-space', '2027-02-03', 'This item is no longer shown on this day.',
    );
    expect(announceRemoval).toHaveBeenCalledOnce();
  });

  it('renders a date-only source task as a todo and navigates through the generic source registry', async () => {
    fixture.componentRef.setInput('$slotContext', {
      slot: { id: 'due', start: { date: '2026-09-30' }, repeats: 'once' },
      timing: { start: { date: '2026-09-30' } },
      happening: {
        id: 'due-task',
        space: { id: 'test-space' },
        dbo: {
          type: 'single', status: 'active', kind: 'task', title: 'Pay electricity bill',
          slots: {},
          sourceLinkedDateTask: {
            revision: 1,
            source: { namespace: 'debtus', ownerSpaceID: 'test-space', recordID: 'bill1', lineID: 'share1' },
            state: 'active', actionID: 'open-source', actionDisposition: 'navigate',
          },
          related: { debtus: { sourceObligations: { bill1: { rolesToItem: { source: {} } } } } },
        },
      },
      title: 'Pay electricity bill', repeats: 'once',
    });
    fixture.detectChanges();
    expect(fixture.nativeElement.textContent).toContain('To do');
    expect(fixture.nativeElement.querySelector('ion-item').getAttribute('aria-label')).toBe('To do: Pay electricity bill');
    expect(fixture.nativeElement.querySelector('ion-button[title="Actions"]')).toBeNull();
    fixture.nativeElement.querySelector('ion-item').click();
    await fixture.whenStable();
    expect(navigateToSourceLinkedDateTask).toHaveBeenCalledOnce();
    expect(navigateToHappeningPage).not.toHaveBeenCalled();
  });

  it('opens an ordinary happening at a URL with the shown space type', async () => {
    fixture.componentRef.setInput('$space', {
      id: 'test-space',
      type: 'company',
    });
    fixture.detectChanges();
    fixture.nativeElement.querySelector('ion-item').click();
    await fixture.whenStable();
    expect(navigateForwardToSpacePage).toHaveBeenCalledWith(
      { id: 'test-space', type: 'company' },
      'happening/test-happening',
      expect.anything(),
    );
  });

  it('opens a moved occurrence by its original date', async () => {
    fixture.componentRef.setInput('$space', { id: 'test-space', type: 'family' });
    fixture.componentRef.setInput('dateID', '2027-01-07');
    fixture.componentRef.setInput('$slotContext', {
      slot: { id: 'slot1' }, timing: { start: { time: '12:00' } },
      happening: { id: 'h1', space: { id: 'test-space', type: 'family' } },
      movedHere: {
        happeningID: 'h1', slotID: 'slot1', originalDate: '2027-01-05', timeZone: 'Europe/Dublin',
        start: { date: '2027-01-07', time: '12:00' }, end: { date: '2027-01-07', time: '13:00' },
      },
    });
    fixture.detectChanges();
    fixture.nativeElement.querySelector('ion-item').click();
    await fixture.whenStable();
    expect(navigateForwardToSpacePage).toHaveBeenCalledWith(
      expect.anything(), 'happening/h1',
      { state: expect.objectContaining({
        calendarOccurrence: expect.objectContaining({ originalDate: '2027-01-05', currentDate: '2027-01-07' }),
      }) },
    );
  });
});
