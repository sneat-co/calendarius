import { CurrencyPipe } from "@angular/common";
import {
  ChangeDetectionStrategy,
  Component,
  EventEmitter,
  effect,
  Output,
  signal,
  inject,
  input,
} from "@angular/core";
import {
  IonButton,
  IonButtons,
  IonCard,
  IonIcon,
  IonItem,
  IonItemDivider,
  IonLabel,
  IonInput,
  IonSelect,
  IonSelectOption,
  IonSegment,
  IonSegmentButton,
  IonSpinner,
  ModalController,
} from "@ionic/angular";
import { Decimal64p2Pipe } from "@sneat/components";
import { ErrorLogger, IErrorLogger } from "@sneat/core";
import {
  IHappeningBrief,
  IHappeningContext,
  IHappeningPrice,
  IFinancialAgreementFact,
  IFinancialAgreementRevisionView,
} from "@sneat/extension-calendarius-contract";
import {
  CONTACTUS_SPACE_SERVICE,
  IContactWithBriefAndSpace,
} from "@sneat/extension-contactus-contract";
import {
  ContactTitlePipe,
  ContactsSelectorService,
  IContactSelectorProps,
} from "@sneat/extension-contactus-ui";
import { spacePageUrl } from "@sneat/space-components";
import { ISpaceContext } from "@sneat/space-models";
import { switchMap, take } from "rxjs";
import { HappeningService } from "../../../services/happening.service";
import { HappeningPriceModalComponent } from "../happening-price-form/happening-price-modal.component";

/**
 * The counterpart's Space type is unknown to the owner at offer time --
 * Space discovery/sharing is out of scope for this bounded MVP, so the
 * counterpart's Space ID is exchanged out of band and the offer link always
 * targets the 'family' Space-page route. If the counterpart Space is not a
 * family Space this link 404s at the router; that is an accepted MVP gap.
 */
const OFFER_LINK_SPACE_TYPE = "family";

@Component({
  selector: "sneat-happening-pricing",
  templateUrl: "happening-prices.component.html",
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [
    Decimal64p2Pipe,
    IonCard,
    IonItemDivider,
    IonLabel,
    IonButtons,
    IonButton,
    IonIcon,
    IonItem,
    IonSpinner,
    IonInput,
    IonSelect,
    IonSelectOption,
    IonSegment,
    IonSegmentButton,
    CurrencyPipe,
    ContactTitlePipe,
  ],
})
export class HappeningPricesComponent {
  private readonly errorLogger = inject<IErrorLogger>(ErrorLogger);
  private readonly modalCtrl = inject(ModalController);
  private readonly happeningService = inject(HappeningService);
  private readonly contactsSelector = inject(ContactsSelectorService);
  private readonly contactusSpaceService = inject(CONTACTUS_SPACE_SERVICE);

  // TODO: Skipped for migration because:
  //  Your application code writes to the input. This prevents migration.
  readonly happening = input.required<IHappeningContext | undefined>();
  readonly space = input.required<ISpaceContext>();
  @Output() readonly happeningChange = new EventEmitter<IHappeningContext>();

  protected openNewPriceForm(): void {
    this.modalCtrl
      .create({
        component: HappeningPriceModalComponent,
        componentProps: {
          happening: this.happening(),
          happeningChange: new EventEmitter<IHappeningContext>(),
        },
      })
      .then((modal) => {
        modal
          .present()
          .then(() => {
            const modalHappeningChange = modal?.componentProps?.[
              "happeningChange"
            ] as EventEmitter<IHappeningContext>;
            modalHappeningChange.subscribe({
              next: (happening: IHappeningContext) => {
                this.happeningChange.emit(happening);
              },
            });
          })
          .catch(
            this.errorLogger.logErrorHandler(
              "Failed to present modal of new price form",
            ),
          );
      })
      .catch(
        this.errorLogger.logErrorHandler(
          "Failed to create modal of new price form",
        ),
      );
  }

