import { Injectable, inject } from '@angular/core';
import { SneatApiService } from '@sneat/api';
import {
  ICompleteResponsibilityOccurrenceRequest,
  ICreateScheduledResponsibilityRequest,
  IResponsibilityCompletionMutation,
  IResponsibilityOccurrence,
  IScheduledResponsibilityMutation,
} from '@sneat/extension-calendarius-contract';
import { Observable } from 'rxjs';

@Injectable({ providedIn: 'root' })
export class ResponsibilityService {
  private readonly sneatApiService = inject(SneatApiService);

  createScheduledResponsibility(
    request: ICreateScheduledResponsibilityRequest,
  ): Observable<IScheduledResponsibilityMutation> {
    return this.sneatApiService.post<IScheduledResponsibilityMutation>(
      'responsibilities/create',
      request,
    );
  }

  listResponsibilityOccurrences(
    spaceID: string,
    happeningID: string,
    from: string,
    to: string,
  ): Observable<IResponsibilityOccurrence[]> {
    const query = new URLSearchParams({ spaceID, happeningID, from, to });
    return this.sneatApiService.get<IResponsibilityOccurrence[]>(
      `responsibilities/occurrences?${query.toString()}`,
    );
  }

  completeResponsibilityOccurrence(
    request: ICompleteResponsibilityOccurrenceRequest,
  ): Observable<IResponsibilityCompletionMutation> {
    return this.sneatApiService.post<IResponsibilityCompletionMutation>(
      'responsibilities/complete',
      request,
    );
  }
}
