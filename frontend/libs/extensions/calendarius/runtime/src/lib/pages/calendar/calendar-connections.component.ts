import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  ElementRef,
  inject,
  input,
  OnDestroy,
  signal,
  untracked,
  viewChild,
} from "@angular/core";
import { toSignal } from "@angular/core/rxjs-interop";
import { SneatApiService } from "@sneat/api";
import { SneatAuthStateService } from "@sneat/auth-core";
import { map, Observable, Subscription, take, timeout } from "rxjs";

type Phase = "status" | "choose" | "confirm" | "remove" | "issued";
type Action = "status" | "apple_create" | "apple_rotate" | "apple_remove";
interface Choice {
  id: string;
  title: string;
  start: string;
  end: string;
}
interface OtherLink {
  id: string;
  spaceID: string;
}
interface Status {
  offset?: number;
  more?: boolean;
  limited?: boolean;
  otherLinks?: OtherLink[];
  paused?: string;
  appleAvailable: boolean;
  apple?: {
    id: string;
    showTitle: boolean;
    happeningIDs?: string[];
    lastFetch?: string;
  };
  choices?: Choice[];
  warnings?: string[];
  zone?: string;
  from?: string;
  to?: string;
  problem?: string;
  issuedURL?: string;
}

@Component({
  selector: "sneat-calendar-connections",
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: "./calendar-connections.component.html",
  styleUrl: "./calendar-connections.component.scss",
})
export class CalendarConnectionsComponent implements OnDestroy {
  readonly spaceID = input.required<string>();
  readonly spaceTitle = input<string>();
  private readonly api = inject(SneatApiService);
  private readonly auth = inject(SneatAuthStateService);
  private readonly owner = toSignal(
    this.auth.authUser.pipe(map((user) => user?.uid)),
  );
  protected readonly account = toSignal(
    this.auth.authUser.pipe(
      map((user) => user?.email || user?.displayName || user?.uid),
    ),
  );
  protected readonly other = signal<OtherLink | undefined>(undefined);
  protected readonly signedIn = computed(() => !!this.owner());
  private readonly trigger =
    viewChild.required<ElementRef<HTMLButtonElement>>("trigger");
  private readonly heading = viewChild<ElementRef<HTMLElement>>("heading");
  protected readonly expanded = signal(false);
  protected readonly busy = signal(false);
  protected readonly status = signal<Status | undefined>(undefined);
  protected readonly phase = signal<Phase>("status");
  protected readonly selected = signal<string[]>([]);
  protected readonly all = signal(false);
  protected readonly titles = signal(false);
  protected readonly problem = signal("");
  protected readonly notice = signal("");
  protected readonly issued = signal("");
  protected readonly previewData = signal<Status | undefined>(undefined);
  protected readonly example = computed(() =>
    this.previewData()?.choices?.find(
      (c) => this.all() || this.selected().includes(c.id),
    ),
  );
  protected readonly missing = computed(() =>
    this.selected().filter(
      (id) => !this.status()?.choices?.some((c) => c.id === id),
    ),
  );
  private request?: Subscription;

