import { Provider } from '@angular/core';
import {
  FINANCIAL_OCCURRENCE_SERVICE,
  SCHEDULE_NAV_SERVICE,
} from '@sneat/extension-calendarius-contract';
import { FinancialOccurrenceService, ScheduleNavService } from './services';

/**
 * Provides the concrete calendarius services and binds them to the
 * contract injection tokens. Consumed at app bootstrap; other
 * extensions must NOT import this.
 */
export function provideCalendarius(): Provider[] {
  return [
    ScheduleNavService,
    { provide: SCHEDULE_NAV_SERVICE, useExisting: ScheduleNavService },
    FinancialOccurrenceService,
    {
      provide: FINANCIAL_OCCURRENCE_SERVICE,
      useExisting: FinancialOccurrenceService,
    },
  ];
}
