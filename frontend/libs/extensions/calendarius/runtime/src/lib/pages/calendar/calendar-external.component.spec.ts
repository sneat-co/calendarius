import { TestBed } from "@angular/core/testing";
import { SneatAuthStateService } from "@sneat/auth-core";
import { SneatApiService } from "@sneat/api";
import { of, Subject, throwError } from "rxjs";
import { describe, expect, it, vi } from "vitest";
import { CalendarExternalComponent } from "./calendar-external.component";

function render() {
  const post = vi.fn();
  TestBed.configureTestingModule({
    imports: [CalendarExternalComponent],
    providers: [
      {
        provide: SneatAuthStateService,
        useValue: { authUser: of({ uid: "u" }) },
      },
      { provide: SneatApiService, useValue: { post } },
    ],
  });
  const fixture = TestBed.createComponent(CalendarExternalComponent);
  const set = (name: string, value: string | boolean) => {
    fixture.componentRef.setInput(name, value);
    fixture.detectChanges();
  };
  fixture.componentRef.setInput("spaceID", "family");
  fixture.componentRef.setInput("connectionID", "g");
  set("date", "2026-03-08");
  const page = fixture.nativeElement as HTMLElement;
  const click = (label: string) => {
    Array.from(page.querySelectorAll("button"))
      .find((x) => x.textContent?.trim().startsWith(label))!
      .click();
    fixture.detectChanges();
  };
  return { page, set, post, fixture, click };
}
const view = {
  connectionID: "g",
  zone: "UTC",
  date: "2026-03-08",
  events: [
    {
      title: "Private meeting",
      start: "2026-03-08T10:00:00Z",
      end: "2026-03-08T11:00:00Z",
    },
  ],
};
describe("My private calendars", () => {
  it("does not fetch until requested and invalidates on navigation, hide and permission failure", () => {
    const { post, page, set, fixture, click } = render();
    expect(post).not.toHaveBeenCalled();
    const late = new Subject<unknown>();
    post
      .mockReturnValueOnce(late)
      .mockReturnValueOnce(of({ ...view, events: [] }));
    click("Show private");
    expect(post.mock.calls[0][1]).toMatchObject({
      days: 1,
      date: "2026-03-08",
      action: "events",
    });
    set("tab", "week");
    expect(post.mock.calls[1][1].days).toBe(7);
    late.next(view);
    fixture.detectChanges();
    expect(page.textContent).not.toContain("Private meeting");
    post.mockReturnValueOnce(of(view));
    click("Refresh");
    expect(page.textContent).toContain("Private meeting");
    post.mockReturnValueOnce(throwError(() => new Error("private")));
    click("Refresh");
    expect(page.textContent).toContain("unavailable");
    expect(page.textContent).not.toContain("Private meeting");
    click("Hide private");
    set("tab", "singles");
    expect(page.textContent).toContain("Open Day");
    expect(post).toHaveBeenCalledTimes(4);
  });
  it("keeps all calendars hidden until explicit selection and treats Busy separately", () => {
    const { page, fixture, post, click } = render();
    const revised = vi.fn();
    fixture.componentInstance.revised.subscribe(revised);
    post.mockReturnValueOnce(
      of({ connectionID: "g", calendars: [{ key: "one", label: "Work" }] }),
    );
    click("Choose private");
    const select = page.querySelector("select")!;
    expect(select.value).toBe("off");
    for (const mode of ["titles", "off", "busy"]) {
      select.value = mode;
      select.dispatchEvent(new Event("change"));
      fixture.detectChanges();
    }
    post.mockReturnValueOnce(of({ connectionID: "new", selection: [] }));
    click("Save private");
    expect(post.mock.calls[1][1]).toMatchObject({
      selection: [{ key: "one", titles: false }],
      action: "select",
    });
    expect(revised).toHaveBeenCalledWith("new");
    expect(page.textContent).not.toContain("Work");
  });
  it("clears the layer on account changes and editing", () => {
    const { post, page, set, click } = render();
    post.mockReturnValueOnce(of(view));
    click("Show private");
    expect(page.textContent).toContain("Private meeting");
    set("disabled", true);
    expect(page.textContent).not.toContain("Private meeting");
    set("disabled", false);
    expect(post).toHaveBeenCalledTimes(1);
  });

  it("loads the next private page and clears all results on a failed page", () => {
    const { post, page, click } = render();
    post
      .mockReturnValueOnce(of({ ...view, next: "one" }))
      .mockReturnValueOnce(of({ ...view, events: [], next: "two" }))
      .mockReturnValueOnce(throwError(() => new Error()));
    click("Show private");
    expect(page.textContent).toContain("Incomplete");
    click("Load more");
    expect(post.mock.calls.at(-1)?.[1].cursor).toBe("one");
    expect(page.textContent).toContain("Private meeting");
    click("Load more");
    expect(page.textContent).not.toContain("Private meeting");
  });
  it("invalidates an outstanding request when another tab changes privacy", () => {
    const { post, page, click, fixture } = render();
    const delayed = new Subject<unknown>();
    const reload = vi.fn();
    fixture.componentInstance.reload.subscribe(reload);
    post.mockReturnValueOnce(delayed);
    click("Show private");
    window.dispatchEvent(new Event("pagehide"));
    delayed.next(view);
    window.dispatchEvent(new Event("pageshow"));
    fixture.detectChanges();
    expect(page.textContent).not.toContain("Private meeting");
    expect(reload).toHaveBeenCalled();
  });
  it("stays in the editor across date changes and reconciles failed commits", () => {
    const { post, fixture, set, page, click } = render();
    const pending = new Subject<unknown>();
    post
      .mockReturnValueOnce(
        of({ connectionID: "g", calendars: [{ key: "one", label: "School" }] }),
      )
      .mockReturnValueOnce(pending)
      .mockReturnValueOnce(of({ google: { id: "g", reading: true } }));
    click("Choose private");
    const select = page.querySelector("select")!;
    select.value = "busy";
    select.dispatchEvent(new Event("change"));
    click("Save private");
    set("date", "2026-03-09");
    expect(post).toHaveBeenCalledTimes(2);
    pending.error(new Error());
    fixture.detectChanges();
    expect(page.textContent).toContain("ready to retry");
    expect(select.value).toBe("busy");
  });

  it("keeps an uncertain draft and save alive across visibility changes", () => {
    const { page, post, fixture, click } = render();
    const pending = new Subject<unknown>();
    post
      .mockReturnValueOnce(
        of({ connectionID: "g", calendars: [{ key: "one", label: "School" }] }),
      )
      .mockReturnValueOnce(pending)
      .mockReturnValueOnce(throwError(() => new Error()));
    click("Choose private");
    const select = page.querySelector("select")!;
    select.value = "busy";
    select.dispatchEvent(new Event("change"));
    click("Save private");
    window.dispatchEvent(new Event("pagehide"));
    pending.error(new Error());
    fixture.detectChanges();
    expect(page.textContent).toContain("Could not confirm");
    expect(page.querySelector("select")?.value).toBe("busy");
  });
});
