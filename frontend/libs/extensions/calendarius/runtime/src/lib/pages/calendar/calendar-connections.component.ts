import {
  ChangeDetectionStrategy,
  Component,
  computed,
  effect,
  ElementRef,
  inject,
  input,
  output,
  OnDestroy,
  signal,
  untracked,
  viewChild,
} from "@angular/core";
import {
  CalendarExternalComponent,
  calendarViewID,
} from "./calendar-external.component";
import { toSignal } from "@angular/core/rxjs-interop";
import { SneatApiService } from "@sneat/api";
import { SneatAuthStateService } from "@sneat/auth-core";
import { map, Observable, Subscription, take, timeout } from "rxjs";

import {
  CalendarConsent,
  GoogleAction,
  GoogleResult,
  GoogleStatus,
} from "./google-consent";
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
  // Only an Apple status or discovery page can seed the Apple editor.
  refreshChoices?: boolean;
  pausedGoogleID?: string;
  excludedCopies?: number;
  google?: GoogleStatus;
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
  imports: [CalendarExternalComponent],
  changeDetection: ChangeDetectionStrategy.OnPush,
  templateUrl: "./calendar-connections.component.html",
  styleUrl: "./calendar-connections.component.scss",
})
export class CalendarConnectionsComponent implements OnDestroy {
  readonly spaceID = input.required<string>();
  readonly spaceTitle = input<string>();
  readonly created = output<string>();
  private readonly pendingReload = signal(false);
  readonly date = input("");
  readonly tab = input("day");
  protected revised(id: string) {
    this.status.update((s) =>
      s?.google ? { ...s, google: { ...s.google, id } } : s,
    );
  }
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
  private readonly consent = new CalendarConsent();
  protected readonly publishingGoogle = signal(false);
  protected readonly pauseMessage = computed(() =>
    this.phase() === "choose" && this.publishingGoogle()
      ? undefined
      : (this.previewData() ?? this.status())?.paused,
  );
  protected readonly stop = signal<
    | "forget"
    | "disconnect"
    | "revoke_now"
    | "stop_publish"
    | "stop_read"
    | undefined
  >(undefined);
  private readonly warning = viewChild<ElementRef<HTMLElement>>("warning");
  protected confirmStop(
    action?:
      "forget" | "disconnect" | "revoke_now" | "stop_publish" | "stop_read",
  ) {
    this.stop.set(action);
    requestAnimationFrame(() =>
      (this.warning() ?? this.heading())?.nativeElement.focus(),
    );
  }
  protected readonly recovery = signal("");
  protected readonly waiting = signal(false);
  protected readonly overlap = signal(false);
  protected readonly secondRoute = computed(() =>
    this.publishingGoogle()
      ? !!this.status()?.apple
      : !!(
          this.status()?.pausedGoogleID ||
          this.status()?.google?.publishing ||
          this.status()?.google?.cleaning
        ),
  );

