import { CUSTOM_ELEMENTS_SCHEMA } from '@angular/core';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { ErrorLogger } from '@sneat/core';
import { ContactsSelectorService } from '@sneat/extension-contactus-ui';
import { SpaceNavService } from '@sneat/space-services';
import { ClassName } from '@sneat/ui';
import { PopoverController } from '@ionic/angular';
import { of } from 'rxjs';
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
