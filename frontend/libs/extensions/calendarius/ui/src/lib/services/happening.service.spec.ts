import { TestBed } from '@angular/core/testing';
import { HappeningService, ICreateHappeningRequest } from './happening.service';
import { SneatApiService } from '@sneat/api';
import { ErrorLogger } from '@sneat/core';
import { Firestore } from 'firebase/firestore';
import { of } from 'rxjs';
import { describe, it, expect, beforeEach, vi, Mock } from 'vitest';
import { HappeningStatus, IHappeningContext } from '@sneat/extension-calendarius-contract';

vi.mock('@sneat/space-services', () => ({
  ModuleSpaceItemService: class {
    watchSpaceItemByIdWithSpaceRef = vi.fn();
    watchModuleSpaceItemsWithSpaceRef = vi.fn();
  },
}));

vi.mock('firebase/firestore', () => ({
  Firestore: vi.fn(),
  orderBy: vi.fn(),
}));

describe('HappeningService', () => {
  let service: HappeningService;
  let sneatApiServiceMock: { post: Mock; delete: Mock };
  let errorLoggerMock: { logErrorHandler: Mock };

  beforeEach(() => {
    sneatApiServiceMock = {
      post: vi.fn(),
      delete: vi.fn(),
    };
    errorLoggerMock = {
      logErrorHandler: vi.fn(),
    };

    TestBed.configureTestingModule({
      providers: [
        HappeningService,
        { provide: SneatApiService, useValue: sneatApiServiceMock },
        { provide: ErrorLogger, useValue: errorLoggerMock },
        { provide: Firestore, useValue: {} },
      ],
    });
    service = TestBed.inject(HappeningService);
  });

  it('should be created', () => {
    expect(service).toBeTruthy();
  });

  describe('statusFilter', () => {
    it('should return == operator for single status', () => {
      const filter = HappeningService.statusFilter(['active']);
      expect(filter).toEqual({
        field: 'status',
        operator: '==',
        value: 'active',
      });
    });

    it('should return in operator for multiple statuses', () => {
      const filter = HappeningService.statusFilter([
        'active',
        'canceled' as HappeningStatus,
      ]);
      expect(filter).toEqual({
        field: 'status',
        operator: 'in',
        value: ['active', 'canceled'],
      });
    });
  });

  describe('createHappening', () => {
    it('should trim title and call api', () => {
      const request = {
        happening: {
          title: '  Test Title  ',
          type: 'single',
          slots: {
            s1: {
              repeats: 'once',
              start: { time: '10:00' },
            },
          },
        },
      } as unknown as ICreateHappeningRequest;
      sneatApiServiceMock.post.mockReturnValue(of({}));

      service.createHappening(request).subscribe();

      expect(sneatApiServiceMock.post).toHaveBeenCalledWith(
        'happenings/create_happening',
        expect.objectContaining({
          happening: expect.objectContaining({
            title: 'Test Title',
          }),
        }),
      );
    });

    it('should throw error if single happening has recurring slots', async () => {
      const request = {
        happening: {
          title: 'Test',
          type: 'single',
          slots: {
            s1: { repeats: 'weekly' },
          },
        },
      } as unknown as ICreateHappeningRequest;

      try {
        await new Promise((resolve, reject) => {
          service.createHappening(request).subscribe({
            next: resolve,
            error: reject,
          });
        });
        throw new Error('Should have thrown');
      } catch (err) {
        expect(err).toBe(
          'Single occurrence happening cannot have recurring slots',
        );
      }
    });
  });

  describe('deleteHappening', () => {
    it('should call delete api', () => {
      const happening = {
        id: 'h1',
        space: { id: 's1' },
      } as unknown as IHappeningContext;
      sneatApiServiceMock.delete.mockReturnValue(of({}));

      service.deleteHappening(happening).subscribe();

      expect(sneatApiServiceMock.delete).toHaveBeenCalledWith(
        'happenings/delete_happening',
        undefined,
        expect.objectContaining({
          spaceID: 's1',
          happeningID: 'h1',
        }),
      );
    });
  });

  describe('addParticipants — the role on the wire', () => {
    it('sends a supplied role beside the contact id', () => {
      sneatApiServiceMock.post.mockReturnValue(of({}));

      service
        .addParticipants({
          spaceID: 's1',
          happeningID: 'h1',
          contacts: [{ id: 'alice', role: 'teacher' }],
        })
        .subscribe();

      expect(sneatApiServiceMock.post).toHaveBeenCalledWith(
        'happenings/add_participants',
        {
          spaceID: 's1',
          happeningID: 'h1',
          contacts: [{ id: 'alice', role: 'teacher' }],
        },
      );
    });

    it('sends NO role key when the caller does not set one', () => {
      // The no-migration claim rests on this: the body a caller that never
      // touches roles produces must be byte-identical to the pre-role one, not
      // an explicit "participant" the server would have defaulted anyway.
      sneatApiServiceMock.post.mockReturnValue(of({}));

      service
        .addParticipants({
          spaceID: 's1',
          happeningID: 'h1',
          contacts: [{ id: 'alice' }],
        })
        .subscribe();

      const [, body] = sneatApiServiceMock.post.mock.calls[0];
      expect(JSON.stringify(body)).toBe(
        '{"spaceID":"s1","happeningID":"h1","contacts":[{"id":"alice"}]}',
      );
    });

    it('carries a role through the single-contact convenience method', () => {
      sneatApiServiceMock.post.mockReturnValue(of({}));

      service
        .addParticipant({
          spaceID: 's1',
          happeningID: 'h1',
          contact: { id: 'alice', role: 'organizer' },
        })
        .subscribe();

      expect(sneatApiServiceMock.post).toHaveBeenCalledWith(
        'happenings/add_participants',
        expect.objectContaining({
          contacts: [{ id: 'alice', role: 'organizer' }],
        }),
      );
    });

    it('removes a participant without naming a role', () => {
      // Removal is role-agnostic: it unlinks the ref, it does not un-name a
      // role. A remove that had to match the role would leave a contact
      // stranded the moment their role was edited.
      sneatApiServiceMock.post.mockReturnValue(of({}));

      service
        .removeParticipant({
          spaceID: 's1',
          happeningID: 'h1',
          contact: { id: 'alice' },
        })
        .subscribe();

      expect(sneatApiServiceMock.post).toHaveBeenCalledWith(
        'happenings/remove_participants',
        expect.objectContaining({ contacts: [{ id: 'alice' }] }),
      );
    });
  });

  describe('updateHappeningTags', () => {
    it('posts tags to update_happening_texts, not to a second route', () => {
      sneatApiServiceMock.post.mockReturnValue(of({}));

      service
        .updateHappeningTags({
          spaceID: 's1',
          happeningID: 'h1',
          title: 'Thursday guitar',
          tags: ['guitar'],
        })
        .subscribe();

      expect(sneatApiServiceMock.post).toHaveBeenCalledWith(
        'happenings/update_happening_texts',
        {
          spaceID: 's1',
          happeningID: 'h1',
          title: 'Thursday guitar',
          tags: ['guitar'],
        },
      );
    });

    it('normalises tags with the same rules the server applies', () => {
      // A school typing "Guitar " and one typing "guitar" must end up
      // filterable as the same lesson, and the chips the user saw must be the
      // chips that get stored.
      sneatApiServiceMock.post.mockReturnValue(of({}));

      service
        .updateHappeningTags({
          spaceID: 's1',
          happeningID: 'h1',
          title: 'Thursday guitar',
          tags: [' Guitar ', 'GUITAR', 'Beginner-Group', '  '],
        })
        .subscribe();

      const [, body] = sneatApiServiceMock.post.mock.calls[0];
      expect(body.tags).toEqual(['guitar', 'beginner-group']);
    });

    it('sends an empty list to clear the tags', () => {
      // Distinct from update_happening_texts WITHOUT a tags key, which leaves
      // the stored tags alone — that is what stops a deployed client that only
      // renames a happening from wiping its tags.
      sneatApiServiceMock.post.mockReturnValue(of({}));

      service
        .updateHappeningTags({
          spaceID: 's1',
          happeningID: 'h1',
          title: 'Thursday guitar',
          tags: [],
        })
        .subscribe();

      const [, body] = sneatApiServiceMock.post.mock.calls[0];
      expect(body.tags).toEqual([]);
    });

    it('updateHappeningTexts sends no tags key at all when not asked to', () => {
      sneatApiServiceMock.post.mockReturnValue(of({}));

      service
        .updateHappeningTexts({
          spaceID: 's1',
          happeningID: 'h1',
          title: 'Renamed',
        })
        .subscribe();

      const [, body] = sneatApiServiceMock.post.mock.calls[0];
      expect('tags' in body).toBe(false);
    });
  });
});