  protected deletePrice(price: IHappeningPrice): void {
    if (!confirm("Are you sure you want delete this price?")) {
      return;
    }

    const happeningValue = this.happening();
    const happeningID = happeningValue?.id,
      spaceID = happeningValue?.space?.id;

    if (!happeningID) {
      const removePrice = <T extends IHappeningBrief>(h: T) => ({
        ...h,
        prices: h.prices?.filter((p) => p.id !== price.id),
      });
      let happening = happeningValue;
      if (happening?.brief) {
        happening = { ...happening, brief: removePrice(happening.brief) };
      }
      if (happening?.dbo) {
        happening = { ...happening, dbo: removePrice(happening.dbo) };
      }
      this.happeningChange.emit(happening);
      return;
    }

    if (!spaceID) {
      return;
    }

    this.updatingPriceIDs.set([...this.updatingPriceIDs(), price.id]);

    this.happeningService
      .deleteHappeningPrices({
        spaceID: spaceID,
        happeningID,
        priceIDs: [price.id],
      })
      .subscribe({
        error: this.errorLogger.logErrorHandler(
          `Failed to delete happening price with ID=${price.id}`,
        ),
        complete: () => {
          this.updatingPriceIDs.set(
            this.updatingPriceIDs().filter((id) => id !== price.id),
          );
        },
      });
  }

  protected updatingPriceIDs = signal<readonly string[]>([]);

  protected readonly selectedPriceID = signal("");
  protected readonly reportingSide = signal<"payer" | "receiver">("payer");
  protected readonly quantity = signal(1);
  protected readonly effectiveFromISO = signal(localDateISO(new Date()));
  protected readonly otherPartyKind = signal<"contact" | "space">("contact");
  protected readonly counterparty = signal<
    IContactWithBriefAndSpace | undefined
  >(undefined);
  protected readonly counterpartSpaceID = signal("");
  protected readonly savingAgreement = signal(false);
  protected readonly savedAgreement = signal<
    { agreementID: string; revision: number } | undefined
  >(undefined);
  /** The full current fact for a Space-party agreement -- state, confirmations,
   * and the parties themselves -- kept alongside `savedAgreement` (which only
   * carries id+revision for the save-request path). */
  protected readonly loadedAgreement = signal<
    IFinancialAgreementFact | undefined
  >(undefined);
  protected readonly agreementLoadIssue = signal<string | undefined>(undefined);
  protected readonly agreementLoadState = signal<
    "loading" | "ready" | "failed"
  >("loading");
  protected readonly agreementHistory = signal<
    readonly IFinancialAgreementRevisionView[]
  >([]);
  protected readonly agreementHistoryComplete = signal(true);
  protected readonly confirmingOwnSide = signal(false);
  protected readonly withdrawing = signal(false);
  protected readonly linkCopied = signal(false);
  private loadedAgreementKey = "";
  private pendingIDs?: { agreementID: string; operationID: string };
  private pendingConfirmOperationID?: string;
  private pendingWithdrawOperationID?: string;
  private readonly loadAgreement = effect(() => {
    const happening = this.happening();
    const ownerSpaceID = happening?.space?.id;
    const happeningID = happening?.id;
    if (!ownerSpaceID || !happeningID) {
      return;
    }
    const key = `${ownerSpaceID}/${happeningID}`;
    if (this.loadedAgreementKey === key) {
      return;
    }
    this.loadedAgreementKey = key;
    this.happeningService
      .listFinancialAgreements({
        ownerSpaceID,
        happeningID,
        pageSize: 64,
      })
      .subscribe({
        next: (result) => {
          const current = this.happening();
          if (
            current?.id !== happeningID ||
            current.space?.id !== ownerSpaceID
          ) {
            return;
          }
          const agreements = result.agreements.filter(
            (item) => item.state !== "ended" && item.state !== "cancelled",
          );
          if (!result.snapshotConsistent || result.hasMore) {
            this.clearLoadedAgreement();
            this.agreementLoadState.set("failed");
            this.agreementLoadIssue.set(
              "The payment agreements could not be loaded completely. Reload before editing.",
            );
            return;
          }
          if (agreements.length > 1) {
            this.clearLoadedAgreement();
            this.agreementLoadState.set("failed");
            this.agreementLoadIssue.set(
              "More than one active payment agreement exists. Choose the agreement explicitly before editing it.",
            );
            return;
          }
          this.agreementLoadState.set("ready");
          this.agreementLoadIssue.set(undefined);
          const agreement = agreements[0];
          if (agreement) {
            this.applyAgreement(agreement);
            this.loadAgreementHistory(ownerSpaceID, agreement.agreementID);
          }
        },
        error: (error) => {
          this.clearLoadedAgreement();
          this.agreementLoadState.set("failed");
          this.agreementLoadIssue.set(
            "The payment agreements could not be loaded. Reload before editing.",
          );
          this.errorLogger.logErrorHandler(
            "Failed to load the selected payment option",
          )(error);
        },
      });
  });

