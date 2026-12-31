import { DatePipe } from '@angular/common';
import {
  ChangeDetectionStrategy,
  Component,
  EventEmitter,
  OnChanges,
  Output,
  SimpleChanges,
  ViewChild,
  inject,
  input,
  model,
  signal,
} from '@angular/core';
import {
  FormControl,
  FormsModule,
  ReactiveFormsModule,
  UntypedFormGroup,
  Validators,
} from '@angular/forms';
import {
  IonAccordion,
  IonAccordionGroup,
  IonButton,
  IonButtons,
  IonCol,
  IonGrid,
  IonIcon,
  IonInput,
  IonItem,
  IonLabel,
  IonModal,
  IonRow,
  IonSelect,
  IonSelectOption,
  ModalController,
} from '@ionic/angular';
import {
  dateToIso,
  isoStringsToDate,
  isValidaTimeString,
  isValidDateString,
  SneatSelectAllOnFocusDirective,
} from '@sneat/core';
import { HappeningType, ITiming } from '@sneat/extension-calendarius-contract';
import { dateToTimeOnlyStr } from '@sneat/extension-calendarius-contract';
import { ErrorLogger, IErrorLogger } from '@sneat/core';
import { civilDate, isTomorrow, nextCivilDay } from '../calendar-core';
import { StartEndDatesRangeFormComponent } from '../start-end-dates-range-form/start-end-dates-range-form.component';
import { TimeSelectorComponent } from './time-selector.component';

const minutesInDay = 24 * 60;

@Component({
  changeDetection: ChangeDetectionStrategy.OnPush,
  selector: 'sneat-start-end-datetime-form',
  templateUrl: 'start-end-datetime-form.component.html',
  styles: `
    .range { margin: .25rem 1rem; }
    .range-row {
      display: grid;
      grid-template-columns: minmax(2.5rem, auto) minmax(0, 1fr) minmax(0, 1fr);
      align-items: center;
      gap: .5rem;
      border-bottom: 1px solid var(--ion-color-light-shade);
    }
    .range-row ion-input { min-width: 0; min-height: 44px; }
    :host-context(.ion-palette-dark) .range-row ion-input { color-scheme: dark; }
    .end-day { color: var(--ion-color-medium); }
    .timing-options, .range-error, .range-submit { margin: .25rem 1rem; }
    .timing-options summary { min-height: 44px; align-content: center; cursor: pointer; }
    .range-error { color: var(--ion-color-danger); }
  `,
  imports: [
    ReactiveFormsModule,
    FormsModule,
    DatePipe,
    TimeSelectorComponent,
    StartEndDatesRangeFormComponent,
    SneatSelectAllOnFocusDirective,
    IonAccordion,
    IonAccordionGroup,
    IonGrid,
    IonRow,
    IonCol,
    IonItem,
    IonInput,
    IonLabel,
    IonButtons,
    IonButton,
    IonIcon,
    IonModal,
    IonSelectOption,
    IonSelect,
  ],
})
export class StartEndDatetimeFormComponent implements OnChanges {
  private readonly errorLogger = inject<IErrorLogger>(ErrorLogger);
  private readonly modalController = inject(ModalController);

  readonly addSlotLabel = input<string | undefined>(undefined);
  readonly editableStartDate = input(false);
  readonly editableEndDate = input(false);
  readonly saving = input(false);
  readonly mode = input.required<HappeningType | undefined>();
  readonly date = input.required<string | undefined>();
  /** Editing one occurrence. Otherwise `date` is only the suggested start. */
  readonly occurrence = input(false);

  // TODO: Skipped for migration because:
  //  Your application code writes to the input. This prevents migration.
  readonly timing = model.required<ITiming>();

  @Output() readonly addClick = new EventEmitter<ITiming>();

  @ViewChild('durationInput') durationInput?: IonInput;
  @ViewChild('startDateInput') private startDateInput?: IonInput;
  @ViewChild('startTimeInput') private startTimeInput?: IonInput;
  @ViewChild('endTimeInput') private endTimeInput?: IonInput;