  constructor() {
    effect(() => {
      if (!this.busy() && this.pendingReload()) {
        untracked(() => {
          this.pendingReload.set(false);
          if (this.expanded() && this.phase() === "status")
            this.send("status", false, false, 0, true);
        });
      }
    });
    effect(() => {
      this.spaceID();
      this.owner();
      untracked(() => this.clear());
    });
  }
  ngOnDestroy() {
    this.clear();
  }
  public showSaved() {
    this.notice.set("Happening saved. Open it from the Space calendar.");
  }
  public clear() {
    this.pendingReload.set(false);
    this.problemBeforeReload = undefined;
    this.other.set(undefined);
    this.request?.unsubscribe();
    this.consent.close();
    this.waiting.set(false);
    this.stop.set(undefined);
    this.publishingGoogle.set(false);
    this.recovery.set("");
    this.overlap.set(false);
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
    if (phase === "status" || phase === "remove")
      this.publishingGoogle.set(false);
    this.problemBeforeReload = undefined;
    this.problem.set("");
    this.notice.set("");
    if (phase !== "issued") this.issued.set("");
    if (phase !== "remove") this.other.set(undefined);
    if (phase !== "confirm") this.previewData.set(undefined);
    this.stop.set(undefined);
    this.overlap.set(false);
    this.phase.set(phase);
    requestAnimationFrame(() => this.heading()?.nativeElement.focus());
  }
  protected edit(google = false) {
    this.publishingGoogle.set(google);
    const state = this.status();
    const apple = google
      ? state?.google?.publishing
        ? state.google
        : undefined
      : state?.apple;
    this.selected.set(apple?.happeningIDs ?? []);
    this.all.set(!!apple && !apple.happeningIDs?.length);
    this.titles.set(!!apple?.showTitle);
    this.step("choose");
    if (google || state?.refreshChoices || state?.offset)
      this.send("status", true);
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
  private revoked() {
    this.notice.set(
      "Link revoked. Remove the subscription in Apple Calendar to clear old entries.",
    );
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
    quiet = false,
  ) {
    const spaceID = this.spaceID(),
      owner = this.owner(),
      current = this.status()?.apple,
      googleID = this.status()?.google?.id ?? this.status()?.pausedGoogleID;
    if (quiet && this.busy()) this.pendingReload.set(true);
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
      ...(action === "apple_create" || action === "apple_rotate"
        ? { otherID: googleID, allowOverlap: this.overlap() }
        : {}),
      ...(discover ? { discover: true, offset } : {}),
      ...(preview ? { preview: true } : {}),
      ...((discover || preview) && this.publishingGoogle()
        ? { googleSelection: true }
        : {}),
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
        // Preview is a subset. Mutations can retain old choices in the
        // merged status, but those may be for a different selection.
        value.refreshChoices =
          action !== "status" ||
          preview ||
          (discover && this.publishingGoogle());
        if (quiet) {
          this.status.set(value);
          return;
        }
        // The reply for a different Space has that Space's Google settings.
        // Never merge it into the current Space, including on failure.
        if (removing) {
          if (!value.appleAvailable || value.problem) {
            this.problem.set(
              value.problem ||
                "Cannot confirm revocation. Reload your calendars.",
            );
            return;
          }
          this.status.update(
            (s) =>
              s && {
                ...s,
                otherLinks: s.otherLinks?.filter(
                  (link) => link.id !== removing.id,
                ),
              },
          );
          this.step("status");
          this.revoked();
          return;
        }
        if (action === "status" || !value.appleAvailable) {
          if (
            (discover || preview) &&
            ((this.publishingGoogle()
              ? !value.google
              : !value.appleAvailable) ||
              current?.id !== value.apple?.id ||
              googleID !== (value.google?.id ?? value.pausedGoogleID))
          ) {
            // Draft results contain neither saved pause state nor a full
            // schedule. A changed connection needs a fresh status response.
            this.status.set(undefined);
            this.step("status");
            this.problem.set(
              "The connection changed. Reload status to review the current selection.",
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
            apple: value.apple,
            otherLinks: previous?.otherLinks,
            paused: undefined,
          }));
          this.issued.set(issuedURL ?? "");
          this.step(issuedURL ? "issued" : "status");
          if (action === "apple_remove") this.revoked();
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
  protected google(action: GoogleAction, state?: string, code?: string) {
    const spaceID = this.spaceID(),
      owner = this.owner(),
      google = this.status()?.google;
    if (!google || !spaceID || !owner || this.busy()) return;
    if (action === "publish" && !this.all() && !this.selected().length) return;
    const begin = action === "begin_publish" || action === "begin_read";
    if (begin && !this.consent.open()) {
      this.problem.set(
        "Allow pop-ups to connect your account, then try again.",
      );
      return;
    }
    this.problem.set("");
    this.notice.set("");
    this.busy.set(true);
    if (
      ["stop_read", "disconnect", "revoke_now", "finish"].includes(action) &&
      typeof BroadcastChannel !== "undefined"
    ) {
      const channel = new BroadcastChannel("sneat-calendar-settings");
      channel.postMessage(calendarViewID);
      channel.close();
    }
    const request: Observable<GoogleResult> = this.api.post("calendar/google", {
      action,
      spaceID,
      connectionID: google.id,
      ...(action === "finish" ? { state, code } : {}),
      ...(action === "recover" ? { calendarID: this.recovery().trim() } : {}),
      ...(action === "publish"
        ? {
            otherID: this.status()?.apple?.id,
            allowOverlap: this.overlap(),
            entireSpace: this.all(),
            showTitle: this.titles(),
            happeningIDs: this.all() ? [] : this.selected(),
          }
        : {}),
    });
    this.request = request.pipe(timeout(45000), take(1)).subscribe({
      next: (result) => {
        if (this.spaceID() !== spaceID || this.owner() !== owner) return;
        if (!begin && typeof BroadcastChannel !== "undefined") {
          const channel = new BroadcastChannel("sneat-calendar-settings");
          channel.postMessage(calendarViewID);
          channel.close();
        }
        this.status.update((previous) =>
          previous ? { ...previous, google: result.status } : previous,
        );
        if (begin) {
          this.waiting.set(true);
          this.consent.wait(result, (token, authCode) => {
            this.waiting.set(false);
            this.busy.set(false);
            if (!token || !authCode) {
              this.notice.set(
                "Connection cancelled. Existing calendars are unchanged.",
              );
              return;
            }
            this.google("finish", token, authCode);
          });
          return;
        }
        this.busy.set(false);
        this.step("status");
        this.recovery.set("");
        if (action === "publish")
          this.notice.set(
            "Sharing saved. Check status after Google refreshes.",
          );
        if (
          action === "stop_publish" ||
          action === "disconnect" ||
          action === "revoke_now"
        )
          this.notice.set("Stopping updates. Refresh status to check cleanup.");
      },
      error: () => {
        this.consent.close();
        this.busy.set(false);
        this.stop.set(undefined);
        this.problem.set(
          "Couldn’t confirm the Google change. Reload status before trying again. Reconnect using the original Google account.",
        );
      },
    });
  }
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
