import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  input,
  OnDestroy,
  signal,
} from "@angular/core";
import { IonButton } from "@ionic/angular";
import type { IHappeningContext } from "@sneat/extension-calendarius-contract";
import { HappeningService } from "@sneat/extension-calendarius-ui";
import { Subscription, take, timeout } from "rxjs";

@Component({
  selector: "sneat-calendar-file",
  changeDetection: ChangeDetectionStrategy.OnPush,
  imports: [IonButton],
  templateUrl: "./calendar-file.component.html",
  styleUrl: "./calendar-file.component.scss",
})
export class CalendarFileComponent implements OnDestroy {
  readonly happening = input.required<IHappeningContext>();
  private readonly service = inject(HappeningService);
  protected readonly recurring = computed(
    () => this.happening().dbo?.type === "recurring",
  );
  protected readonly slots = computed(() =>
    Object.entries(this.happening().dbo?.slots ?? {}).map(([id, slot]) => ({
      id,
      label: [
        slot.start?.date,
        slot.weekdays?.join(", ").toUpperCase(),
        slot.start?.time ?? "All day",
      ]
        .filter(Boolean)
        .join(" · "),
      unbounded: !slot.start?.date,
    })),
  );
  protected readonly scope = signal<"all" | "slot" | "date">("all");
  protected readonly selected = signal("");
  protected readonly date = signal("");
  protected readonly busy = signal(false);
  protected readonly problem = signal("");
  protected readonly ready = signal(false);
  protected readonly continuous = computed(() =>
    this.slots().some((slot) => slot.unbounded),
  );
  private request?: Subscription;

  constructor() {
    effect(() => {
      const h = this.happening();
      this.reset(h.dbo?.slots ? Object.keys(h.dbo.slots)[0] : "");
    });
  }
  protected reset(slotID = this.slots()[0]?.id ?? ""): void {
    this.request?.unsubscribe();
    this.busy.set(false);
    this.ready.set(false);
    this.problem.set("");
    this.scope.set("all");
    this.date.set("");
    this.selected.set(slotID);
  }
  protected changed(): void {
    this.ready.set(false);
    this.problem.set("");
  }
  protected download(): void {
    if (this.busy()) return;
    const h = this.happening();
    const slotID = this.scope() === "all" ? undefined : this.selected();
    const originalDate = this.scope() === "date" ? this.date() : undefined;
    this.changed();
    if (this.scope() === "date" && !originalDate) {
      this.problem.set(
        "Choose the date this occurrence was originally scheduled for.",
      );
      return;
    }
    this.busy.set(true);
    this.request = this.service
      .calendarFile({
        spaceID: h.space.id,
        happeningID: h.id,
        slotID,
        originalDate,
      })
      .pipe(timeout(30000), take(1))
      .subscribe({
        next: (result) => {
          this.busy.set(false);
          if (this.happening() !== h) return;
          if (!result.content) {
            this.problem.set(
              result.problem ||
                "No scheduled time was found. Check the saved happening.",
            );
            return;
          }
          try {
            const url = URL.createObjectURL(
              new Blob([result.content], {
                type: "text/calendar;charset=utf-8",
              }),
            );
            const anchor = document.createElement("a");
            anchor.href = url;
            anchor.download = "happening.ics";
            document.body.appendChild(anchor);
            try {
              anchor.click();
              this.ready.set(true);
            } finally {
              anchor.remove();
              setTimeout(() => URL.revokeObjectURL(url), 60000);
            }
          } catch {
            this.problem.set(
              "This device could not save the file. Try a browser that supports downloads.",
            );
          }
        },
        error: () => {
          this.busy.set(false);
          this.problem.set(
            "Could not prepare the file. Check your connection and Space access, then try again.",
          );
        },
      });
  }
  ngOnDestroy(): void {
    this.request?.unsubscribe();
  }
}