  protected readonly endTimeError = signal('');

  focusPrimaryControl(): void {
    this.focusTimingInput(this.startDateInput ?? this.startTimeInput);
  }

  private focusTimingInput(input?: IonInput): void {
    // The native control may still be hydrating after a keyed form reload.
    void input?.getInputElement().then(element => {
      if (element?.isConnected) {
        element.focus();
      }
    });
  }

  protected readonly today = new Date();
  protected maxDate = new Date(this.today.getFullYear() + 1, 11, 31)
    .toISOString()
    .substring(0, 10);

  protected tab: 'duration' | 'end' = 'duration';
  protected durationUnits: 'minutes' | 'hours' = 'minutes';
  // protected startDateVal? = new Date().toISOString().substring(0, 10);

  protected readonly startDate = new FormControl<string>(
    '', //TODO: set to current date only for single happenings: new Date().toISOString().substring(0, 10),
    {
      // dateToIso(new Date())
      validators: Validators.required,
    },
  );
  protected readonly endDate = new FormControl<string>('', {
    // validators: Validators.required,
  });
  protected readonly startTime = new FormControl<string>('', {
    validators: [Validators.required, Validators.pattern(/[0-2]\d:[0-5]\d/)],
  });
  protected readonly endTime = new FormControl<string>('', {
    validators: [Validators.required, Validators.pattern(/[0-2]\d:[0-5]\d/)],
  });
  protected readonly duration = new FormControl<number>(60, {
    validators: [
      Validators.required,
      // The control does not exist yet when it validates its first value.
      (control) =>
        this.durationInMinutes(control.value) === undefined
          ? { duration: true }
          : null,
    ],
  });

  protected readonly form = new UntypedFormGroup({
    startDate: this.startDate,
    startTime: this.startTime,
    endTime: this.endTime,
    duration: this.duration,
  });

  protected onTimingChanged(timing: ITiming | undefined): void {
    if (timing) {
      this.timing.set(timing);
    }
  }

  protected get disabled(): boolean {
    return !this.mode();
  }

  protected get hideStartDate(): boolean {
    return this.mode() === 'recurring';
  }

  // public get timing(): ITiming {
  // 	let start: IDateTime = {
  // 		time: this.startTime.value || '',
  // 	};
  // 	if (this.startDate.value) {
  // 		start = { ...start, date: this.startDate.value };
  // 	}
  // 	let end: IDateTime = {
  // 		time: this.endTime.value || '',
  // 	};
  // 	if (this.endDate.value) {
  // 		end = { ...end, date: this.endDate.value };
  // 	}
  // 	const timing: ITiming = {
  // 		start, end,
  // 		durationMinutes: Number(this.duration.value),
  // 	};
  // 	return timing;
  // }

  // Nothing may be saved while the duration cannot be stored: the timing still
  // has the end before it. A stored event of a day or longer that nobody
  // touched keeps its end, so its other fields can be saved.
  public get isDurationValid(): boolean {
    return !this.showsDurationOptions() || this.duration.valid || this.duration.pristine;
  }

  // Is public property as might be used by component's parent component
  public get isValid(): boolean {
    this.form.markAllAsTouched();
    return (
      this.isDurationValid &&
      isValidaTimeString(this.startTime.value || '') &&
      (this.mode() === 'single'
        ? !!civilDate(this.startDate.value || undefined) && isValidaTimeString(this.endTime.value || '')
        : !this.endTime.value || isValidaTimeString(this.endTime.value))
    );
  }

  constructor() {
    this.endTime.disable();
  }

  ngOnChanges(changes: SimpleChanges): void {
    if (changes['mode'] && this.mode() === 'single') {
      this.endTime.enable({ emitEvent: false });
    }

    if (changes['date']) {
      this.onDateChanged();
    }

    const happeningSlotChange = changes['timing'];
    if (happeningSlotChange?.currentValue) {
      this.onTimingChange();
    }
  }

  protected readonly civilDate = civilDate;

