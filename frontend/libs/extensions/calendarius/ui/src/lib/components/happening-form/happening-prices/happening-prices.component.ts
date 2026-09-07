import { CurrencyPipe } from "@angular/common";
import {
  ChangeDetectionStrategy,
  Component,
  EventEmitter,
  effect,
  Output,
  signal,
  computed,
  inject,
  input,
} from "@angular/core";
import { RouterLink } from "@angular/router";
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
// TODO(contract): extensions may import only `*-contract` packages, but this
// component still pulls `ContactTitlePipe` and `ContactsSelectorService` from
// `@sneat/extension-contactus-ui`. The contract package now exposes a
// `contactTitle()` function and a `CONTACTS_SELECTOR` / `IContactsSelectorService`
// injection token that look like the intended replacements, but swapping to
// them here would depend on the host actually providing `CONTACTS_SELECTOR`
// (host wiring lands in wave 3) and on reworking the template's pipe usage
// into a computed value. Left as-is pending a founder/contract-owner call;
// flagged in the wave-2 landing PR comment rather than blocking landing.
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
 * How the payment option being drafted/loaded is meant to be handled:
 * - "recorded_external": the option already agreed with the contact out of
 *   band; recorded for our own bookkeeping only (unchanged legacy
 *   behaviour).
 * - "offered": an in-app offer sent to the contact for confirmation. Per the
 *   founder decision, cross-Space linking is done via the contact record
 *   (invitus), never by typing a Space ID -- there is no more "Another
 *   Space" party kind.
 */
type AgreementMode = "recorded_external" | "offered";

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
    RouterLink,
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
  protected readonly agreementMode = signal<AgreementMode>("recorded_external");
  protected readonly counterparty = signal<
    IContactWithBriefAndSpace | undefined
  >(undefined);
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
    this.agreementMode.set("recorded_external");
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
    this.agreementMode.set(
      agreement.state === "recorded_external"
        ? "recorded_external"
        : "offered",
    );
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

  protected setAgreementMode(mode: string | number | undefined): void {
    if (mode !== "recorded_external" && mode !== "offered") return;
    this.agreementMode.set(mode);
    this.pendingIDs = undefined;
  }

  /** Whether the chosen contact can confirm in-app: they must already be
   * linked to a Sneat.app user (set by Invitus when they claim an invite). */
  protected readonly counterpartHasUser = computed<boolean>(
    () => !!this.counterparty()?.brief?.userID,
  );

  protected readonly inviteContactUrl = computed<string | undefined>(() => {
    const contactID = this.counterparty()?.id;
    if (!contactID) return undefined;
    return spacePageUrl(this.space(), `contact/${contactID}`);
  });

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
    if (!agreement || this.agreementMode() !== "offered") return undefined;
    if (agreement.state === "confirmed") {
      return "Confirmed";
    }
    if (agreement.state === "offered") {
      const contact = this.counterparty();
      const title = contact?.brief?.title;
      return `Offered to ${title || "the contact"} · awaiting confirmation`;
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

  /**
   * Space-agnostic: the counterpart's Space is discovered from their signed-in
   * user via the top-level `payment-offer` app route (item 3), never typed in
   * here -- see the founder decision against manual Space IDs.
   */
  protected copyOfferLink(): void {
    const agreement = this.loadedAgreement();
    if (!agreement) return;
    const url = `${location.origin}/payment-offer?owner=${agreement.ownerSpaceID}&agreement=${agreement.agreementID}`;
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
    const otherPartyChosen = !!this.counterparty()?.id;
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
    const counterpartyID = this.counterparty()?.id;
    if (!this.canSaveAgreement() || !happeningID || !spaceID || !happeningDbo || !counterpartyID) {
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
    // The counterpart is always our own Space's contact -- cross-Space
    // linking happens via Invitus when the contact claims an invite and
    // gains a userID, never by typing a Space ID (founder decision).
    const reportingSpaceID = spaceID;
    const reportingSpaceSide = side;
    const otherParty = {
      kind: "contact" as const,
      spaceID,
      contactID: counterpartyID,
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
            state: this.agreementMode(),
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
