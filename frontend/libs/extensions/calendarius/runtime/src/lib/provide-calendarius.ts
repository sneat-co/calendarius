import { Provider } from '@angular/core';
import {
  FINANCIAL_OCCURRENCE_SERVICE,
  SCHEDULE_NAV_SERVICE,
  SOURCE_LINKED_DATE_TASK_READER,
} from '@sneat/extension-calendarius-contract';
import { HappeningService } from '@sneat/extension-calendarius-ui';
import { FinancialOccurrenceService, ScheduleNavService } from './services';

/**
 * Provides the concrete calendarius services and binds them to the
 * contract injection tokens. Consumed at app bootstrap; other
 * extensions must NOT import this.
 */
export function provideCalendarius(): Provider[] {
  return [
    HappeningService,
    {
      provide: SOURCE_LINKED_DATE_TASK_READER,
      useExisting: HappeningService,
    },
    ScheduleNavService,
    { provide: SCHEDULE_NAV_SERVICE, useExisting: ScheduleNavService },
    FinancialOccurrenceService,
    {
      provide: FINANCIAL_OCCURRENCE_SERVICE,
      useExisting: FinancialOccurrenceService,
    },
  ];
}