  protected showsDurationOptions(): boolean {
    if (this.mode() !== 'single' || this.occurrence()) {
      return true;
    }
    const start = this.timing().start;
    const end = this.timing().end;
    const startDay = civilDate(start?.date);
    const endDay = civilDate(end?.date);
    return !this.editableEndDate() && (!startDay || !endDay ||
      (endDay.getTime() - startDay.getTime() < 86_400_000 ||
        (end?.date === nextCivilDay(start?.date) && (end?.time || '') < (start?.time || ''))));
  }

  protected displayEndDate(): string | undefined {
    return (!this.occurrence() && this.timing().end?.date) || this.inferredEndDate();
  }

  private inferredEndDate(): string | undefined {
    const date = this.startDate.value || undefined;
    const start = this.startTime.value;
    const end = this.endTime.value;
    return start && end && end < start ? nextCivilDay(date) : date;
  }

  protected onEndDateChanged(): void {
    const timing = this.timing();
    this.timing.set({ ...timing, end: { ...timing.end, date: this.endDate.value || '' } });
  }

  private onDateChanged(): void {

    if (this.mode() === 'single') {
      if (!this.startDate.dirty) {
        const date = this.date() || new Date().toISOString().substring(0, 10);
        this.startDate.setValue(date);
      }
    } else {
      this.startDate.setValue('');
    }
  }

  private onTimingChange(): void {
    // if (this.happeningSlot.repeats === 'UNKNOWN') {
    // 	this.setRepeatsBasedOnHappeningType();
    // }
    if (!this.startDate.dirty) {
      const startDate = this.timing().start?.date || (this.mode() === 'single' ? this.date() : undefined);
      if (startDate) {
        this.startDate.setValue(startDate);
      }
    }
    const timing = this.timing();
    if (!this.startTime.dirty) {
      this.startTime.setValue(timing.start?.time || '');
    }
    if (!this.endDate.dirty) {
      this.endDate.setValue(timing.end?.date || '');
    }
    if (!this.endTime.dirty) {
      this.endTime.setValue(timing.end?.time || '');
    }
    if (!this.isDurationValid) {
      return; // Keep what the person typed, with the message about it.
    }
    this.setDuration();
  }

  protected setStartTime(value: string): void {
    if (!isValidaTimeString(value)) {
      this.errorLogger.logError(
        new Error('not valid time string:' + value),
        'Invalid start time',
      );
      return;
    }
    this.modalController.dismiss().catch(console.error);
    this.startTime.setValue(value);
    this.timing.set({
      ...this.timing(),
      start: { ...this.timing().start, time: value },
    });
    this.setEndTime();
    this.emitTimingChanged('setStartTime');
    setTimeout(() => {
      this.durationInput
        ?.setFocus()
        .then(() => {
          // TODO: Remove this workaround once SneatSelectAllOnFocusDirective is fixed
          this.durationInput?.getInputElement()?.then((el) => el.select());
        })
        .catch(
          this.errorLogger.logErrorHandler(
            'Failed to set focus to duration input',
          ),
        );
    }, 50);
  }

  protected addToStart(v: { days?: number; hours?: number }): void {
    let d: Date | undefined = undefined;
    try {
      let startDate = this.startDate.value || '';
      let startTime = this.startTime.value || '';
      d = isoStringsToDate(startDate || '2000-01-01', startTime);
      if (v.days) {
        d.setDate(d.getDate() + v.days);
      }
      if (v.hours) {
        d.setTime(d.getTime() + v.hours * 60 * 60 * 1000);
      }
      if (this.startDate.value) {
        // For recurring events startDate is not set
        startDate = dateToIso(d);
        this.timing.set({
          ...this.timing(),
          start: { ...this.timing().start, date: startDate },
        });
        this.startDate.setValue(startDate);
      }
      if (this.startTime.value) {
        startTime = dateToTimeOnlyStr(d);
        this.timing.set({
          ...this.timing(),
          start: { ...this.timing().start, time: startTime },
        });
        this.startTime.setValue(startTime);
      }
      this.setEndTime();
      this.emitTimingChanged('addToStart');
    } catch (e) {
      throw new Error(
        `failed to add ${JSON.stringify(v)} to ${d} [${this.startDate.value} ${
          this.startTime.value
        }]: ${e}`,
        { cause: e },
      );
    }
  }

