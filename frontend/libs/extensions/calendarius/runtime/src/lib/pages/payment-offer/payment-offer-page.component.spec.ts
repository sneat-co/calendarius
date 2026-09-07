import { CurrencyPipe } from "@angular/common";
import { CUSTOM_ELEMENTS_SCHEMA } from "@angular/core";
import { ComponentFixture, TestBed } from "@angular/core/testing";
import { ActivatedRoute, provideRouter } from "@angular/router";
import { Decimal64p2Pipe } from "@sneat/components";
import { BehaviorSubject, of, throwError } from "rxjs";

import { PaymentOfferPageComponent } from "./payment-offer-page.component";
import {
  mockHappeningService,
  provideCalendariusMocks,
} from "../../testing/test-utils";

const testOverrideImports = [Decimal64p2Pipe, CurrencyPipe];

const offeredOffer = {
  ownerSpaceID: "owner-1",
  reportingSpaceID: "space-1",
  agreementID: "agreement-1",
  happeningID: "happening-1",
  happeningTitle: "Guitar lessons",
  revision: 1,
  termsRevision: 1,
  state: "offered",
  payers: [{ party: { kind: "space", spaceID: "space-1" }, amountMinor: 4000 }],
  receivers: [
    { party: { kind: "space", spaceID: "owner-1" }, amountMinor: 4000 },
  ],
  acceptedPrice: {
    priceID: "price-1",
    priceRevision: 0,
    amountMinor: 4000,
    currency: "EUR",
    quantity: 2,
    term: { unit: "month", length: 1 },
  },
  effectiveFromISO: "2026-09-01",
  yourParty: { kind: "space", spaceID: "space-1" },
};

const confirmedOffer = { ...offeredOffer, state: "confirmed" };

const offeredOfferWithoutYourParty = {
  ...offeredOffer,
  yourParty: undefined,
};

function queryParamMapProvider(params: Record<string, string>) {
  const get = (key: string) => params[key] ?? null;
  const spaceParamGet = (key: string) => (key === "spaceID" ? "space-1" : null);
  return {
    provide: ActivatedRoute,
    useValue: {
      params: of({ spaceID: "space-1" }),
      paramMap: of({ get: spaceParamGet }),
      queryParams: of(params),
      queryParamMap: new BehaviorSubject({ get }),
      snapshot: {
        paramMap: { get: spaceParamGet },
        queryParamMap: { get },
      },
    },
  };
}

async function createFixture(
  params: Record<string, string> = {
    owner: "owner-1",
    agreement: "agreement-1",
  },
): Promise<ComponentFixture<PaymentOfferPageComponent>> {
  await TestBed.configureTestingModule({
    imports: [PaymentOfferPageComponent],
    providers: [
      provideRouter([]),
      ...provideCalendariusMocks(),
      queryParamMapProvider(params),
    ],
    schemas: [CUSTOM_ELEMENTS_SCHEMA],
  })
    .overrideComponent(PaymentOfferPageComponent, {
      set: { imports: testOverrideImports, schemas: [CUSTOM_ELEMENTS_SCHEMA] },
    })
    .compileComponents();
  const fixture = TestBed.createComponent(PaymentOfferPageComponent);
  fixture.detectChanges();
  await fixture.whenStable();
  return fixture;
}

describe("PaymentOfferPageComponent", () => {
  beforeEach(() => {
    TestBed.resetTestingModule();
    mockHappeningService.readFinancialAgreementOffer.mockReset();
    mockHappeningService.confirmFinancialAgreement.mockReset();
    mockHappeningService.revokeFinancialAgreement.mockReset();
  });

  it("shows a Confirm button for an offered agreement", async () => {
    mockHappeningService.readFinancialAgreementOffer.mockReturnValue(
      of(offeredOffer),
    );
    const fixture = await createFixture();
    expect(
      mockHappeningService.readFinancialAgreementOffer,
    ).toHaveBeenCalledWith(
      expect.objectContaining({
        ownerSpaceID: "owner-1",
        agreementID: "agreement-1",
      }),
    );
    const html = fixture.nativeElement.textContent as string;
    expect(html).toContain("Confirm");
    expect(html).not.toContain("Revoke");
  });

  it("shows a Revoke button for a confirmed agreement", async () => {
    mockHappeningService.readFinancialAgreementOffer.mockReturnValue(
      of(confirmedOffer),
    );
    const fixture = await createFixture();
    const html = fixture.nativeElement.textContent as string;
    expect(html).toContain("Revoke");
  });

  it("shows a not-a-party message on 403", async () => {
    mockHappeningService.readFinancialAgreementOffer.mockReturnValue(
      throwError(() => ({ status: 403 })),
    );
    const fixture = await createFixture();
    // happy-dom's textContent misreports elements whose only child is a text
    // node immediately followed by an Angular container comment; innerHTML
    // is unaffected and is the reliable check here.
    const html = fixture.nativeElement.innerHTML as string;
    expect(html).toContain("Your Space is not a party to this offer.");
  });

  it("shows a not-a-party message when the offer has no yourParty for us", async () => {
    mockHappeningService.readFinancialAgreementOffer.mockReturnValue(
      of(offeredOfferWithoutYourParty),
    );
    const fixture = await createFixture();
    const html = fixture.nativeElement.innerHTML as string;
    expect(html).toContain("Your Space is not a party to this offer.");
    expect(html).not.toContain(">Confirm<");
  });

  it("shows a not-available message on 404", async () => {
    mockHappeningService.readFinancialAgreementOffer.mockReturnValue(
      throwError(() => ({ status: 404 })),
    );
    const fixture = await createFixture();
    const html = fixture.nativeElement.innerHTML as string;
    expect(html).toContain("This offer is no longer available.");
  });

  it("re-reads the offer when the query params change on a cold reload", async () => {
    mockHappeningService.readFinancialAgreementOffer.mockReturnValue(
      of(offeredOffer),
    );
    const params = {
      get: (key: string) => (key === "owner" ? "owner-2" : "agreement-9"),
    };
    const queryParamMap$ = new BehaviorSubject(params);
    await TestBed.configureTestingModule({
      imports: [PaymentOfferPageComponent],
      providers: [
        provideRouter([]),
        ...provideCalendariusMocks(),
        {
          provide: ActivatedRoute,
          useValue: {
            params: of({ spaceID: "space-1" }),
            paramMap: of({
              get: (key: string) => (key === "spaceID" ? "space-1" : null),
            }),
            queryParams: of({}),
            queryParamMap: queryParamMap$,
            snapshot: {
              paramMap: {
                get: (key: string) => (key === "spaceID" ? "space-1" : null),
              },
              queryParamMap: { get: () => null },
            },
          },
        },
      ],
      schemas: [CUSTOM_ELEMENTS_SCHEMA],
    })
      .overrideComponent(PaymentOfferPageComponent, {
        set: {
          imports: testOverrideImports,
          schemas: [CUSTOM_ELEMENTS_SCHEMA],
        },
      })
      .compileComponents();
    const fixture = TestBed.createComponent(PaymentOfferPageComponent);
    fixture.detectChanges();
    await fixture.whenStable();

    expect(
      mockHappeningService.readFinancialAgreementOffer,
    ).toHaveBeenCalledWith(
      expect.objectContaining({
        ownerSpaceID: "owner-2",
        agreementID: "agreement-9",
      }),
    );
  });
});
