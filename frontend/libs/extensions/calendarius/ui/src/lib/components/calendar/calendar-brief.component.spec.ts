import { CUSTOM_ELEMENTS_SCHEMA } from '@angular/core';
import { ComponentFixture, TestBed } from '@angular/core/testing';
import { ActivatedRoute } from '@angular/router';
import { NavController } from '@ionic/angular';
import { existsSync, readFileSync } from 'node:fs';
import { resolve } from 'node:path';
import { Firestore } from 'firebase/firestore';
import { SneatApiService } from '@sneat/api';
import {
  AuthStatus,
  SneatAuthStateService,
  SneatUserService,
} from '@sneat/auth-core';
import { CONTACTUS_SPACE_SERVICE } from '@sneat/extension-contactus-contract';
import {
  ErrorLogger,
  APP_INFO,
  LOGGER_FACTORY,
  AnalyticsService,
  NgModulePreloaderService,
} from '@sneat/core';
import { SpaceNavService, SpaceService } from '@sneat/space-services';
import { SpaceComponentBaseParams } from '@sneat/space-components';
import { ClassName } from '@sneat/ui';
import { BehaviorSubject, NEVER, of } from 'rxjs';
import { CalendarDayService } from '../../services/calendar-day.service';
import { CalendariusSpaceService } from '../../services/calendarius-space.service';
import { HappeningService } from '../../services/happening.service';
import { CalendarFilterService } from '../calendar-filter.service';
import { CalendarBriefComponent } from './calendar-brief.component';

vi.mock('firebase/firestore');

describe('CalendarBriefComponent', () => {
  const templatePathFromLibraryRoot = resolve(
    process.cwd(),
    'src/lib/components/calendar/calendar-brief.component.html',
  );
  const templatePath = existsSync(templatePathFromLibraryRoot)
    ? templatePathFromLibraryRoot
    : resolve(
        process.cwd(),
        'libs/extensions/calendarius/ui/src/lib/components/calendar/calendar-brief.component.html',
      );
  const template = readFileSync(templatePath, 'utf8');
  let component: CalendarBriefComponent;
  let fixture: ComponentFixture<CalendarBriefComponent>;
  let authStatus$: BehaviorSubject<AuthStatus>;
  let watchCalendarDay: ReturnType<typeof vi.fn>;
  let watchSingles: ReturnType<typeof vi.fn>;
  let watchCalendariusSpace: ReturnType<typeof vi.fn>;
  let watchContactusSpace: ReturnType<typeof vi.fn>;

  beforeEach(async () => {
    authStatus$ = new BehaviorSubject<AuthStatus>('authenticating');
    watchCalendarDay = vi.fn(() => NEVER);
    watchSingles = vi.fn(() => NEVER);
    watchCalendariusSpace = vi.fn(() => NEVER);
    watchContactusSpace = vi.fn(() => NEVER);
    await TestBed.configureTestingModule({
      imports: [CalendarBriefComponent],
      providers: [
        { provide: ClassName, useValue: 'CalendarBriefComponent' },
        {
          provide: ErrorLogger,
          useValue: { logError: vi.fn(), logErrorHandler: () => vi.fn() },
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
            authStatus: authStatus$,
          },
        },
        { provide: NavController, useValue: {} },
        { provide: Firestore, useValue: {} },
        {
          provide: SneatApiService,
          useValue: { post: vi.fn(() => of({})), get: vi.fn(() => of({})) },
        },
        {
          provide: HappeningService,
          useValue: { watchSinglesOnSpecificDay: watchSingles },
        },
        {
          provide: CalendarDayService,
          useValue: { watchSpaceDay: watchCalendarDay },
        },
        {
          provide: CalendariusSpaceService,
          useValue: { watchSpaceModuleRecord: watchCalendariusSpace },
        },
        {
          provide: CONTACTUS_SPACE_SERVICE,
          useValue: {
            watchSpaceModuleRecord: watchContactusSpace,
          },
        },
        CalendarFilterService,
        SpaceComponentBaseParams,
      ],
      schemas: [CUSTOM_ELEMENTS_SCHEMA],
    })
      .overrideComponent(CalendarBriefComponent, {
        set: {
          imports: [],
          schemas: [CUSTOM_ELEMENTS_SCHEMA],
          template: '',
          providers: [],
        },
      })
      .compileComponents();
    fixture = TestBed.createComponent(CalendarBriefComponent);
    component = fixture.componentInstance;
    fixture.componentRef.setInput('$space', { id: 'test-space' });
    // Zoneless: drain the async work the component scheduled during
    // construction/first CD, which zone.js used to flush for us.
    await fixture.whenStable();
  });

  it('should create', () => {
    expect(component).toBeTruthy();
  });

  it('distinguishes the card header from light section headers without Ionic bottom lines', () => {
    expect(template.match(/color="header"/g)).toHaveLength(1);
    expect(template.match(/color="light"/g)).toHaveLength(2);
    expect(template.match(/sneat-card-header/g)).toHaveLength(1);
    expect(template.match(/lines="none"/g)).toHaveLength(5);
    expect(template).not.toContain('lines="full"');
  });

  it('does not start protected space watchers until auth and root-space access succeed', async () => {
    fixture.detectChanges();
    await fixture.whenStable();

    expect(watchCalendariusSpace).not.toHaveBeenCalled();
    expect(watchCalendarDay).not.toHaveBeenCalled();
    expect(watchSingles).not.toHaveBeenCalled();
    expect(watchContactusSpace).not.toHaveBeenCalled();

    authStatus$.next('authenticated');
    fixture.detectChanges();
    await fixture.whenStable();

    expect(watchCalendariusSpace).not.toHaveBeenCalled();
    expect(watchCalendarDay).not.toHaveBeenCalled();
    expect(watchSingles).not.toHaveBeenCalled();
    expect(watchContactusSpace).not.toHaveBeenCalled();

    fixture.componentRef.setInput('$space', {
      id: 'test-space',
      dbo: { type: 'family', userIDs: ['test-user'] },
    });
    fixture.detectChanges();
    await fixture.whenStable();

    expect(watchCalendariusSpace).toHaveBeenCalledWith('test-space');
    expect(watchCalendarDay).toHaveBeenCalledTimes(2);
    expect(watchSingles).toHaveBeenCalledTimes(2);
    expect(watchContactusSpace).toHaveBeenCalledWith('test-space');
  });

  it('exposes a terminal signed-out state instead of leaving day readers loading', async () => {
    const cardState = () =>
      (
        component as unknown as {
          $cardState: () => 'loading' | 'signInRequired' | 'ready';
        }
      ).$cardState();

    fixture.detectChanges();
    await fixture.whenStable();
    expect(cardState()).toBe('loading');

    authStatus$.next('notAuthenticated');
    fixture.detectChanges();
    await fixture.whenStable();
    expect(cardState()).toBe('signInRequired');

    authStatus$.next('authenticated');
    fixture.detectChanges();
    await fixture.whenStable();
    expect(cardState()).toBe('loading');

    fixture.componentRef.setInput('$space', {
      id: 'test-space',
      dbo: { type: 'family', userIDs: ['test-user'] },
    });
    fixture.detectChanges();
    await fixture.whenStable();
    expect(cardState()).toBe('ready');
  });

  it('renders explicit loading and sign-in states before the day sections', () => {
    expect(template).toContain('Loading calendar...');
    expect(template).toContain('Sign in to view calendar.');
  });
});
