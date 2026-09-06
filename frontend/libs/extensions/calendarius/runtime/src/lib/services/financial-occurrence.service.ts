import { Injectable, inject } from '@angular/core';
import { SneatApiService } from '@sneat/api';
import {
  IFinancialOccurrenceQuery,
  IFinancialOccurrenceQueryResponse,
  IFinancialOccurrenceService,
  parseFinancialOccurrenceQueryResponse,
} from '@sneat/extension-calendarius-contract';
import { Observable, map } from 'rxjs';

/** Calendarius-owned authenticated transport for financial source projections. */
@Injectable()
export class FinancialOccurrenceService implements IFinancialOccurrenceService {
  private readonly sneatApiService = inject(SneatApiService);

  listFinancialOccurrences(
    query: IFinancialOccurrenceQuery,
  ): Observable<IFinancialOccurrenceQueryResponse> {
    return this.sneatApiService
      .post<unknown>('happenings/financial_occurrences', query)
      .pipe(map(parseFinancialOccurrenceQueryResponse));
  }
}
