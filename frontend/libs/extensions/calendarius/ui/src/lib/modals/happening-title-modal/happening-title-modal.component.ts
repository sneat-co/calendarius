import { civilDate, nextCivilDay } from "../../components/calendar-core";
import { HttpErrorResponse } from "@angular/common/http";
import {
  ChangeDetectionStrategy,
  Component,
  DestroyRef,
  ElementRef,
  Injector,
  Input,
  afterNextRender,
  OnInit,
  computed,
  inject,
  viewChild,
  signal,
} from "@angular/core";
import { takeUntilDestroyed } from "@angular/core/rxjs-interop";
import {
  FormControl,
  FormGroup,
  ReactiveFormsModule,
  Validators,
} from "@angular/forms";
import {
  IonButton,
  IonCheckbox,
  IonContent,
  IonFooter,
  IonHeader,
  IonInput,
  IonItem,
  IonSpinner,
  IonTextarea,
  IonTitle,
  IonToolbar,
} from "@ionic/angular";
import { IHappeningContext } from "@sneat/extension-calendarius-contract";
import { ClassName, SneatBaseModalComponent } from "@sneat/ui";
import { HappeningRsvpComponent } from "../../components/happening-rsvp/happening-rsvp.component";
import {
  HappeningService,
  HappeningServiceModule,
  IHappeningEditRequest,
  IHappeningEditSchedule,
  IHappeningEditView,
} from "../../services/happening.service";

const emptySchedule: IHappeningEditSchedule = {
  startDate: "",
  startTime: "",
  endDate: "",
  endTime: "",
};

function dateAndTime(date?: string, time?: string): string {
  return [date, time].filter(Boolean).join(" ");
}

function scheduleIssue(schedule: IHappeningEditSchedule): string {
  const { startDate, startTime, endDate, endTime } = schedule;
  const clock = /^(?:[01]\d|2[0-3]):[0-5]\d$/;
  if (!civilDate(startDate) || !civilDate(endDate) ||
    !clock.test(startTime) || !clock.test(endTime) ||
    `${endDate}T${endTime}` <= `${startDate}T${startTime}`) {
    return "Enter a complete date and time range with the end after the start.";
  }
  const last = nextCivilDay(startDate);
  return last && endDate > last ? "This editor supports a single day or two consecutive dates." : "";
}

