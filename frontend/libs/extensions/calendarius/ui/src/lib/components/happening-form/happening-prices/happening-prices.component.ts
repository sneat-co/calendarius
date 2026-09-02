import { CurrencyPipe } from '@angular/common';
import {
  ChangeDetectionStrategy,
  Component,
  EventEmitter,
  Output,
  signal,
  inject,
  input
} from '@angular/core';
import {
  IonButton,
  IonButtons,
  IonCard,
  IonCheckbox,
  IonIcon,
  IonItem,
  IonItemDivider,
  IonLabel,
  IonSpinner,
  ModalController,
} from '@ionic/angular';
import { Decimal64p2Pipe } from '@sneat/components';
import { ErrorLogger, IErrorLogger } from '@sneat/core';
import { IHappeningBrief, IHappeningContext, IHappeningPrice } from '@sneat/extension-calendarius-contract';
import {
  HappeningService,
  IHappeningPricesRequest,
} from '../../../services/happening.service';
import { HappeningPriceModalComponent } from '../happening-price-form/happening-price-modal.component';

@Component({
  selector: 'sneat-happening-pricing',
  templateUrl: 'happening-prices.component.html',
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
    IonCheckbox,
    CurrencyPipe,
  ],
})
export class HappeningPricesComponent {
  private readonly errorLogger = inject<IErrorLogger>(ErrorLogger);
  private readonly modalCtrl = inject(ModalController);
  private readonly happeningService = inject(HappeningService);

  // TODO: Skipped for migration because:
  //  Your application code writes to the input. This prevents migration.
  readonly happening = input.required<IHappeningContext | undefined>();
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
              'happeningChange'
            ] as EventEmitter<IHappeningContext>;
            modalHappeningChange.subscribe({
              next: (happening: IHappeningContext) => {
                this.happeningChange.emit(happening);
              },
            });
          })
          .catch(
            this.errorLogger.logErrorHandler(
              'Failed to present modal of new price form',
            ),
          );
      })
      .catch(
        this.errorLogger.logErrorHandler(
          'Failed to create modal of new price form',
        ),
      );
  }

  protected deletePrice(price: IHappeningPrice): void {
    if (!confirm('Are you sure you want delete this price?')) {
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

  protected priceChecked(price: IHappeningPrice, event: Event): void {
    event.stopPropagation();
    event.preventDefault();

    const happening = this.happening();
    if (!happening) {
      return;
    }

    const isChecked = !!(event as CustomEvent).detail.checked;
    const expenseQuantity = isChecked ? 1 : 0;

    if (!happening?.id) {
      const setPrices = <T extends IHappeningBrief>(h: T): T => ({
        ...h,
        prices: h.prices?.map((p) =>
          p.id === price.id ? { ...p, expenseQuantity } : p,
        ),
      });

      let updatedHappening = happening;
      if (updatedHappening?.brief) {
        updatedHappening = {
          ...happening,
          brief: setPrices(updatedHappening.brief),
        };
      }
      if (updatedHappening?.dbo) {
        updatedHappening = {
          ...updatedHappening,
          dbo: setPrices(updatedHappening.dbo),
        };
      }
      this.happeningChange.emit(updatedHappening);
      return;
    }

    this.updatingPriceIDs.set([...this.updatingPriceIDs(), price.id]);

    const request: IHappeningPricesRequest = {
      spaceID: happening?.space?.id || '',
      happeningID: happening?.id || '',
      prices: [{ ...price, expenseQuantity }],
    };
    this.happeningService.setHappeningPrices(request).subscribe({
      error: this.errorLogger.logErrorHandler(
        `Failed to update happening price with ID=${price.id}`,
      ),
      complete: () => {
        this.updatingPriceIDs.set(
          this.updatingPriceIDs().filter((id) => id !== price.id),
        );
      },
    });
  }
}
