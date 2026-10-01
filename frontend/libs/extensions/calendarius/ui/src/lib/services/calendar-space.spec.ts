import { IErrorLogger } from '@sneat/core';
import { CalendarSpace } from './calendar-space';
import { CalendariusSpaceService } from './calendarius-space.service';
import { of, throwError } from 'rxjs';

describe('CalendarSpace', () => {
  it('should create', () => {
    const mockCalendariusSpaceService = {
      watchSpaceModuleRecord: vi.fn(() => of({ id: 'test', dbo: null })),
    } as unknown as CalendariusSpaceService;
    const mockErrorLogger = {
      logError: vi.fn(),
      logErrorHandler: () => vi.fn(),
    } as unknown as IErrorLogger;
    const calendarSpace = new CalendarSpace(
      'test-space',
      mockCalendariusSpaceService,
      mockErrorLogger,
    );
    expect(calendarSpace).toBeTruthy();
    calendarSpace.destroy();
  });

  it('should log an error when watchSpaceModuleRecord fails', () => {
    const mockCalendariusSpaceService = {
      watchSpaceModuleRecord: vi.fn(() =>
        throwError(() => new Error('boom')),
      ),
    } as unknown as CalendariusSpaceService;
    const logErrorHandler = vi.fn();
    const mockErrorLogger = {
      logError: vi.fn(),
      logErrorHandler: vi.fn(() => logErrorHandler),
    } as unknown as IErrorLogger;
    const calendarSpace = new CalendarSpace(
      'test-space',
      mockCalendariusSpaceService,
      mockErrorLogger,
    );
    expect(mockErrorLogger.logErrorHandler).toHaveBeenCalledWith(
      'Failed to watch calendarius space record with ID=test-space',
      { show: false, feedback: false },
    );
    calendarSpace.destroy();
  });
});
