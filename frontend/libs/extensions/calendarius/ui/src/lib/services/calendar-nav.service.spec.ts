import { TestBed } from '@angular/core/testing';
import { CalendarNavService } from './calendar-nav.service';
import { ErrorLogger } from '@sneat/core';
import { SpaceNavService } from '@sneat/space-services';
import { describe, it, expect, beforeEach, vi, Mock } from 'vitest';
import { ISlotUIEvent } from '@sneat/extension-calendarius-contract';

describe('CalendarNavService', () => {
  let service: CalendarNavService;
  let spaceNavServiceMock: Partial<Record<keyof SpaceNavService, Mock>>;
  let errorLoggerMock: Partial<Record<keyof ErrorLogger, Mock>>;

  beforeEach(() => {
    spaceNavServiceMock = {
      navigateForwardToSpacePage: vi.fn().mockResolvedValue(true),
    };
    errorLoggerMock = {
      logErrorHandler: vi.fn().mockReturnValue(() => {
        /* noop */
      }),
    };

    TestBed.configureTestingModule({
      providers: [
        CalendarNavService,
        { provide: SpaceNavService, useValue: spaceNavServiceMock },
        { provide: ErrorLogger, useValue: errorLoggerMock },
      ],
    });
    service = TestBed.inject(CalendarNavService);
  });

  it('should be created', () => {
    expect(service).toBeTruthy();
  });

  it('should navigate to happening page', () => {
    const args = {
      slot: {
        happening: {
          id: 'h1',
          space: { id: 's1' },
          title: 'Test Happening',
        },
      },
    } as unknown as ISlotUIEvent;

    service.navigateToHappeningPage(args);

    expect(spaceNavServiceMock.navigateForwardToSpacePage).toHaveBeenCalledWith(
      (args.slot.happening as unknown as { space: unknown }).space,
      'happening/h1',
      {
        state: { happening: args.slot.happening },
      },
    );
  });

  it.each([
    ['moved', '2027-01-09', '2027-01-09', 60, '2027-01-09'],
    ['copied series dates', '2027-01-01', '2027-03-26', 60, '2027-01-08'],
    ['copied start', '2027-01-01', undefined, undefined, '2027-01-08'],
    ['legacy typed move', '2027-01-09', undefined, undefined, '2027-01-09'],
  ])(
    'passes the original and effective date for %s',
    (_, date, end, durationInMinutes, currentDate) => {
      service.navigateToHappeningPage(
        {
          slot: {
            happening: { id: 'school', space: { id: 's' } },
            slot: { id: 's2', start: { date: '2027-01-01' } },
            adjustment: {
              requestIDs: ['move'],
              adjustment: {
                repeats: 'weekly',
                timeZone: 'Europe/Dublin',
                start: { date, time: '11:00' },
                end: { date: end, time: '12:00' },
                durationInMinutes,
              },
            },
          },
        } as unknown as ISlotUIEvent,
        undefined,
        '2027-01-08',
      );
      expect(
        spaceNavServiceMock.navigateForwardToSpacePage,
      ).toHaveBeenCalledWith({ id: 's' }, 'happening/school', {
        state: expect.objectContaining({
          calendarOccurrence: {
            spaceID: 's',
            happeningID: 'school',
            slotID: 's2',
            originalDate: '2027-01-08',
            currentDate,
          },
        }),
      });
    },
  );

  it.each([
    ['2026-10-12', '09:00', '2026-11-23', '11:00', '2026-10-26'],
    ['2026-10-12', '09:00', '2026-10-12', '11:00', '2026-10-12'],
    ['2026-11-01', '00:30', '2026-11-01', '01:30', '2026-11-01'],
    ['2026-11-01', '01:30', '2026-11-01', '02:30', '2026-11-01'],
    ['2026-11-01', '01:30', '2026-11-01', '03:30', '2026-10-26'],
  ])(
    'checks the stored New York endpoint for %s %s to %s %s',
    (date, time, until, finish, currentDate) => {
      const adjustment = {
        start: { date, time },
        end: { date: until, time: finish },
        timeZone: 'America/New_York',
        durationInMinutes: 120,
        repeats: 'weekly' as const,
      };
      service.navigateToHappeningPage(
        {
          slot: {
            happening: { id: 'school', space: { id: 's' } },
            slot: { id: 's2', start: { date: '2026-10-12' } },
            adjustment: { requestIDs: ['move'], adjustment },
          },
        } as unknown as ISlotUIEvent,
        undefined,
        '2026-10-26',
      );
      expect(
        spaceNavServiceMock.navigateForwardToSpacePage,
      ).toHaveBeenCalledWith({ id: 's' }, 'happening/school', {
        state: expect.objectContaining({
          calendarOccurrence: {
            spaceID: 's',
            happeningID: 'school',
            slotID: 's2',
            originalDate: '2026-10-26',
            currentDate,
          },
        }),
      });
    },
  );

  it('takes the space type from the shown space (slots carry only the ID)', () => {
    const happening = { id: 'h1', space: { id: 's1' } };
    service.navigateToHappeningPage(
      { slot: { happening } } as unknown as ISlotUIEvent,
      { id: 's1', type: 'company' },
    );
    expect(spaceNavServiceMock.navigateForwardToSpacePage).toHaveBeenCalledWith(
      { id: 's1', type: 'company' },
      'happening/h1',
      // History state carries the same space as the URL.
      {
        state: {
          happening: { ...happening, space: { id: 's1', type: 'company' } },
        },
      },
    );
  });

  it("keeps the slot's space when the shown space is another one", () => {
    const happening = { id: 'h1', space: { id: 's1' } };
    service.navigateToHappeningPage(
      { slot: { happening } } as unknown as ISlotUIEvent,
      { id: 's2', type: 'family' },
    );
    expect(spaceNavServiceMock.navigateForwardToSpacePage).toHaveBeenCalledWith(
      { id: 's1' },
      'happening/h1',
      { state: { happening } },
    );
  });

  it('should log error when navigation fails', async () => {
    const error = new Error('Navigation failed');
    spaceNavServiceMock.navigateForwardToSpacePage?.mockRejectedValue(error);
    const errorHandler = vi.fn();
    errorLoggerMock.logErrorHandler?.mockReturnValue(errorHandler);

    const args = {
      slot: {
        happening: {
          id: 'h1',
          space: { id: 's1' },
        },
      },
    } as unknown as ISlotUIEvent;

    service.navigateToHappeningPage(args);

    // Wait for the promise to reject
    await new Promise((resolve) => {
      setTimeout(resolve, 0);
    });

    expect(errorLoggerMock.logErrorHandler).toHaveBeenCalledWith(
      'failed to navigate to recurring happening page',
    );
    expect(errorHandler).toHaveBeenCalled();
  });

  it('opens a moved occurrence with its original and new dates', () => {
    spaceNavServiceMock.navigateForwardToSpacePage?.mockResolvedValue(true);
    service.navigateToHappeningPage({
      slot: {
        slot: { id: 'slot1' },
        movedHere: {
          happeningID: 'h1', slotID: 'slot1', originalDate: '2027-01-05', timeZone: 'Europe/Dublin',
          start: { date: '2027-01-07', time: '12:00' }, end: { date: '2027-01-07', time: '13:00' },
        },
        happening: { id: 'h1', space: { id: 's1', type: 'family' } },
      },
    } as unknown as ISlotUIEvent, undefined, '2027-01-05');
    expect(spaceNavServiceMock.navigateForwardToSpacePage).toHaveBeenCalledWith(
      expect.anything(), 'happening/h1',
      { state: expect.objectContaining({
        calendarOccurrence: expect.objectContaining({ originalDate: '2027-01-05', currentDate: '2027-01-07' }),
      }) },
    );
  });
});
