import { TestBed } from '@angular/core/testing';
import { SneatApiService } from '@sneat/api';
import { of } from 'rxjs';
import { describe, expect, it, vi } from 'vitest';
import { ResponsibilityService } from './responsibility.service';

describe('ResponsibilityService', () => {
  it('uses the responsibility HTTPS routes', () => {
    const api = { post: vi.fn(() => of({})), get: vi.fn(() => of([])) };
    TestBed.configureTestingModule({
      providers: [
        ResponsibilityService,
        { provide: SneatApiService, useValue: api },
      ],
    });
    const service = TestBed.inject(ResponsibilityService);
    const create = { spaceID: 'home', requestID: 'create', spec: {} } as never;
    const complete = { spaceID: 'home', requestID: 'done', ref: {} } as never;

    service.createScheduledResponsibility(create).subscribe();
    service
      .listResponsibilityOccurrences(
        'home',
        'happening',
        '2026-09-01T00:00:00Z',
        '2026-09-30T00:00:00Z',
      )
      .subscribe();
    service.completeResponsibilityOccurrence(complete).subscribe();

    expect(api.post).toHaveBeenNthCalledWith(
      1,
      'responsibilities/create',
      create,
    );
    expect(api.get).toHaveBeenCalledWith(
      'responsibilities/occurrences?spaceID=home&happeningID=happening&from=2026-09-01T00%3A00%3A00Z&to=2026-09-30T00%3A00%3A00Z',
    );
    expect(api.post).toHaveBeenNthCalledWith(
      2,
      'responsibilities/complete',
      complete,
    );
  });
});
