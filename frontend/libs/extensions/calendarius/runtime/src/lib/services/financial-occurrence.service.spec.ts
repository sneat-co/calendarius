import { TestBed } from '@angular/core/testing';
import { SneatApiService } from '@sneat/api';
import { firstValueFrom, of } from 'rxjs';
import { FinancialOccurrenceService } from './financial-occurrence.service';

describe('FinancialOccurrenceService', () => {
  it('posts the bounded owner query and preserves the opaque occurrence ID', async () => {
    const api = {
      post: vi.fn(() =>
        of({
          hasMore: false,
          occurrences: [
            {
              happeningID: 'electricity',
              occurrenceID: 'month:2026-09',
              periodStartDate: '2026-09-01',
              periodEndDate: '2026-09-30',
              title: 'Electricity',
              priceID: 'monthly-price',
              priceRevision: 2,
              currency: 'EUR',
              expectedMinor: 12000,
              pricingAvailability: 'available',
            },
          ],
        }),
      ),
    };
    TestBed.configureTestingModule({
      providers: [
        FinancialOccurrenceService,
        { provide: SneatApiService, useValue: api },
      ],
    });
    const service = TestBed.inject(FinancialOccurrenceService);
    const query = {
      spaceID: 'space-1',
      fromDate: '2026-09-01',
      toDate: '2026-09-30',
    };

    const result = await firstValueFrom(service.listFinancialOccurrences(query));

    expect(api.post).toHaveBeenCalledWith(
      'happenings/financial_occurrences',
      query,
    );
    expect(result.occurrences[0]?.occurrenceID).toBe('month:2026-09');
  });
});
