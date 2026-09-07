import { CUSTOM_ELEMENTS_SCHEMA } from "@angular/core";
import { ComponentFixture, TestBed } from "@angular/core/testing";
import { ModalController } from "@ionic/angular";
import { ErrorLogger } from "@sneat/core";
import { IHappeningContext } from "@sneat/extension-calendarius-contract";
import { ContactsSelectorService } from "@sneat/extension-contactus-ui";
import { CONTACTUS_SPACE_SERVICE } from "@sneat/extension-contactus-contract";
import { ISpaceContext } from "@sneat/space-models";
import { of, Subject, throwError } from "rxjs";
import { HappeningService } from "../../../services/happening.service";
import { HappeningPricesComponent } from "./happening-prices.component";

type TestComponent = {
  selectedPriceID: { (): string; set(value: string): void };
  counterparty: { (): { id?: string } | undefined; set(value: unknown): void };
  effectiveFromISO: { set(value: string): void };
  reportingSide: { set(value: "payer" | "receiver"): void };
  quantity: { (): number; set(value: number): void };
  agreementMode: {
    (): "recorded_external" | "offered";
    set(value: "recorded_external" | "offered"): void;
  };
  savingAgreement(): boolean;
  canSaveAgreement(): boolean;
  saveAgreement(): void;
  loadedAgreement(): unknown;
  agreementStateLabel(): string | undefined;
  termsAreConfirmed(): boolean;
  ourUnrevokedConfirmation(): unknown;
  confirmOwnSide(): void;
  withdraw(): void;
  copyOfferLink(): void;
  confirmingOwnSide(): boolean;
  withdrawing(): boolean;
  linkCopied(): boolean;
  counterpartHasUser(): boolean;
  inviteContactUrl(): string | undefined;
};

