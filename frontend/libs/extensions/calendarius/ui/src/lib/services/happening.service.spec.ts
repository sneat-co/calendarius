import { TestBed } from "@angular/core/testing";
import { HappeningService, ICreateHappeningRequest } from "./happening.service";
import { SneatApiService } from "@sneat/api";
import { ErrorLogger } from "@sneat/core";
import { Firestore } from "firebase/firestore";
import { of } from "rxjs";
import { describe, it, expect, beforeEach, vi, Mock } from "vitest";
import {
  HappeningStatus,
  IHappeningContext,
} from "@sneat/extension-calendarius-contract";

vi.mock("@sneat/space-services", () => ({
  ModuleSpaceItemService: class {
    watchSpaceItemByIdWithSpaceRef = vi.fn();
    watchModuleSpaceItemsWithSpaceRef = vi.fn();
  },
}));

vi.mock("firebase/firestore", () => ({
  Firestore: vi.fn(),
  orderBy: vi.fn(),
}));

describe("HappeningService", () => {
  let service: HappeningService;
  let sneatApiServiceMock: { post: Mock; delete: Mock };
  let errorLoggerMock: { logErrorHandler: Mock };
  let moduleSpaceItemService: {
    watchSpaceItemByIdWithSpaceRef: Mock;
  };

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
    moduleSpaceItemService = (
      service as unknown as { spaceItemService: typeof moduleSpaceItemService }
    ).spaceItemService;
  });

  it("should be created", () => {
    expect(service).toBeTruthy();
  });

  it.each([
    ["2027-01-03", "23:00", "01:00"],
    ["2027-01-04", "16:00", "17:00"],
  ])(
    "omits a copied end date %s when adjusting a single occurrence",
    (endDate, start, end) => {
      const date = "2027-01-03";
      sneatApiServiceMock.post.mockReturnValue(of(undefined));
      service
        .adjustSlot(
          "s",
          "h",
          {
            id: "slot",
            repeats: "weekly",
            start: { time: start, date: "2026-01-04" },
            end: { time: end, date: endDate },
          },
          date,
        )
        .subscribe();
      expect(sneatApiServiceMock.post).toHaveBeenCalledWith(
        "happenings/adjust_slot",
        {
          spaceID: "s",
          happeningID: "h",
          date,
          slot: {
            id: "slot",
            repeats: "once",
            start: { time: start, date },
            end: { time: end },
          },
        },
      );
    },
  );

  it("reads canonical source-linked due task metadata from the happening", () => {
    moduleSpaceItemService.watchSpaceItemByIdWithSpaceRef.mockReturnValue(
      of({
        id: "due-1",
        dbo: {
          title: "Pay electricity bill",
          type: "single",
          status: "active",
          kind: "task",
          sourceLinkedDateTask: {
            revision: 3,
            source: {
              namespace: "debtus",
              ownerSpaceID: "space-1",
              recordID: "bill-1",
              lineID: "line-1",
            },
            state: "active",
          },
          slots: { due: { repeats: "once", start: { date: "2026-09-30" } } },
        },
      }),
    );

    let actual: unknown;
    service
      .observeSourceLinkedDateTask("space-1", "due-1")
      .subscribe((value) => (actual = value));

    expect(actual).toEqual(
      expect.objectContaining({
        happeningID: "due-1",
        title: "Pay electricity bill",
        dueDate: "2026-09-30",
        revision: 3,
        state: "active",
      }),
    );
  });

  it("resolves a Space-qualified linked task reference to its physical happening", () => {
    moduleSpaceItemService.watchSpaceItemByIdWithSpaceRef.mockReturnValue(
      of({
        id: "due-1",
        dbo: {
          title: "Pay electricity bill",
          type: "single",
          status: "active",
          kind: "task",
          sourceLinkedDateTask: {
            revision: 3,
            source: {
              namespace: "listus",
              ownerSpaceID: "space-1",
              recordID: "do!tasks",
              lineID: "item-1",
            },
            state: "active",
          },
          slots: { due: { repeats: "once", start: { date: "2026-09-30" } } },
        },
      }),
    );

    let actual: ISourceLinkedDateTask | undefined;
    service
      .observeSourceLinkedDateTask("space-1", "due-1@space-1")
      .subscribe((value) => (actual = value));

    expect(
      moduleSpaceItemService.watchSpaceItemByIdWithSpaceRef,
    ).toHaveBeenCalledWith(expect.objectContaining({ id: "space-1" }), "due-1");
    expect(actual?.happeningID).toBe("due-1@space-1");
    expect(actual?.dueDate).toBe("2026-09-30");
  });

  it("rejects a linked task reference qualified for a different Space", () => {
    let actualError: unknown;
    service
      .observeSourceLinkedDateTask("space-1", "due-1@space-2")
      .subscribe({ error: (error) => (actualError = error) });

    expect(actualError).toBeInstanceOf(Error);
    expect(
      moduleSpaceItemService.watchSpaceItemByIdWithSpaceRef,
    ).not.toHaveBeenCalled();
  });

  it("does not expose an ordinary happening as a source-linked task", () => {
    moduleSpaceItemService.watchSpaceItemByIdWithSpaceRef.mockReturnValue(
      of({
        id: "ordinary",
        dbo: {
          title: "Dinner",
          type: "single",
          status: "active",
          kind: "event",
          slots: {},
        },
      }),
    );
    let actual: unknown = "unset";
    service
      .observeSourceLinkedDateTask("space-1", "ordinary")
      .subscribe((value) => (actual = value));
    expect(actual).toBeUndefined();
  });

  describe("statusFilter", () => {
    it("should return == operator for single status", () => {
      const filter = HappeningService.statusFilter(["active"]);
      expect(filter).toEqual({
        field: "status",
        operator: "==",
        value: "active",
      });
    });

    it("should return in operator for multiple statuses", () => {
      const filter = HappeningService.statusFilter([
        "active",
        "canceled" as HappeningStatus,
      ]);
      expect(filter).toEqual({
        field: "status",
        operator: "in",
        value: ["active", "canceled"],
      });
    });
  });

  describe("createHappening", () => {
    it("should trim title and call api", () => {
      const request = {
        happening: {
          title: "  Test Title  ",
          type: "single",
          slots: {
            s1: {
              repeats: "once",
              start: { time: "10:00" },
            },
          },
        },
      } as unknown as ICreateHappeningRequest;
      sneatApiServiceMock.post.mockReturnValue(of({}));

      service.createHappening(request).subscribe();

      expect(sneatApiServiceMock.post).toHaveBeenCalledWith(
        "happenings/create_happening",
        expect.objectContaining({
          happening: expect.objectContaining({
            title: "Test Title",
          }),
        }),
      );
    });

    it("should throw error if single happening has recurring slots", async () => {
      const request = {
        happening: {
          title: "Test",
          type: "single",
          slots: {
            s1: { repeats: "weekly" },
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
        throw new Error("Should have thrown");
      } catch (err) {
        expect(err).toBe(
          "Single occurrence happening cannot have recurring slots",
        );
      }
    });
  });

  describe("deleteHappening", () => {
    it("should call delete api", () => {
      const happening = {
        id: "h1",
        space: { id: "s1" },
      } as unknown as IHappeningContext;
      sneatApiServiceMock.delete.mockReturnValue(of({}));

      service.deleteHappening(happening).subscribe();

      expect(sneatApiServiceMock.delete).toHaveBeenCalledWith(
        "happenings/delete_happening",
        undefined,
        expect.objectContaining({
          spaceID: "s1",
          happeningID: "h1",
        }),
      );
    });
  });

  describe("addParticipants — the role on the wire", () => {
    it("sends a supplied role beside the contact id", () => {
      sneatApiServiceMock.post.mockReturnValue(of({}));

      service
        .addParticipants({
          spaceID: "s1",
          happeningID: "h1",
          contacts: [{ id: "alice", role: "teacher" }],
        })
        .subscribe();

      expect(sneatApiServiceMock.post).toHaveBeenCalledWith(
        "happenings/add_participants",
        {
          spaceID: "s1",
          happeningID: "h1",
          contacts: [{ id: "alice", role: "teacher" }],
        },
      );
    });

    it("sends NO role key when the caller does not set one", () => {
      // The no-migration claim rests on this: the body a caller that never
      // touches roles produces must be byte-identical to the pre-role one, not
      // an explicit "participant" the server would have defaulted anyway.
      sneatApiServiceMock.post.mockReturnValue(of({}));

      service
        .addParticipants({
          spaceID: "s1",
          happeningID: "h1",
          contacts: [{ id: "alice" }],
        })
        .subscribe();

      const [, body] = sneatApiServiceMock.post.mock.calls[0];
      expect(JSON.stringify(body)).toBe(
        '{"spaceID":"s1","happeningID":"h1","contacts":[{"id":"alice"}]}',
      );
    });

    it("carries a role through the single-contact convenience method", () => {
      sneatApiServiceMock.post.mockReturnValue(of({}));

      service
        .addParticipant({
          spaceID: "s1",
          happeningID: "h1",
          contact: { id: "alice", role: "organizer" },
        })
        .subscribe();

      expect(sneatApiServiceMock.post).toHaveBeenCalledWith(
        "happenings/add_participants",
        expect.objectContaining({
          contacts: [{ id: "alice", role: "organizer" }],
        }),
      );
    });

    it("removes a participant without naming a role", () => {
      // Removal is role-agnostic: it unlinks the ref, it does not un-name a
      // role. A remove that had to match the role would leave a contact
      // stranded the moment their role was edited.
      sneatApiServiceMock.post.mockReturnValue(of({}));

      service
        .removeParticipant({
          spaceID: "s1",
          happeningID: "h1",
          contact: { id: "alice" },
        })
        .subscribe();

      expect(sneatApiServiceMock.post).toHaveBeenCalledWith(
        "happenings/remove_participants",
        expect.objectContaining({ contacts: [{ id: "alice" }] }),
      );
    });
  });

  describe("updateHappeningTags", () => {
    it("posts ONLY the tags, to update_happening_texts", () => {
      // The exact body, not objectContaining: this assertion is the client half
      // of MB-2, and its previous version certified a DATA-LOSS bug. It asserted
      // {spaceID, happeningID, title, tags} against a server where summary and
      // description were "always sent" plain strings -- so an absent key decoded
      // to "" and the worker wrote "" over whatever the school had written. A
      // teacher who typed "Bring your own guitar. Parents welcome." lost it by
      // adding one tag.
      //
      // Every text field is now a pointer server-side, so absent means "leave it
      // alone" -- and the honest request for a tag save names nothing but tags.
      // `title` goes too: resending one read at page load is a last-write-wins
      // rename that undoes somebody else's edit, which is the same class of
      // defect one field over.
      sneatApiServiceMock.post.mockReturnValue(of({}));

      service
        .updateHappeningTags({
          spaceID: "s1",
          happeningID: "h1",
          tags: ["guitar"],
        })
        .subscribe();

      expect(sneatApiServiceMock.post).toHaveBeenCalledWith(
        "happenings/update_happening_texts",
        { spaceID: "s1", happeningID: "h1", tags: ["guitar"] },
      );
    });

    it("names no text field at all -- not even as an explicit undefined", () => {
      // This assertion used to certify a DATA-LOSS bug. The body is the same
      // four keys, but what it means has been inverted: summary and description
      // are `*string` on UpdateHappeningRequest, so absent means "leave the
      // stored text exactly as it is". Before that, an absent key decoded to ""
      // and the worker wrote "" over whatever the school had written -- a
      // teacher who typed "Bring your own guitar. Parents welcome." lost it by
      // adding one tag.
      //
      // Sending them back would be the other possible fix and is the WRONG one:
      // it makes every tag save a blind full-document overwrite that clobbers
      // any edit made between load and save. Absence is the correct wire, and
      // TestUpdateHappeningTagsKeepsSummaryAndDescription is what proves the
      // server honours it.
      sneatApiServiceMock.post.mockReturnValue(of({}));

      service
        .updateHappeningTags({
          spaceID: "s1",
          happeningID: "h1",
          tags: ["guitar"],
        })
        .subscribe();

      const [, body] = sneatApiServiceMock.post.mock.calls[0];
      expect("summary" in body).toBe(false);
      expect("description" in body).toBe(false);
      expect("title" in body).toBe(false);
      // Nor as an explicit undefined/null, either of which a server could
      // reasonably read as "clear it".
      expect(JSON.stringify(body)).not.toContain("summary");
      expect(JSON.stringify(body)).not.toContain("description");
      expect(JSON.stringify(body)).not.toContain("title");
    });

    it("never invents a summary or description it was not given", () => {
      // A caller that DOES want to change the texts passes them, and then they
      // must travel -- the fix must not have made the fields unreachable.
      sneatApiServiceMock.post.mockReturnValue(of({}));

      service
        .updateHappeningTexts({
          spaceID: "s1",
          happeningID: "h1",
          title: "Thursday guitar",
          summary: "Weekly lesson",
          description: "Bring your own guitar.",
        })
        .subscribe();

      const [, body] = sneatApiServiceMock.post.mock.calls[0];
      expect(body.summary).toBe("Weekly lesson");
      expect(body.description).toBe("Bring your own guitar.");
    });

    it("normalises tags with the same rules the server applies", () => {
      // A school typing "Guitar " and one typing "guitar" must end up
      // filterable as the same lesson, and the chips the user saw must be the
      // chips that get stored.
      sneatApiServiceMock.post.mockReturnValue(of({}));

      service
        .updateHappeningTags({
          spaceID: "s1",
          happeningID: "h1",
          tags: [" Guitar ", "GUITAR", "Beginner-Group", "  "],
        })
        .subscribe();

      const [, body] = sneatApiServiceMock.post.mock.calls[0];
      expect(body.tags).toEqual(["guitar", "beginner-group"]);
    });

    it("sends an empty list to clear the tags", () => {
      // Distinct from update_happening_texts WITHOUT a tags key, which leaves
      // the stored tags alone — that is what stops a deployed client that only
      // renames a happening from wiping its tags.
      sneatApiServiceMock.post.mockReturnValue(of({}));

      service
        .updateHappeningTags({
          spaceID: "s1",
          happeningID: "h1",
          tags: [],
        })
        .subscribe();

      const [, body] = sneatApiServiceMock.post.mock.calls[0];
      expect(body.tags).toEqual([]);
    });

    it("updateHappeningTexts sends no tags key at all when not asked to", () => {
      sneatApiServiceMock.post.mockReturnValue(of({}));

      service
        .updateHappeningTexts({
          spaceID: "s1",
          happeningID: "h1",
          title: "Renamed",
        })
        .subscribe();

      const [, body] = sneatApiServiceMock.post.mock.calls[0];
      expect("tags" in body).toBe(false);
    });
  });

  describe("readFinancialAgreementOffer", () => {
    it("posts to financial_agreements_offer_read", () => {
      const response = { agreementID: "agr-1", state: "offered" };
      sneatApiServiceMock.post.mockReturnValue(of(response));

      let actual: unknown;
      service
        .readFinancialAgreementOffer({
          ownerSpaceID: "owner-1",
          agreementID: "agr-1",
          partySpaceID: "party-1",
        })
        .subscribe((value) => (actual = value));

      expect(sneatApiServiceMock.post).toHaveBeenCalledWith(
        "happenings/financial_agreements_offer_read",
        {
          ownerSpaceID: "owner-1",
          agreementID: "agr-1",
          partySpaceID: "party-1",
        },
      );
      expect(actual).toEqual(response);
    });
  });

  describe("confirmFinancialAgreement", () => {
    it("posts to financial_agreements_confirm", () => {
      sneatApiServiceMock.post.mockReturnValue(of({}));

      service
        .confirmFinancialAgreement({
          reportingSpaceID: "space-1",
          ownerSpaceID: "owner-1",
          agreementID: "agr-1",
          expectedRevision: 1,
          termsRevision: 1,
          operationID: "op-1",
          party: { kind: "space", spaceID: "space-1" },
        })
        .subscribe();

      expect(sneatApiServiceMock.post).toHaveBeenCalledWith(
        "happenings/financial_agreements_confirm",
        expect.objectContaining({ agreementID: "agr-1", operationID: "op-1" }),
      );
    });
  });

  describe("revokeFinancialAgreement", () => {
    it("posts to financial_agreements_revoke", () => {
      sneatApiServiceMock.post.mockReturnValue(of({}));

      service
        .revokeFinancialAgreement({
          reportingSpaceID: "space-1",
          ownerSpaceID: "owner-1",
          agreementID: "agr-1",
          expectedRevision: 2,
          termsRevision: 1,
          operationID: "op-2",
          party: { kind: "space", spaceID: "space-1" },
          reason: "changed mind",
        })
        .subscribe();

      expect(sneatApiServiceMock.post).toHaveBeenCalledWith(
        "happenings/financial_agreements_revoke",
        expect.objectContaining({
          agreementID: "agr-1",
          operationID: "op-2",
          reason: "changed mind",
        }),
      );
    });
  });
});
