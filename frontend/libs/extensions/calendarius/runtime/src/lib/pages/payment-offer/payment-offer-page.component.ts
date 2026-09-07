import { CurrencyPipe } from "@angular/common";
import {
  ChangeDetectionStrategy,
  Component,
  computed,
  inject,
  signal,
} from "@angular/core";
import { ParamMap } from "@angular/router";
import {
  IonBackButton,
  IonButton,
  IonButtons,
  IonCard,
  IonChip,
  IonContent,
  IonHeader,
  IonItem,
  IonLabel,
  IonMenuButton,
  IonSpinner,
  IonTitle,
  IonToolbar,
} from "@ionic/angular";
import { Decimal64p2Pipe } from "@sneat/components";
import {
  IFinancialAgreementOfferView,
  IFinancialPartyRef,
  IFinancialPartyShare,
} from "@sneat/extension-calendarius-contract";
import {
  HappeningService,
  HappeningServiceModule,
} from "@sneat/extension-calendarius-ui";
import { SpaceServiceModule } from "@sneat/space-services";
import { ClassName } from "@sneat/ui";
import { CalendarBasePage } from "../calendar-base-page";

type LoadState = "loading" | "ready" | "error";

/**
 * `yourParty` is not yet published on `IFinancialAgreementOfferView` in
 * `@sneat/extension-calendarius-contract` -- the backend already returns it
 * (backend/facade4calendarius/financial_agreement_confirmation.go). Extend
 * locally here rather than editing the published contract package; add
 * `readonly yourParty?: IFinancialPartyRef` to the contract's
 * `IFinancialAgreementOfferView` in a follow-up.
 */
interface IFinancialAgreementOfferViewWithParty
  extends IFinancialAgreementOfferView {
  readonly yourParty?: IFinancialPartyRef;
}

function partyRefsEqual(
  a: IFinancialPartyRef | undefined,
  b: IFinancialPartyRef | undefined,
): boolean {
  if (!a || !b) return false;
  return (
    a.kind === b.kind &&
    a.spaceID === b.spaceID &&
    (a.contactID || "") === (b.contactID || "")
  );
}

@Component({
  imports: [
    HappeningServiceModule,
    SpaceServiceModule,
    Decimal64p2Pipe,
    CurrencyPipe,
    IonHeader,
    IonButtons,
    IonToolbar,
    IonMenuButton,
    IonBackButton,
    IonTitle,
    IonContent,
    IonCard,
    IonItem,
    IonLabel,
    IonChip,
    IonButton,
    IonSpinner,
  ],
  providers: [{ provide: ClassName, useValue: "PaymentOfferPageComponent" }],
  changeDetection: ChangeDetectionStrategy.OnPush,
  selector: "sneat-payment-offer-page",
  templateUrl: "./payment-offer-page.component.html",
})
export class PaymentOfferPageComponent extends CalendarBasePage {
  private readonly happeningService = inject(HappeningService);

  protected readonly $loadState = signal<LoadState>("loading");
  protected readonly $errorMessage = signal<string | undefined>(undefined);
  protected readonly $offer = signal<
    IFinancialAgreementOfferViewWithParty | undefined
  >(undefined);
  protected readonly $weConfirmed = signal(false);
  protected readonly $acting = signal(false);
  protected readonly $actionMessage = signal<string | undefined>(undefined);

  private ownerSpaceID = "";
  private agreementID = "";
  private loadedKey = "";
  private pendingOperationID?: string;

  protected readonly $ourShare = computed<IFinancialPartyShare | undefined>(
    () => {
      const offer = this.$offer();
      const yourParty = offer?.yourParty;
      if (!offer || !yourParty) return undefined;
      return [...offer.payers, ...offer.receivers].find((share) =>
        partyRefsEqual(share.party, yourParty),
      );
    },
  );

  protected readonly $ourSide = computed<"payer" | "receiver" | undefined>(
    () => {
      const offer = this.$offer();
      const yourParty = offer?.yourParty;
      if (!offer || !yourParty) return undefined;
      if (offer.payers.some((share) => partyRefsEqual(share.party, yourParty))) {
        return "payer";
      }
      if (
        offer.receivers.some((share) => partyRefsEqual(share.party, yourParty))
      ) {
        return "receiver";
      }
      return undefined;
    },
  );

