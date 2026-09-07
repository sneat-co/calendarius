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
import { ISpaceContext } from "@sneat/space-models";
import { switchMap, take } from "rxjs";
import { HappeningService } from "../../../services/happening.service";
import { HappeningPriceModalComponent } from "../happening-price-form/happening-price-modal.component";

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
  protected readonly counterparty = signal<
    IContactWithBriefAndSpace | undefined
  >(undefined);
  protected readonly savingAgreement = signal(false);
  protected readonly savedAgreement = signal<
    { agreementID: string; revision: number } | undefined
  >(undefined);
  protected readonly agreementLoadIssue = signal<string | undefined>(undefined);
  protected readonly agreementLoadState = signal<"loading" | "ready" | "failed">("loading");
  protected readonly agreementHistory = signal<
    readonly IFinancialAgreementRevisionView[]
  >([]);
  protected readonly agreementHistoryComplete = signal(true);
  private loadedAgreementKey = "";
  private pendingIDs?: { agreementID: string; operationID: string };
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
    this.savedAgreement.set(undefined);
    this.agreementHistory.set([]);
  }

  private loadAgreementHistory(ownerSpaceID: string, agreementID: string): void {
    this.happeningService
      .readFinancialAgreements({ ownerSpaceID, agreementID, historyLimit: 10 })
      .subscribe({
        next: (result) => {
          const selected = this.savedAgreement();
          if (selected?.agreementID !== agreementID || result.agreement.ownerSpaceID !== ownerSpaceID || result.agreement.agreementID !== agreementID) return;
          this.agreementHistory.set(result.revisions);
          this.agreementHistoryComplete.set(result.historyComplete);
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
    this.savedAgreement.set({
      agreementID: agreement.agreementID,
      revision: agreement.revision,
    });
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
    return !!(
      happening?.id &&
      happening.space?.id &&
      happening.dbo &&
      this.selectedPriceID() &&
      this.counterparty()?.id &&
      this.quantity() > 0 &&
      /^\d{4}-\d{2}-\d{2}$/.test(this.effectiveFromISO()) &&
      this.agreementLoadState() === "ready" &&
      !this.savingAgreement()
    );
  }

  protected saveAgreement(): void {
    const happening = this.happening();
    const spaceID = happening?.space?.id;
    const happeningID = happening?.id;
    const happeningDbo = happening?.dbo;
    const counterpartyID = this.counterparty()?.id;
    if (
      !this.canSaveAgreement() ||
      !happeningID ||
      !spaceID ||
      !happeningDbo ||
      !counterpartyID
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
            reportingSpaceID: spaceID,
            agreementID: ids.agreementID,
            enrollmentID: enrollment.enrollmentID,
            happeningID,
            priceID: selectedPriceID,
            expectedPriceRevision: happeningDbo.priceRevision || 0,
            quantity,
            operationID: ids.operationID,
            expectedRevision: existingAgreement?.revision || 0,
            state: "recorded_external",
            reportingSpaceSide: side,
            payers: [
              {
                party:
                  side === "payer"
                    ? { kind: "space", spaceID }
                    : { kind: "contact", spaceID, contactID: counterpartyID },
                shares: 1,
              },
            ],
            receivers: [
              {
                party:
                  side === "receiver"
                    ? { kind: "space", spaceID }
                    : { kind: "contact", spaceID, contactID: counterpartyID },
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
