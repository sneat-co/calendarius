import { Provider } from "@angular/core";
import { of } from "rxjs";
import { ActivatedRoute } from "@angular/router";
import { ClassName } from "@sneat/ui";
import { SpaceComponentBaseParams } from "@sneat/space-components";
import {
  APP_INFO,
  LOGGER_FACTORY,
  NgModulePreloaderService,
  AnalyticsService,
} from "@sneat/core";
import { ErrorLogger } from "@sneat/core";
import { SneatUserService } from "@sneat/auth-core";
import { SpaceNavService, SpaceService } from "@sneat/space-services";
import { ScheduleNavService } from "../services";
import {
  HappeningService,
  CalendariusSpaceService,
  HappeningComponentBaseParams,
} from "@sneat/extension-calendarius-ui";

export const mockSneatUserService = {
  user$: of({}),
  currentUserId: "test-user",
};

export const mockSpaceService = {
  watchSpace: vi.fn(() => of({ id: "space-1" })),
  watchSpaceModuleRecord: vi.fn(() => of({})),
  watchSpaceItemByIdWithSpaceRef: vi.fn(() => of({})),
};

export const mockScheduleNavService = {
  goNewHappening: vi.fn(),
  navigateToHappening: vi.fn(),
};

export const mockHappeningService = {
  watchHappeningByID: vi.fn(() => of({})),
  readFinancialAgreementOffer: vi.fn(() => of({})),
  confirmFinancialAgreement: vi.fn(() => of({})),
  revokeFinancialAgreement: vi.fn(() => of({})),
};

export const mockCalendariusSpaceService = {
  watchSpaceModuleRecord: vi.fn(() => of({})),
};

export function provideCalendariusMocks(): Provider[] {
  return [
    { provide: ClassName, useValue: "TestComponent" },
    { provide: SneatUserService, useValue: mockSneatUserService },
    { provide: SpaceService, useValue: mockSpaceService },
    { provide: ScheduleNavService, useValue: mockScheduleNavService },
    { provide: HappeningService, useValue: mockHappeningService },
    { provide: CalendariusSpaceService, useValue: mockCalendariusSpaceService },
    {
      provide: ActivatedRoute,
      useValue: {
        paramMap: of({ get: () => null }),
        queryParamMap: of({ get: () => null }),
        snapshot: {
          paramMap: { get: () => null },
          queryParamMap: { get: () => null },
        },
        params: of({}),
      },
    },
    {
      provide: APP_INFO,
      useValue: { appId: "calendarius", appTitle: "Calendarius" },
    },
    { provide: LOGGER_FACTORY, useValue: { getLogger: () => console } },
    {
      provide: ErrorLogger,
      useValue: { logError: vi.fn(), logErrorHandler: () => vi.fn() },
    },
    { provide: AnalyticsService, useValue: { logEvent: vi.fn() } },
    {
      provide: SpaceNavService,
      useValue: { navigateForwardToSpacePage: vi.fn() },
    },
    { provide: NgModulePreloaderService, useValue: { preload: vi.fn() } },
    SpaceComponentBaseParams,
    HappeningComponentBaseParams,
  ];
}