  // private setRepeatsBasedOnHappeningType(): void {
  // 	switch (this.mode) {
  // 		case 'recurring':
  // 			this.happeningSlot = {...this.happeningSlot};
  // 			break;
  // 		case 'single':
  // 			this.happeningSlot = {...this.happeningSlot};
  // 			break;
  // 	}
  // }

  protected setStartDate(event: Event, code: 'today' | 'tomorrow'): void {
    const today = new Date();
    let d: Date;
    switch (code) {
      case 'today':
        d = today;
        break;
      case 'tomorrow':
        d = new Date();
        d.setDate(today.getDate() + 1);
        break;
    }
    if (d) {
      const date = dateToIso(d);
      this.startDate.setValue(date);
      this.onStartDateChanged();
    }
  }

  private emitTimingChanged(_source?: string): void {
    void _source;
    this.timing.set({ ...this.timing() });
  }

  protected addSlot(): void {
    if (this.saving()) {
      return;
    }
    if (!this.isValid) {
      if (this.mode() === 'single' && !isValidaTimeString(this.endTime.value || '')) {
        this.endTimeError.set('Enter an end time.');
        this.focusTimingInput(this.endTimeInput);
      }
      return;
    }
    this.endTimeError.set('');
    const timing = this.timing();
    const dated = this.mode() === 'single' && !this.editableEndDate()
      ? { ...timing, end: { ...timing.end, date: this.displayEndDate() } }
      : timing;
    this.timing.set({ ...dated });
    this.addClick.emit(dated);
  }

  protected onStartTimeBlur(): void {
    // console.log('StartEndDatetimeFormComponent.onStartTimeBlur()');
    const startTime = (this.startTime.value as string) || '';
    if (startTime.match(/^\d{2}$/)) {
      this.startTime.setValue(startTime + ':00');
    }
  }

  protected onStartDateChanged(): void {
    let startDate = this.startDate.value || '';
    if (startDate.includes('T')) {
      startDate = startDate.split('T')[0];
      this.startDate.setValue(startDate);
    }
    const slot = this.timing();
    const oldStart = civilDate(slot.start?.date);
    const oldEnd = civilDate(slot.end?.date);
    const newStart = civilDate(startDate);
    if (!newStart) {
      return;
    }
    const shiftedEnd = !this.editableEndDate() && oldStart && oldEnd
      ? new Date(newStart.getTime() + oldEnd.getTime() - oldStart.getTime()).toISOString().slice(0, 10)
      : slot.end?.date;
    this.timing.set({
      ...slot,
      start: { ...slot.start, date: startDate },
      ...(shiftedEnd && { end: { ...slot.end, date: shiftedEnd } }),
    });
    if (
      (!this.startTime.value ||
        isValidaTimeString(this.startTime.value as string)) &&
      (!this.endTime.value ||
        isValidaTimeString(this.endTime.value as string)) &&
      (!this.startDate.value ||
        isValidDateString(this.startDate.value as string))
    ) {
      this.emitTimingChanged('onStartDateChanged');
    }
  }

  protected onStartTimeChanged(): void {
    const slot = this.timing();
    this.timing.set({
      ...slot,
      start: { ...slot.start, time: this.startTime.value || '' },
    });
    const timing = this.timing();
    if (
      timing.start?.time &&
      !timing.start?.date &&
      this.startDate.value
    ) {
      this.timing.set({
        ...timing,
        start: { ...timing.start, date: this.startDate.value },
      });
    }
    if (this.mode() === 'single') {
      if (!this.endTime.value && isValidaTimeString(this.startTime.value || '') && !this.editableEndDate()) {
        this.setEndTime();
      } else {
        this.setDuration();
      }
      this.emitTimingChanged('onStartTimeChanged');
    } else if (isValidaTimeString(this.startTime.value as string) && this.duration.value) {
      this.setEndTime();
    }
  }