  private clearLoadedAgreement(): void {
    this.selectedPriceID.set("");
    this.counterparty.set(undefined);
    this.counterpartSpaceID.set("");
    this.otherPartyKind.set("contact");
    this.savedAgreement.set(undefined);
    this.loadedAgreement.set(undefined);
    this.agreementHistory.set([]);
  }

  private loadAgreementHistory(
    ownerSpaceID: string,
    agreementID: string,
  ): void {
    this.happeningService
      .readFinancialAgreements({ ownerSpaceID, agreementID, historyLimit: 10 })
      .subscribe({
        next: (result) => {
          const selected = this.savedAgreement();
          if (
            selected?.agreementID !== agreementID ||
            result.agreement.ownerSpaceID !== ownerSpaceID ||
            result.agreement.agreementID !== agreementID
          )
            return;
          this.agreementHistory.set(result.revisions);
          this.agreementHistoryComplete.set(result.historyComplete);
          this.loadedAgreement.set(result.agreement);
        },
        error: this.errorLogger.logErrorHandler(
          "Failed to load the payment option history",
        ),
      });
  }

  private applyAgreement(agreement: IFinancialAgreementFact): void {
    this.selectedPriceID.set(agreement.acceptedPrice.priceID);
    this.reportingSide.set(agreement.reportingSpaceSide);
    this.quantity.set(agreement.acceptedPrice.quantity);
    this.effectiveFromISO.set(agreement.effectiveFromISO);
    this.loadedAgreement.set(agreement);
    this.savedAgreement.set({
      agreementID: agreement.agreementID,
      revision: agreement.revision,
    });
    const ownSpaceID = this.happening()?.space?.id;
    const allParties = [...agreement.payers, ...agreement.receivers].map(
      (item) => item.party,
    );
    const counterpartSpace = allParties.find(
      (party) => party.kind === "space" && party.spaceID !== ownSpaceID,
    );
    if (counterpartSpace) {
      this.otherPartyKind.set("space");
      this.counterpartSpaceID.set(counterpartSpace.spaceID);
      this.counterparty.set(undefined);
      // A Space offer stores the COUNTERPART's side as the reporting side;
      // our own segment is its mirror.
      this.reportingSide.set(
        agreement.reportingSpaceSide === "payer" ? "receiver" : "payer",
      );
      return;
    }
    this.otherPartyKind.set("contact");
    const others =
      agreement.reportingSpaceSide === "payer"
        ? agreement.receivers
        : agreement.payers;
    const contact = others.find((item) => item.party.kind === "contact")?.party;
    if (contact?.contactID) {
      const contactID = contact.contactID;
      const stillCurrent = (): boolean =>
        this.happening()?.id === agreement.happeningID &&
        this.happening()?.space?.id === agreement.ownerSpaceID &&
        this.counterparty()?.id === contactID;
      this.counterparty.set({
        id: contactID,
        space: this.space(),
        brief: { title: "Loading contact…" },
      } as IContactWithBriefAndSpace);
      this.contactusSpaceService
        .watchContactBriefs(contact.spaceID)
        .pipe(take(1))
        .subscribe({
          next: (contacts) => {
            if (!stillCurrent()) return;
            const resolved = contacts.find((item) => item.id === contactID);
            if (resolved) {
              this.counterparty.set({ ...resolved, space: this.space() });
            } else {
              this.counterparty.set({
                id: contactID,
                space: this.space(),
                brief: { title: "Unavailable contact" },
              } as IContactWithBriefAndSpace);
            }
          },
          error: () => {
            if (!stillCurrent()) return;
            this.counterparty.set({
              id: contactID,
              space: this.space(),
              brief: { title: "Unavailable contact" },
            } as IContactWithBriefAndSpace);
          },
        });
    }
  }