describe("HappeningPricesComponent", () => {
  let component: HappeningPricesComponent;
  let fixture: ComponentFixture<HappeningPricesComponent>;
  let resolveFinancialEnrollment: ReturnType<typeof vi.fn>;
  let saveFinancialAgreement: ReturnType<typeof vi.fn>;
  let listFinancialAgreements: ReturnType<typeof vi.fn>;
  let readFinancialAgreements: ReturnType<typeof vi.fn>;
  let confirmFinancialAgreement: ReturnType<typeof vi.fn>;
  let revokeFinancialAgreement: ReturnType<typeof vi.fn>;
  let logErrorHandler: ReturnType<typeof vi.fn>;

  const happening = {
    id: "happening-1",
    space: { id: "space-1" },
    dbo: {
      title: "Basketball",
      priceRevision: 3,
      prices: [
        {
          id: "price-monthly",
          amount: { value: 4000, currency: "EUR" },
          term: { unit: "month", length: 1 },
        },
      ],
    },
  } as unknown as IHappeningContext;
  const space = { id: "space-1" } as ISpaceContext;

  beforeEach(async () => {
    resolveFinancialEnrollment = vi.fn(() =>
      of({
        enrollmentID: "enrollment-1",
        scope: { kind: "whole_happening", subjects: [] },
        identityStatus: "verified",
        createdAt: "2026-09-06T10:00:00Z",
      }),
    );
    saveFinancialAgreement = vi.fn((request) =>
      of({
        agreementID: request.agreementID,
        revision: request.expectedRevision + 1,
        updatedAt: "2026-09-06T10:00:00Z",
      }),
    );
    listFinancialAgreements = vi.fn(() =>
      of({
        agreements: [],
        hasMore: false,
        snapshotConsistent: true,
      }),
    );
    readFinancialAgreements = vi.fn(() =>
      of({
        agreement: {
          ownerSpaceID: "space-1",
          agreementID: "agreement-existing",
        },
        revisions: [],
        historyComplete: true,
      }),
    );
    confirmFinancialAgreement = vi.fn(() =>
      of({
        agreementID: "agreement-existing",
        revision: 5,
        state: "confirmed",
        updatedAt: "2026-09-06T10:00:00Z",
      }),
    );
    revokeFinancialAgreement = vi.fn(() =>
      of({
        agreementID: "agreement-existing",
        revision: 6,
        state: "offered",
        updatedAt: "2026-09-06T10:00:00Z",
      }),
    );
    logErrorHandler = vi.fn(() => vi.fn());
    await TestBed.configureTestingModule({
      imports: [HappeningPricesComponent],
      providers: [
        {
          provide: ErrorLogger,
          useValue: { logError: vi.fn(), logErrorHandler },
        },
        { provide: ModalController, useValue: { create: vi.fn() } },
        {
          provide: CONTACTUS_SPACE_SERVICE,
          useValue: {
            watchContactBriefs: vi.fn(() =>
              of([{ id: "vendor-1", brief: { title: "Basketball School" } }]),
            ),
          },
        },
        {
          provide: ContactsSelectorService,
          useValue: { selectMultipleContacts: vi.fn() },
        },
        {
          provide: HappeningService,
          useValue: {
            resolveFinancialEnrollment,
            saveFinancialAgreement,
            listFinancialAgreements,
            readFinancialAgreements,
            confirmFinancialAgreement,
            revokeFinancialAgreement,
          },
        },
      ],
      schemas: [CUSTOM_ELEMENTS_SCHEMA],
    })
      .overrideComponent(HappeningPricesComponent, {
        set: { imports: [], schemas: [CUSTOM_ELEMENTS_SCHEMA], template: "" },
      })
      .compileComponents();
    fixture = TestBed.createComponent(HappeningPricesComponent);
    component = fixture.componentInstance;
    fixture.componentRef.setInput("happening", happening);
    fixture.componentRef.setInput("space", space);
    await fixture.whenStable();
  });

  const editable = (): TestComponent => component as unknown as TestComponent;

  function completeDraft(side: "payer" | "receiver" = "payer"): void {
    const view = editable();
    view.selectedPriceID.set("price-monthly");
    view.counterparty.set({
      id: "vendor-1",
      space: { id: "space-1" },
      brief: { title: "Basketball School" },
    });
    view.reportingSide.set(side);
    view.quantity.set(1);
    view.effectiveFromISO.set("2026-09-15");
  }

  it("resolves the enrollment and records exactly one selected payer option", () => {
    completeDraft("payer");

    editable().saveAgreement();

    expect(resolveFinancialEnrollment).toHaveBeenCalledWith({
      ownerSpaceID: "space-1",
      happeningID: "happening-1",
      operationID: expect.stringMatching(/^enrollment-agreement-operation-/),
      scope: { kind: "whole_happening", subjects: [] },
    });
    expect(saveFinancialAgreement).toHaveBeenCalledWith(
      expect.objectContaining({
        ownerSpaceID: "space-1",
        reportingSpaceID: "space-1",
        enrollmentID: "enrollment-1",
        happeningID: "happening-1",
        priceID: "price-monthly",
        expectedPriceRevision: 3,
        quantity: 1,
        state: "recorded_external",
        reportingSpaceSide: "payer",
        payers: [
          {
            party: { kind: "space", spaceID: "space-1" },
            shares: 1,
          },
        ],
        receivers: [
          {
            party: {
              kind: "contact",
              spaceID: "space-1",
              contactID: "vendor-1",
            },
            shares: 1,
          },
        ],
        effectiveFromISO: "2026-09-15",
      }),
    );
    expect(editable().savingAgreement()).toBe(false);
  });

  it("keeps command IDs for an exact retry after an uncertain failure", () => {
    saveFinancialAgreement
      .mockReturnValueOnce(throwError(() => new Error("connection lost")))
      .mockReturnValueOnce(
        of({
          agreementID: "agreement-1",
          revision: 1,
          updatedAt: "2026-09-06T10:00:00Z",
        }),
      );
    completeDraft();

    editable().saveAgreement();
    const first = saveFinancialAgreement.mock.calls[0][0];
    editable().saveAgreement();
    const retry = saveFinancialAgreement.mock.calls[1][0];

    expect(retry.operationID).toBe(first.operationID);
    expect(retry.agreementID).toBe(first.agreementID);
    expect(logErrorHandler).toHaveBeenCalledWith(
      "Failed to save the selected payment option",
    );
    expect(editable().savingAgreement()).toBe(false);
  });

  it("uses the saved revision when the option is corrected", () => {
    completeDraft();

    editable().saveAgreement();
    editable().quantity.set(2);
    editable().saveAgreement();

    const created = saveFinancialAgreement.mock.calls[0][0];
    const corrected = saveFinancialAgreement.mock.calls[1][0];
    expect(corrected.agreementID).toBe(created.agreementID);
    expect(corrected.operationID).not.toBe(created.operationID);
    expect(corrected.expectedRevision).toBe(1);
    expect(corrected.quantity).toBe(2);
  });

  it("restores an existing selected option on a cold visit", async () => {
    fixture.destroy();
    listFinancialAgreements.mockReturnValue(
      of({
        agreements: [
          {
            ownerSpaceID: "space-1",
            reportingSpaceID: "space-1",
            agreementID: "agreement-existing",
            enrollmentID: "enrollment-1",
            happeningID: "happening-1",
            revision: 4,
            termsRevision: 2,
            state: "recorded_external",
            reportingSpaceSide: "payer",
            reportingAmountMinor: 8000,
            payers: [
              {
                party: { kind: "space", spaceID: "space-1" },
                amountMinor: 8000,
              },
            ],
            receivers: [
              {
                party: {
                  kind: "contact",
                  spaceID: "space-1",
                  contactID: "vendor-1",
                },
                amountMinor: 8000,
              },
            ],
            contactAttributions: [],
            assetAttributions: [],
            acceptedPrice: {
              priceID: "price-monthly",
              priceRevision: 3,
              amountMinor: 4000,
              currency: "EUR",
              quantity: 2,
              term: { unit: "month", length: 1 },
            },
            effectiveFromISO: "2026-09-01",
            externallyRecorded: true,
            confirmations: [],
          },
        ],
        hasMore: false,
        snapshotConsistent: true,
      }),
    );
    fixture = TestBed.createComponent(HappeningPricesComponent);
    component = fixture.componentInstance;
    fixture.componentRef.setInput("happening", happening);
    fixture.componentRef.setInput("space", space);
    await fixture.whenStable();

    expect(editable().selectedPriceID()).toBe("price-monthly");
    expect(editable().quantity()).toBe(2);
    expect(listFinancialAgreements).toHaveBeenCalledWith({
      ownerSpaceID: "space-1",
      happeningID: "happening-1",
      pageSize: 64,
    });
    expect(readFinancialAgreements).toHaveBeenCalledWith({
      ownerSpaceID: "space-1",
      agreementID: "agreement-existing",
      historyLimit: 10,
    });

    editable().saveAgreement();
    expect(saveFinancialAgreement).toHaveBeenCalledWith(
      expect.objectContaining({
        agreementID: "agreement-existing",
        expectedRevision: 4,
      }),
    );
  });

  it("does not silently choose among multiple active agreements", async () => {
    fixture.destroy();
    const agreement = {
      ownerSpaceID: "space-1",
      reportingSpaceID: "space-1",
      agreementID: "agreement-a",
      happeningID: "happening-1",
      revision: 1,
      state: "recorded_external",
    };
    listFinancialAgreements.mockReturnValue(
      of({
        agreements: [agreement, { ...agreement, agreementID: "agreement-b" }],
        hasMore: false,
        snapshotConsistent: true,
      }),
    );
    fixture = TestBed.createComponent(HappeningPricesComponent);
    component = fixture.componentInstance;
    fixture.componentRef.setInput("happening", happening);
    fixture.componentRef.setInput("space", space);
    await fixture.whenStable();

    expect(editable().selectedPriceID()).toBe("");
    completeDraft();
    expect(editable().canSaveAgreement()).toBe(false);
  });

  it.each([
    {
      agreements: [],
      hasMore: true,
      nextCursor: "next",
      snapshotConsistent: false,
      incompleteReason: "query_limit",
    },
    {
      agreements: [],
      hasMore: false,
      snapshotConsistent: false,
      incompleteReason: "query_limit",
    },
  ])(
    "blocks creation when the agreement list is incomplete",
    async (result) => {
      fixture.destroy();
      listFinancialAgreements.mockReturnValue(of(result));
      fixture = TestBed.createComponent(HappeningPricesComponent);
      component = fixture.componentInstance;
      fixture.componentRef.setInput("happening", happening);
      fixture.componentRef.setInput("space", space);
      await fixture.whenStable();
      completeDraft();
      expect(editable().canSaveAgreement()).toBe(false);
    },
  );

  it("blocks creation when loading agreements fails", async () => {
    fixture.destroy();
    listFinancialAgreements.mockReturnValue(
      throwError(() => new Error("outage")),
    );
    fixture = TestBed.createComponent(HappeningPricesComponent);
    component = fixture.componentInstance;
    fixture.componentRef.setInput("happening", happening);
    fixture.componentRef.setInput("space", space);
    await fixture.whenStable();
    completeDraft();
    expect(editable().canSaveAgreement()).toBe(false);
  });

  it("does not replace a newer contact selection with a late saved-contact result", async () => {
    fixture.destroy();
    const contacts = new Subject<{ id: string; brief: { title: string } }[]>();
    const service = TestBed.inject(CONTACTUS_SPACE_SERVICE) as unknown as {
      watchContactBriefs: ReturnType<typeof vi.fn>;
    };
    service.watchContactBriefs.mockReturnValue(contacts);
    listFinancialAgreements.mockReturnValue(
      of({
        agreements: [
          {
            ownerSpaceID: "space-1",
            reportingSpaceID: "space-1",
            agreementID: "agreement-existing",
            enrollmentID: "enrollment-1",
            happeningID: "happening-1",
            revision: 4,
            state: "recorded_external",
            reportingSpaceSide: "payer",
            acceptedPrice: { priceID: "price-monthly", quantity: 1 },
            effectiveFromISO: "2026-09-01",
            payers: [],
            receivers: [
              {
                party: {
                  kind: "contact",
                  spaceID: "space-1",
                  contactID: "vendor-1",
                },
              },
            ],
          },
        ],
        hasMore: false,
        snapshotConsistent: true,
      }),
    );
    fixture = TestBed.createComponent(HappeningPricesComponent);
    component = fixture.componentInstance;
    fixture.componentRef.setInput("happening", happening);
    fixture.componentRef.setInput("space", space);
    await fixture.whenStable();
    editable().counterparty.set({ id: "vendor-new" });
    contacts.next([{ id: "vendor-1", brief: { title: "Old vendor" } }]);
    expect(editable().counterparty()?.id).toBe("vendor-new");
  });

  describe("offering to a contact for confirmation", () => {
    function completeOfferDraft(side: "payer" | "receiver" = "payer"): void {
      const view = editable();
      view.selectedPriceID.set("price-monthly");
      view.counterparty.set({
        id: "vendor-1",
        space: { id: "space-1" },
        brief: { title: "Basketball School", userID: "user-vendor-1" },
      });
      view.agreementMode.set("offered");
      view.reportingSide.set(side);
      view.quantity.set(1);
      view.effectiveFromISO.set("2026-09-15");
    }

    it("saves an offered agreement against our own Space with the contact as the other party", () => {
      completeOfferDraft("receiver");

      editable().saveAgreement();

      expect(saveFinancialAgreement).toHaveBeenCalledWith(
        expect.objectContaining({
          ownerSpaceID: "space-1",
          reportingSpaceID: "space-1",
          state: "offered",
          reportingSpaceSide: "receiver",
          payers: [
            {
              party: {
                kind: "contact",
                spaceID: "space-1",
                contactID: "vendor-1",
              },
              shares: 1,
            },
          ],
          receivers: [
            { party: { kind: "space", spaceID: "space-1" }, shares: 1 },
          ],
          contactAttributions: [],
          assetAttributions: [],
        }),
      );
    });

    it("confirms our own side of a loaded offered agreement with a contact", async () => {
      fixture.destroy();
      listFinancialAgreements.mockReturnValue(
        of({
          agreements: [
            {
              ownerSpaceID: "space-1",
              reportingSpaceID: "space-1",
              agreementID: "agreement-existing",
              enrollmentID: "enrollment-1",
              happeningID: "happening-1",
              revision: 4,
              termsRevision: 1,
              state: "offered",
              reportingSpaceSide: "receiver",
              reportingAmountMinor: 8000,
              payers: [
                {
                  party: {
                    kind: "contact",
                    spaceID: "space-1",
                    contactID: "vendor-1",
                  },
                  amountMinor: 8000,
                },
              ],
              receivers: [
                {
                  party: { kind: "space", spaceID: "space-1" },
                  amountMinor: 8000,
                },
              ],
              contactAttributions: [],
              assetAttributions: [],
              acceptedPrice: {
                priceID: "price-monthly",
                priceRevision: 3,
                amountMinor: 4000,
                currency: "EUR",
                quantity: 2,
                term: { unit: "month", length: 1 },
              },
              effectiveFromISO: "2026-09-01",
              confirmations: [],
            },
          ],
          hasMore: false,
          snapshotConsistent: true,
        }),
      );
      readFinancialAgreements.mockReturnValue(
        of({
          agreement: {
            ownerSpaceID: "space-1",
            reportingSpaceID: "space-1",
            agreementID: "agreement-existing",
            revision: 4,
            termsRevision: 1,
            state: "offered",
            payers: [
              {
                party: {
                  kind: "contact",
                  spaceID: "space-1",
                  contactID: "vendor-1",
                },
                amountMinor: 8000,
              },
            ],
            receivers: [
              {
                party: { kind: "space", spaceID: "space-1" },
                amountMinor: 8000,
              },
            ],
            confirmations: [],
          },
          revisions: [],
          historyComplete: true,
        }),
      );
      fixture = TestBed.createComponent(HappeningPricesComponent);
      component = fixture.componentInstance;
      fixture.componentRef.setInput("happening", happening);
      fixture.componentRef.setInput("space", space);
      await fixture.whenStable();

      expect(editable().agreementMode()).toBe("offered");
      expect(editable().agreementStateLabel()).toContain(
        "awaiting confirmation",
      );
      editable().confirmOwnSide();

      expect(confirmFinancialAgreement).toHaveBeenCalledWith(
        expect.objectContaining({
          reportingSpaceID: "space-1",
          ownerSpaceID: "space-1",
          agreementID: "agreement-existing",
          expectedRevision: 4,
          termsRevision: 1,
          party: { kind: "space", spaceID: "space-1" },
        }),
      );
    });

    it("blocks editing terms once the agreement is confirmed and allows withdrawing", async () => {
      fixture.destroy();
      const confirmations = [
        {
          party: { kind: "space", spaceID: "space-1" },
          termsRevision: 1,
          actorUserID: "u1",
          confirmedAt: "2026-09-06T10:00:00Z",
        },
        {
          party: {
            kind: "contact",
            spaceID: "space-1",
            contactID: "vendor-1",
          },
          termsRevision: 1,
          actorUserID: "user-vendor-1",
          confirmedAt: "2026-09-06T10:05:00Z",
        },
      ];
      listFinancialAgreements.mockReturnValue(
        of({
          agreements: [
            {
              ownerSpaceID: "space-1",
              reportingSpaceID: "space-1",
              agreementID: "agreement-existing",
              enrollmentID: "enrollment-1",
              happeningID: "happening-1",
              revision: 5,
              termsRevision: 1,
              state: "confirmed",
              reportingSpaceSide: "receiver",
              reportingAmountMinor: 8000,
              payers: [
                {
                  party: {
                    kind: "contact",
                    spaceID: "space-1",
                    contactID: "vendor-1",
                  },
                  amountMinor: 8000,
                },
              ],
              receivers: [
                {
                  party: { kind: "space", spaceID: "space-1" },
                  amountMinor: 8000,
                },
              ],
              contactAttributions: [],
              assetAttributions: [],
              acceptedPrice: {
                priceID: "price-monthly",
                priceRevision: 3,
                amountMinor: 4000,
                currency: "EUR",
                quantity: 2,
                term: { unit: "month", length: 1 },
              },
              effectiveFromISO: "2026-09-01",
              confirmations,
            },
          ],
          hasMore: false,
          snapshotConsistent: true,
        }),
      );
      readFinancialAgreements.mockReturnValue(
        of({
          agreement: {
            ownerSpaceID: "space-1",
            reportingSpaceID: "space-1",
            agreementID: "agreement-existing",
            revision: 5,
            termsRevision: 1,
            state: "confirmed",
            payers: [
              {
                party: {
                  kind: "contact",
                  spaceID: "space-1",
                  contactID: "vendor-1",
                },
                amountMinor: 8000,
              },
            ],
            receivers: [
              {
                party: { kind: "space", spaceID: "space-1" },
                amountMinor: 8000,
              },
            ],
            confirmations,
          },
          revisions: [],
          historyComplete: true,
        }),
      );
      fixture = TestBed.createComponent(HappeningPricesComponent);
      component = fixture.componentInstance;
      fixture.componentRef.setInput("happening", happening);
      fixture.componentRef.setInput("space", space);
      await fixture.whenStable();

      expect(editable().termsAreConfirmed()).toBe(true);
      expect(editable().canSaveAgreement()).toBe(false);
      expect(editable().agreementStateLabel()).toBe("Confirmed");
      expect(editable().ourUnrevokedConfirmation()).toBeTruthy();

      editable().withdraw();
      expect(revokeFinancialAgreement).toHaveBeenCalledWith(
        expect.objectContaining({
          agreementID: "agreement-existing",
          party: { kind: "space", spaceID: "space-1" },
        }),
      );
    });

    it("shows an invite prompt instead of offer actions when the contact has no linked user", async () => {
      fixture.destroy();
      listFinancialAgreements.mockReturnValue(
        of({
          agreements: [
            {
              ownerSpaceID: "space-1",
              reportingSpaceID: "space-1",
              agreementID: "agreement-existing",
              enrollmentID: "enrollment-1",
              happeningID: "happening-1",
              revision: 1,
              termsRevision: 0,
              state: "offered",
              reportingSpaceSide: "receiver",
              payers: [
                {
                  party: {
                    kind: "contact",
                    spaceID: "space-1",
                    contactID: "vendor-1",
                  },
                  amountMinor: 4000,
                },
              ],
              receivers: [
                {
                  party: { kind: "space", spaceID: "space-1" },
                  amountMinor: 4000,
                },
              ],
              contactAttributions: [],
              assetAttributions: [],
              acceptedPrice: {
                priceID: "price-monthly",
                priceRevision: 3,
                amountMinor: 4000,
                currency: "EUR",
                quantity: 1,
                term: { unit: "month", length: 1 },
              },
              effectiveFromISO: "2026-09-01",
              confirmations: [],
            },
          ],
          hasMore: false,
          snapshotConsistent: true,
        }),
      );
      const service = TestBed.inject(CONTACTUS_SPACE_SERVICE) as unknown as {
        watchContactBriefs: ReturnType<typeof vi.fn>;
      };
      service.watchContactBriefs.mockReturnValue(
        of([{ id: "vendor-1", brief: { title: "Basketball School" } }]),
      );
      fixture = TestBed.createComponent(HappeningPricesComponent);
      component = fixture.componentInstance;
      fixture.componentRef.setInput("happening", happening);
      fixture.componentRef.setInput("space", space);
      await fixture.whenStable();

      expect(editable().counterpartHasUser()).toBe(false);
    });
  });
});