@Component({
  imports: [
    HappeningRsvpComponent,
    HappeningServiceModule,
    ReactiveFormsModule,
    IonButton,
    IonCheckbox,
    IonContent,
    IonFooter,
    IonHeader,
    IonInput,
    IonItem,
    IonSpinner,
    IonTextarea,
    IonTitle,
    IonToolbar,
  ],
  providers: [{ provide: ClassName, useValue: "HappeningTitleModalComponent" }],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: "./happening-title-modal.component.html",
  selector: "sneat-happening-title-modal",
  host: { "(ionViewDidEnter)": "onPresented()" },
  styles: `
    .scope,
    .notice {
      margin: 0.75rem 1rem;
    }
    .times {
      margin: 0.25rem 1rem;
    }
    .time-row {
      display: grid;
      grid-template-columns: minmax(2.5rem, auto) minmax(0, 1fr) minmax(0, 1fr);
      align-items: center;
      gap: 0.5rem;
      border-bottom: 1px solid var(--ion-color-light-shade);
    }
    .time-row ion-input {
      min-width: 0;
      min-height: 44px;
    }
    .changes {
      margin: 1rem;
    }
    .changes dt {
      font-weight: 600;
    }
    .changes dd {
      margin: 0.25rem 0 1rem;
      overflow-wrap: anywhere;
      white-space: pre-wrap;
    }
    .changes span {
      color: var(--ion-color-medium);
    }
    .actions {
      display: flex;
      flex-wrap: wrap;
      justify-content: flex-end;
      gap: 0.25rem;
      padding: 0.25rem 0.5rem;
    }
    .actions ion-button {
      min-height: 44px;
      margin: 0;
      font-size: 0.9rem;
      --padding-start: 0.625rem;
      --padding-end: 0.625rem;
    }
    @media (max-width: 360px) {
      .save-suffix {
        display: none;
      }
    }
  `,
})
export class HappeningTitleModalComponent
  extends SneatBaseModalComponent
  implements OnInit
{
  @Input({ required: true }) happening?: IHappeningContext;
  @Input() spaceTitle = "";

  private readonly injector = inject(Injector);
  private readonly titleInput = viewChild<IonInput>("titleInput");
  private readonly statusHeading =
    viewChild<ElementRef<HTMLElement>>("statusHeading");
  private readonly errorNotice =
    viewChild<ElementRef<HTMLElement>>("errorNotice");
  private readonly modalHeading = viewChild("modalHeading", {
    read: ElementRef<HTMLElement>,
  });
  private presented = false;

  private readonly happeningService = inject(HappeningService);
  private readonly destroyRef = inject(DestroyRef);

  protected readonly original = signal<IHappeningEditView | undefined>(
    undefined,
  );
  protected readonly preview = signal<IHappeningEditView | undefined>(
    undefined,
  );
  protected readonly saved = signal<IHappeningEditView | undefined>(undefined);
  private readonly reviewedRequest = signal<IHappeningEditRequest | undefined>(
    undefined,
  );
  protected readonly busy = signal(false);
  protected readonly saving = signal(false);
  protected readonly saveFailed = signal(false);
  protected readonly stale = signal(false);
  protected readonly error = signal("");

  protected readonly form = new FormGroup({
    title: new FormControl("", {
      nonNullable: true,
      validators: [Validators.required, Validators.maxLength(100)],
    }),
    summary: new FormControl("", {
      nonNullable: true,
      validators: [Validators.maxLength(200)],
    }),
    description: new FormControl("", {
      nonNullable: true,
      validators: [Validators.maxLength(5000)],
    }),
    startDate: new FormControl("", { nonNullable: true }),
    startTime: new FormControl("", { nonNullable: true }),
    endDate: new FormControl("", { nonNullable: true }),
    endTime: new FormControl("", { nonNullable: true }),
    series: new FormControl(false, { nonNullable: true }),
  });

  protected readonly changes = computed(() => {
    const before = this.original();
    const after = this.preview();
    if (!before || !after) {
      return [];
    }
    return [
      { label: "Title", before: before.title, after: after.title },
      { label: "Summary", before: before.summary, after: after.summary },
      {
        label: "Description",
        before: before.description,
        after: after.description,
      },
      {
        label: "Starts",
        before: dateAndTime(
          before.schedule?.startDate,
          before.schedule?.startTime,
        ),
        after: dateAndTime(
          after.schedule?.startDate,
          after.schedule?.startTime,
        ),
      },
      {
        label: "Ends",
        before: dateAndTime(before.schedule?.endDate, before.schedule?.endTime),
        after: dateAndTime(after.schedule?.endDate, after.schedule?.endTime),
      },
    ].filter((field) => field.before !== field.after);
  });

  ngOnInit(): void {
    this.reload();
  }

  protected onPresented(): void {
    this.presented = true;
    this.focusCurrentStep();
  }

  private focusCurrentStep(): void {
    if (!this.presented) {
      return;
    }
    afterNextRender(
      () => {
        const error = this.errorNotice();
        const heading = this.statusHeading();
        const title = this.titleInput();
        if (error || heading) {
          (error ?? heading)?.nativeElement.focus();
        } else if (title) {
          // A rebuilt Ionic input exposes its native element after hydration.
          void title.getInputElement().then((element) => {
            if (this.titleInput() === title && element.isConnected) {
              element.focus();
            }
          });
        } else {
          this.modalHeading()?.nativeElement.focus();
        }
      },
      { injector: this.injector },
    );
  }

  protected reload(): void {
    const happening = this.happening;
    if (!happening?.id || !happening.space?.id || this.busy()) {
      return;
    }
    this.error.set("");
    this.backToEdit();
    this.busy.set(true);
    this.happeningService
      .getHappeningEdit({
        spaceID: happening.space.id,
        happeningID: happening.id,
      })
      .pipe(takeUntilDestroyed(this.destroyRef))
      .subscribe({
        next: (view) => {
          this.original.set(view);
          this.stale.set(false);
          this.form.reset({
            title: view.title,
            summary: view.summary,
            description: view.description,
            ...(view.schedule ?? emptySchedule),
            series: false,
          });
          this.busy.set(false);
          this.focusCurrentStep();
        },
        error: (error: unknown) =>
          this.failed(error, "Could not load this happening. Try again."),
      });
  }

  protected review(): void {
    const before = this.original();
    const { title, summary, description, series, ...schedule } =
      this.form.getRawValue();
    if (!before?.canEdit || this.busy() || this.stale()) {
      return;
    }
    if (this.form.invalid || !title.trim()) {
      this.error.set("Enter a title and check the text lengths.");
      this.focusCurrentStep();
      return;
    }
    if (before.scope === "series" && !series) {
      this.error.set(
        "Choose “Apply to the entire series” to review these changes.",
      );
      this.focusCurrentStep();
      return;
    }
    const changeSchedule =
      before.canReschedule &&
      Object.keys(schedule).some((key) => {
        const field = key as keyof IHappeningEditSchedule;
        return schedule[field] !== before.schedule?.[field];
      });
    if (changeSchedule) {
      const issue = scheduleIssue(schedule);
      if (issue) {
        this.error.set(issue);
        this.focusCurrentStep();
        return;
      }
    }
    const request: IHappeningEditRequest = {
      spaceID: before.spaceID,
      happeningID: before.happeningID,
      revision: before.revision,
      scope: before.scope,
      ...(title !== before.title ? { title } : {}),
      ...(summary !== before.summary ? { summary } : {}),
      ...(description !== before.description ? { description } : {}),
      ...(changeSchedule ? { schedule } : {}),
    };
    this.error.set("");
    this.busy.set(true);
    this.happeningService
      .previewHappeningEdit(request)
      .pipe(takeUntilDestroyed(this.destroyRef))
      .subscribe({
        next: (view) => {
          this.preview.set(view);
          this.reviewedRequest.set(request);
          this.busy.set(false);
          this.focusCurrentStep();
        },
        error: (error: unknown) =>
          this.failed(
            error,
            "Could not review the changes. Check the date, time and text.",
          ),
      });
  }

  protected backToEdit(): void {
    this.preview.set(undefined);
    this.reviewedRequest.set(undefined);
    this.saveFailed.set(false);
    this.error.set("");
    this.focusCurrentStep();
  }

  protected save(): void {
    const request = this.reviewedRequest();
    if (!request || !this.changes().length || this.busy() || this.stale()) {
      return;
    }
    this.error.set("");
    this.busy.set(true);
    this.saving.set(true);
    this.saveFailed.set(false);
    this.happeningService
      .saveHappeningEdit(request)
      .pipe(takeUntilDestroyed(this.destroyRef))
      .subscribe({
        next: (view) => {
          this.saved.set(view);
          this.saving.set(false);
          this.busy.set(false);
          this.focusCurrentStep();
        },
        error: (error: unknown) =>
          this.failed(
            error,
            "Could not confirm the save. Try again or reload the latest details.",
          ),
      });
  }

  protected finish(): void {
    this.dismissModal(this.saved(), "saved");
  }

  private failed(error: unknown, fallback: string): void {
    this.busy.set(false);
    this.saveFailed.set(this.saving());
    this.saving.set(false);
    this.focusCurrentStep();
    if (error instanceof HttpErrorResponse && error.status === 409) {
      this.stale.set(true);
      this.error.set(
        "This happening changed while you were editing. Reload the latest details before trying again.",
      );
      return;
    }
    this.errorLogger.logError(error, fallback);
    this.error.set(fallback);
  }
}
