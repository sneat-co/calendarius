import { TestBed } from '@angular/core/testing';
import { doc, DocumentReference, Firestore, onSnapshot, where } from 'firebase/firestore';
import { SneatApiService } from '@sneat/api';
import { ErrorLogger, SneatUrlOperationBlocker } from '@sneat/core';
import { firstValueFrom, of } from 'rxjs';
import { CalendarDayService } from './calendar-day.service';

vi.mock('firebase/firestore');

describe('CalendarDayService', () => {
  beforeEach(() => {
    TestBed.configureTestingModule({
      providers: [
        CalendarDayService,
        { provide: SneatUrlOperationBlocker, useValue: { isBlocked: () => false } },
        {
          provide: ErrorLogger,
          useValue: { logError: vi.fn(), logErrorHandler: () => vi.fn() },
        },
        {
          provide: Firestore,
          useValue: { type: 'Firestore', toJSON: () => ({}) },
        },
        {
          provide: SneatApiService,
          useValue: { post: vi.fn(() => of({})), get: vi.fn(() => of({})) },
        },
      ],
    });
  });

  it('should be created', () => {
    expect(TestBed.inject(CalendarDayService)).toBeTruthy();
  });

  it('normalizes a raw destination-only snapshot while preserving the incoming move', async () => {
    const date = '2027-02-03';
    const raw = {
      movedHere: [{
        happeningID: 'lesson', slotID: 'weekly', originalDate: '2027-01-03',
        start: { date, time: '12:00' }, end: { date, time: '13:00' },
        timeZone: 'Europe/Dublin',
      }],
    };
    vi.mocked(doc).mockReturnValueOnce({ id: date } as DocumentReference);
    vi.mocked(onSnapshot).mockImplementationOnce((...args: unknown[]) => {
      const next = args[1] as (snapshot: unknown) => void;
      next({ exists: () => true, data: () => raw });
      return () => undefined;
    });
    const day = await firstValueFrom(TestBed.inject(CalendarDayService).watchSpaceDay({ id: 'space-1' }, date));
    expect(day.dbo).toEqual({ ...raw, happeningAdjustments: {} });
    expect(day.brief).toEqual({ ...raw, id: date, happeningAdjustments: {} });
    expect(raw).not.toHaveProperty('happeningAdjustments');
    expect(onSnapshot).toHaveBeenCalledWith(
      { id: date }, expect.any(Function), expect.any(Function), expect.any(Function),
    );
    expect(where).not.toHaveBeenCalled();
  });
});
