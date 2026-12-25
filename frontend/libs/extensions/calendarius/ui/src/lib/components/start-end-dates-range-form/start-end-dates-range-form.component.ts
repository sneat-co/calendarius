import {
  ChangeDetectionStrategy,
  Component,
  model,
  OnChanges,
  signal,
  SimpleChanges,
} from '@angular/core';
import {
  IonCheckbox,
  IonCol,
  IonGrid,
  IonInput,
  IonItem,
  IonRow,
} from '@ionic/angular';
import { IDateTime, ITiming } from '@sneat/extension-calendarius-contract';

@Component({
  selector: 'sneat-start-end-dates-range-form',
  templateUrl: './start-end-dates-range-form.component.html',
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [IonGrid, IonRow, IonCol, IonItem, IonCheckbox, IonInput],
})
export class StartEndDatesRangeFormComponent implements OnChanges {
  // TODO: Skipped for migration because:
  //  Your application code writes to the input. This prevents migration.
  readonly timing = model.required<ITiming | undefined>();

  protected startEnabled = signal(false);
  protected endEnabled = signal(false);

  protected onStartChecked(event: Event): void {
    const ce = event as CustomEvent;
    const checked = ce.detail.checked;
    this.startEnabled.set(checked);
    const timingValue = this.timing();
    let start = timingValue?.start;
    if (!start?.date) {
      start = { ...start, date: new Date().toISOString().substring(0, 10) };
      const timing = { ...timingValue, start };
      this.timing.set(timing);
    }
  }

  protected onEndChecked(event: Event): void {
    const ce = event as CustomEvent;
    const checked = ce.detail.checked;
    this.endEnabled.set(checked);
    const timing = this.timing();
    if (!checked && timing?.end?.date) {
      this.timing.set({ ...timing, end: { ...timing.end, date: undefined } });
    }
  }

  protected onStartChanged(event: Event): void {
    const ce = event as CustomEvent;
    const date = ce.detail.value;
    const timingValue = this.timing();
    const start: IDateTime | undefined = timingValue?.start;
    const timing = { ...timingValue, start: { ...start, date } };
    this.timing.set(timing);
  }

  protected onEndChanged(event: Event): void {
    const ce = event as CustomEvent;
    const date = ce.detail.value;
    const timingValue = this.timing();
    const end: IDateTime | undefined = timingValue?.end;
    const timing: ITiming = {
      ...timingValue,
      end: { ...end, date },
      start: timingValue?.start || { date, time: '' },
    };
    this.timing.set(timing);
  }

  public ngOnChanges(changes: SimpleChanges): void {
    // console.log('StartEndDatesRangeFormComponent.ngOnChanges', { changes });
    if (changes['timing']) {
      const timing = this.timing();
      if (timing?.start?.date && !this.startEnabled()) {
        this.startEnabled.set(true);
      }
      if (timing?.end?.date && !this.endEnabled()) {
        this.endEnabled.set(true);
      }
    }
  }
}
