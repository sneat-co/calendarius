import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  DestroyRef,
  inject,
  input,
  output,
  signal,
  untracked,
} from "@angular/core";
import { CalendarLinkComponent, LinkTarget } from "./calendar-link.component";
import { SneatApiService } from "@sneat/api";
import { Observable, Subscription, take, timeout } from "rxjs";

export const calendarViewID = Math.random().toString(36);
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
  recognized?: boolean;
  linkedTarget?: string;
  scope?: string;
  repeated?: boolean;
}
interface View {
  next?: string;
  emptySelection?: boolean;
  problem?: string;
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
  imports: [CalendarLinkComponent],
  host: {
    "(document:visibilitychange)": "visibility()",
    "(window:pagehide)": "invalidate()",
    "(window:pageshow)": "visibility()",
  },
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
  readonly reload = output<boolean>();
  readonly spaceTitle = input<string>();
  readonly targets = input<LinkTarget[]>([]);
  readonly created = output<string>();
  protected readonly saving = signal(false);
  private needsReload = false;
  private channel?: BroadcastChannel;
  protected invalidate(remote = false) {
    if (!remote && !this.visible()) return;
    this.schedule.set(undefined);
    if (this.saving()) return;
    this.needsReload = true;
    this.close();
  }
  protected visibility() {
    if (document.hidden) this.invalidate();
    else if (this.needsReload) {
      this.needsReload = false;
      this.reload.emit(true);
    }
  }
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
    if (typeof BroadcastChannel !== "undefined") {
      const channel = (this.channel = new BroadcastChannel(
        "sneat-calendar-settings",
      ));
      channel.onmessage = (event) => {
        if (event.data === calendarViewID) return;
        this.invalidate(true);
        this.visibility();
      };
      inject(DestroyRef).onDestroy(() => channel.close());
    }
    effect((onCleanup) => {
      const connection = this.connectionID(),
        space = this.spaceID();
      const edit = this.edit(),
        show = this.visible(),
        disabled = this.disabled();
      const date = edit ? "" : this.date(),
        days = edit ? 0 : this.days();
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
    this.saving.set(false);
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
  protected more() {
    this.load(
      "events",
      this.connectionID(),
      this.spaceID(),
      this.date(),
      this.days(),
      this.schedule(),
    );
  }
  protected recover() {
    this.close();
    this.reload.emit(false);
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
  private reconcile(id: number, spaceID: string, connectionID: string) {
    this.issue.set("Checking whether your changes were saved…");
    this.channel?.postMessage(calendarViewID);
    const status: Observable<{ google?: { id: string; reading?: boolean } }> =
      this.api.post("calendar/connections", { spaceID, action: "status" });
    this.work = status.pipe(timeout(22000), take(1)).subscribe({
      next: (state) => {
        if (id !== this.serial) return;
        this.saving.set(false);
        if (state.google?.reading && state.google.id === connectionID) {
          this.issue.set(
            "Changes were not saved. Your choices are ready to retry.",
          );
        } else {
          this.recover();
        }
      },
      error: () => {
        if (id === this.serial) {
          this.saving.set(false);
          this.issue.set(
            "Could not confirm changes. Reload status before trying again.",
          );
        }
      },
    });
  }
  private load(
    action: "events" | "catalog" | "select",
    connectionID: string,
    spaceID: string,
    date?: string,
    days?: number,
    previous?: View,
  ) {
    this.cancel();
    this.loading.set(true);
    this.saving.set(action === "select");
    if (action === "select") this.channel?.postMessage(calendarViewID);
    this.issue.set("");
    if (!previous) this.schedule.set(undefined);
    const id = this.serial;
    const call: Observable<View> = this.api.post("calendar/external", {
      action,
      connectionID,
      spaceID,
      ...(action === "events" ? { date, days, cursor: previous?.next } : {}),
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
          this.channel?.postMessage(calendarViewID);
          this.close();
          this.revised.emit(view.connectionID);
          this.visible.set(!document.hidden && !!view.selection?.length);
        } else if (view.connectionID !== connectionID) {
          this.close();
        } else if (action === "catalog") {
          this.catalog.set(view);
          this.selection.set(view.selection ?? []);
        } else if (view.problem) {
          this.schedule.set(undefined);
          this.issue.set(view.problem);
        } else if (previous) {
          const events = [
            ...(previous.events ?? []),
            ...(view.events ?? []),
          ].sort((a, b) => a.start.localeCompare(b.start));
          this.schedule.set({ ...view, events });
        } else this.schedule.set(view);
      },
      error: () => {
        if (id !== this.serial) return;
        this.loading.set(false);
        this.schedule.set(undefined);
        if (action === "select") {
          this.reconcile(id, spaceID, connectionID);
          return;
        }
        this.catalog.set(undefined);
        this.issue.set(
          "Private calendar unavailable. This view may be incomplete. Reload status to check access or changed settings.",
        );
      },
    });
  }
}