  protected setOtherPartyKind(kind: string | number | undefined): void {
    if (kind !== "contact" && kind !== "space") return;
    this.otherPartyKind.set(kind);
    this.pendingIDs = undefined;
  }

  protected setCounterpartSpaceID(value: string | null | undefined): void {
    this.counterpartSpaceID.set((value || "").trim());
    this.pendingIDs = undefined;
  }

  /** Confirmed terms are frozen: withdraw the confirmation to reopen them. */
  protected readonly termsAreConfirmed = () =>
    this.loadedAgreement()?.state === "confirmed";

  protected readonly ourUnrevokedConfirmation = () => {
    const agreement = this.loadedAgreement();
    const ownSpaceID = this.happening()?.space?.id;
    if (!agreement || !ownSpaceID) return undefined;
    return agreement.confirmations.find(
      (item) =>
        item.party.kind === "space" &&
        item.party.spaceID === ownSpaceID &&
        !item.revokedAt,
    );
  };

  protected readonly agreementStateLabel = (): string | undefined => {
    const agreement = this.loadedAgreement();
    if (!agreement || this.otherPartyKind() !== "space") return undefined;
    const total = agreement.payers.length + agreement.receivers.length;
    if (agreement.state === "confirmed") {
      return `Confirmed · ${total}/${total} parties`;
    }
    if (agreement.state === "offered") {
      const ownSpaceID = this.happening()?.space?.id;
      const counterpartSpace = [...agreement.payers, ...agreement.receivers]
        .map((item) => item.party)
        .find(
          (party) => party.kind === "space" && party.spaceID !== ownSpaceID,
        );
      return `Offered · awaiting ${counterpartSpace?.spaceID || "the other Space"}`;
    }
    return undefined;
  };

  protected confirmOwnSide(): void {
    const agreement = this.loadedAgreement();
    const ownSpaceID = this.happening()?.space?.id;
    if (!agreement || !ownSpaceID || this.confirmingOwnSide()) return;
    this.pendingConfirmOperationID ||= `agreement-confirm-${crypto.randomUUID()}`;
    const operationID = this.pendingConfirmOperationID;
    this.confirmingOwnSide.set(true);
    this.happeningService
      .confirmFinancialAgreement({
        reportingSpaceID: agreement.ownerSpaceID,
        ownerSpaceID: agreement.ownerSpaceID,
        agreementID: agreement.agreementID,
        expectedRevision: agreement.revision,
        termsRevision: agreement.termsRevision,
        operationID,
        party: { kind: "space", spaceID: ownSpaceID },
      })
      .subscribe({
        next: () => {
          this.pendingConfirmOperationID = undefined;
          this.loadAgreementHistory(
            agreement.ownerSpaceID,
            agreement.agreementID,
          );
        },
        error: (error) => {
          this.confirmingOwnSide.set(false);
          this.errorLogger.logErrorHandler(
            "Failed to confirm our side of the payment agreement",
          )(error);
        },
        complete: () => this.confirmingOwnSide.set(false),
      });
  }

