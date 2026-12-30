import {
  ChangeDetectionStrategy,
  Component,
  ElementRef,
  DestroyRef,
  effect,
  untracked,
  OnDestroy,
  inject,
  input,
  output,
  signal,
  viewChild,
} from "@angular/core";
import { SneatApiService } from "@sneat/api";
import { toSignal } from "@angular/core/rxjs-interop";
import { SneatAuthStateService } from "@sneat/auth-core";
import { map, Observable, Subscription, take, timeout } from "rxjs";
export interface LinkTarget {
  id: string;
  title: string;
  start: string;
}
interface Fields {
  title: string;
  start: string;
  end: string;
  through?: string;
  cancelled?: boolean;
}
interface Review {
  problem?: string;
  preview?: string;
  management?: boolean;
  ownerCopy?: boolean;
  state?: string;
  source?: Fields;
  native?: Fields;
  zone?: string;
  target?: string;
  saved?: boolean;
  suppressed?: boolean;
  sourceChanges?: string[];
  nativeChanges?: string[];
}
@Component({
  selector: "sneat-calendar-link",
  host: {
    class: "ph-no-capture ph-mask",
    "data-private": "",
    "(document:visibilitychange)": "visibility()",
    "(window:pagehide)": "clearPrivate()",
  },
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: "./calendar-link.component.html",
  styleUrl: "./calendar-link.component.scss",
})
export class CalendarLinkComponent implements OnDestroy {
  readonly reference = input.required<string>();
  readonly repeated = input(false);
  readonly spaceID = input.required<string>();
  readonly spaceTitle = input<string>();
  readonly connectionID = input.required<string>();
  readonly initialScope = input("one");
  readonly fixedTarget = input("");
  private readonly uid = toSignal(
    inject(SneatAuthStateService).authUser.pipe(map((user) => user?.uid)),
  );
  readonly targets = input<LinkTarget[]>([]);
  readonly created = output<string>();
  readonly changed = output<void>();
  protected readonly page = signal<
    | {
        choices?: LinkTarget[];
        offset?: number;
        more?: boolean;
        problem?: string;
      }
    | undefined
  >(undefined);
  protected readonly expanded = signal(false);
  protected readonly scope = signal("one");
  protected readonly target = signal("");
  protected readonly title = signal("");
  protected readonly time = signal("");
  protected readonly review = signal<Review | undefined>(undefined);
  protected readonly issue = signal("");
  protected readonly busy = signal(false);
  protected readonly notice = signal("");
  private readonly api = inject(SneatApiService);
  private readonly heading = viewChild<ElementRef<HTMLElement>>("heading");
  private readonly trigger =
    viewChild<ElementRef<HTMLButtonElement>>("trigger");
  private request?: Subscription;
  constructor() {
    if (typeof BroadcastChannel !== "undefined") {
      const settings = new BroadcastChannel("sneat-calendar-settings");
      settings.onmessage = () => this.clearPrivate();
      inject(DestroyRef).onDestroy(() => settings.close());
    }
    effect(() => {
      this.uid();
      this.initialScope();
      this.fixedTarget();
      this.spaceID();
      this.reference();
      this.connectionID();
      untracked(() => this.clearPrivate());
    });
  }
  protected visibility() {
    if (document.hidden) this.clearPrivate();
  }
  clearPrivate() {
    this.request?.unsubscribe();
    this.reset();
    this.expanded.set(false);
    this.busy.set(false);
    this.page.set(undefined);
    this.target.set(this.fixedTarget());
    this.scope.set(this.initialScope());
  }
  ngOnDestroy() {
    this.request?.unsubscribe();
  }
  protected open() {
    this.expanded.set(true);
    this.focus();
  }
  protected cancel() {
    this.expanded.set(false);
    this.reset();
    requestAnimationFrame(() => this.trigger()?.nativeElement.focus());
  }
  protected reset() {
    this.review.set(undefined);
    this.title.set("");
    this.time.set("");
    this.issue.set("");
    this.notice.set("");
  }
  private focus() {
    requestAnimationFrame(() => this.heading()?.nativeElement.focus());
  }
  protected browse(offset: number) {
    if (this.busy() || this.fixedTarget()) return;
    this.reset();
    this.busy.set(true);
    const spaceID = this.spaceID();
    const uid = this.uid();
    const call: Observable<{
      choices?: LinkTarget[];
      offset?: number;
      more?: boolean;
      problem?: string;
    }> = this.api.post("calendar/connections", {
      spaceID,
      action: "status",
      discover: true,
      offset,
    });
    this.request = call.pipe(take(1), timeout(30000)).subscribe({
      next: (value) => {
        if (spaceID !== this.spaceID() || uid !== this.uid()) return;
        this.busy.set(false);
        if (value.problem) {
          this.issue.set(value.problem);
          return;
        }
        this.page.set({
          choices: value.choices ?? [],
          more: value.more,
          offset,
        });
        this.target.set("");
      },
      error: () => {
        this.busy.set(false);
        this.issue.set("Could not load happenings. Try browsing again.");
      },
    });
  }
  protected run(action: string, cancellation?: string) {
    const previous = this.review();
    if (
      this.busy() ||
      (action !== "preview" && action !== "manage" && !previous?.preview)
    )
      return;
    this.busy.set(true);
    this.issue.set("");
    this.notice.set("");
    const fixedTarget = this.fixedTarget(),
      uid = this.uid(),
      reference = this.reference(),
      spaceID = this.spaceID(),
      connectionID = this.connectionID();
    const request: Observable<Review> = this.api.post("calendar/link", {
      action,
      reference,
      connectionID,
      spaceID,
      scope: this.scope(),
      target: this.target(),
      ...(action === "preview" || action === "manage"
        ? {}
        : {
            preview: previous?.preview,
            management: previous?.management,
            title: this.title(),
            time: this.time(),
            cancellation,
          }),
    });
    this.request = request.pipe(take(1), timeout(30000)).subscribe({
      next: (result) => {
        if (
          uid !== this.uid() ||
          fixedTarget !== this.fixedTarget() ||
          reference !== this.reference() ||
          spaceID !== this.spaceID() ||
          connectionID !== this.connectionID()
        )
          return;
        this.busy.set(false);
        this.reset();
        if (result.problem) {
          this.issue.set(result.problem);
        } else if (result.saved) {
          this.expanded.set(false);
          this.notice.set(
            action === "unlink"
              ? "Link ended. The happening and your duplicate preference are unchanged."
              : "Saved. The original Google event is unchanged.",
          );
          if (previous?.state === "new" && result.target)
            this.created.emit(result.target);
          else this.changed.emit();
        } else {
          this.review.set(result);
        }
        this.focus();
      },
      error: () => {
        this.busy.set(false);
        this.reset();
        this.issue.set(
          "Could not confirm this change. Refresh the private view and review again. Retrying will check for an existing happening.",
        );
        this.focus();
      },
    });
  }
}
