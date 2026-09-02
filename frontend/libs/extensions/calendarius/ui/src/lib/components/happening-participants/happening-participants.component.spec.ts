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

  beforeEach(async () => {
    logError = vi.fn();
    selectMultipleContacts = vi.fn();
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
        { provide: HappeningService, useValue: {} },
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
});