  protected withdraw(): void {
    const agreement = this.loadedAgreement();
    const ownSpaceID = this.happening()?.space?.id;
    if (!agreement || !ownSpaceID || this.withdrawing()) return;
    this.pendingWithdrawOperationID ||= `agreement-revoke-${crypto.randomUUID()}`;
    const operationID = this.pendingWithdrawOperationID;
    this.withdrawing.set(true);
    this.happeningService
      .revokeFinancialAgreement({
        reportingSpaceID: agreement.ownerSpaceID,
        ownerSpaceID: agreement.ownerSpaceID,
        agreementID: agreement.agreementID,
        expectedRevision: agreement.revision,
        termsRevision: agreement.termsRevision,
        operationID,
        party: { kind: "space", spaceID: ownSpaceID },
      })
      .subscribe({
        next: () => {
          this.pendingWithdrawOperationID = undefined;
          this.loadAgreementHistory(
            agreement.ownerSpaceID,
            agreement.agreementID,
          );
        },
        error: (error) => {
          this.withdrawing.set(false);
          this.errorLogger.logErrorHandler(
            "Failed to withdraw our confirmation of the payment agreement",
          )(error);
        },
        complete: () => this.withdrawing.set(false),
      });
  }

  protected copyOfferLink(): void {
    const agreement = this.loadedAgreement();
    if (!agreement) return;
    const counterpartSpace = [...agreement.payers, ...agreement.receivers]
      .map((item) => item.party)
      .find(
        (party) =>
          party.kind === "space" &&
          party.spaceID !== this.happening()?.space?.id,
      );
    if (!counterpartSpace) return;
    const path = spacePageUrl(
      {
        id: counterpartSpace.spaceID,
        type: OFFER_LINK_SPACE_TYPE,
      } as ISpaceContext,
      "payment-offer",
    );
    if (!path) return;
    const url = `${location.origin}${path}?owner=${agreement.ownerSpaceID}&agreement=${agreement.agreementID}`;
    navigator.clipboard
      .writeText(url)
      .then(() => {
        this.linkCopied.set(true);
        setTimeout(() => this.linkCopied.set(false), 3000);
      })
      .catch(this.errorLogger.logErrorHandler("Failed to copy the offer link"));
  }

  protected selectCounterparty(): void {
    const componentProps: IContactSelectorProps = {
      space: this.space(),
      okButtonLabel: "Choose",
    };
    const selected = this.counterparty();
    void this.contactsSelector.selectMultipleContacts({
      title: "Choose the other party",
      selectedItems: selected ? [selected] : [],
      componentProps,
      onSelected: (contacts) => {
        this.counterparty.set(contacts?.[0]);
        this.pendingIDs = undefined;
        return Promise.resolve();
      },
    });
  }

  protected selectPrice(priceID: string): void {
    this.selectedPriceID.set(priceID);
    this.pendingIDs = undefined;
  }

  protected setReportingSide(side: string | number | undefined): void {
    if (side !== "payer" && side !== "receiver") return;
    this.reportingSide.set(side);
    this.pendingIDs = undefined;
  }

  protected setQuantity(raw: string | number | null | undefined): void {
    const value = Number(raw);
    this.quantity.set(Number.isSafeInteger(value) && value > 0 ? value : 0);
    this.pendingIDs = undefined;
  }

  protected setEffectiveFromISO(value: string | null | undefined): void {
    this.effectiveFromISO.set(value || "");
    this.pendingIDs = undefined;
  }

  protected canSaveAgreement(): boolean {
    const happening = this.happening();
    const spaceID = happening?.space?.id;
    const otherPartyChosen =
      this.otherPartyKind() === "space"
        ? !!this.counterpartSpaceID() && this.counterpartSpaceID() !== spaceID
        : !!this.counterparty()?.id;
    return !!(
      happening?.id &&
      spaceID &&
      happening.dbo &&
      this.selectedPriceID() &&
      otherPartyChosen &&
      this.quantity() > 0 &&
      /^\d{4}-\d{2}-\d{2}$/.test(this.effectiveFromISO()) &&
      this.agreementLoadState() === "ready" &&
      !this.termsAreConfirmed() &&
      !this.savingAgreement()
    );
  }