  constructor() {
    effect(() => {
      this.spaceID();
      this.owner();
      untracked(() => this.clear());
    });
  }
  ngOnDestroy() {
    this.clear();
  }
  public clear() {
    this.problemBeforeReload = undefined;
    this.other.set(undefined);
    this.request?.unsubscribe();
    this.expanded.set(false);
    this.busy.set(false);
    this.status.set(undefined);
    this.previewData.set(undefined);
    this.problem.set("");
    this.notice.set("");
    this.issued.set("");
    this.phase.set("status");
    this.selected.set([]);
    this.titles.set(false);
    this.all.set(false);
  }
  protected toggle() {
    if (this.expanded()) {
      this.clear();
      this.trigger().nativeElement.focus();
      return;
    }
    this.expanded.set(true);
    this.send("status");
  }
  protected step(phase: Phase) {
    this.problemBeforeReload = undefined;
    this.problem.set("");
    this.notice.set("");
    if (phase !== "issued") this.issued.set("");
    if (phase !== "remove") this.other.set(undefined);
    if (phase !== "confirm") this.previewData.set(undefined);
    this.phase.set(phase);
    requestAnimationFrame(() => this.heading()?.nativeElement.focus());
  }
  protected edit() {
    const apple = this.status()?.apple;
    this.selected.set(apple?.happeningIDs ?? []);
    this.all.set(!!apple && !apple.happeningIDs?.length);
    this.titles.set(!!apple?.showTitle);
    this.step("choose");
  }
  protected select(id: string, checked: boolean) {
    this.selected.update((ids) =>
      checked ? [...ids, id] : ids.filter((value) => value !== id),
    );
  }
  protected time(iso: string) {
    return iso.length === 10
      ? iso
      : iso.slice(0, 16).replace("T", " ") +
          " UTC" +
          (iso.endsWith("Z") ? "" : iso.slice(19));
  }
  protected removeOther(link: OtherLink) {
    this.other.set(link);
    this.step("remove");
  }
  protected send(
    action: Action,
    discover = false,
    preview = false,
    offset = 0,
  ) {
    const spaceID = this.spaceID(),
      owner = this.owner(),
      current = this.status()?.apple;
    if (this.busy() || !spaceID || !owner) return;
    if (
      (action === "apple_create" || action === "apple_rotate") &&
      !this.all() &&
      !this.selected().length
    )
      return;
    this.busy.set(true);
    this.problem.set("");
    this.notice.set("");
    this.issued.set("");
    const removing = action === "apple_remove" ? this.other() : undefined;
    const call: Observable<Status> = this.api.post("calendar/connections", {
      spaceID: removing?.spaceID ?? spaceID,
      action,
      connectionID: removing?.id ?? current?.id,
      ...(discover ? { discover: true, offset } : {}),
      ...(preview ? { preview: true } : {}),
      ...(preview || action === "apple_create" || action === "apple_rotate"
        ? {
            entireSpace: this.all(),
            showTitle: this.titles(),
            happeningIDs: this.all() ? [] : this.selected(),
          }
        : {}),
    });
    this.request = call.pipe(timeout(30000), take(1)).subscribe({
      next: (result) => {
        if (this.spaceID() !== spaceID || this.owner() !== owner) return;
        this.busy.set(false);
        const { issuedURL, ...value } = result;
        if (action === "status" || !value.appleAvailable) {
          if (
            (discover || preview) &&
            (!value.appleAvailable || current?.id !== value.apple?.id)
          ) {
            this.status.set(value);
            this.step("status");
            this.notice.set(
              "The connection changed. Review the current selection before editing.",
            );
            return;
          }
          if (preview) {
            if (value.problem) {
              this.problem.set(value.problem);
              return;
            }
            this.previewData.set(value);
            this.step("confirm");
            return;
          }
          const retry = this.problemBeforeReload;
          this.problemBeforeReload = undefined;
          const retain =
            retry && retry.id === value.apple?.id && !value.problem;
          this.status.set(value);
          this.step(
            discover && !value.problem
              ? "choose"
              : retain
                ? retry.phase === "confirm"
                  ? "choose"
                  : retry.phase
                : "status",
          );
          if (retry && !retain)
            this.notice.set(
              "The connection changed. Check its status before continuing. Replace the link if you lost it.",
            );
        } else if (value.problem) {
          this.problem.set(value.problem);
        } else {
          this.status.update((previous) => ({
            ...previous,
            ...value,
            apple: removing ? previous?.apple : value.apple,
            otherLinks: previous?.otherLinks?.filter(
              (link) => link.id !== removing?.id,
            ),
            paused: removing ? previous?.paused : undefined,
          }));
          this.issued.set(issuedURL ?? "");
          this.step(issuedURL ? "issued" : "status");
          if (action === "apple_remove")
            this.notice.set(
              "Link revoked. Remove the subscription in Apple Calendar to clear old entries.",
            );
        }
      },
      error: () => {
        this.busy.set(false);
        if (action !== "status" && !removing)
          this.problemBeforeReload = { id: current?.id, phase: this.phase() };
        this.problem.set(
          "Couldn’t confirm the connection. Check your access and reload its status before trying again.",
        );
      },
    });
  }
  private problemBeforeReload?: { id?: string; phase: Phase };
  protected async copy() {
    const link = this.issued();
    this.problem.set("");
    this.notice.set("");
    try {
      await navigator.clipboard.writeText(link);
      if (this.issued() === link)
        this.notice.set("Link copied. Paste it into Apple Calendar.");
    } catch {
      if (this.issued() === link)
        this.problem.set("Copy the link manually from the field above.");
    }
  }
}