  protected onDurationChanged(): void {
    // console.log('StartEndDatetimeFormComponent.onDurationChanged()');
    if (this.showsDurationOptions() && isValidaTimeString(this.startTime.value as string)) {
      this.setEndTime();
    } else {
      this.emitTimingChanged('onDurationChanged');
    }
  }

  protected onDurationUnitsChanged(units: 'minutes' | 'hours'): void {
    const shownMinutes = this.shownMinutes();
    this.durationUnits = units;
    if (this.duration.dirty) {
      // A person typed the number: it now counts the other units.
      this.duration.updateValueAndValidity();
      this.onDurationChanged();
    } else {
      this.showDuration(Math.round(shownMinutes));
    }
  }

  private shownMinutes(value: unknown = this.duration.value): number {
    return Number(value) * (this.durationUnits === 'hours' ? 60 : 1);
  }

  // The duration, or undefined if a slot cannot store it: an end has only a
  // time, so it must be less than a day after the start.
  private durationInMinutes(value?: unknown): number | undefined {
    const shown = this.shownMinutes(value);
    const minutes = Math.round(shown);
    // 1.33 hours are 80 minutes: that is how the form shows them.
    const isWhole =
      Math.abs(shown - minutes) < 0.001 ||
      Math.abs(shown - this.shownMinutes(this.inShownUnits(minutes))) < 0.001;
    return isWhole && minutes >= 1 && minutes < minutesInDay
      ? minutes
      : undefined;
  }

  private inShownUnits(minutes: number): number {
    return this.durationUnits === 'hours'
      ? Math.round((minutes / 60) * 100) / 100
      : minutes;
  }

  private showDuration(minutes: number): void {
    this.duration.setValue(this.inShownUnits(minutes));
  }

  private setEndTime(): void {
    const duration = this.durationInMinutes();
    if (duration === undefined) {
      this.duration.markAsDirty();
      return; // The form shows why, and nothing is saved.
    }
    const startTime = this.startTime.value as string;
    const startHour = Number(startTime.substring(0, 2));
    const startMin = Number(startTime.substring(3, 5));

    // An end earlier than the start is on the next day.
    const end = (startHour * 60 + startMin + duration) % minutesInDay;

    const toStr = (v: number) => {
      const s = '00' + ('' + v).replace(/^0+/, '');
      return s.substring(s.length - 2, s.length);
    };

    const endHour = toStr(~~(end / 60));
    const endMin = toStr(end % 60);
    const endTime = `${endHour}:${endMin}`;
    this.endTime.setValue(endTime);
    this.endTimeError.set('');
    const slot = this.timing();
    const date = this.mode() === 'single' && slot.end?.date ? this.inferredEndDate() : slot.end?.date;
    this.timing.set({
      ...slot,
      end: { ...slot.end, time: endTime, ...(date ? { date } : {}) },
    });
    this.emitTimingChanged('setEndTime');
  }

  protected onEndTimeChanged(): void {
    this.endTimeError.set('');
    const slot = this.timing();
    this.timing.set({
      ...slot,
      end: { ...slot.end, time: this.endTime.value || '' },
    });
    if (isValidaTimeString(this.startTime.value as string)) {
      this.setDuration();
    }
    this.emitTimingChanged('onEndTimeChanged');
  }

  private setDuration(): void {
    const startTime = this.startTime.value as string;
    const endTime = this.endTime.value as string;

    if (!startTime || !endTime) {
      return;
    }

    const startHour = Number(startTime.substring(0, 2));
    const startMin = Number(startTime.substring(3, 5));
    const startAt = startHour * 60 + startMin;

    const endHour = Number(endTime.substring(0, 2));
    const endMin = Number(endTime.substring(3, 5));
    const endAt = endHour * 60 + endMin;

    // An end at or before the start is on the next day.
    const durationMinutes =
      endAt - startAt + (endAt <= startAt ? minutesInDay : 0);
    this.showDuration(durationMinutes);
    this.timing.set({ ...this.timing(), durationMinutes });
  }

  protected readonly isTomorrow = isTomorrow;
}