  protected saveAgreement(): void {
    const happening = this.happening();
    const spaceID = happening?.space?.id;
    const happeningID = happening?.id;
    const happeningDbo = happening?.dbo;
    const isSpaceOffer = this.otherPartyKind() === "space";
    const counterpartyID = this.counterparty()?.id;
    const counterpartSpaceID = this.counterpartSpaceID();
    if (
      !this.canSaveAgreement() ||
      !happeningID ||
      !spaceID ||
      !happeningDbo ||
      (isSpaceOffer ? !counterpartSpaceID : !counterpartyID)
    ) {
      return;
    }
    const side = this.reportingSide();
    const selectedPriceID = this.selectedPriceID();
    const quantity = this.quantity();
    const effectiveFromISO = this.effectiveFromISO();
    const existingAgreement = this.savedAgreement();
    this.pendingIDs ||= {
      agreementID:
        existingAgreement?.agreementID || `agreement-${crypto.randomUUID()}`,
      operationID: `agreement-operation-${crypto.randomUUID()}`,
    };
    const ids = this.pendingIDs;
    this.savingAgreement.set(true);
    // A Space offer is authored from the owner's side but the reporting
    // grant it creates is issued to the COUNTERPART Space -- that is who
    // needs read access to accept it -- and its side is the mirror of "Our
    // Space pays/receives": if our Space pays, the counterpart receives.
    const reportingSpaceID = isSpaceOffer ? counterpartSpaceID : spaceID;
    const reportingSpaceSide = isSpaceOffer
      ? side === "payer"
        ? "receiver"
        : "payer"
      : side;
    const otherParty = isSpaceOffer
      ? { kind: "space" as const, spaceID: counterpartSpaceID }
      : {
          kind: "contact" as const,
          spaceID,
          contactID: counterpartyID as string,
        };
    this.happeningService
      .resolveFinancialEnrollment({
        ownerSpaceID: spaceID,
        happeningID,
        operationID: `enrollment-${ids.operationID}`,
        scope: { kind: "whole_happening", subjects: [] },
      })
      .pipe(
        switchMap((enrollment) =>
          this.happeningService.saveFinancialAgreement({
            ownerSpaceID: spaceID,
            reportingSpaceID,
            agreementID: ids.agreementID,
            enrollmentID: enrollment.enrollmentID,
            happeningID,
            priceID: selectedPriceID,
            expectedPriceRevision: happeningDbo.priceRevision || 0,
            quantity,
            operationID: ids.operationID,
            expectedRevision: existingAgreement?.revision || 0,
            state: isSpaceOffer ? "offered" : "recorded_external",
            reportingSpaceSide,
            payers: [
              {
                party:
                  side === "payer" ? { kind: "space", spaceID } : otherParty,
                shares: 1,
              },
            ],
            receivers: [
              {
                party:
                  side === "receiver" ? { kind: "space", spaceID } : otherParty,
                shares: 1,
              },
            ],
            contactAttributions: [],
            assetAttributions: [],
            effectiveFromISO,
          }),
        ),
      )
      .subscribe({
        next: (saved) => {
          const current = this.happening();
          if (current?.id !== happeningID || current.space?.id !== spaceID) {
            return;
          }
          this.savedAgreement.set({
            agreementID: saved.agreementID,
            revision: saved.revision,
          });
          this.loadAgreementHistory(spaceID, saved.agreementID);
          this.pendingIDs = undefined;
        },
        error: (error) => {
          this.savingAgreement.set(false);
          this.errorLogger.logErrorHandler(
            "Failed to save the selected payment option",
          )(error);
        },
        complete: () => this.savingAgreement.set(false),
      });
  }
}

function localDateISO(date: Date): string {
  const month = String(date.getMonth() + 1).padStart(2, "0");
  const day = String(date.getDate()).padStart(2, "0");
  return `${date.getFullYear()}-${month}-${day}`;
}

function localMonthISO(date: Date): string {
  return localDateISO(date).slice(0, 7);
}
