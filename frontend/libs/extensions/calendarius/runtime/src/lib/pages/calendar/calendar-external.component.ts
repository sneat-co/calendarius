import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  inject,
  input,
  output,
  signal,
  untracked,
} from "@angular/core";
import { SneatApiService } from "@sneat/api";
import { Observable, Subscription, take, timeout } from "rxjs";

interface Choice {
  key: string;
  titles?: boolean;
}
interface Calendar {
  key: string;
  label: string;
}
interface Entry {
  title: string;
  start: string;
  end: string;
  reference?: string;
}
interface View {
  connectionID: string;
  date?: string;
  zone?: string;
  calendars?: Calendar[];
  selection?: Choice[];
  events?: Entry[];
  missing?: number;
}

@Component({
  selector: "sneat-calendar-external",
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: "./calendar-external.component.html",
  styleUrl: "./calendar-connections.component.scss",
})
export class CalendarExternalComponent {
  readonly spaceID = input.required<string>();
  readonly connectionID = input.required<string>();
  readonly date = input("");
  readonly tab = input("day");
  readonly revised = output<string>();
  readonly disabled = input(false);
  private readonly api = inject(SneatApiService);
  protected readonly visible = signal(false);
  protected readonly loading = signal(false);
  protected readonly issue = signal("");
  protected readonly edit = signal(false);
  protected readonly selection = signal<Choice[]>([]);
  protected readonly catalog = signal<View | undefined>(undefined);
  protected readonly schedule = signal<View | undefined>(undefined);
  protected readonly days = computed(() =>
    this.tab() === "week" ? 7 : this.tab() === "day" ? 1 : 0,
  );
  private work?: Subscription;
  private serial = 0;
  constructor() {
    effect((onCleanup) => {
      const connection = this.connectionID(),
        space = this.spaceID(),
        date = this.date(),
        days = this.days();
      const show = this.visible(),
        edit = this.edit(),
        disabled = this.disabled();
      untracked(() => {
        this.cancel();
        this.schedule.set(undefined);
        this.issue.set("");
        if (disabled) {
          this.close();
          return;
        }
        if (edit) {
          this.catalog.set(undefined);
          this.load("catalog", connection, space);
        } else if (show && days)
          this.load("events", connection, space, date, days);
      });
      onCleanup(() => this.cancel());
    });
  }
  private cancel() {
    this.serial++;
    this.work?.unsubscribe();
    this.loading.set(false);
  }
  protected toggle() {
    this.edit.set(false);
    this.catalog.set(undefined);
    this.visible.update((v) => !v);
  }
  protected close() {
    this.cancel();
    this.edit.set(false);
    this.catalog.set(undefined);
    this.schedule.set(undefined);
    this.visible.set(false);
    this.issue.set("");
  }
  protected mode(key: string) {
    const item = this.selection().find((x) => x.key === key);
    return !item ? "off" : item.titles ? "titles" : "busy";
  }
  protected choose(key: string, mode: string) {
    this.selection.update((old) => [
      ...old.filter((x) => x.key !== key),
      ...(mode === "off" ? [] : [{ key, titles: mode === "titles" }]),
    ]);
  }
  protected refresh() {
    this.load(
      "events",
      this.connectionID(),
      this.spaceID(),
      this.date(),
      this.days(),
    );
  }
  protected options() {
    this.close();
    this.edit.set(true);
  }
  protected save() {
    this.load("select", this.connectionID(), this.spaceID());
  }
  protected clock(value: string) {
    return value.length === 10
      ? value
      : value.slice(0, 16).replace("T", " ") +
          (value.endsWith("Z") ? " UTC" : " " + value.slice(19));
  }
  private load(
    action: "events" | "catalog" | "select",
    connectionID: string,
    spaceID: string,
    date?: string,
    days?: number,
  ) {
    this.cancel();
    this.loading.set(true);
    this.issue.set("");
    this.schedule.set(undefined);
    const id = this.serial;
    const call: Observable<View> = this.api.post("calendar/external", {
      action,
      connectionID,
      spaceID,
      ...(action === "events" ? { date, days } : {}),
      ...(action === "select" ? { selection: this.selection() } : {}),
    });
    this.work = call.pipe(timeout(22000), take(1)).subscribe({
      next: (view) => {
        if (
          id !== this.serial ||
          connectionID !== this.connectionID() ||
          spaceID !== this.spaceID() ||
          (action === "events" &&
            (date !== this.date() || days !== this.days()))
        )
          return;
        this.loading.set(false);
        if (action === "select") {
          this.close();
          this.revised.emit(view.connectionID);
          this.visible.set(!!view.selection?.length);
        } else if (view.connectionID !== connectionID) {
          this.close();
        } else if (action === "catalog") {
          this.catalog.set(view);
          this.selection.set(view.selection ?? []);
        } else this.schedule.set(view);
      },
      error: () => {
        if (id !== this.serial) return;
        this.loading.set(false);
        this.schedule.set(undefined);
        this.catalog.set(undefined);
        this.issue.set(
          "Private calendar unavailable. This view may be incomplete. Choose fewer calendars, check access or reconnect Google.",
        );
      },
    });
  }
}
