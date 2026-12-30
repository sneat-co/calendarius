import { TestBed } from "@angular/core/testing";
import { SneatApiService } from "@sneat/api";
import { SneatAuthStateService } from "@sneat/auth-core";
import { BehaviorSubject, Subject, of, throwError } from "rxjs";
import { afterEach, describe, expect, it, vi } from "vitest";
import { CalendarConnectionsComponent } from "./calendar-connections.component";

const status = {
  appleAvailable: true,
  zone: "Europe/Dublin",
  from: "2026-03-01",
  to: "2026-09-27",
  choices: [
    {
      id: "piano",
      title: "Private piano",
      start: "2026-03-08T10:00:00Z",
      end: "2026-03-08T11:00:00+00:00",
    },
  ],
};
const apple = { id: "generation", showTitle: false, happeningIDs: ["piano"] };
const link = "https://calendar.example/subscription.ics?k=opaque";
function render() {
  const post = vi.fn().mockReturnValue(of(status));
  const authUser = new BehaviorSubject({ uid: "a" });
  TestBed.configureTestingModule({
    imports: [CalendarConnectionsComponent],
    providers: [
      { provide: SneatApiService, useValue: { post } },
      { provide: SneatAuthStateService, useValue: { authUser } },
    ],
  });
  const fixture = TestBed.createComponent(CalendarConnectionsComponent);
  const set = (space: string) => {
    fixture.componentRef.setInput("spaceID", space);
    fixture.detectChanges();
  };
  set("family");
  const page: HTMLElement = fixture.nativeElement;
  const button = (label: string) =>
    Array.from(page.querySelectorAll("button")).find((b) =>
      b.textContent?.trim().startsWith(label),
    )!;
  const click = (label: string) => {
    button(label).click();
    fixture.detectChanges();
  };
  const check = (index: number) => {
    page
      .querySelectorAll<HTMLInputElement>("input[type=checkbox]")
      [index].click();
    fixture.detectChanges();
  };
  return { post, authUser, fixture, set, page, button, click, check };
}
describe("Private subscriptions", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  });
  it("requires a selection, previews Busy and issues one private link", async () => {
    const { post, page, click, check, fixture, button } = render();
    expect(post).not.toHaveBeenCalled();
    click("Calendars");
    click("Subscribe");
    expect(button("Preview").disabled).toBe(true);
    check(1);
    click("Preview");
    expect(page.textContent).not.toContain("Private piano");
    expect(page.textContent).toContain("Busy");
    expect(page.textContent).not.toContain("UTCZ");
    expect(post).toHaveBeenCalledTimes(2);
    const pending = new Subject<unknown>();
    post.mockReturnValueOnce(pending);
    click("Create");
    click("Create");
    expect(post).toHaveBeenCalledTimes(3);
    expect(post).toHaveBeenLastCalledWith(
      "calendar/connections",
      expect.objectContaining({
        spaceID: "family",
        action: "apple_create",
        showTitle: false,
        happeningIDs: ["piano"],
      }),
    );
    pending.next({ appleAvailable: true, apple, issuedURL: link });
    fixture.detectChanges();
    expect(page.querySelector("input")?.value).toBe(link);
    const writeText = vi.fn().mockResolvedValue(undefined);
    vi.stubGlobal("navigator", { clipboard: { writeText } });
    click("Copy");
    await Promise.resolve();
    fixture.detectChanges();
    expect(writeText).toHaveBeenCalledWith(link);
    expect(page.textContent).toContain("Link copied");
    click("Hide");
    expect(page.textContent).toContain("No fetch recorded");
    expect(page.querySelector("input")).toBeNull();
    click("Close");
    expect(document.activeElement).toBe(button("Calendars"));
  });
  it("reloads after an uncertain create without issuing a second URL", () => {
    const { post, click, check, page } = render();
    click("Calendars");
    click("Subscribe");
    check(0);
    check(1);
    click("Preview");
    expect(page.textContent).toContain("Private piano");
    post.mockReturnValueOnce(throwError(() => new Error("private")));
    click("Create");
    expect(page.textContent).toContain("Couldn’t confirm");
    post.mockReturnValueOnce(of({ ...status, apple }));
    click("Reload");
    expect(page.textContent).toContain("connection changed");
    expect(post.mock.calls.map((c) => c[1].action)).toEqual([
      "status",
      "status",
      "apple_create",
      "status",
    ]);
    click("Replace link");
    post.mockReturnValueOnce(of({ ...status, apple }));
    click("Preview");
    expect(page.textContent).toContain("every device");
    post.mockReturnValueOnce(
      of({
        appleAvailable: true,
        apple: { ...apple, id: "next" },
        issuedURL: link,
      }),
    );
    click("Replace private");
    expect(post.mock.calls.at(-1)?.[1].connectionID).toBe("generation");
    click("Hide");
    click("Revoke");
    click("Cancel");
    click("Revoke");
    click("Revoke link");
    expect(post.mock.calls.at(-1)?.[1]).toEqual({
      spaceID: "family",
      connectionID: "next",
      action: "apple_remove",
    });
    expect(page.textContent).toContain("Link revoked");
  });
  it("revokes a former Space link without changing the current selection", () => {
    const { post, click, page } = render();
    post
      .mockReturnValueOnce(
        of({
          ...status,
          apple,
          google: {
            id: "g",
            connected: true,
            publishing: true,
            happeningIDs: ["piano"],
          },
          otherLinks: [{ spaceID: "old", id: "former" }],
        }),
      )
      .mockReturnValueOnce(
        of({
          appleAvailable: true,
          google: {
            id: "g",
            connected: true,
            publishing: true,
            showTitle: true,
          },
        }),
      );
    click("Calendars");
    click("Revoke link for");
    click("Revoke link");
    expect(post.mock.calls.at(-1)?.[1]).toEqual({
      spaceID: "old",
      connectionID: "former",
      action: "apple_remove",
    });
    expect(page.textContent).toContain("Link active");
    expect(page.textContent).not.toContain("My links in other Spaces");
    expect(page.textContent).toContain("Sharing Busy times only");
    expect(page.textContent).not.toContain("Sharing titles and times");
  });
  it("explains suppressed Google copies without previewing an entry that will not be sent", () => {
    const { post, page, click, check } = render();
    const google = { id: "g", connected: true };
    post.mockReturnValue(of({ ...status, google }));
    click("Calendars");
    click("Show in Google");
    expect(post.mock.calls.at(-1)?.[1]).toMatchObject({
      discover: true,
      googleSelection: true,
    });
    check(1);
    post.mockReturnValueOnce(
      of({ ...status, google, choices: [], excludedCopies: 1 }),
    );
    click("Preview");
    expect(post.mock.calls.at(-1)?.[1]).toMatchObject({
      preview: true,
      googleSelection: true,
    });
    expect(page.textContent).toContain("Hidden to avoid duplicates");
    expect(page.textContent).toContain("No entries will be shared");
    expect(page.querySelector("blockquote")).toBeNull();
    expect(page.textContent).not.toContain("Nothing scheduled");
  });
  it("keeps the Apple access warning out of the Google editor and restores it on cancel", () => {
    const { post, page, click } = render();
    post.mockReturnValue(
      of({
        ...status,
        apple,
        paused: "Replace this Apple link",
        google: { id: "g", connected: true },
      }),
    );
    click("Calendars");
    expect(page.textContent).toContain("Replace this Apple link");
    click("Show in Google");
    expect(page.textContent).not.toContain("Replace this Apple link");
    click("Cancel");
    expect(page.textContent).toContain("Replace this Apple link");
    click("Revoke link");
    expect(page.querySelector("h2")?.textContent).toContain("Apple Calendar");
  });
  it("returns to the Apple selection after browsing Google choices", () => {
    const { post, page, click } = render();
    const settings = { ...status, apple, google: { id: "g", connected: true } };
    post.mockReturnValue(of(settings));
    click("Calendars");
    post.mockReturnValueOnce(of({ ...settings, choices: [], more: true }));
    click("Show in Google");
    click("Cancel");
    click("Replace link");
    expect(post.mock.calls.at(-1)?.[1]).toMatchObject({
      discover: true,
      offset: 0,
    });
    expect(post.mock.calls.at(-1)?.[1].googleSelection).toBeUndefined();
    expect(page.textContent).toContain("Private piano");
    expect(page.textContent).not.toContain("missing from this list");
  });
  it("refreshes Apple choices after cancelling Google and revoking this Space's link", () => {
    const { post, page, click } = render();
    const google = { id: "g", connected: true };
    post.mockReturnValue(of({ ...status, google, apple }));
    click("Calendars");
    post.mockReturnValueOnce(of({ ...status, google, apple, choices: [] }));
    click("Show in Google");
    click("Cancel");
    click("Revoke link");
    post.mockReturnValueOnce(of({ appleAvailable: true, google }));
    click("Revoke link");
    post.mockReturnValue(of({ ...status, google }));
    click("Subscribe");
    expect(post.mock.calls.at(-1)?.[1]).toMatchObject({
      discover: true,
      offset: 0,
    });
    expect(page.textContent).toContain("Private piano");
  });
  it("never uses a stale Google preview as the Apple choice list", () => {
    const { post, page, click, check } = render();
    post.mockReturnValue(
      of({ ...status, apple, google: { id: "g", connected: true } }),
    );
    click("Calendars");
    click("Show in Google");
    check(1);
    const google = { id: "changed", connected: true };
    post.mockReturnValueOnce(of({ ...status, google, apple, choices: [] }));
    click("Preview");
    expect(page.textContent).toContain("connection changed");
    expect(page.textContent).not.toContain("Link active");
    post.mockReturnValue(
      of({ ...status, google, apple, paused: "Access changed" }),
    );
    click("Reload status");
    expect(post.mock.calls.at(-1)?.[1]).toEqual({
      action: "status",
      spaceID: "family",
      connectionID: undefined,
    });
    expect(page.textContent).toContain("Access changed");
    click("Replace link");
    expect(page.textContent).toContain("Private piano");
  });
  it("stops a Google preview if the provider goes offline with the same paused ID", () => {
    const { post, page, click, check } = render();
    post.mockReturnValue(
      of({ ...status, google: { id: "g", connected: true } }),
    );
    click("Calendars");
    click("Show in Google");
    check(1);
    post.mockReturnValueOnce(of({ ...status, pausedGoogleID: "g" }));
    click("Preview");
    expect(page.textContent).toContain("connection changed");
    expect(page.textContent).not.toContain("Share with Google");
    expect(page.querySelector("blockquote")).toBeNull();
  });
  it("offers a full disconnect when reading is the only Google grant", () => {
    const { post, page, click, button } = render();
    post.mockReturnValue(of({ ...status, google: { id: "g", reading: true } }));
    click("Calendars");
    expect(button("Stop reading Google")).toBeUndefined();
    click("Disconnect Google");
    expect(page.textContent).toContain("Google may remove permissions");
  });
  it("discovers more schedules only when requested", () => {
    const { post, click, page } = render();
    post.mockReturnValueOnce(of({ ...status, apple }));
    click("Calendars");
    click("Replace link");
    expect(post).toHaveBeenCalledTimes(1);
    post.mockReturnValueOnce(of({ ...status, apple, limited: true }));
    click("Show other");
    expect(post.mock.calls.at(-1)?.[1].discover).toBe(true);
    expect(page.textContent).toContain("Only part");
    post.mockReturnValueOnce(of({ ...status, apple }));
    click("Preview");
    expect(page.textContent).toContain("1 selected");
  });
  it("requests the exact selection before confirming across pages", () => {
    const { post, click, page, check } = render();
    post.mockReturnValueOnce(of({ ...status, more: true }));
    click("Calendars");
    click("Subscribe");
    check(1);
    post.mockReturnValueOnce(of({ ...status, offset: 100, choices: [] }));
    click("More happenings");
    expect(post.mock.calls.at(-1)?.[1].offset).toBe(100);
    click("Preview");
    expect(post.mock.calls.at(-1)?.[1]).toMatchObject({
      preview: true,
      happeningIDs: ["piano"],
    });
    expect(page.textContent).toContain("10:00 UTC");
    expect(page.textContent).not.toContain("Nothing scheduled");
  });
  it("binds the popup to this attempt and waits for explicit outbound consent", () => {
    const { post, click, page, fixture, check } = render();
    const popup = {
      location: { replace: vi.fn() },
      closed: false,
      close: vi.fn(),
    };
    vi.spyOn(window, "open").mockReturnValue(popup as unknown as Window);
    const google = { id: "g", connected: true, email: "owner@example.com" };
    post.mockReturnValueOnce(of({ ...status, google: { id: "" } }));
    click("Calendars");
    post.mockReturnValueOnce(
      of({
        status: { id: "pending" },
        authorizationURL:
          "https://accounts.google.com/o/oauth2/v2/auth?state=s",
        redirectOrigin: "https://api.example",
      }),
    );
    click("Connect Google");
    expect(popup.location.replace).toHaveBeenCalledTimes(1);
    const reply = (origin: string, state: string) => {
      const event = new Event("message");
      Object.assign(event, {
        origin,
        source: popup,
        data: { type: "sneat-calendar", code: "one-use", state },
      });
      window.dispatchEvent(event);
      fixture.detectChanges();
    };
    reply("https://elsewhere.example", "s");
    reply("https://api.example", "stale");
    expect(post).toHaveBeenCalledTimes(2);
    post.mockReturnValueOnce(of({ status: google }));
    reply("https://api.example", "s");
    reply("https://api.example", "s");
    expect(post).toHaveBeenCalledTimes(3);
    expect(post.mock.calls.at(-1)?.[1]).toMatchObject({
      connectionID: "pending",
      action: "finish",
      state: "s",
    });
    expect(page.textContent).toContain("not being shared");
    post.mockReturnValue(of({ ...status, google }));
    click("Show in Google");
    check(1);
    click("Preview");
    expect(page.textContent).not.toContain("Private piano");
    expect(page.textContent).toContain("owner@example.com");
    post.mockReturnValueOnce(
      of({ status: { ...google, id: "updated", publishing: true } }),
    );
    click("Share with Google");
    expect(post.mock.calls.at(-1)?.[1]).toMatchObject({
      connectionID: "g",
      action: "publish",
      showTitle: false,
      entireSpace: false,
      happeningIDs: ["piano"],
    });
    expect(page.textContent).toContain("Sharing saved");
  });
  it("requires a deliberate second route and checks for account changes", () => {
    const { post, click, page, check, button } = render();
    post.mockReturnValue(
      of({ ...status, google: { id: "g", connected: true }, apple }),
    );
    click("Calendars");
    click("Show in Google");
    check(0);
    click("Preview");
    expect(button("Share with Google").disabled).toBe(true);
    check(0);
    expect(button("Share with Google").disabled).toBe(false);
    click("Back");
    click("Cancel");
    click("Disconnect Google");
    click("Cancel");
    expect(page.textContent).toContain("Show in Google");
    expect(post.mock.calls.every((c) => c[1].action === "status")).toBe(true);
  });
  it("warns before forgetting the disconnected destination", () => {
    const { post, click, page } = render();
    post.mockReturnValueOnce(
      of({ ...status, google: { id: "old", email: "a@example.com" } }),
    );
    click("Calendars");
    click("Set up a new");
    expect(page.textContent).toContain("remove earlier copies");
    click("Cancel");
    expect(post).toHaveBeenCalledTimes(1);
    click("Set up a new");
    post.mockReturnValueOnce(of({ status: { id: "new" } }));
    click("Confirm");
    expect(post.mock.calls.at(-1)?.[1]).toMatchObject({
      action: "forget",
      connectionID: "old",
    });
  });
  it("cleans up cancelled and blocked sign-in", () => {
    const { post, click, page } = render();
    post.mockReturnValue(of({ ...status, google: { id: "" } }));
    const open = vi.spyOn(window, "open").mockReturnValue(null);
    click("Calendars");
    click("Connect Google");
    expect(page.textContent).toContain("Allow pop-ups");
    expect(post).toHaveBeenCalledTimes(1);
    const popup = {
      location: { replace: vi.fn() },
      closed: false,
      close: vi.fn(),
    };
    open.mockReturnValue(popup as unknown as Window);
    post.mockReturnValueOnce(
      of({
        status: { id: "pending" },
        authorizationURL: "https://accounts.google.com/?state=s",
        redirectOrigin: "https://api.example",
      }),
    );
    click("Connect Google");
    click("Close");
    expect(popup.close).toHaveBeenCalled();
  });
  it("requires a fresh edit if discovery races a rotation", () => {
    const { post, click, page } = render();
    post.mockReturnValueOnce(of({ ...status, apple }));
    click("Calendars");
    click("Replace link");
    post.mockReturnValueOnce(
      of({ ...status, apple: { ...apple, id: "next" } }),
    );
    click("Show other");
    expect(page.textContent).toContain("connection changed");
    expect(page.textContent).not.toContain("Preview");
  });
  it("clears private results on account or Space changes", () => {
    const { post, page, click, check, fixture, set, authUser } = render();
    click("Calendars");
    click("Subscribe");
    check(1);
    click("Preview");
    const pending = new Subject<unknown>();
    post.mockReturnValueOnce(pending);
    click("Create");
    authUser.next({ uid: "b" });
    fixture.detectChanges();
    pending.next({ ...status, apple, issuedURL: link });
    fixture.detectChanges();
    expect(page.querySelector("input")).toBeNull();
    expect(page.querySelector("section")).toBeNull();
    click("Calendars");
    click("Subscribe");
    set("other");
    expect(page.textContent).not.toContain("Private piano");
  });
  it("preserves a limited selection on retry and clears pending disclosures on close", () => {
    const { post, click, check, page, fixture } = render();
    click("Calendars");
    click("Subscribe");
    check(1);
    click("Preview");
    post.mockReturnValueOnce(throwError(() => new Error()));
    click("Create");
    click("Reload");
    click("Preview");
    expect(page.textContent).toContain("1 selected");
    const pending = new Subject<unknown>();
    post.mockReturnValueOnce(pending);
    click("Create");
    click("Close");
    pending.next({ ...status, apple, issuedURL: link });
    fixture.detectChanges();
    expect(page.querySelector("section")).toBeNull();
  });
});