  public constructor() {
    super();
    this.route?.queryParamMap
      .pipe(this.takeUntilDestroyed())
      .subscribe({ next: this.onQueryParamsChanged });
  }

  private readonly onQueryParamsChanged = (queryParams: ParamMap): void => {
    const owner = queryParams.get("owner") || "";
    const agreement = queryParams.get("agreement") || "";
    this.ownerSpaceID = owner;
    this.agreementID = agreement;
    this.tryLoadOffer();
  };

  protected override onSpaceIdChanged(): void {
    super.onSpaceIdChanged();
    this.tryLoadOffer();
  }

  private tryLoadOffer(): void {
    const partySpaceID = this.$spaceID();
    if (!this.ownerSpaceID || !this.agreementID || !partySpaceID) {
      return;
    }
    const key = `${this.ownerSpaceID}/${this.agreementID}/${partySpaceID}`;
    if (this.loadedKey === key && this.$loadState() !== "error") {
      return;
    }
    this.loadedKey = key;
    this.loadOffer(partySpaceID);
  }

  private loadOffer(partySpaceID: string): void {
    this.$loadState.set("loading");
    this.$errorMessage.set(undefined);
    this.happeningService
      .readFinancialAgreementOffer({
        ownerSpaceID: this.ownerSpaceID,
        agreementID: this.agreementID,
        partySpaceID,
      })
      .subscribe({
        next: (offer) => {
          this.$offer.set(offer as IFinancialAgreementOfferViewWithParty);
          this.$loadState.set("ready");
          if (offer.state === "confirmed") {
            this.$weConfirmed.set(true);
          }
        },
        error: (error: unknown) => {
          this.$loadState.set("error");
          const status = (error as { status?: number })?.status;
          if (status === 403) {
            this.$errorMessage.set("Your Space is not a party to this offer.");
          } else if (status === 404) {
            this.$errorMessage.set("This offer is no longer available.");
          } else {
            this.$errorMessage.set("Failed to load the offer. Please retry.");
          }
          this.errorLogger.logErrorHandler(
            "Failed to load financial agreement offer",
          )(error);
        },
      });
  }

  protected retry(): void {
    const partySpaceID = this.$spaceID();
    if (partySpaceID) {
      this.loadOffer(partySpaceID);
    }
  }

  protected confirm(): void {
    this.act(false);
  }

  protected revoke(): void {
    this.act(true);
  }

  private act(revoke: boolean): void {
    const offer = this.$offer();
    const spaceID = this.$spaceID();
    const yourParty = offer?.yourParty;
    if (!offer || !spaceID || !yourParty || this.$acting()) {
      return;
    }
    this.pendingOperationID ||= `agreement-${revoke ? "revoke" : "confirm"}-${crypto.randomUUID()}`;
    const operationID = this.pendingOperationID;
    this.$acting.set(true);
    this.$actionMessage.set(undefined);
    const request = {
      reportingSpaceID: spaceID,
      ownerSpaceID: offer.ownerSpaceID,
      agreementID: offer.agreementID,
      expectedRevision: offer.revision,
      termsRevision: offer.termsRevision,
      operationID,
      party: yourParty,
    };
    const action$ = revoke
      ? this.happeningService.revokeFinancialAgreement(request)
      : this.happeningService.confirmFinancialAgreement(request);
    action$.subscribe({
      next: () => {
        this.pendingOperationID = undefined;
        this.$weConfirmed.set(!revoke);
        this.$actionMessage.set(
          revoke ? "Confirmation withdrawn." : "Confirmed.",
        );
        this.loadOffer(spaceID);
      },
      error: (error: unknown) => {
        this.$acting.set(false);
        const status = (error as { status?: number })?.status;
        if (!revoke && status === 409) {
          // Already confirmed by this party -- treat as success and re-read.
          this.pendingOperationID = undefined;
          this.$weConfirmed.set(true);
          this.$actionMessage.set("Confirmed.");
          this.loadOffer(spaceID);
          return;
        }
        this.errorLogger.logErrorHandler(
          `Failed to ${revoke ? "revoke" : "confirm"} the financial agreement`,
        )(error);
      },
      complete: () => this.$acting.set(false),
    });
  }
}
