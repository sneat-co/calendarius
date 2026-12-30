import { CUSTOM_ELEMENTS_SCHEMA, Injector, signal } from '@angular/core';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { ErrorLogger, IErrorLogger } from '@sneat/core';
import { ContactsSelectorService } from '@sneat/extension-contactus-ui';
import { SpaceNavService } from '@sneat/space-services';
import { ClassName } from '@sneat/ui';
import { AlertController, PopoverController } from '@ionic/angular';
import { of } from 'rxjs';
import { CalendarDay, ICalendarDayInput } from '../../../../services/calendar-day';
import { CalendarDayService } from '../../../../services/calendar-day.service';
import { groupRecurringSlotsByWeekday } from '../../../../services/calendar-types';
import { HappeningService } from '../../../../services/happening.service';
import { HappeningSlotModalService } from '../../../happening-slot-form/happening-slot-modal.service';
import { SlotContextMenuComponent } from './slot-context-menu.component';

describe('SlotContextMenuComponent', () => {
  let component: SlotContextMenuComponent;
  let fixture: ComponentFixture<SlotContextMenuComponent>;

  beforeEach(async () => {
    await TestBed.configureTestingModule({
      imports: [SlotContextMenuComponent],
      providers: [
        { provide: ClassName, useValue: 'SlotContextMenuComponent' },
        {
          provide: ErrorLogger,
          useValue: { logError: vi.fn(), logErrorHandler: () => vi.fn() },
        },
        {
          provide: SpaceNavService,
          useValue: { navigateForwardToSpacePage: vi.fn() },
        },
        { provide: AlertController, useValue: { create: vi.fn() } },
        {
          provide: PopoverController,
          useValue: { dismiss: vi.fn(() => Promise.resolve()) },
        },
        {
          provide: HappeningService,
          useValue: {
            deleteSlot: vi.fn(() => of({})),
            cancelHappening: vi.fn(() => of({})),
            revokeHappeningCancellation: vi.fn(() => of({})),
            cancelAdjustment: vi.fn(() => of({})),
            getSlotTiming: vi.fn(() => of({ revision: 'original', canRestore: true })),
            saveSlotTiming: vi.fn(() => of(undefined)),
            addParticipant: vi.fn(() => of(undefined)),
            removeParticipant: vi.fn(() => of(undefined)),
          },
        },
        {
          provide: HappeningSlotModalService,
          useValue: { editSingleHappeningSlot: vi.fn(() => Promise.resolve()) },
        },
        {
          provide: ContactsSelectorService,
          useValue: { selectMultipleContacts: vi.fn() },
        },
      ],
      schemas: [CUSTOM_ELEMENTS_SCHEMA],
    })
      .overrideComponent(SlotContextMenuComponent, {
        set: { imports: [], schemas: [CUSTOM_ELEMENTS_SCHEMA], template: '' },
      })
      .compileComponents();
    fixture = TestBed.createComponent(SlotContextMenuComponent);
    component = fixture.componentInstance;
    fixture.componentRef.setInput('$space', { id: 'test-space' });
    // Zoneless: drain the async work the component scheduled during
    // construction/first CD, which zone.js used to flush for us.
    await fixture.whenStable();
  });

  it('should create', () => {
    expect(component).toBeTruthy();
  });

  it('opens the Splitus draft with only the explicitly selected occurrence identifiers', async () => {
    const space = { id: 'space1', type: 'family' };
    fixture.componentRef.setInput('$space', space);
    fixture.componentRef.setInput('dateID', '2027-01-03');
    fixture.componentRef.setInput('slotContext', {
      slot: { id: 'slot1' },
      happening: { id: 'happening1', space, dbo: { title: 'Private title' } },
      title: 'Private text',
    });
    const nav = TestBed.inject(SpaceNavService);
    expect(nav.navigateForwardToSpacePage).not.toHaveBeenCalled();
    await (component as unknown as { splitExpense(event: Event): Promise<void> }).splitExpense(new Event('click'));
    expect(nav.navigateForwardToSpacePage).toHaveBeenCalledWith(space, 'new-bill', {
      queryParams: {
        source: 'calendarius', happeningID: 'happening1', occurrenceDate: '2027-01-03', slotID: 'slot1',
      },
    });
  });

  it.each(['single', 'recurring'] as const)('opens a %s projected with an ID-only Space reference', async (type) => {
    const space = { id: 'space1', type: 'family' };
    const source = { id: space.id };
    const brief = { title: 'Sunday lunch', status: 'active', kind: 'activity', type };
    const slot = {
      repeats: type === 'single' ? 'once' : 'weekly',
      start: { time: '12:00', ...(type === 'single' ? { date: '2027-07-04' } : {}) }, end: { time: '13:00' },
      ...(type === 'recurring' ? { weekdays: ['su'] } : {}),
    };
    const recurring = groupRecurringSlotsByWeekday({
      id: space.id, space: source, dbo: { recurringHappenings: type === 'recurring'
        ? { h1: { ...brief, slots: { s1: slot } } } : {} },
    } as Parameters<typeof groupRecurringSlotsByWeekday>[0]);
    const inputs = signal<readonly ICalendarDayInput[]>([{
      spaceID: space.id, $recurringSlots: signal(recurring), recurringSlots$: of(recurring),
      watchDatedSingles: () => of({ happenings: type === 'single'
        ? [{ id: 'h1', space: source, dbo: { ...brief, kind: 'activity', status: 'active', slots: { s1: { ...slot, repeats: 'once' } } } }]
        : [] }),
    }]);
    const day = new CalendarDay(
      new Date(2027, 6, 4), TestBed.inject(Injector), inputs,
      TestBed.inject<IErrorLogger>(ErrorLogger),
      { watchSpaceDay: () => of({ id: 'day', dbo: null }) } as unknown as CalendarDayService,
    );
    TestBed.tick();
    const projected = day.slots?.[0];
    day.destroy();
    expect(projected?.happening.space).toEqual({ id: 'space1' });

    fixture.componentRef.setInput('$space', space);
    fixture.componentRef.setInput('dateID', '2027-07-04');
    fixture.componentRef.setInput('slotContext', projected);
    await component['edit'](new Event('click'), type === 'single' ? 'one-off' : 'single');
    const edit = TestBed.inject(HappeningSlotModalService).editSingleHappeningSlot;
    expect(edit).toHaveBeenCalledOnce();
    expect(vi.mocked(edit).mock.calls[0][1].space).toEqual(space);
    await component['splitExpense'](new Event('click'));
    expect(TestBed.inject(SpaceNavService).navigateForwardToSpacePage).toHaveBeenCalledWith(
      space, 'new-bill', { queryParams: { source: 'calendarius', happeningID: 'h1', occurrenceDate: '2027-07-04', slotID: 's1' } },
    );
    expect(projected?.happening.space).toEqual({ id: 'space1' });
  });

  it('rejects an explicit conflicting Space type even when the IDs match', async () => {
    selectSeries();
    const selected = component.slotContext();
    if (!selected) {
      throw new Error('Expected a selected occurrence');
    }
    fixture.componentRef.setInput('slotContext', {
      ...selected, happening: { ...selected.happening, space: { id: 'space1', type: 'team' } },
    });
    await component['edit'](new Event('click'), 'series');
    await component['splitExpense'](new Event('click'));
    expect(TestBed.inject(HappeningSlotModalService).editSingleHappeningSlot).not.toHaveBeenCalled();
    expect(TestBed.inject(SpaceNavService).navigateForwardToSpacePage).not.toHaveBeenCalled();
  });

  it('does not open a draft for an occurrence from another Space', async () => {
    fixture.componentRef.setInput('$space', { id: 'space1', type: 'family' });
    fixture.componentRef.setInput('dateID', '2027-01-03');
    fixture.componentRef.setInput('slotContext', {
      slot: { id: 'slot1' }, happening: { id: 'happening2', space: { id: 'space2', type: 'family' } },
    });
    await (component as unknown as { splitExpense(event: Event): Promise<void> }).splitExpense(new Event('click'));
    expect(TestBed.inject(SpaceNavService).navigateForwardToSpacePage).not.toHaveBeenCalled();
  });

  it('does not open a draft for a canceled brief-only happening', async () => {
    const space = { id: 'space1', type: 'family' };
    fixture.componentRef.setInput('$space', space);
    fixture.componentRef.setInput('dateID', '2027-01-03');
    fixture.componentRef.setInput('slotContext', {
      slot: { id: 'slot1' }, happening: { id: 'happening1', space, brief: { status: 'canceled' } },
    });
    await (component as unknown as { splitExpense(event: Event): Promise<void> }).splitExpense(new Event('click'));
    expect(TestBed.inject(SpaceNavService).navigateForwardToSpacePage).not.toHaveBeenCalled();
  });
  function selectSeries(canceled = false): void {
    const space = { id: 'space1', type: 'family' };
    fixture.componentRef.setInput('$space', space);
    fixture.componentRef.setInput('dateID', '2027-07-04');
    fixture.componentRef.setInput('slotContext', {
      slot: { id: 'slot1', repeats: 'weekly' },
      happening: { id: 'h1', space, brief: { type: 'recurring', kind: 'activity', status: 'active' } },
      wd: 'su',
      ...(canceled ? { adjustment: { canceled: {} } } : {}),
    });
  }

  it('opens the weekly editor from an individually canceled occurrence', async () => {
    selectSeries(true);
    const event = new Event('click');
    await component['edit'](event, 'single');
    const service = TestBed.inject(HappeningSlotModalService);
    expect(service.editSingleHappeningSlot).not.toHaveBeenCalled();
    await component['edit'](event, 'series');
    expect(service.editSingleHappeningSlot).toHaveBeenCalledOnce();
    expect(vi.mocked(service.editSingleHappeningSlot).mock.calls[0][2]?.editMode).toBe('series');
  });

  it('cancels and restores only the keyed occurrence', async () => {
    selectSeries();
    const expected = { spaceID: 'space1', happeningID: 'h1', slotID: 'slot1', date: '2027-07-04', weekday: 'su' };
    const service = TestBed.inject(HappeningService);
    await component.markCanceled(new Event('click'), 'slot');
    expect(service.cancelHappening).toHaveBeenCalledWith(expected);
    component['$happeningState'].set(undefined);
    selectSeries(true);
    component.revokeCancellation(new Event('click'));
    expect(service.revokeHappeningCancellation).toHaveBeenCalledWith(expected);
  });

  function selectMovedLesson(canceled = false): void {
    selectSeries();
    fixture.componentRef.setInput('dateID', '2027-02-03');
    const start = { date: '2027-02-03', time: '12:00' };
    const end = { date: '2027-02-03', time: '13:00' };
    fixture.componentRef.setInput('slotContext', {
      ...component.slotContext(),
      timing: { start, end },
      movedHere: {
        happeningID: 'h1', slotID: 'slot1', originalDate: '2027-01-03',
        start, end, timeZone: 'Europe/Dublin', ...(canceled ? { canceled: true } : {}),
      },
    });
  }

  it('uses the original day to edit, cancel and reinstate a moved lesson', async () => {
    selectMovedLesson();
    expect(component['shownOccurrenceDate']()?.toISOString()).toBe('2027-02-03T00:00:00.000Z');
    expect(component['occurrenceDate']()?.toISOString()).toBe('2027-01-03T00:00:00.000Z');
    expect(component['occurrenceTiming']()?.start?.time).toBe('12:00');
    const event = new Event('click');
    await component['edit'](event, 'single');
    const edit = TestBed.inject(HappeningSlotModalService).editSingleHappeningSlot;
    expect(edit).toHaveBeenCalledWith(
      event, expect.objectContaining({ id: 'h1' }),
      expect.objectContaining({ dateID: '2027-01-03', editMode: 'single' }),
      expect.objectContaining({ id: 'slot1' }),
      undefined,
    );
    const service = TestBed.inject(HappeningService);
    const target = { spaceID: 'space1', happeningID: 'h1', slotID: 'slot1', date: '2027-01-03' };
    await component.markCanceled(event, 'slot');
    expect(service.cancelHappening).toHaveBeenCalledWith(expect.objectContaining(target));
    component['$happeningState'].set(undefined);
    selectMovedLesson(true);
    expect(component.isCancelled).toBe(true);
    component.revokeCancellation(event);
    expect(service.revokeHappeningCancellation).toHaveBeenCalledWith(expect.objectContaining(target));
  });

  it.each(['unchanged', 'another day', 'another time'])(
    'restores a move only when the original key and frozen timing still match (%s)',
    (change) => {
      selectMovedLesson();
      const service = TestBed.inject(HappeningService);
      const target = { spaceID: 'space1', happeningID: 'h1', slotID: 'slot1', date: '2027-01-03' };
      vi.mocked(service.getSlotTiming).mockReturnValueOnce(of({
        ...target, revision: 'latest', canRestore: true,
        date: change === 'another day' ? '2027-01-10' : target.date,
        schedule: {
          startDate: '2027-02-03', startTime: '12:00',
          endDate: '2027-02-03', endTime: change === 'another time' ? '13:30' : '13:00',
        },
      }));
      component['cancelAdjustment'](new Event('click'));
      expect(service.getSlotTiming).toHaveBeenCalledWith(target);
      if (change === 'unchanged') {
        expect(service.saveSlotTiming).toHaveBeenCalledWith({ ...target, revision: 'latest', restore: true });
      } else {
        expect(service.saveSlotTiming).not.toHaveBeenCalled();
        expect(component['adjustmentError']()).toContain('Close and reopen');
      }
    },
  );

  it('requires confirmation before canceling the entire series', async () => {
    selectSeries();
    const create = vi.mocked(TestBed.inject(AlertController).create);
    const dialog = (role: string) => ({
      present: async () => undefined,
      onDidDismiss: async () => ({ role }),
    }) as HTMLIonAlertElement;
    create.mockResolvedValueOnce(dialog('cancel'));
    const service = TestBed.inject(HappeningService);
    await component.markCanceled(new Event('click'), 'whole');
    expect(service.cancelHappening).not.toHaveBeenCalled();
    create.mockResolvedValueOnce(dialog('confirm'));
    await component.markCanceled(new Event('click'), 'whole');
    expect(service.cancelHappening).toHaveBeenCalledWith({ spaceID: 'space1', happeningID: 'h1' });
    component['$happeningState'].set(undefined);
    component.revokeCancellation(new Event('click'));
    expect(service.revokeHappeningCancellation).toHaveBeenCalledWith({ spaceID: 'space1', happeningID: 'h1' });
  });

  it('dismisses the popover as editing before handing focus to the modal', async () => {
    selectMovedLesson();
    const editorClosed = vi.fn();
    fixture.componentRef.setInput('editorClosed', editorClosed);
    await component['edit'](new Event('click'), 'single');
    const dismiss = vi.mocked(TestBed.inject(PopoverController).dismiss);
    const edit = vi.mocked(TestBed.inject(HappeningSlotModalService).editSingleHappeningSlot);
    expect(dismiss).toHaveBeenCalledWith(undefined, 'editing');
    expect(dismiss.mock.invocationCallOrder[0]).toBeLessThan(edit.mock.invocationCallOrder[0]);
    expect(edit.mock.calls[0][4]).toBe(editorClosed);
  });

  it.each(['unchanged', 'another time', 'concurrent move', 'different original date'])(
    'restores only the shown time adjustment (%s)',
    (change) => {
    selectSeries();
    const selected = component.slotContext();
    if (!selected) {
      throw new Error('Expected a selected occurrence');
    }
    fixture.componentRef.setInput('slotContext', {
      ...selected, adjustment: { adjustment: {
        repeats: 'once', start: { time: '12:15' }, end: { time: '13:15' },
      } },
    });
    const service = TestBed.inject(HappeningService);
    const concurrentMove = change === 'concurrent move';
    const movedDate = concurrentMove ? '2027-07-07' : '';
    const adjustment = {
      startDate: movedDate, startTime: '12:15', endDate: movedDate,
      endTime: change === 'another time' ? '13:30' : '13:15',
      durationInMinutes: 0,
    };
    const target = { spaceID: 'space1', happeningID: 'h1', slotID: 'slot1', date: '2027-07-04' };
    vi.mocked(service.getSlotTiming).mockReturnValueOnce(of({
      ...target, date: change === 'different original date' ? '2027-07-11' : target.date,
      revision: 'latest', canRestore: true, adjustment,
      schedule: { ...adjustment, startDate: movedDate || target.date, endDate: movedDate || target.date },
    }));
    component['cancelAdjustment'](new Event('click'));
    expect(service.getSlotTiming).toHaveBeenCalledWith(target);
    if (change !== 'unchanged') {
      expect(service.saveSlotTiming).not.toHaveBeenCalled();
      expect(component['adjustmentError']()).toContain('Close and reopen');
    } else {
      expect(service.saveSlotTiming).toHaveBeenCalledWith({ ...target, revision: 'latest', restore: true });
    }
  });

  it('omits timing restore when only adjustment metadata remains', () => {
    selectSeries();
    const selected = component.slotContext();
    fixture.componentRef.setInput('slotContext', {
      ...selected, adjustment: { adjustment: { repeats: 'once', location: { title: 'Room' } } },
    });
    expect(component['hasTimingAdjustment']()).toBe(false);
    component['cancelAdjustment'](new Event('click'));
    expect(TestBed.inject(HappeningService).getSlotTiming).not.toHaveBeenCalled();
  });

  it('refuses all occurrence mutations when the selected happening is in a different Space', async () => {
    fixture.componentRef.setInput('$space', { id: 'space1', type: 'family' });
    fixture.componentRef.setInput('dateID', '2027-07-04');
    fixture.componentRef.setInput('slotContext', {
      slot: { id: 'slot1', repeats: 'weekly' },
      happening: {
        id: 'happening2', space: { id: 'space2', type: 'family' },
        brief: { type: 'recurring', kind: 'activity', status: 'active' },
      },
    });
    const event = new Event('click');
    await component['edit'](event, 'single');
    await component.delete(event);
    await component.markCanceled(event, 'slot');
    component.revokeCancellation(event);
    component['cancelAdjustment'](event);
    component['assign'](event);
    const contact = { id: 'contact1', brief: { title: 'Pat' }, space: { id: 'space1' } };
    component['onContactAdded'](contact);
    component['onContactRemoved'](contact);
    const mutation = TestBed.inject(HappeningService);
    for (const method of [
      mutation.deleteSlot, mutation.cancelHappening, mutation.revokeHappeningCancellation,
      mutation.cancelAdjustment, mutation.addParticipant, mutation.removeParticipant,
    ]) {
      expect(method).not.toHaveBeenCalled();
    }
    expect(TestBed.inject(HappeningSlotModalService).editSingleHappeningSlot).not.toHaveBeenCalled();
    expect(TestBed.inject(ContactsSelectorService).selectMultipleContacts).not.toHaveBeenCalled();
  });
});
