import { CUSTOM_ELEMENTS_SCHEMA } from '@angular/core';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { ActivatedRoute } from '@angular/router';
import { NavController } from '@ionic/angular';
import { Firestore } from 'firebase/firestore';
import { SneatApiService } from '@sneat/api';
import { SneatAuthStateService, SneatUserService } from '@sneat/auth-core';
import {
  ErrorLogger,
  APP_INFO,
  LOGGER_FACTORY,
  AnalyticsService,
  NgModulePreloaderService,
} from '@sneat/core';
import { SpaceNavService, SpaceService } from '@sneat/space-services';
import { SpaceComponentBaseParams } from '@sneat/space-components';
import { ContactsSelectorService } from '@sneat/extension-contactus-ui';
import { CONTACTUS_SPACE_SERVICE } from '@sneat/extension-contactus-contract';
import { ClassName } from '@sneat/ui';
import { of } from 'rxjs';
import { HappeningService } from '../../services/happening.service';
import { HappeningParticipantsComponent } from './happening-participants.component';

vi.mock('firebase/firestore');

describe('HappeningParticipantsComponent', () => {
  let component: HappeningParticipantsComponent;
  let fixture: ComponentFixture<HappeningParticipantsComponent>;
  let logError: ReturnType<typeof vi.fn>;
  let selectMultipleContacts: ReturnType<typeof vi.fn>;
  let addParticipant: ReturnType<typeof vi.fn>;
  let addParticipants: ReturnType<typeof vi.fn>;
  let removeParticipant: ReturnType<typeof vi.fn>;
  let happeningServiceMock: Record<string, unknown>;

  beforeEach(async () => {
    logError = vi.fn();
    selectMultipleContacts = vi.fn();
    addParticipant = vi.fn(() => of({}));
    addParticipants = vi.fn(() => of({}));
    removeParticipant = vi.fn(() => of({}));
    happeningServiceMock = {
      addParticipant,
      addParticipants,
      removeParticipant,
      removeParticipants: vi.fn(() => of({})),
    };
    await TestBed.configureTestingModule({
      imports: [HappeningParticipantsComponent],
      providers: [
        { provide: ClassName, useValue: 'HappeningParticipantsComponent' },
        {
          // The panel watches the contactus space itself so a role badge can
          // name the teacher instead of printing their contact ID.
          provide: CONTACTUS_SPACE_SERVICE,
          useValue: { watchSpaceModuleRecord: () => of(undefined) },
        },
        {
          provide: ErrorLogger,
          useValue: { logError, logErrorHandler: () => vi.fn() },
        },
        {
          provide: ActivatedRoute,
          useValue: {
            paramMap: of({ get: () => null }),
            queryParamMap: of({ get: () => null }),
            queryParams: of({}),
            params: of({}),
            snapshot: {
              paramMap: { get: () => null },
              queryParamMap: { get: () => null },
            },
          },
        },
        { provide: APP_INFO, useValue: { appId: 'test', appTitle: 'Test' } },
        { provide: LOGGER_FACTORY, useValue: { getLogger: () => console } },
        { provide: AnalyticsService, useValue: { logEvent: vi.fn() } },
        {
          provide: SpaceNavService,
          useValue: { navigateForwardToSpacePage: vi.fn() },
        },
        { provide: NgModulePreloaderService, useValue: { preload: vi.fn() } },
        { provide: SpaceService, useValue: {} },
        {
          provide: SneatUserService,
          useValue: {
            user$: of({}),
            userState: of({}),
            userChanged: of(undefined),
            currentUserID: undefined,
          },
        },
        {
          provide: SneatAuthStateService,
          useValue: {
            authState: of({ status: 'notAuthenticated' }),
            authStatus: of('notAuthenticated'),
          },
        },
        { provide: NavController, useValue: {} },
        { provide: Firestore, useValue: {} },
        {
          provide: SneatApiService,
          useValue: { post: vi.fn(() => of({})), get: vi.fn(() => of({})) },
        },
        { provide: HappeningService, useValue: happeningServiceMock },
        {
          provide: ContactsSelectorService,
          useValue: { selectMultipleContacts },
        },
        SpaceComponentBaseParams,
      ],
      schemas: [CUSTOM_ELEMENTS_SCHEMA],
    })
      .overrideComponent(HappeningParticipantsComponent, {
        set: { imports: [], schemas: [CUSTOM_ELEMENTS_SCHEMA], template: '' },
      })
      .compileComponents();
    fixture = TestBed.createComponent(HappeningParticipantsComponent);
    component = fixture.componentInstance;
    fixture.componentRef.setInput('$space', { id: 'test-space' });
    fixture.componentRef.setInput('$happening', {
      id: '',
      space: { id: 'test-space' },
    });
    // Zoneless: drain the async work the component scheduled during
    // construction/first CD, which zone.js used to flush for us.
    await fixture.whenStable();
  });

  it('should create', () => {
    expect(component).toBeTruthy();
  });

  it('logs a failed add-participants through errorLogger instead of alert()', async () => {
    // This environment (happy-dom) has no window.alert to spy on - stub one
    // directly so a regression back to alert(err) still fails the assertion.
    const alertSpy = vi.fn();
    (globalThis as unknown as { alert: typeof alertSpy }).alert = alertSpy;
    const boom = new Error('boom');
    selectMultipleContacts.mockReturnValue(Promise.reject(boom));

    (
      component as unknown as {
        addContact(event: Event, source: string): void;
      }
    ).addContact(new Event('click'), 'test');
    // addContact()'s .then()/.catch() chain is plain-promise, not tracked by
    // Angular's zoneless PendingTasks - whenStable() won't wait for it, so
    // poll instead.
    await vi.waitFor(() =>
      expect(logError).toHaveBeenCalledWith(
        boom,
        'Failed to add participants',
      ),
    );
    expect(alertSpy).not.toHaveBeenCalled();
  });

  // ─── MB-4: the role selector must govern BOTH add paths ───
  //
  // It governed only the "Add" modal. The checkbox next to a contact's name --
  // the control an admin is MOST likely to use for the founder's own use case,
  // "add the teacher contact with the teacher role" -- ignored it silently, and
  // the badge row that would have revealed the loss renders only when somebody
  // holds a named role, so it stayed empty precisely because the role was lost.
  // A control that sits above two lists it does not affect is worse than no
  // control, so both directions are pinned here.
  describe('the role selector reaches both add paths', () => {
    function setRole(role: string): void {
      (
        component as unknown as {
          onRoleForNewContactsChange(r: string): void;
        }
      ).onRoleForNewContactsChange(role);
    }

    function currentRole(): string {
      return (
        component as unknown as { $roleForNewContacts(): string }
      ).$roleForNewContacts();
    }

    function check(id: string, checked: boolean): void {
      (
        component as unknown as {
          onCheckChanged(args: Record<string, unknown>): void;
        }
      ).onCheckChanged({
        event: new Event('click'),
        id,
        checked,
        resolve: vi.fn(),
        reject: vi.fn(),
      });
    }

    beforeEach(() => {
      fixture.componentRef.setInput('$happening', {
        id: 'h1',
        space: { id: 'test-space' },
        brief: { title: 'Thursday guitar' },
        dbo: { title: 'Thursday guitar' },
      });
    });

    it('CHECKBOX path: sends the selected role', () => {
      setRole('teacher');
      check('alice', true);
      expect(addParticipant).toHaveBeenCalledWith(
        expect.objectContaining({
          happeningID: 'h1',
          contact: { id: 'alice', role: 'teacher' },
        }),
      );
    });

    it('CHECKBOX path: sends NO role key when the default is selected', () => {
      check('alice', true);
      const [request] = addParticipant.mock.calls[0];
      expect(JSON.stringify(request.contact)).toBe('{"id":"alice"}');
    });

    it('CHECKBOX path: resets to participant after a successful add', () => {
      setRole('teacher');
      check('alice', true);
      expect(currentRole()).toBe('participant');
    });

    it('CHECKBOX path: unchecking sends no role and does not clear the selection', () => {
      // Unchecking UNLINKS the contact; it does not un-name one of their roles,
      // so sending the selector's value would read as "remove their teacher
      // role" and do something else entirely. And an uncheck must not throw
      // away a role the user picked for their next add.
      setRole('teacher');
      check('alice', false);
      const [request] = removeParticipant.mock.calls[0];
      expect(JSON.stringify(request.contact)).toBe('{"id":"alice"}');
      expect(currentRole()).toBe('teacher');
    });

    it('MODAL path: sends the selected role, and resets afterwards', async () => {
      setRole('organizer');
      selectMultipleContacts.mockImplementation(
        async (args: { onSelected(c: { id: string }[]): Promise<void> }) => {
          await args.onSelected([{ id: 'bob' }]);
        },
      );

      (
        component as unknown as {
          addContact(event: Event, source: string): void;
        }
      ).addContact(new Event('click'), 'test');

      await vi.waitFor(() => expect(addParticipants).toHaveBeenCalled());
      const [request] = addParticipants.mock.calls[0];
      expect(request.contacts).toEqual([{ id: 'bob', role: 'organizer' }]);
      await vi.waitFor(() => expect(currentRole()).toBe('participant'));
    });
  });
});
